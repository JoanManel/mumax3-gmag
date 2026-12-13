package gpucontrol

import "reflect"

// CheckPublicationReplayAt checks the same authority and token fence as
// completed reconciliation but has no successful state mutation. The
// subsequent remote effect is only publication of this exact accepted job,
// never permission or token clearance. Do not hold manager locks across RPCs.
func(m *DurableManager) CheckPublicationReplayAt(expected RecoverySnapshot,t Token)error{
 m.mu.Lock();defer m.mu.Unlock()
 if !reflect.DeepEqual(expected,m.observeRecoveryLocked()){return ErrRevision}
 if !expected.CompletedCandidate(t){return ErrBlocked}
 if err:=m.checkContinuityLocked();err!=nil{return err}
 if err:=m.checkConfigLocked();err!=nil{return err}
 if m.store.version!=1&&m.store.version!=5{return ErrBlocked}
 if m.recovery{return m.verifyStandaloneRecoveryLocked()}
 return nil
}
