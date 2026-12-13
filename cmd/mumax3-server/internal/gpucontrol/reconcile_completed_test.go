package gpucontrol

import "testing"

func TestCompletedCommitPreservesDenyAndRejectsStale(t *testing.T){
 _,_,m:=durableFixture(t)
 defer m.Close()
 require(t,m.SetEnabled("GPU-a",true))
 tok,e:=m.BeginClaim("GPU-a","peer");require(t,e)
 require(t,m.ResolveClaim(tok,Granted,"accepted.mx3"))
 require(t,m.Start(tok))
 require(t,m.Finish(tok))
 require(t,m.MarkUncertain(tok,"lost publication"))
 expect(t,m.CommitCompletedAt(m.ObserveRecovery(),tok),ErrBlocked)
 require(t,m.SetEnabled("GPU-a",false))
 s:=m.ObserveRecovery()
 if !s.CompletedCandidate(tok){t.Fatal(s)}
 require(t,m.SetEnabled("GPU-b",true))
 expect(t,m.CommitCompletedAt(s,tok),ErrRevision)
 s=m.ObserveRecovery()
 require(t,m.CommitCompletedAt(s,tok))
 after:=m.ObserveRecovery()
 if after.Revision!=s.Revision+1||after.ControlRevision!=s.ControlRevision||!m.Snapshot()[0].Drained()||!m.Snapshot()[1].Eligible(){t.Fatal(after)}
 expect(t,m.CommitCompletedAt(s,tok),ErrRevision)
}
