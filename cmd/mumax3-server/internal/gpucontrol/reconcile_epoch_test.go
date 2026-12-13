package gpucontrol

import "testing"

func TestStandaloneEpochRetainsFenceUntilAllOperationsResolved(t *testing.T){
 path,ids,m:=durableFixture(t)
 require(t,m.SetEnabled("GPU-a",true))
 a,e:=m.BeginClaim("GPU-a","peer");require(t,e)
 require(t,m.SetEnabled("GPU-b",true))
 b,e:=m.BeginClaim("GPU-b","peer");require(t,e)
 require(t,m.ResolveClaim(b,Granted,"job.mx3"))
 require(t,m.Start(b))
 require(t,m.Finish(b))
 // Simulate process death at a committed dirty state; no clean Close.
 require(t,m.store.close())
 m,e=Open(path,ids);require(t,e)
 s:=m.ObserveRecovery()
 if !s.RecoveryRequired||!s.DeniedClaimCandidate(a)||!s.CompletedCandidate(b){t.Fatal(s)}
 expect(t,m.CommitStandaloneEpochAt(s),ErrBlocked)
 require(t,m.CommitDeniedClaimAt(s,a))
 s=m.ObserveRecovery()
 if !s.RecoveryRequired||!s.Devices[0].Enabled||m.Snapshot()[0].Eligible()||m.Snapshot()[0].Drained(){t.Fatal(s)}
 expect(t,m.CommitStandaloneEpochAt(s),ErrBlocked)
 require(t,m.CommitCompletedAt(s,b))
 s=m.ObserveRecovery()
 if !s.StandaloneEpochCandidate(){t.Fatal(s)}
 require(t,m.CommitStandaloneEpochAt(s))
 after:=m.ObserveRecovery()
 if after.RecoveryRequired||after.Revision!=s.Revision+1{t.Fatal(after)}
 for _,d:=range m.Snapshot(){if d.Enabled||d.Eligible()||!d.Drained(){t.Fatal(d)}}
 expect(t,m.CommitStandaloneEpochAt(s),ErrRevision)
 require(t,m.Close())
 m,e=Open(path,ids);require(t,e)
 defer m.Close()
 if m.ObserveRecovery().RecoveryRequired||m.Snapshot()[0].Eligible(){t.Fatal(m.Snapshot())}
 require(t,m.SetEnabled("GPU-a",true))
 next,e:=m.BeginClaim("GPU-a","peer");require(t,e)
 if next.Sequence<=b.Sequence{t.Fatal("sequence reused")}
 require(t,m.ResolveClaim(next,NoGrant,""))
}

func TestStandaloneEpochRejectsPersistedMismatch(t *testing.T){
 path,ids,m:=durableFixture(t)
 require(t,m.SetEnabled("GPU-a",true))
 require(t,m.store.close())
 m,e:=Open(path,ids);require(t,e)
 s:=m.ObserveRecovery()
 if !s.StandaloneEpochCandidate(){t.Fatal(s)}
 _,e=m.store.db.Exec("UPDATE gpus SET enabled=0 WHERE uuid='GPU-a'");require(t,e)
 expect(t,m.CommitStandaloneEpochAt(s),ErrPersistence)
 if !m.ObserveRecovery().RecoveryRequired||!m.ObserveRecovery().FaultObserved{t.Fatal("fence lost")}
 expect(t,m.Close(),ErrPersistence)
}
