package protectedworker

import (
 "context"
 "encoding/json"
 "reflect"
 "os"
 "strconv"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
 "github.com/mumax/3/cmd/mumax3-server/internal/peertransport"
)

type PublicationReplayResult struct{
 Protocol, UUID, OperationID, Revision, Result string
 OriginState string
 PublicationVerified, StateChanged bool
}

type publicationReplayIntent struct{
 Version int
 StoreID, CheckpointID string
 Revision, ControlRevision int64
 Token gpucontrol.Token
 Peer peerDescriptor
 Local completedLocalEvidence
 ExpectedCompleted origingrant.Record
}

func (i *RecoveryInspector) ReplayPublication(ctx context.Context,uuid,op string,revision int64,apply bool) PublicationReplayResult{
 return i.ReplayPublicationWithBudget(ctx,uuid,op,revision,apply,false)
}
func(i *RecoveryInspector) ReplayPublicationLarge(ctx context.Context,uuid,op string,revision int64,apply bool) PublicationReplayResult{
 return i.ReplayPublicationWithBudget(ctx,uuid,op,revision,apply,true)
}
func(i *RecoveryInspector) ReplayPublicationWithBudget(ctx context.Context,uuid,op string,revision int64,apply,large bool)(out PublicationReplayResult){
 out=PublicationReplayResult{Protocol:"gmag-mumax-publication-replay/1",UUID:uuid,OperationID:op,Result:"not_eligible"}
 if len(uuid)==0||len(uuid)>256||!validHex(op,16){return}
 select{case i.querySlot<-struct{}{}:defer func(){<-i.querySlot}();default:out.Result="busy";return}
 before:=i.manager.ObserveRecovery()
 out.Revision=strconv.FormatInt(before.Revision,10)
 if revision!=before.Revision{out.Result="stale_revision";return}
 var d gpucontrol.Status
 for _,s:=range before.Devices{if s.Identity.UUID==uuid{d=s;break}}
 if d.Token.OperationID!=op||!before.CompletedCandidate(d.Token){return}
 defer func(){
  out.StateChanged=!reflect.DeepEqual(before,i.manager.ObserveRecovery())
  if out.StateChanged{out.Result="state_changed";out.PublicationVerified=false}
 }()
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
 timeout:=20*time.Second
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
 query:=c
 query.http=peertransport.Client(tr,min(cfg.RequestTimeout,5*time.Second))
 rec,e:=query.callContext(ctx,"query",req,nil)
 if e!=nil||!validObservedRecord(rec,d)||rec.Job!=d.JobID||rec.Terminal!=local.End.Terminal||
  (rec.State!=origingrant.Sealed&&rec.State!=origingrant.Installing&&rec.State!=origingrant.Completed){out.Result="publication_not_verified";return}
 out.OriginState=string(rec.State)
 expected:=rec;expected.State=origingrant.Completed
 if local.ReceiptPresent&&(rec.State!=origingrant.Completed||local.Receipt!=expected){out.Result="contradictory_receipt";return}
 route:="verify-pending-publication"
 if rec.State==origingrant.Completed{route="verify-publication"}
 verified,e:=c.callContext(ctx,route+suffix,req,nil)
 if e!=nil||verified!=rec{out.Result="publication_not_verified";return}
 again,ok:=collectCompletedLocalLimit(ctx,root,before,d,p,logLimit)
 if !ok||!reflect.DeepEqual(local,again)||ctx.Err()!=nil||!reflect.DeepEqual(before,i.manager.ObserveRecovery()){out.Result="observation_invalidated";return}
 if rec.State==origingrant.Completed{out.Result="already_published";out.PublicationVerified=true;return}
 out.Result="proposal_ready"
 if !apply{return}
 intent:=publicationReplayIntent{Version:1,StoreID:before.StoreID,CheckpointID:before.RunningCheckpointID,Revision:before.Revision,ControlRevision:before.ControlRevision,Token:d.Token,Peer:p,Local:local,ExpectedCompleted:expected}
 name:=op+".publication-replay-"+out.Revision+".json"
 if e=writeContainment(i.spool,name,intent);e!=nil{
  // Explicit retry only, with freshly verified source and the same intent.
  // Never replace a partial, malformed or conflicting audit.
  if !os.IsExist(e){out.Result="audit_unavailable_or_conflicting";return}
  existing,status:=readCanonicalEvidence[publicationReplayIntent](root,name)
  if status!="parsed"||!reflect.DeepEqual(existing,intent){out.Result="audit_unavailable_or_conflicting";return}
 }
 again,ok=collectCompletedLocalLimit(ctx,root,before,d,p,logLimit)
 if !ok||!reflect.DeepEqual(local,again)||ctx.Err()!=nil{out.Result="observation_invalidated";return}
 if e=i.manager.CheckPublicationReplayAt(before,d.Token);e!=nil{out.Result="authority_not_verified";return}
 // Publish rechecks the sealed source, exact identity and no-overwrite
 // destination under the origin's attempt lock. A lost response is unknown.
 done,e:=c.callContext(ctx,"publish",req,nil)
 if e!=nil||done!=expected{out.Result="publication_outcome_unknown";return}
 fresh,e:=c.callContext(ctx,"verify-publication"+suffix,req,nil)
 if e!=nil||fresh!=expected{out.Result="publication_outcome_unknown";return}
 out.OriginState=string(fresh.State)
 out.Result="publication_verified"
 out.PublicationVerified=true
 // Deliberately retain local token; R3b is a separate explicit action.
 return
}
