package protectedworker

import (
 "context"
 "reflect"
 "strconv"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
)

type EpochRecoveryResult struct{
 Protocol, Revision, Result string
 Committed bool
 NativePermissionsWillBeDisabled bool
}

type epochRecoveryIntent struct{
 Version int
 StoreID string
 Revision, ControlRevision int64
 Action string
 Devices []gpucontrol.Status
}

// ReconcileStandaloneEpoch never runs a simulator or probes a GPU. It
// assumes the original private, un-restored store and an exclusive contained
// worker deployment. The explicit local action disables all native GPUs;
// normal subsequent enable commands are separate.
func(i *RecoveryInspector) ReconcileStandaloneEpoch(ctx context.Context,revision int64,apply bool)(out EpochRecoveryResult){
 out=EpochRecoveryResult{Protocol:"gmag-mumax-reconcile-standalone-epoch/1",Result:"not_eligible",NativePermissionsWillBeDisabled:true}
 select{case i.querySlot<-struct{}{}:defer func(){<-i.querySlot}();default:out.Result="busy";return}
 before:=i.manager.ObserveRecovery()
 out.Revision=strconv.FormatInt(before.Revision,10)
 if revision!=before.Revision{out.Result="stale_revision";return}
 if !before.StandaloneEpochCandidate(){return}
 if len(i.origins)==0{return}
 for _,cfg:=range i.origins{if !cfg.Contain{return}}
 root:=i.openSpool()
 if root==nil{out.Result="spool_unavailable";return}
 defer root.Close()
 if ctx.Err()!=nil{return}
 out.Result="proposal_ready"
 if !apply{return}
 intent:=epochRecoveryIntent{Version:1,StoreID:before.StoreID,Revision:before.Revision,ControlRevision:before.ControlRevision,Action:"disable_all_and_clear_standalone_fence",Devices:before.Devices}
 name:="epoch-"+before.StoreID+"-"+out.Revision+".reconcile-disable-all.json"
 if e:=writeContainment(i.spool,name,intent);e!=nil{out.Result="audit_unavailable_or_existing";return}
 if ctx.Err()!=nil||!reflect.DeepEqual(before,i.manager.ObserveRecovery()){out.Result="observation_invalidated";return}
 if e:=i.manager.CommitStandaloneEpochAt(before);e!=nil{out.Result="commit_not_confirmed";return}
 out.Committed=true
 out.Result="committed"
 out.Revision=strconv.FormatInt(before.Revision+1,10)
 return
}
