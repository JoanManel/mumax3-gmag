package gpucontrol

import "reflect"

// StandaloneEpochCandidate requires every retained operation to have been
// independently resolved. It cannot certify a restored database or external
// processes. The caller must enforce the original, exclusive worker boundary.
func(s RecoverySnapshot) StandaloneEpochCandidate()bool{
 if s.Managed||!s.RecoveryRequired||s.Closed||s.FaultObserved||s.Quiescing||s.ConfigurationMismatch||!validID(s.StoreID)||len(s.Devices)==0{return false}
 for _,d:=range s.Devices{
  if d.managed||d.externalAllowed||d.Activity!=Idle||d.Uncertain||d.Token!=(Token{})||d.JobID!=""||d.Peer!=""||d.Diagnostic!=""{return false}
 }
 return true
}

// Verify the original, exclusively locked store against the current manager.
// A detached or restored database is not a valid recovery source.
func(m *DurableManager) verifyStandaloneRecoveryLocked()error{
 if m.store.version!=1||m.manualReadOnly||!m.recovery{return ErrBlocked}
 id:=m.store.storeID
 if err:=m.store.connection.VerifyLock();err!=nil{m.fault=persistenceError(err);return m.fault}
 s,e:=m.store.read()
 if e!=nil||m.store.storeID!=id||s.revision!=m.revision||s.controlRevision!=m.controlRevision||s.sequence!=m.core.sequence||
  !s.dirty||!s.recovery||!reflect.DeepEqual(s.devices,m.core.Snapshot()){
  m.store.storeID=id
  m.fault=persistenceError(ErrState)
  return m.fault
 }
 return nil
}

// CommitStandaloneEpochAt is explicitly a native deny-all and fence-clear
// transaction. It grants no permissions and cannot be called in managed mode.
// The caller has persisted an intent and checked the exclusive contained
// worker boundary. No operation may be deleted by this transition.
func(m *DurableManager) CommitStandaloneEpochAt(expected RecoverySnapshot)error{
 m.mu.Lock();defer m.mu.Unlock()
 if !reflect.DeepEqual(expected,m.observeRecoveryLocked()){return ErrRevision}
 if !expected.StandaloneEpochCandidate(){return ErrBlocked}
 if err:=m.checkContinuityLocked();err!=nil{return err}
 if err:=m.checkConfigLocked();err!=nil{return err}
 if err:=m.verifyStandaloneRecoveryLocked();err!=nil{return err}
 c:=m.cloneCore()
 c.DrainAll()
 if err:=m.store.save(c,m.revision,true,false,m.controlRevision,m.controlRevision,nil);err!=nil{
  m.fault=persistenceError(err);return m.fault
 }
 m.core=c
 m.revision++
 m.recovery=false
 return nil
}
