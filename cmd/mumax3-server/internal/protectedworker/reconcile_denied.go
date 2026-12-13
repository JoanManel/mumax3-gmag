package protectedworker

import (
 "context"
 "encoding/json"
 "os"
 "reflect"
 "strconv"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
 "github.com/mumax/3/cmd/mumax3-server/internal/peertransport"
)

type DeniedRecoveryResult struct {
 Protocol, UUID, OperationID, Revision, Result string
 Committed bool
}

// This write-ahead record is an attempt, not a commit receipt. A failure
// after writing it leaves the exact revision blocked for operator review.
type deniedRecoveryIntent struct {
 Version int
 StoreID, CheckpointID string
 Revision, ControlRevision int64
 Token gpucontrol.Token
 Peer peerDescriptor
 OriginRecord origingrant.Record
}

func noAttemptArtifacts(root *os.Root,op string)bool{
 for _,suffix:=range []string{".log",".report.json",".receipt.json",".containment-start.json",".containment-empty.json"}{
  if _,e:=root.Lstat(op+suffix);!os.IsNotExist(e){return false}
 }
 return true
}

// ReconcileDeniedClaim always collects fresh evidence. Proposal requests
// never write; apply is explicitly authorized by the local handler and
// compares the caller's revision before contacting the origin.
func(i *RecoveryInspector) ReconcileDeniedClaim(ctx context.Context,uuid,op string,revision int64,apply bool)(out DeniedRecoveryResult){
 out=DeniedRecoveryResult{Protocol:"gmag-mumax-reconcile-denied/1",UUID:uuid,OperationID:op,Result:"not_eligible"}
 if len(uuid)==0||len(uuid)>256||!validHex(op,16){return}
 select{case i.querySlot<-struct{}{}:defer func(){<-i.querySlot}();default:out.Result="busy";return}
 before:=i.manager.ObserveRecovery()
 out.Revision=strconv.FormatInt(before.Revision,10)
 if revision!=before.Revision{out.Result="stale_revision";return}
 var device gpucontrol.Status
 for _,d:=range before.Devices{if d.Identity.UUID==uuid{device=d;break}}
 if device.Token.OperationID!=op||!before.DeniedClaimCandidate(device.Token){return}
 match,_:=i.peerMatch(device.Peer)
 if match!="configured"{out.Result="peer_not_verified";return}
 var peer peerDescriptor
 if json.Unmarshal([]byte(device.Peer),&peer)!=nil{out.Result="peer_not_verified";return}
 var cfg Config
 for n,p:=range i.peers{if p==peer{cfg=i.origins[n];break}}
 if !cfg.Contain||!validHex(cfg.Credential,32)||cfg.RequestTimeout<=0{out.Result="peer_not_verified";return}
 root:=i.openSpool()
 if root==nil{out.Result="spool_unavailable";return}
 defer root.Close()
 if !noAttemptArtifacts(root,op){out.Result="attempt_evidence_present_or_unavailable";return}
 scheme,tr,e:=peertransport.New(cfg.Origin,cfg.CAPEM)
 if e!=nil{out.Result="peer_not_verified";return}
 defer tr.CloseIdleConnections()
 timeout:=min(cfg.RequestTimeout,5*time.Second)
 ctx,cancel:=context.WithTimeout(ctx,timeout);defer cancel()
 c:=client{cfg:cfg,scheme:scheme,http:peertransport.Client(tr,timeout)}
 req:=origingrant.Request{OriginID:cfg.OriginID,OperationID:op,Worker:cfg.Worker,GPU:uuid}
 rec,e:=c.callContext(ctx,"query",req,nil)
 if e!=nil||!noGrant(rec){out.Result="denial_not_verified";return}
 if ctx.Err()!=nil||!reflect.DeepEqual(before,i.manager.ObserveRecovery())||!noAttemptArtifacts(root,op){out.Result="observation_invalidated";return}
 out.Result="proposal_ready"
 if !apply{return}
 intent:=deniedRecoveryIntent{Version:1,StoreID:before.StoreID,CheckpointID:before.RunningCheckpointID,Revision:before.Revision,ControlRevision:before.ControlRevision,Token:device.Token,Peer:peer,OriginRecord:rec}
 name:=op+".reconcile-denied-"+out.Revision+".json"
 if e=writeContainment(i.spool,name,intent);e!=nil{out.Result="audit_unavailable_or_existing";return}
 if ctx.Err()!=nil||!noAttemptArtifacts(root,op){out.Result="observation_invalidated";return}
 if e=i.manager.CommitDeniedClaimAt(before,device.Token);e!=nil{out.Result="commit_not_confirmed";return}
 out.Result="committed"
 out.Committed=true
 out.Revision=strconv.FormatInt(before.Revision+1,10)
 return
}
