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

type CompletedRecoveryResult struct {
 Protocol, UUID, OperationID, Revision, Result string
 Committed bool
}

type completedLocalEvidence struct{
 Start containmentIntent
 End containmentTerminal
 Report report
 ReceiptPresent bool
 Receipt origingrant.Record
}

type completedRecoveryIntent struct{
 Version int
 StoreID, CheckpointID string
 Revision, ControlRevision int64
 Token gpucontrol.Token
 Peer peerDescriptor
 Local completedLocalEvidence
 OriginRecord origingrant.Record
}

// A lost publish response may mean no local receipt exists. In that case
// the fresh verified origin record is required; any existing conflicting or
// unreadable receipt blocks rather than being ignored or overwritten.
func collectCompletedLocal(ctx context.Context,root *os.Root,s gpucontrol.RecoverySnapshot,d gpucontrol.Status,p peerDescriptor)(completedLocalEvidence,bool){
 return collectCompletedLocalLimit(ctx,root,s,d,p,maxEvidenceLog)
}
func collectCompletedLocalLimit(ctx context.Context,root *os.Root,s gpucontrol.RecoverySnapshot,d gpucontrol.Status,p peerDescriptor,limit int64)(completedLocalEvidence,bool){
 var v completedLocalEvidence
 op:=d.Token.OperationID
 req:=origingrant.Request{OriginID:p.OriginID,OperationID:op,Worker:p.Worker,GPU:d.Identity.UUID}
 r,rs:=readCanonicalEvidence[report](root,op+".report.json")
 if rs!="parsed"||r.Version!=1||r.Peer!=p||r.Request!=req||r.Job!=d.JobID||r.Child.StartedAt.IsZero(){return v,false}
 if _,e:=origingrant.PathKey(r.Job);e!=nil{return v,false}
 ev:=origingrant.TerminalEvidence{StartNS:r.Child.StartedAt.UnixNano(),DurationNS:int64(r.Child.Duration),ExitCode:r.Child.ExitCode,LogSHA256:r.LogSHA256,LogBytes:r.LogBytes}
 exit:=0;if ev.ExitCode!=0{exit=1}
 if !ev.Valid(exit){return v,false}
 start,ss:=readCanonicalEvidence[containmentIntent](root,op+".containment-start.json")
 end,es:=readCanonicalEvidence[containmentTerminal](root,op+".containment-empty.json")
 if ss!="parsed"||es!="parsed"||!matchesContainmentIntent(start,s,d,p)||end.Version!=1||end.Intent!=start||end.Terminal!=ev{return v,false}
 if checkEvidenceLogLimit(ctx,root,op+".log",ev,limit)!="matches_report"{return v,false}
 receipt,cs:=readCanonicalEvidence[origingrant.Record](root,op+".receipt.json")
 if cs!="missing"&&(cs!="parsed"||receipt.Request!=req||receipt.Job!=d.JobID||receipt.State!=origingrant.Completed||!validObservedRecord(receipt,d)||receipt.Terminal!=ev||receipt.ExitStatus!=exit){return v,false}
 if ctx.Err()!=nil{return v,false}
 return completedLocalEvidence{Start:start,End:end,Report:r,ReceiptPresent:cs=="parsed",Receipt:receipt},true
}

func(i *RecoveryInspector) ReconcileCompleted(ctx context.Context,uuid,op string,revision int64,apply bool) CompletedRecoveryResult{
 return i.ReconcileCompletedWithBudget(ctx,uuid,op,revision,apply,false)
}
func(i *RecoveryInspector) ReconcileCompletedLarge(ctx context.Context,uuid,op string,revision int64,apply bool) CompletedRecoveryResult{
 return i.ReconcileCompletedWithBudget(ctx,uuid,op,revision,apply,true)
}
func(i *RecoveryInspector) ReconcileCompletedWithBudget(ctx context.Context,uuid,op string,revision int64,apply,large bool)(out CompletedRecoveryResult){
 out=CompletedRecoveryResult{Protocol:"gmag-mumax-reconcile-completed/1",UUID:uuid,OperationID:op,Result:"not_eligible"}
 if len(uuid)==0||len(uuid)>256||!validHex(op,16){return}
 select{case i.querySlot<-struct{}{}:defer func(){<-i.querySlot}();default:out.Result="busy";return}
 before:=i.manager.ObserveRecovery()
 out.Revision=strconv.FormatInt(before.Revision,10)
 if revision!=before.Revision{out.Result="stale_revision";return}
 var d gpucontrol.Status
 for _,s:=range before.Devices{if s.Identity.UUID==uuid{d=s;break}}
 if d.Token.OperationID!=op||!before.CompletedCandidate(d.Token){return}
 match,_:=i.peerMatch(d.Peer)
 if match!="configured"{out.Result="peer_not_verified";return}
 var p peerDescriptor
 if json.Unmarshal([]byte(d.Peer),&p)!=nil{out.Result="peer_not_verified";return}
 var cfg Config
 for n,known:=range i.peers{if known==p{cfg=i.origins[n];break}}
 if !cfg.Contain||!validHex(cfg.Credential,32)||cfg.RequestTimeout<=0{out.Result="peer_not_verified";return}
 root:=i.openSpool()
 if root==nil{out.Result="spool_unavailable";return}
 defer root.Close()
 timeout:=10*time.Second
 remoteTimeout:=min(cfg.RequestTimeout,5*time.Second)
 logLimit:=int64(maxEvidenceLog)
 suffix:=""
 if large{
  timeout=cfg.largeRecoveryTimeout()
  if timeout<=0{out.Result="large_recovery_disabled";return}
  remoteTimeout=timeout;logLimit=largeEvidenceLog;suffix="-large"
 }
 ctx,cancel:=context.WithTimeout(ctx,timeout);defer cancel()
 local,ok:=collectCompletedLocalLimit(ctx,root,before,d,p,logLimit)
 if !ok{out.Result="terminal_evidence_unverified";return}
 scheme,tr,e:=peertransport.New(cfg.Origin,cfg.CAPEM)
 if e!=nil{out.Result="peer_not_verified";return}
 defer tr.CloseIdleConnections()
 c:=client{cfg:cfg,scheme:scheme,http:peertransport.Client(tr,remoteTimeout)}
 req:=origingrant.Request{OriginID:cfg.OriginID,OperationID:op,Worker:cfg.Worker,GPU:uuid}
 rec,e:=c.callContext(ctx,"verify-publication"+suffix,req,nil)
 if e!=nil||rec.State!=origingrant.Completed||!validObservedRecord(rec,d)||rec.Job!=d.JobID||rec.Terminal!=local.End.Terminal||
  (local.ReceiptPresent&&rec!=local.Receipt){out.Result="publication_not_verified";return}
 again,ok:=collectCompletedLocalLimit(ctx,root,before,d,p,logLimit)
 if !ok||!reflect.DeepEqual(local,again)||!reflect.DeepEqual(before,i.manager.ObserveRecovery())||ctx.Err()!=nil{out.Result="observation_invalidated";return}
 out.Result="proposal_ready"
 if !apply{return}
 intent:=completedRecoveryIntent{Version:1,StoreID:before.StoreID,CheckpointID:before.RunningCheckpointID,Revision:before.Revision,ControlRevision:before.ControlRevision,Token:d.Token,Peer:p,Local:local,OriginRecord:rec}
 name:=op+".reconcile-completed-"+out.Revision+".json"
 if e=writeContainment(i.spool,name,intent);e!=nil{out.Result="audit_unavailable_or_existing";return}
 // The private spool and origin are trusted against independent writes.
 // Repeat local evidence after durable intent; compare state atomically.
 again,ok=collectCompletedLocalLimit(ctx,root,before,d,p,logLimit)
 if !ok||!reflect.DeepEqual(local,again)||ctx.Err()!=nil{out.Result="observation_invalidated";return}
 if e=i.manager.CommitCompletedAt(before,d.Token);e!=nil{out.Result="commit_not_confirmed";return}
 out.Committed=true
 out.Result="committed"
 out.Revision=strconv.FormatInt(before.Revision+1,10)
 return
}
