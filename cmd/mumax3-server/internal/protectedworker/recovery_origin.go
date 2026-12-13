package protectedworker

import (
 "context"
 "encoding/json"
 "reflect"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
 "github.com/mumax/3/cmd/mumax3-server/internal/peertransport"
)

// OriginObservation is deliberately not a receipt or a release authorization.
// It describes a historical origin record, not current process or output bytes.
type OriginObservation struct {
 Protocol, OperationID, UUID, Result, OriginState string
 StateChanged bool
 ProcessEvidence, PublicationEvidence string
}

func (i *RecoveryInspector) ObserveOrigin(ctx context.Context, uuid, operation string) OriginObservation {
 return i.observeOrigin(ctx,uuid,operation,false)
}
func (i *RecoveryInspector) ObservePublication(ctx context.Context,uuid,operation string) OriginObservation {
 return i.observeOrigin(ctx,uuid,operation,true)
}
func (i *RecoveryInspector) observeOrigin(ctx context.Context, uuid, operation string, publication bool) OriginObservation {
 out:=OriginObservation{Protocol:"gmag-mumax-recovery-origin/1",UUID:uuid,OperationID:operation,
  Result:"not_eligible",ProcessEvidence:"not_checked",PublicationEvidence:"not_checked"}
 if publication{out.Protocol="gmag-mumax-recovery-publication/1"}
 if len(uuid)==0||len(uuid)>256||!validHex(operation,16){return out}
 select{case i.querySlot<-struct{}{}:defer func(){<-i.querySlot}();default:out.Result="busy";return out}
 before:=i.manager.ObserveRecovery()
 var device gpucontrol.Status
 for _,s:=range before.Devices{if s.Identity.UUID==uuid{device=s;break}}
 if device.Token.OperationID!=operation||device.Token.UUID!=uuid||device.Token.Sequence==0||
  !device.Uncertain||before.Closed||before.ConfigurationMismatch{return out}
 match,_:=i.peerMatch(device.Peer)
 if match!="configured"{out.Result="peer_not_verified";return out}
 var cfg Config
 for n,p:=range i.peers{
  b,_:=json.Marshal(p)
  if string(b)==device.Peer{cfg=i.origins[n];break}
 }
 if !validHex(cfg.Credential,32)||cfg.RequestTimeout<=0{out.Result="peer_not_verified";return out}
 scheme,tr,e:=peertransport.New(cfg.Origin,cfg.CAPEM)
 if e!=nil{out.Result="peer_not_verified";return out}
 defer tr.CloseIdleConnections()
 timeout:=min(cfg.RequestTimeout,5*time.Second)
 ctx,cancel:=context.WithTimeout(ctx,timeout);defer cancel()
 c:=client{cfg:cfg,scheme:scheme,http:peertransport.Client(tr,timeout)}
 req:=origingrant.Request{OriginID:cfg.OriginID,OperationID:operation,Worker:cfg.Worker,GPU:uuid}
 route:="query"
 if publication{route="verify-publication";out.Protocol="gmag-mumax-recovery-publication/1"}
 rec,e:=c.callContext(ctx,route,req,nil)
 out.StateChanged=!reflect.DeepEqual(before,i.manager.ObserveRecovery())
 if out.StateChanged{out.Result="state_changed";return out}
 if e!=nil{out.Result="unavailable_or_unverified";return out}
 if !validObservedRecord(rec,device)||publication&&(rec.State!=origingrant.Completed||device.JobID==""||rec.Job!=device.JobID){out.Result="invalid_record";return out}
 out.Result="historical_record_observed"
 out.OriginState=string(rec.State)
 if publication{out.Result="publication_observed";out.PublicationEvidence="origin_verified_at_query"}
 return out
}

func validObservedRecord(r origingrant.Record,s gpucontrol.Status)bool{
 if r.State==origingrant.NoGrant{return s.JobID==""&&noGrant(r)}
 if r.Job==""||(s.JobID!=""&&s.JobID!=r.Job)||r.HeartbeatNS<0{return false}
 if _,e:=origingrant.PathKey(r.Job);e!=nil{return false}
 switch r.State{
 case origingrant.Active:
  return active(r,r.Job)&&r.Terminal==(origingrant.TerminalEvidence{})
 case origingrant.Uncertain:
  return r.ExitStatus==-1&&r.Diagnostic!=""&&r.Manifest==(origingrant.Manifest{})&&r.Terminal==(origingrant.TerminalEvidence{})
 case origingrant.Sealed,origingrant.Installing,origingrant.Completed:
  // Reuse seal invariants for the terminal publication record. A matching
  // historical manifest does not prove that the final files still exist.
  r.State=origingrant.Sealed
  return (r.ExitStatus==0||r.ExitStatus==1)&&sealed(r,r.Job,r.ExitStatus)&&r.Terminal.Valid(r.ExitStatus)
 }
 return false
}
