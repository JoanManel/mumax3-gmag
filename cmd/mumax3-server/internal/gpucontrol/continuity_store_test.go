package gpucontrol

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/mumax/3/cmd/mumax3-server/internal/continuity"
)

func protectedPaths(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	dbdir, mdir := filepath.Join(root, "db"), filepath.Join(root, "outside")
	require(t, os.Mkdir(dbdir, 0700))
	require(t, os.Mkdir(mdir, 0700))
	return filepath.Join(dbdir, "state.db"), filepath.Join(mdir, "witness.json")
}
func TestProtectedRestartAndOldRestore(t *testing.T) {
	path, marker := protectedPaths(t)
	ids, spec := wireFixture()
	m, err := initializeProtected(path, marker, ids, spec)
	require(t, err)
	require(t, m.SetEnabled(wireA, true))
	_, err = m.wirePermission(wireRaw(t, wireOp(t, m, "grant", "33333333-4444-5555-6666-777777777777", "1")))
	require(t, err)
	require(t, m.Close())
	old, err := os.ReadFile(path)
	require(t, err)
	first, err := continuity.Bind(path, marker)
	require(t, err)
	oldWitness, err := first.Read()
	require(t, err)
	if oldWitness.State != "clean" {
		t.Fatal(oldWitness)
	}
	m, err = openProtected(path, marker, ids, spec)
	require(t, err)
	if !m.Snapshot()[0].Eligible() {
		t.Fatal("clean restart lost permission")
	}
	_, err = m.wirePermission(wireRaw(t, wireOp(t, m, "deny", "44444444-5555-6666-7777-888888888888", "2")))
	require(t, err)
	require(t, m.Close())
	newer, err := first.Read()
	require(t, err)
	if newer.State != "clean" || newer.CheckpointID == oldWitness.CheckpointID {
		t.Fatal(newer)
	}
	require(t, os.WriteFile(path, old, 0600))
	_, err = openProtected(path, marker, ids, spec)
	expect(t, err, ErrPersistence)
	// The new witness is preserved; restoration never regenerates it from DB.
	require(t, first.Verify(newer))
	st, err := acquireStore(path, false, 5)
	require(t, err)
	defer st.close()
	var recovery int
	require(t, st.db.QueryRow("SELECT recovery_required FROM metadata").Scan(&recovery))
	if recovery != 1 {
		t.Fatal(recovery)
	}
}
func TestProtectedPendingClose(t *testing.T) {
	path, marker := protectedPaths(t)
	ids, spec := wireFixture()
	m, err := initializeProtected(path, marker, ids, spec)
	require(t, err)
	require(t, m.SetEnabled(wireA, true))
	_, err = m.wirePermission(wireRaw(t, wireOp(t, m, "grant", "33333333-4444-5555-6666-777777777777", "1")))
	require(t, err)
	tok, err := m.BeginClaim(wireA, "peer")
	require(t, err)
	expect(t, m.Close(), ErrBlocked)
	w, err := continuity.Bind(path, marker)
	require(t, err)
	r, err := w.Read()
	require(t, err)
	if r.State != "running" {
		t.Fatal(r)
	}
	_, err = openProtected(path, marker, ids, spec)
	expect(t, err, ErrPersistence)
	st, err := acquireStore(path, false, 5)
	require(t, err)
	defer st.close()
	var oid string
	require(t, st.db.QueryRow("SELECT operation_id FROM operations").Scan(&oid))
	if oid != tok.OperationID {
		t.Fatal(oid, tok)
	}
}
func TestProtectedMissingWitnessBlocksClaim(t *testing.T) {
	path, marker := protectedPaths(t)
	ids, spec := wireFixture()
	m, err := initializeProtected(path, marker, ids, spec)
	require(t, err)
	defer func() { _ = m.Close() }()
	require(t, m.SetEnabled(wireA, true))
	_, err = m.wirePermission(wireRaw(t, wireOp(t, m, "grant", "33333333-4444-5555-6666-777777777777", "1")))
	require(t, err)
	require(t, os.Remove(marker))
	tok, err := m.BeginClaim(wireA, "peer")
	expect(t, err, ErrPersistence)
	if tok != (Token{}) || m.Snapshot()[0].Eligible() {
		t.Fatal(tok, m.Snapshot())
	}
	expect(t, m.Close(), ErrPersistence)
	_, err = openProtected(path, marker, ids, spec)
	expect(t, err, ErrPersistence)
}
func TestProtectedCloseCheckpointCrashHelper(t *testing.T) {
	path, marker := os.Getenv("GMAG_PROTECTED_DB"), os.Getenv("GMAG_PROTECTED_WITNESS")
	if path == "" {
		return
	}
	ids, spec := wireFixture()
	m, err := initializeProtected(path, marker, ids, spec)
	require(t, err)
	tx, err := m.store.db.Begin()
	require(t, err)
	_, err = tx.Exec("UPDATE metadata SET revision=revision+1,controller_dirty=0")
	require(t, err)
	_, err = m.store.prepareCheckpoint(tx, "clean")
	require(t, err)
	require(t, tx.Commit())
	// The real SQLite checkpoint is committed, but clean has not been published.
	os.Exit(19)
}
func TestProtectedCrashBeforeCleanMarker(t *testing.T) {
	path, marker := protectedPaths(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestProtectedCloseCheckpointCrashHelper$")
	cmd.Env = append(os.Environ(), "GMAG_PROTECTED_DB="+path, "GMAG_PROTECTED_WITNESS="+marker)
	out, err := cmd.CombinedOutput()
	exit, ok := err.(*exec.ExitError)
	if !ok || exit.ExitCode() != 19 {
		t.Fatalf("child: %v %s", err, out)
	}
	ids, spec := wireFixture()
	_, err = openProtected(path, marker, ids, spec)
	expect(t, err, ErrPersistence)
	w, err := continuity.Bind(path, marker)
	require(t, err)
	r, err := w.Read()
	require(t, err)
	if r.State != "running" {
		t.Fatal(r)
	}
}
func TestProtectedDigestAndLegacyGate(t *testing.T) {
	path, marker := protectedPaths(t)
	ids, spec := wireFixture()
	m, err := initializeProtected(path, marker, ids, spec)
	require(t, err)
	_, err = openProtected(path, marker, ids, spec)
	expect(t, err, ErrPersistence)
	require(t, m.Close())
	_, err = Open(path, ids)
	expect(t, err, ErrPersistence)
	_, err = openEnrolled(path, ids, spec)
	expect(t, err, ErrPersistence)
	st, err := acquireStore(path, false, 5)
	require(t, err)
	_, err = st.db.Exec("UPDATE gpus SET enabled=1 WHERE uuid=?", wireA)
	require(t, err)
	require(t, st.close())
	_, err = openProtected(path, marker, ids, spec)
	expect(t, err, ErrPersistence)
}
