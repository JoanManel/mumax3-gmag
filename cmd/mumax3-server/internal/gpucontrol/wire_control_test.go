package gpucontrol

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mumax/3/cmd/mumax3-server/internal/coordwire"
)

const wireA = "GPU-00000000-0000-0000-0000-000000000001"
const wireB = "GPU-00000000-0000-0000-0000-000000000002"

func wireFixture() ([]Identity, enrollmentSpec) {
	a, b := []any{"Host-A", wireA}, []any{"Host-A", wireB}
	return []Identity{{wireA, 0}, {wireB, 1}}, enrollmentSpec{AuthorityID: "Central-A", AuthorityLineage: "11111111-2222-3333-4444-555555555555", RecipientID: "MuMax-A", HostID: "Host-A", ConfigDigest: strings.Repeat("a", 64), Profiles: [][]any{{"gmag-gpu-mapping/1", "MuMax-A", "Profile-A", "1", []any{a, b}, []any{[]any{"Scope-A", []any{a}}, []any{"Scope-B", []any{b}}}}}}
}
func TestEnrollmentValidation(t *testing.T) {
	ids, s := wireFixture()
	e, err := validateEnrollment(s, ids)
	require(t, err)
	if len(e.devices) != 2 {
		t.Fatal(e)
	}
	s.ConfigDigest = strings.Repeat("b", 64)
	other, err := validateEnrollment(s, ids)
	require(t, err)
	if other.canonical == e.canonical {
		t.Fatal("config digest ignored")
	}
	s.Profiles[0][2] = "Changed"
	if _, ok := e.profiles["Profile-A"]; !ok {
		t.Fatal("mutable enrollment")
	}
	_, s = wireFixture()
	s.Profiles = append(s.Profiles, append([]any(nil), s.Profiles[0]...))
	s.Profiles[1][2] = "Profile-B"
	_, err = validateEnrollment(s, ids)
	expect(t, err, ErrIdentity)
	_, s = wireFixture()
	_, err = validateEnrollment(s, ids[:1])
	expect(t, err, ErrIdentity)
}
func wireOp(t *testing.T, m *DurableManager, action, oid, revision string) map[string]any {
	t.Helper()
	e := m.store.enrollment
	p := e.profiles["Profile-A"]
	v := p.Values()
	lineage, err := coordwire.HexUUID(m.store.storeID)
	require(t, err)
	return map[string]any{"protocol": "gmag-gpu-control/1", "action": action, "operation_id": oid, "reservation_id": "22222222-3333-4444-5555-666666666666", "authority_id": e.authorityID, "authority_lineage": e.authorityLineage, "recipient_id": e.recipientID, "recipient_lineage": lineage, "expected_control_revision": revision, "profile_id": v[2], "profile_revision": v[3], "mapping_digest": p.Digest(), "gpu_keys": v[4], "scope": []any{"Scope-A", "Scope-B"}}
}
func wireRaw(t *testing.T, o map[string]any) []byte {
	t.Helper()
	b, err := json.Marshal(o)
	require(t, err)
	return b
}
func TestWireDurableReceipt(t *testing.T) {
	ids, s := wireFixture()
	path := filepath.Join(t.TempDir(), "state.db")
	m, err := initializeEnrolled(path, ids, s)
	require(t, err)
	defer func() { _ = m.Close() }()
	require(t, m.SetEnabled(wireA, true))
	require(t, m.SetEnabled(wireB, true))
	if m.Snapshot()[0].Eligible() {
		t.Fatal("initial grant")
	}
	grant := wireOp(t, m, "grant", "33333333-4444-5555-6666-777777777777", "2")
	partial := wireOp(t, m, "grant", grant["operation_id"].(string), "2")
	partial["scope"] = []any{"Scope-A"}
	_, err = m.wirePermission(wireRaw(t, partial))
	expect(t, err, ErrIdentity)
	body, err := m.wirePermission(wireRaw(t, grant))
	require(t, err)
	r, err := coordwire.ParseReceipt(body)
	require(t, err)
	if r["new_control_revision"] != "3" || !m.Snapshot()[0].Eligible() || !m.Snapshot()[1].Eligible() {
		t.Fatal(r, m.Snapshot())
	}
	other := wireOp(t, m, "grant", "44444444-5555-6666-7777-888888888888", "3")
	other["reservation_id"] = "55555555-6666-7777-8888-999999999999"
	_, err = m.wirePermission(wireRaw(t, other))
	expect(t, err, ErrBlocked)
	claim, err := m.BeginClaim(wireA, "peer")
	require(t, err)
	veto := wireOp(t, m, "deny", "66666666-7777-8888-9999-aaaaaaaaaaaa", "3")
	_, err = m.wirePermission(wireRaw(t, veto))
	require(t, err)
	if m.Snapshot()[0].Token != claim || m.Snapshot()[0].externalDrained() || !m.Snapshot()[1].externalDrained() {
		t.Fatal(m.Snapshot())
	}
	require(t, m.ResolveClaim(claim, NoGrant, ""))
	require(t, m.Close())
	m, err = openEnrolled(path, ids, s)
	require(t, err)
	replay, err := m.wirePermission(wireRaw(t, grant))
	require(t, err)
	if !bytes.Equal(body, replay) || m.controlRevision != 4 || m.Snapshot()[0].Eligible() {
		t.Fatal("replay changed state")
	}
	grant["action"] = "deny"
	_, err = m.wirePermission(wireRaw(t, grant))
	expect(t, err, errOperationConflict)
	require(t, m.Close())
	_, err = Open(path, ids)
	expect(t, err, ErrPersistence)
	_, err = openWithMode(path, ids, []string{wireA, wireB})
	expect(t, err, ErrPersistence)
	s.ConfigDigest = strings.Repeat("b", 64)
	_, err = openEnrolled(path, ids, s)
	expect(t, err, ErrPersistence)
}
func TestWireReceiptRollbackAndMappingGate(t *testing.T) {
	ids, s := wireFixture()
	m, err := initializeEnrolled(filepath.Join(t.TempDir(), "state.db"), ids, s)
	require(t, err)
	defer func() { _ = m.Close() }()
	require(t, m.SetEnabled(wireA, true))
	o := wireOp(t, m, "grant", "33333333-4444-5555-6666-777777777777", "1")
	_, err = m.store.db.Exec("CREATE TRIGGER reject_wire BEFORE INSERT ON external_receipts BEGIN SELECT RAISE(ABORT,'injected receipt failure'); END")
	require(t, err)
	body, err := m.wirePermission(wireRaw(t, o))
	expect(t, err, ErrPersistence)
	if body != nil || m.Snapshot()[0].Healthy {
		t.Fatal("uncommitted receipt or health")
	}
	var count, allowed, rev int
	require(t, m.store.db.QueryRow("SELECT count(*) FROM external_receipts").Scan(&count))
	require(t, m.store.db.QueryRow("SELECT sum(external_allowed) FROM gpus").Scan(&allowed))
	require(t, m.store.db.QueryRow("SELECT control_revision FROM metadata").Scan(&rev))
	if count != 0 || allowed != 0 || rev != 1 {
		t.Fatal(count, allowed, rev)
	}
}
func TestWireMappingChangedBlocksClaim(t *testing.T) {
	ids, s := wireFixture()
	m, err := initializeEnrolled(filepath.Join(t.TempDir(), "state.db"), ids, s)
	require(t, err)
	defer func() { _ = m.Close() }()
	require(t, m.SetEnabled(wireA, true))
	_, err = m.wirePermission(wireRaw(t, wireOp(t, m, "grant", "33333333-4444-5555-6666-777777777777", "1")))
	require(t, err)
	_, err = m.store.db.Exec("UPDATE effective_enrollment SET canonical='different'")
	require(t, err)
	token, err := m.BeginClaim(wireA, "peer")
	expect(t, err, ErrPersistence)
	if token != (Token{}) || m.Snapshot()[0].Eligible() {
		t.Fatal(token, m.Snapshot())
	}
}
