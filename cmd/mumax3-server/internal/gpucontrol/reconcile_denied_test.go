package gpucontrol

import (
 "bytes"
 "testing"
)

func TestDeniedClaimCommitRequiresDenyAndCurrentRevision(t *testing.T){
 _,_,m:=durableFixture(t)
 defer m.Close()
 require(t,m.SetEnabled("GPU-a",true))
 tok,e:=m.BeginClaim("GPU-a","peer");require(t,e)
 require(t,m.ResolveClaim(tok,Ambiguous,""))
 s:=m.ObserveRecovery()
 expect(t,m.CommitDeniedClaimAt(s,tok),ErrBlocked)
 require(t,m.SetEnabled("GPU-a",false))
 expect(t,m.CommitDeniedClaimAt(s,tok),ErrRevision)
 s=m.ObserveRecovery()
 if !s.DeniedClaimCandidate(tok){t.Fatal(s)}
 require(t,m.CommitDeniedClaimAt(s,tok))
 after:=m.ObserveRecovery()
 if after.Revision!=s.Revision+1||after.ControlRevision!=s.ControlRevision||!m.Snapshot()[0].Drained()||m.Snapshot()[0].Eligible(){t.Fatal(after)}
 expect(t,m.CommitDeniedClaimAt(s,tok),ErrRevision)
 _,e=m.BeginClaim("GPU-a","peer");expect(t,e,ErrBlocked)
}

func TestDeniedClaimCommitManagedPreservesExternalReceipt(t *testing.T){
 w,o,ids:=runtimeFixture(t)
 o.Access[0].Grant=true
 o.NativeEnabledUUIDs=[]string{wireA}
 p,e:=prepareManagedWorker(w,o,ids,testCoordToken);require(t,e)
 require(t,p.Initialize())
 r,e:=p.Open(func()error{return nil});require(t,e)
 m:=r.Manager()
 grant:=wireOp(t,m,"grant","33333333-4444-5555-6666-777777777777","0")
 coordCall(t,r.Handler(),"POST",coordinationPrefix+"permission",testCoordToken,wireRaw(t,grant),200)
 tok,e:=m.BeginClaim(wireA,"peer");require(t,e)
 require(t,m.ResolveClaim(tok,Ambiguous,""))
 expect(t,m.CommitDeniedClaimAt(m.ObserveRecovery(),tok),ErrBlocked)
 deny:=wireOp(t,m,"deny","44444444-5555-6666-7777-888888888888","1")
 receipt:=coordCall(t,r.Handler(),"POST",coordinationPrefix+"permission",testCoordToken,wireRaw(t,deny),200)
 s:=m.ObserveRecovery()
 if !s.DeniedClaimCandidate(tok){t.Fatal(s)}
 require(t,m.CommitDeniedClaimAt(s,tok))
 if !m.Snapshot()[0].externalDrained()||!m.Snapshot()[0].Enabled||m.controlRevision!=2{t.Fatal(m.Snapshot())}
 if got:=coordCall(t,r.Handler(),"GET",coordinationPrefix+"operations/"+deny["operation_id"].(string),testCoordToken,nil,200);!bytes.Equal(got,receipt){t.Fatal("receipt changed")}
 require(t,r.Close())
}

func TestDeniedClaimRejectsAcceptedAndDirtyState(t *testing.T){
 _,_,m:=durableFixture(t)
 defer m.Close()
 require(t,m.SetEnabled("GPU-a",true))
 tok,e:=m.BeginClaim("GPU-a","peer");require(t,e)
 require(t,m.ResolveClaim(tok,Granted,"accepted.mx3"))
 require(t,m.MarkUncertain(tok,"lost response"))
 require(t,m.SetEnabled("GPU-a",false))
 expect(t,m.CommitDeniedClaimAt(m.ObserveRecovery(),tok),ErrBlocked)
 require(t,m.SetEnabled("GPU-b",true))
 b,e:=m.BeginClaim("GPU-b","peer");require(t,e)
 require(t,m.ResolveClaim(b,Ambiguous,""))
 require(t,m.SetEnabled("GPU-b",false))
 s:=m.ObserveRecovery()
 s.Managed=true;s.RecoveryRequired=true
 if s.DeniedClaimCandidate(b){t.Fatal("managed dirty recovery allowed")}
}
