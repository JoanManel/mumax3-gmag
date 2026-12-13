package protectedworker

import (
 "context"
 "encoding/json"
 "reflect"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
 "github.com/mumax/3/cmd/mumax3-server/internal/simprocess"
)

type ProcessObservation struct {
 Protocol, UUID, OperationID, Result string
 ContainmentStart, NativeObservation string
 StateChanged bool
 ProcessEvidence, OriginEvidence, PublicationEvidence string
}

// ObserveProcess is independent of terminal reports: an interrupted attempt
// may have only a pre-gate intent. Native observation is not a completion
// certificate and must not be used by itself to clear a retained token.
func (i *RecoveryInspector) ObserveProcess(ctx context.Context,uuid,operation string)(out ProcessObservation){
 out=ProcessObservation{Protocol:"gmag-mumax-recovery-process/1",UUID:uuid,OperationID:operation,
 Result:"not_eligible",ContainmentStart:"not_checked",NativeObservation:"not_checked",
 ProcessEvidence:"unknown",OriginEvidence:"not_checked",PublicationEvidence:"not_checked"}
 if len(uuid)==0||len(uuid)>256||!validHex(operation,16){return}
 select{case i.querySlot<-struct{}{}:defer func(){<-i.querySlot}();default:out.Result="busy";return}
 before:=i.manager.ObserveRecovery()
 var device gpucontrol.Status
 for _,s:=range before.Devices{if s.Identity.UUID==uuid{device=s;break}}
 if device.Token.OperationID!=operation||device.Token.UUID!=uuid||device.Token.Sequence==0||
  !device.Uncertain||before.Closed||before.ConfigurationMismatch{return}
 defer func(){
  out.StateChanged=!reflect.DeepEqual(before,i.manager.ObserveRecovery())
  if out.StateChanged{out.Result="state_changed";out.NativeObservation="not_checked";out.ProcessEvidence="unknown"}
 }()
 match,_:=i.peerMatch(device.Peer)
 if match!="configured"||device.JobID==""{out.Result="identity_unverified";return}
 var p peerDescriptor
 if json.Unmarshal([]byte(device.Peer),&p)!=nil{out.Result="identity_unverified";return}
 var cfg Config
 for n,known:=range i.peers{if known==p{cfg=i.origins[n];break}}
 if !cfg.Contain{out.Result="containment_not_configured";return}
 root:=i.openSpool()
 if root==nil{out.Result="spool_unavailable";return}
 defer root.Close()
 start,status:=readCanonicalEvidence[containmentIntent](root,operation+".containment-start.json")
 out.ContainmentStart=status
 if status!="parsed"{out.Result="intent_unverified";return}
 if !matchesContainmentIntent(start,before,device,p){out.ContainmentStart="identity_mismatch";out.Result="intent_unverified";return}
 out.ContainmentStart="launch_intent_recorded"
 if ctx.Err()!=nil{out.Result="cancelled";return}
 out.NativeObservation=simprocess.ObserveRetainedContainment(cfg.CgroupRoot,operation,start.Native)
 // Detect common concurrent replacement of the intent. No claim is made
 // that trusted independent writers are excluded by these metadata reads.
 again,status:=readCanonicalEvidence[containmentIntent](root,operation+".containment-start.json")
 if status!="parsed"||again!=start||ctx.Err()!=nil{out.Result="observation_invalidated";out.NativeObservation="not_checked";return}
 out.Result="native_observation"
 // Even a matching empty cgroup does not prove a normal terminal result,
 // absence of GPU contexts, or that the authority has not been reused.
 return
}
