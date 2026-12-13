package continuity

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T) (*Witness, Record) {
	t.Helper()
	root := t.TempDir()
	dbdir, mdir := filepath.Join(root, "db"), filepath.Join(root, "outside")
	for _, d := range []string{dbdir, mdir} {
		if e := os.Mkdir(d, 0700); e != nil {
			t.Fatal(e)
		}
	}
	db, marker := filepath.Join(dbdir, "state.db"), filepath.Join(mdir, "witness.json")
	if e := os.WriteFile(db, []byte("fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	w, e := Bind(db, marker)
	if e != nil {
		t.Fatal(e)
	}
	return w, Record{Protocol: Protocol, StoreID: strings.Repeat("a", 32), CheckpointID: strings.Repeat("b", 32), Revision: 1, Digest: strings.Repeat("c", 64), DBIdentity: w.DatabaseIdentity(), State: "running"}
}
func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func reject(t *testing.T, e error) {
	t.Helper()
	if e == nil {
		t.Fatal("expected rejection")
	}
}
func TestWitnessLifecycle(t *testing.T) {
	w, r := fixture(t)
	must(t, w.Publish(nil, r))
	must(t, w.Verify(r))
	c := r
	c.State = "clean"
	reject(t, w.Publish(&r, c))
	c.CheckpointID = strings.Repeat("d", 32)
	c.Revision++
	c.ControlRevision++
	must(t, w.Publish(&r, c))
	w2, e := Bind(w.db, w.marker)
	must(t, e)
	must(t, w2.Verify(c))
	reject(t, w2.Verify(r))
	r2 := c
	r2.State = "running"
	must(t, w2.Publish(&c, r2))
	must(t, w.Verify(r2))
	reject(t, w.Publish(&r, c))
}
func TestWitnessMalformedAndAbsent(t *testing.T) {
	w, r := fixture(t)
	reject(t, w.Verify(r))
	must(t, w.Publish(nil, r))
	raw, e := os.ReadFile(w.marker)
	must(t, e)
	for _, bad := range [][]byte{[]byte("{}"), append(append([]byte(nil), raw[:len(raw)-2]...), []byte(",\"state\":\"running\"}\n")...), append(append([]byte(nil), raw...), []byte(" ")...)} {
		must(t, os.WriteFile(w.marker, bad, 0600))
		reject(t, w.Verify(r))
		reject(t, w.Publish(nil, r))
	}
	must(t, os.Remove(w.marker))
	reject(t, w.Verify(r))
}
func TestWitnessPriorAndPath(t *testing.T) {
	w, r := fixture(t)
	c := r
	c.State = "clean"
	reject(t, w.Publish(nil, c))
	must(t, w.Publish(nil, r))
	other := r
	other.Digest = strings.Repeat("d", 64)
	reject(t, w.Publish(&other, c))
	must(t, w.Verify(r))
	if _, e := Bind(w.db, filepath.Join(filepath.Dir(w.db), "marker")); !errors.Is(e, ErrContinuity) {
		t.Fatal(e)
	}
	moved := w.db + ".old"
	must(t, os.Rename(w.db, moved))
	must(t, os.WriteFile(w.db, []byte("fixture"), 0600))
	reject(t, w.Verify(r))
}
func TestWitnessRefusesWrongIdentity(t *testing.T) {
	w, r := fixture(t)
	r.DBIdentity = "other"
	reject(t, w.Publish(nil, r))
	r.DBIdentity = w.DatabaseIdentity()
	r.ControlRevision = 2
	reject(t, w.Publish(nil, r))
}
func TestWitnessCrashHelper(t *testing.T) {
	db, marker := os.Getenv("GMAG_WITNESS_DB"), os.Getenv("GMAG_WITNESS_MARKER")
	if db == "" {
		return
	}
	w, e := Bind(db, marker)
	must(t, e)
	c, e := w.Read()
	must(t, e)
	r := c
	r.State = "running"
	must(t, w.Publish(&c, r))
	os.Exit(19)
}
func TestWitnessAbruptExit(t *testing.T) {
	w, r := fixture(t)
	must(t, w.Publish(nil, r))
	c := r
	c.State = "clean"
	c.CheckpointID = strings.Repeat("d", 32)
	c.Revision++
	must(t, w.Publish(&r, c))
	cmd := exec.Command(os.Args[0], "-test.run=^TestWitnessCrashHelper$")
	cmd.Env = append(os.Environ(), "GMAG_WITNESS_DB="+w.db, "GMAG_WITNESS_MARKER="+w.marker)
	out, e := cmd.CombinedOutput()
	exit, ok := e.(*exec.ExitError)
	if !ok || exit.ExitCode() != 19 {
		t.Fatalf("child: %v %s", e, out)
	}
	reject(t, w.Verify(c))
	r = c
	r.State = "running"
	must(t, w.Verify(r))
}
