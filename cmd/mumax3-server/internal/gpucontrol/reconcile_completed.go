package gpucontrol

import "reflect"

// CompletedCandidate only describes a locally retained finishing token under
// existing deny. It does not assert that external publication has succeeded.
func(s RecoverySnapshot) CompletedCandidate(t Token)bool{
 if s.Closed||s.FaultObserved||(s.Managed&&s.RecoveryRequired)||s.Quiescing||s.ConfigurationMismatch||t.Sequence==0||!validID(t.OperationID){return false}
 for _,d:=range s.Devices{
  if d.Token!=t||d.Identity.UUID!=t.UUID{continue}
  return d.Uncertain&&d.Activity==Finishing&&d.JobID!=""&&d.Peer!=""&&
   ((!s.Managed&&!d.managed&&(s.RecoveryRequired||!d.Enabled))||(s.Managed&&d.managed&&!d.externalAllowed))
 }
 return false
}

// CommitCompletedAt is a trusted internal boundary, after local terminal
// evidence, fresh origin publication verification, and exclusive audit intent.
// Never clear a global recovery fence or change permission/control revision.
func(m *DurableManager) CommitCompletedAt(expected RecoverySnapshot,t Token)error{
 m.mu.Lock();defer m.mu.Unlock()
 if !reflect.DeepEqual(expected,m.observeRecoveryLocked()){return ErrRevision}
 if !expected.CompletedCandidate(t){return ErrBlocked}
 if err:=m.checkContinuityLocked();err!=nil{return err}
 if err:=m.checkConfigLocked();err!=nil{return err}
 if m.store.version!=1&&m.store.version!=5{return ErrBlocked}
 if m.recovery{if err:=m.verifyStandaloneRecoveryLocked();err!=nil{return err}}
 candidate:=m.cloneCore()
 d:=candidate.devices[t.UUID]
 clear(&d)
 candidate.devices[t.UUID]=d
 return m.commit(candidate)
}
