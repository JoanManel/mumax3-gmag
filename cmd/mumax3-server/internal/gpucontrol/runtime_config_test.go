package gpucontrol

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func runtimeFixture(t *testing.T) (EffectiveWorker, CoordinationOptions, []Identity) {
	t.Helper()
	ids, s := wireFixture()
	path, marker := protectedPaths(t)
	root := t.TempDir()
	probe, exe := filepath.Join(root, "nvidia-smi"), filepath.Join(root, "mumax")
	require(t, os.WriteFile(probe, []byte("synthetic probe"), 0600))
	require(t, os.WriteFile(exe, []byte("synthetic simulator"), 0600))
	env := []string{"PATH=synthetic", "HOME=synthetic"}
	if runtime.GOOS == "windows" {
		env = append(env, "SystemRoot=C:\\Windows")
	}
	w := EffectiveWorker{Database: path, NvidiaSMI: probe, Executable: exe, WorkDir: root, SpoolDir: root, AdminListen: "127.0.0.1:8124", AdminToken: strings.Repeat("cd", 32), UUIDs: []string{wireA, wireB}, Environment: env, Origins: []EffectiveOrigin{{Address: "127.0.0.1:8125", OriginID: strings.Repeat("1", 32), Worker: "worker", Credential: strings.Repeat("ef", 32)}}, ProbeTimeout: time.Second, RequestTimeout: time.Second, HeartbeatInterval: time.Second, PollInterval: time.Second}
	o := CoordinationOptions{Marker: marker, Listen: testCoordAddress, CredentialFile: filepath.Join(root, "token"), AuthorityID: s.AuthorityID, AuthorityLineage: s.AuthorityLineage, RecipientID: s.RecipientID, HostID: s.HostID, Profiles: s.Profiles, Access: []CoordinationProfileAccess{{"Profile-A", false, true}}, NativeEnabledUUIDs: []string{}, MaxBodyBytes: 8192, MaxIdentifierBytes: 128}
	return w, o, ids
}
func TestEffectiveWorkerFingerprint(t *testing.T) {
	w, o, ids := runtimeFixture(t)
	a, e := effectiveFingerprint(w, o, ids, testCoordToken)
	require(t, e)
	w.Environment[0], w.Environment[1] = w.Environment[1], w.Environment[0]
	b, e := effectiveFingerprint(w, o, ids, testCoordToken)
	require(t, e)
	if a != b {
		t.Fatal("environment order")
	}
	w.PollInterval = 2 * time.Second
	b, e = effectiveFingerprint(w, o, ids, testCoordToken)
	require(t, e)
	if a == b {
		t.Fatal("timeout not bound")
	}
	w.PollInterval = time.Second
	require(t, os.WriteFile(w.Executable, []byte("changed binary"), 0600))
	b, e = effectiveFingerprint(w, o, ids, testCoordToken)
	require(t, e)
	if a == b {
		t.Fatal("binary not bound")
	}
	w.Environment = append(w.Environment, "PATH=duplicate")
	_, e = effectiveFingerprint(w, o, ids, testCoordToken)
	expect(t, e, ErrIdentity)
}
func TestPrepareManagedWorkerFrozenAndExplicitGrant(t *testing.T) {
	w, o, ids := runtimeFixture(t)
	p, e := prepareManagedWorker(w, o, ids, testCoordToken)
	require(t, e)
	before := p.enrollment.canonical
	if strings.Contains(before, testCoordToken) || strings.Contains(before, w.AdminToken) || strings.Contains(before, w.Origins[0].Credential) {
		t.Fatal("plaintext credential persisted")
	}
	o.Profiles[0][2] = "changed"
	ids[0].UUID = "changed"
	if p.enrollment.canonical != before || p.inventory[0].UUID != wireA {
		t.Fatal("mutable prepared state")
	}
	w, o, ids = runtimeFixture(t)
	o.Access[0].Grant = true
	o.NativeEnabledUUIDs = nil
	_, e = prepareManagedWorker(w, o, ids, testCoordToken)
	expect(t, e, ErrBlocked)
	o.NativeEnabledUUIDs = []string{wireA}
	_, e = prepareManagedWorker(w, o, ids, testCoordToken)
	require(t, e)
	o.NativeEnabledUUIDs = []string{wireA, wireA}
	_, e = prepareManagedWorker(w, o, ids, testCoordToken)
	expect(t, e, ErrIdentity)
	o.NativeEnabledUUIDs = []string{}
	o.Access[0].Grant = false
	_, e = prepareManagedWorker(w, o, ids, w.AdminToken)
	expect(t, e, ErrIdentity)
	_, e = prepareManagedWorker(w, o, ids, w.Origins[0].Credential)
	expect(t, e, ErrIdentity)
	o.Listen = w.AdminListen
	_, e = prepareManagedWorker(w, o, ids, testCoordToken)
	expect(t, e, ErrIdentity)
}
func TestPreparedManagedRuntimeProtected(t *testing.T) {
	w, o, ids := runtimeFixture(t)
	o.NativeEnabledUUIDs = []string{wireA, wireB}
	p, e := prepareManagedWorker(w, o, ids, testCoordToken)
	require(t, e)
	require(t, p.Initialize())
	expect(t, p.Initialize(), ErrIdentity)
	r, e := p.Open(func() error { return nil })
	require(t, e)
	defer func() { _ = r.Close() }()
	coordCall(t, r.Handler(), "GET", coordinationPrefix+"status", testCoordToken, nil, 200)
	expect(t, r.Manager().SetEnabled(wireA, false), ErrBlocked)
	expect(t, r.Manager().DrainAll(), ErrBlocked)
	op := wireOp(t, r.Manager(), "grant", "33333333-4444-5555-6666-777777777777", "0")
	coordCall(t, r.Handler(), "POST", coordinationPrefix+"permission", testCoordToken, wireRaw(t, op), 403)
	op["action"] = "deny"
	coordCall(t, r.Handler(), "POST", coordinationPrefix+"permission", testCoordToken, wireRaw(t, op), 200)
	require(t, r.Quiesce())
	coordCall(t, r.Handler(), "GET", coordinationPrefix+"status", testCoordToken, nil, 423)
	require(t, r.Close())
	w.PollInterval = 2 * time.Second
	changed, e := prepareManagedWorker(w, o, ids, testCoordToken)
	require(t, e)
	_, e = changed.Open(func() error { return nil })
	if e == nil {
		t.Fatal("changed effective config opened authority")
	}
	r, e = p.Open(func() error { return nil })
	require(t, e)
	require(t, r.Close())
}

func TestBulkTimeoutFingerprint(t *testing.T){
 w,o,ids:=runtimeFixture(t)
 a,e:=effectiveFingerprint(w,o,ids,testCoordToken);require(t,e)
 w.BulkTimeout=w.RequestTimeout
 b,e:=effectiveFingerprint(w,o,ids,testCoordToken);require(t,e)
 if a!=b{t.Fatal("inherited timeout changed enrollment")}
 w.BulkTimeout=10*time.Minute
 b,e=effectiveFingerprint(w,o,ids,testCoordToken);require(t,e)
 if a==b{t.Fatal("bulk budget not bound")}
 w.BulkTimeout=time.Nanosecond
 _,e=effectiveFingerprint(w,o,ids,testCoordToken);expect(t,e,ErrIdentity)
}

func TestSimulationGUIFingerprint(t *testing.T){
 w,o,ids:=runtimeFixture(t)
 a,e:=effectiveFingerprint(w,o,ids,testCoordToken);require(t,e)
 w.SimulationGUI=true
 b,e:=effectiveFingerprint(w,o,ids,testCoordToken);require(t,e)
 if a==b{t.Fatal("GUI policy not enrolled")}
 local:=b
 w.SimulationGUIRemote=[]string{"fixture-remote-policy"}
 b,e=effectiveFingerprint(w,o,ids,testCoordToken);require(t,e)
 if b==local{t.Fatal("remote GUI policy not enrolled")}
 w.SimulationGUI=false
 _,e=effectiveFingerprint(w,o,ids,testCoordToken);expect(t,e,ErrIdentity)
 w.SimulationGUIRemote=nil
 b,e=effectiveFingerprint(w,o,ids,testCoordToken);require(t,e)
 if a!=b{t.Fatal("disabled policy changed baseline")}
}
