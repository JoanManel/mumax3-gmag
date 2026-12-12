package gpucontrol

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func testCommand(m *DurableManager, allowed bool, uuids ...string) (externalCommand, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return externalCommand{}, err
	}
	recipient, revision, _ := m.controlView()
	return externalCommand{RecipientID: recipient, OperationID: hex.EncodeToString(id[:]), Binding: strings.Repeat("a", 64), ExpectedRevision: revision, UUIDs: uuids, Allowed: allowed}, nil
}

// Exercise the prior durable permission tests through the receipt-bearing path.
// This helper exists only in tests; no raw durable setter remains in production.
func (m *DurableManager) setExternalPermission(uuid string, allowed bool) error {
	c, err := testCommand(m, allowed, uuid)
	if err != nil {
		return err
	}
	_, err = m.externalPermissionCommand(c)
	return err
}

func newTestCommand(t *testing.T, m *DurableManager, allowed bool, uuids ...string) externalCommand {
	t.Helper()
	c, err := testCommand(m, allowed, uuids...)
	require(t, err)
	return c
}

func TestNormalizeExternalCommand(t *testing.T) {
	c := externalCommand{RecipientID: strings.Repeat("1", 32), OperationID: strings.Repeat("2", 32), Binding: strings.Repeat("3", 64), ExpectedRevision: 7, UUIDs: []string{"GPU-b", "GPU-a"}, Allowed: true}
	n, h, err := normalizeExternal(c)
	require(t, err)
	if !validDigest(h) || n.UUIDs[0] != "GPU-a" || c.UUIDs[0] != "GPU-b" {
		t.Fatal(n, h, c)
	}
	_, h2, err := normalizeExternal(n)
	require(t, err)
	if h != h2 {
		t.Fatal("order-dependent digest")
	}
	n.Allowed = false
	_, h2, err = normalizeExternal(n)
	require(t, err)
	if h == h2 {
		t.Fatal("permission not bound")
	}
	n = c
	n.UUIDs = []string{"GPU-a", "GPU-a"}
	_, _, err = normalizeExternal(n)
	expect(t, err, ErrIdentity)
	n.UUIDs = []string{"\xff"}
	_, _, err = normalizeExternal(n)
	expect(t, err, ErrIdentity)
}

func TestExternalReceiptReplayAndRevision(t *testing.T) {
	path, ids, m := durableManagedFixture(t)
	require(t, m.SetEnabled("GPU-a", true))
	if m.controlRevision != 1 {
		t.Fatal(m.controlRevision)
	}
	require(t, m.SetEnabled("GPU-a", true))
	if m.controlRevision != 1 {
		t.Fatal("no-op manual change advanced control revision")
	}
	grant := newTestCommand(t, m, true, "GPU-a")
	receipt, err := m.externalPermissionCommand(grant)
	require(t, err)
	if receipt.Before != 1 || receipt.After != 2 || !m.Snapshot()[0].Eligible() {
		t.Fatal(receipt, m.Snapshot())
	}
	claim, err := m.BeginClaim("GPU-a", "peer")
	require(t, err)
	require(t, m.ResolveClaim(claim, Granted, "job"))
	require(t, m.Start(claim))
	require(t, m.Finish(claim))
	require(t, m.Complete(claim))
	if m.controlRevision != receipt.After {
		t.Fatal("execution advanced control revision")
	}
	require(t, m.SetEnabled("GPU-a", false))
	veto := newTestCommand(t, m, false, "GPU-a")
	if veto.ExpectedRevision != 3 {
		t.Fatal(veto)
	}
	_, err = m.externalPermissionCommand(veto)
	require(t, err)
	require(t, m.SetEnabled("GPU-a", true))
	replay, err := m.externalPermissionCommand(grant)
	require(t, err)
	if replay != receipt || m.controlRevision != 5 || !m.Snapshot()[0].externalDrained() {
		t.Fatal(replay, receipt, m.controlRevision, m.Snapshot())
	}
	conflict := grant
	conflict.Binding = strings.Repeat("b", 64)
	_, err = m.externalPermissionCommand(conflict)
	expect(t, err, errOperationConflict)
	stale := newTestCommand(t, m, true, "GPU-a")
	stale.ExpectedRevision = grant.ExpectedRevision
	_, err = m.externalPermissionCommand(stale)
	expect(t, err, ErrRevision)
	require(t, m.Close())
	m, err = openWithMode(path, ids, []string{"GPU-a"})
	require(t, err)
	defer func() { _ = m.Close() }()
	replay, err = m.externalPermissionCommand(grant)
	require(t, err)
	if replay != receipt || m.controlRevision != 5 || m.Snapshot()[0].Eligible() {
		t.Fatal(replay, m.controlRevision, m.Snapshot())
	}
}

func TestExternalReceiptGroupAtomicity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.sqlite3")
	ids := []Identity{{"GPU-a", 0}, {"GPU-b", 1}, {"GPU-c", 2}}
	m, err := initializeWithMode(path, ids, []string{"GPU-a", "GPU-b"})
	require(t, err)
	defer func() { _ = m.Close() }()
	for _, id := range ids {
		require(t, m.SetEnabled(id.UUID, true))
	}
	invalid := newTestCommand(t, m, true, "GPU-a", "GPU-c")
	_, err = m.externalPermissionCommand(invalid)
	expect(t, err, ErrBlocked)
	if m.controlRevision != 3 || m.Snapshot()[0].Eligible() || m.Snapshot()[1].Eligible() || !m.Snapshot()[2].Eligible() {
		t.Fatal(m.Snapshot())
	}
	c := newTestCommand(t, m, true, "GPU-b", "GPU-a")
	r, err := m.externalPermissionCommand(c)
	require(t, err)
	c.UUIDs = []string{"GPU-a", "GPU-b"}
	r2, err := m.externalPermissionCommand(c)
	require(t, err)
	if r != r2 || !m.Snapshot()[0].Eligible() || !m.Snapshot()[1].Eligible() || m.controlRevision != 4 {
		t.Fatal(r, r2, m.Snapshot())
	}
	claim, err := m.BeginClaim("GPU-a", "peer")
	require(t, err)
	veto := newTestCommand(t, m, false, "GPU-a", "GPU-b")
	_, err = m.externalPermissionCommand(veto)
	require(t, err)
	if s := m.Snapshot(); s[0].Token != claim || s[0].externalDrained() || !s[1].externalDrained() || !s[2].Eligible() {
		t.Fatal(s)
	}
	require(t, m.ResolveClaim(claim, NoGrant, ""))
	if !m.Snapshot()[0].externalDrained() {
		t.Fatal(m.Snapshot())
	}
	var count int
	require(t, m.store.db.QueryRow("SELECT count(*) FROM external_receipts").Scan(&count))
	if count != 2 || m.controlRevision != 5 {
		t.Fatal(count, m.controlRevision)
	}
}

func TestExternalReceiptInsertRollback(t *testing.T) {
	path, ids, m := durableManagedFixture(t)
	require(t, m.SetEnabled("GPU-a", true))
	c := newTestCommand(t, m, true, "GPU-a")
	_, err := m.store.db.Exec("CREATE TRIGGER reject_receipt BEFORE INSERT ON external_receipts BEGIN SELECT RAISE(ABORT,'injected receipt failure'); END")
	require(t, err)
	r, err := m.externalPermissionCommand(c)
	expect(t, err, ErrPersistence)
	if r != (externalReceipt{}) {
		t.Fatal("uncommitted receipt escaped", r)
	}
	var allowed, count, control int
	require(t, m.store.db.QueryRow("SELECT external_allowed FROM gpus WHERE uuid='GPU-a'").Scan(&allowed))
	require(t, m.store.db.QueryRow("SELECT count(*) FROM external_receipts").Scan(&count))
	require(t, m.store.db.QueryRow("SELECT control_revision FROM metadata").Scan(&control))
	if allowed != 0 || count != 0 || control != 1 || m.Snapshot()[0].Healthy {
		t.Fatal(allowed, count, control, m.Snapshot())
	}
	expect(t, m.Close(), ErrPersistence)
	m, err = openWithMode(path, ids, []string{"GPU-a"})
	require(t, err)
	defer func() { _ = m.Close() }()
	if !m.Snapshot()[0].RecoveryRequired || m.Snapshot()[0].Eligible() {
		t.Fatal(m.Snapshot())
	}
	_, err = m.externalPermissionCommand(c)
	expect(t, err, ErrBlocked)
}

func TestExternalReceiptCompetingRevision(t *testing.T) {
	_, _, m := durableManagedFixture(t)
	c1 := newTestCommand(t, m, true, "GPU-a")
	c2 := newTestCommand(t, m, false, "GPU-a")
	var wg sync.WaitGroup
	var e1, e2 error
	wg.Add(2)
	go func() { defer wg.Done(); _, e1 = m.externalPermissionCommand(c1) }()
	go func() { defer wg.Done(); _, e2 = m.externalPermissionCommand(c2) }()
	wg.Wait()
	if !((e1 == nil && e2 == ErrRevision) || (e2 == nil && e1 == ErrRevision)) {
		t.Fatal(e1, e2)
	}
	var count int
	require(t, m.store.db.QueryRow("SELECT count(*) FROM external_receipts").Scan(&count))
	if count != 1 || m.controlRevision != 1 {
		t.Fatal(count, m.controlRevision)
	}
}

func TestExternalReceiptCrashHelper(t *testing.T) {
	path := os.Getenv("GMAG_TEST_RECEIPT_CRASH_DB")
	if path == "" {
		return
	}
	m, err := initializeWithMode(path, []Identity{{"GPU-a", 0}}, []string{"GPU-a"})
	require(t, err)
	require(t, m.SetEnabled("GPU-a", true))
	c := newTestCommand(t, m, true, "GPU-a")
	c.OperationID = strings.Repeat("4", 32)
	_, err = m.externalPermissionCommand(c)
	require(t, err)
	// No clean close and no acknowledgement to the caller.
	os.Exit(19)
}

func TestExternalReceiptAfterAbruptExit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.sqlite3")
	cmd := exec.Command(os.Args[0], "-test.run=^TestExternalReceiptCrashHelper$")
	cmd.Env = append(os.Environ(), "GMAG_TEST_RECEIPT_CRASH_DB="+path)
	out, err := cmd.CombinedOutput()
	exit, ok := err.(*exec.ExitError)
	if !ok || exit.ExitCode() != 19 {
		t.Fatalf("child did not reach committed receipt: %v %s", err, out)
	}
	m, err := openWithMode(path, []Identity{{"GPU-a", 0}}, []string{"GPU-a"})
	require(t, err)
	defer func() { _ = m.Close() }()
	r, found, err := m.store.receipt(strings.Repeat("4", 32))
	require(t, err)
	if !found || r.After != 2 || !m.Snapshot()[0].externalAllowed || !m.Snapshot()[0].RecoveryRequired || m.Snapshot()[0].Eligible() {
		t.Fatal(r, m.Snapshot())
	}
	c := externalCommand{RecipientID: r.RecipientID, OperationID: r.OperationID, Binding: strings.Repeat("a", 64), ExpectedRevision: r.Before, UUIDs: []string{"GPU-a"}, Allowed: true}
	_, err = m.externalPermissionCommand(c)
	expect(t, err, ErrBlocked)
}

func TestExternalReceiptRejectsOldManagedSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.sqlite3")
	s, err := acquireStore(path, true, 2)
	require(t, err)
	tx, err := s.db.Begin()
	require(t, err)
	_, err = tx.Exec(schemaSQL)
	require(t, err)
	_, err = tx.Exec(schemaV2SQL)
	require(t, err)
	_, err = tx.Exec("INSERT INTO metadata VALUES (1,2,?,0,0,0,0)", strings.Repeat("5", 32))
	require(t, err)
	_, err = tx.Exec("INSERT INTO gpus(uuid,slot,managed) VALUES ('GPU-a',0,1)")
	require(t, err)
	require(t, tx.Commit())
	require(t, s.close())
	_, err = openWithMode(path, []Identity{{"GPU-a", 0}}, []string{"GPU-a"})
	expect(t, err, ErrPersistence)
}
