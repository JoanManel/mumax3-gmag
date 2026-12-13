package gpucontrol

import "reflect"

// DeniedClaimCandidate is a narrow state predicate, not external evidence.
// Recovery must never create an admission permission. Require native deny
// in standalone and external deny in managed, and an otherwise healthy epoch.
func(s RecoverySnapshot) DeniedClaimCandidate(t Token)bool{
 if s.Closed||s.FaultObserved||(s.Managed&&s.RecoveryRequired)||s.Quiescing||s.ConfigurationMismatch||t.Sequence==0||!validID(t.OperationID){return false}
 for _,d:=range s.Devices{
  if d.Token!=t||d.Identity.UUID!=t.UUID{continue}
  return d.Uncertain&&d.Activity==Claiming&&d.JobID==""&&d.Peer!=""&&
   ((!s.Managed&&!d.managed&&(s.RecoveryRequired||!d.Enabled))||(s.Managed&&d.managed&&!d.externalAllowed))
 }
 return false
}

// CommitDeniedClaimAt is an internal trusted-call boundary. Its caller must
// have obtained a fresh exact immutable no_grant record from the configured
// origin, verified the local pre-launch state and durably recorded intent.
// This method has no HTTP exposure of its own. It never clears a global
// recovery fence or changes native/external permissions or control revision.
func(m *DurableManager) CommitDeniedClaimAt(expected RecoverySnapshot,t Token)error{
 m.mu.Lock();defer m.mu.Unlock()
 if !reflect.DeepEqual(expected,m.observeRecoveryLocked()){return ErrRevision}
 if !expected.DeniedClaimCandidate(t){return ErrBlocked}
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
