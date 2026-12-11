package gpucontrol

import (
	"os"
	"path/filepath"
	"bufio"
	"fmt"
	"os/exec"
	"strings"
	"time"
	"testing"
)

func durableFixture(t *testing.T) (string, []Identity, *DurableManager) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state.sqlite3")
	ids := []Identity{{"GPU-a", 0}, {"GPU-b", 1}}
	m, err := Initialize(path, ids)
	require(t, err)
	return path, ids, m
}

func TestDurablePermissionsAndSequence(t *testing.T) {
	path, ids, m := durableFixture(t)
	require(t, m.SetEnabled("GPU-a", true))
	a, err := m.BeginClaim("GPU-a", "peer")
	require(t, err)
	require(t, m.ResolveClaim(a, NoGrant, ""))
	require(t, m.Close())
	m, err = Open(path, ids)
	require(t, err)
	if !m.Snapshot()[0].Eligible() || !m.Snapshot()[1].Drained() {
		t.Fatal(m.Snapshot())
	}
	b, err := m.BeginClaim("GPU-a", "peer")
	require(t, err)
	if b.Sequence <= a.Sequence {
		t.Fatal("sequence reused")
	}
	expect(t, m.ResolveClaim(a, NoGrant, ""), ErrToken)
	require(t, m.ResolveClaim(b, NoGrant, ""))
	require(t, m.DrainAll())
	require(t, m.Close())
	m, err = Open(path, ids)
	require(t, err)
	for _, s := range m.Snapshot() {
		if !s.Drained() {
			t.Fatal(s)
		}
	}
	require(t, m.Close())
}

func TestDurableUnfinishedOperations(t *testing.T) {
	for _, phase := range []Activity{Claiming, Running, Finishing} {
		t.Run(string(phase), func(t *testing.T) {
			path, ids, m := durableFixture(t)
			require(t, m.SetEnabled("GPU-a", true))
			a, err := m.BeginClaim("GPU-a", "peer")
			require(t, err)
			if phase != Claiming {
				require(t, m.ResolveClaim(a, Granted, "job"))
				require(t, m.Start(a))
			}
			if phase == Finishing {
				require(t, m.Finish(a))
			}
			require(t, m.SetEnabled("GPU-a", false))
			require(t, m.Close())
			m, err = Open(path, ids)
			require(t, err)
			s := m.Snapshot()[0]
			if !s.Uncertain || s.Drained() || s.Eligible() || s.Token != a || s.Activity != phase || s.Peer != "peer" || s.Enabled {
				t.Fatal(s)
			}
			require(t, m.SetEnabled("GPU-a", true))
			_, err = m.BeginClaim("GPU-a", "other")
			expect(t, err, ErrBlocked)
			expect(t, m.Complete(a), ErrBlocked)
			require(t, m.Close())
		})
	}
}

func TestDurableExclusiveOwnershipAndMissingState(t *testing.T) {
	path, ids, m := durableFixture(t)
	_, err := Open(path, ids)
	expect(t, err, ErrPersistence)
	require(t, m.Close())
	_, err = Initialize(path, ids)
	expect(t, err, ErrPersistence)
	_, err = Open(filepath.Join(t.TempDir(), "missing.sqlite3"), ids)
	expect(t, err, ErrPersistence)
	m, err = Open(path, ids)
	require(t, err)
	require(t, m.Close())
}

func TestDurableRejectsCorruptDatabase(t *testing.T) {
	path, ids, m := durableFixture(t)
	require(t, m.Close())
	require(t, os.WriteFile(path, []byte("not a SQLite database"), 0600))
	_, err := Open(path, ids)
	expect(t, err, ErrPersistence)
}

func TestDurableRejectsInventoryChange(t *testing.T) {
	path, ids, m := durableFixture(t)
	require(t, m.Close())
	ids[0].Ordinal, ids[1].Ordinal = ids[1].Ordinal, ids[0].Ordinal
	_, err := Open(path, ids)
	expect(t, err, ErrIdentity)
}

func TestDurableWriteFailureBlocksAdmission(t *testing.T) {
	path, ids, m := durableFixture(t)
	require(t, m.SetEnabled("GPU-a", true))
	require(t, m.store.db.Close()) // deterministic write failure injection
	a, err := m.BeginClaim("GPU-a", "peer")
	expect(t, err, ErrPersistence)
	if a != (Token{}) {
		t.Fatal("uncommitted token escaped")
	}
	for _, s := range m.Snapshot() {
		if s.Healthy || s.Eligible() || s.Drained() {
			t.Fatal(s)
		}
	}
	expect(t, m.SetEnabled("GPU-a", false), ErrPersistence)
	expect(t, m.Close(), ErrPersistence)
	m, err = Open(path, ids)
    require(t,err)
    if !m.Snapshot()[0].RecoveryRequired || m.Snapshot()[0].Eligible() { t.Fatal(m.Snapshot()) }
    _,err=m.BeginClaim("GPU-a","peer")
    expect(t,err,ErrBlocked)
    require(t,m.Close())
}

func TestSQLiteRollbackOnConstraintFailure(t *testing.T) {
    path, ids, m := durableFixture(t)
    _,err:=m.store.db.Exec("CREATE TRIGGER reject_enable BEFORE UPDATE OF enabled ON gpus WHEN NEW.enabled=1 BEGIN SELECT RAISE(ABORT,'injected error'); END")
    require(t,err)
    expect(t,m.SetEnabled("GPU-a",true),ErrPersistence)
    var enabled, revision int
    require(t,m.store.db.QueryRow("SELECT enabled FROM gpus WHERE uuid='GPU-a'").Scan(&enabled))
    require(t,m.store.db.QueryRow("SELECT revision FROM metadata").Scan(&revision))
    if enabled!=0 || revision!=0 || m.Snapshot()[0].Healthy { t.Fatal(enabled,revision,m.Snapshot()) }
    _,err=m.store.db.Exec("DROP TRIGGER reject_enable")
    require(t,err)
    expect(t,m.Close(),ErrPersistence)
    m,err=Open(path,ids)
    require(t,err)
    if !m.Snapshot()[0].RecoveryRequired { t.Fatal(m.Snapshot()) }
    require(t,m.Close())
}

// Test process helper: no production process, no GPU.
func TestCrashHelper(t *testing.T) {
    path:=os.Getenv("GMAG_TEST_CRASH_DB")
    if path=="" { return }
    m,err:=Initialize(path,[]Identity{{"GPU-a",0},{"GPU-b",1}})
    require(t,err)
    require(t,m.SetEnabled("GPU-a",true))
    _,err=m.BeginClaim("GPU-a","peer")
    require(t,err)
    require(t,m.SetEnabled("GPU-b",true))
    // Leave an actual SQLite write transaction uncommitted at process death.
    tx,err:=m.store.db.Begin()
    require(t,err)
    _,err=tx.Exec("UPDATE gpus SET enabled=0")
    require(t,err)
    _,err=tx.Exec("UPDATE metadata SET revision=revision+1")
    require(t,err)
    fmt.Println("GMAG_READY")
    var b [1]byte
    // Remain alive until killed by the parent test; do not close the manager.
    _,_=os.Stdin.Read(b[:])
    os.Exit(19)
}

func TestAbruptProcessDeathAndLifetimeLock(t *testing.T) {
    path:=filepath.Join(t.TempDir(),"state.sqlite3")
    ids:=[]Identity{{"GPU-a",0},{"GPU-b",1}}
    cmd:=exec.Command(os.Args[0],"-test.run=^TestCrashHelper$")
    cmd.Env=append(os.Environ(),"GMAG_TEST_CRASH_DB="+path)
    input,err:=cmd.StdinPipe()
    require(t,err)
    defer input.Close()
    output,err:=cmd.StdoutPipe()
    require(t,err)
    cmd.Stderr=os.Stderr
    require(t,cmd.Start())
    waited:=false
    defer func(){ if !waited { _=cmd.Process.Kill(); _=cmd.Wait() } }()
    ready:=make(chan string,1)
    go func(){ r:=bufio.NewReader(output); line,_:=r.ReadString('\n'); ready<-strings.TrimSpace(line) }()
    select {
    case line:=<-ready:
        if line!="GMAG_READY" { t.Fatalf("unexpected child response: %q",line) }
    case <-time.After(30*time.Second):
        t.Fatal("child did not reach committed state")
    }
    _,err=Open(path,ids)
    expect(t,err,ErrPersistence)
    require(t,cmd.Process.Kill())
    if err=cmd.Wait(); err==nil { t.Fatal("child unexpectedly exited cleanly") }
    waited=true
    m,err:=Open(path,ids)
    require(t,err)
    s:=m.Snapshot()
    if !s[0].Enabled || !s[1].Enabled || !s[0].Uncertain || s[0].Token.OperationID=="" || !s[0].RecoveryRequired || !s[1].RecoveryRequired || s[1].Eligible() || s[1].Drained() { t.Fatal(s) }
    _,err=m.BeginClaim("GPU-b","peer")
    expect(t,err,ErrBlocked)
    require(t,m.Close())
    m,err=Open(path,ids)
    require(t,err)
    if !m.Snapshot()[1].RecoveryRequired { t.Fatal("recovery gate lost on clean close") }
    require(t,m.Close())
}

func TestFreshOperationIDAfterRestoringOldSequence(t *testing.T) {
    path, ids, m := durableFixture(t)
    require(t,m.SetEnabled("GPU-a",true))
    require(t,m.Close())
    backup,err:=os.ReadFile(path)
    require(t,err)
    m,err=Open(path,ids)
    require(t,err)
    a,err:=m.BeginClaim("GPU-a","peer")
    require(t,err)
    require(t,m.ResolveClaim(a,NoGrant,""))
    require(t,m.Close())
    // Artificial offline restore, only to test token identity. Restoration
    // must not be used in production without explicit reconciliation.
    require(t,os.WriteFile(path,backup,0600))
    m,err=Open(path,ids)
    require(t,err)
    b,err:=m.BeginClaim("GPU-a","peer")
    require(t,err)
    if a.Sequence!=b.Sequence || a.OperationID==b.OperationID { t.Fatal(a,b) }
    expect(t,m.ResolveClaim(a,NoGrant,""),ErrToken)
    require(t,m.ResolveClaim(b,NoGrant,""))
    require(t,m.Close())
}
