package protectedworker

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "os"
 "path/filepath"
 "reflect"
 "strings"
 "sync"
 "testing"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
 "github.com/mumax/3/cmd/mumax3-server/internal/simprocess"
)

func TestPublicationReplayLostResponseDoesNotClearToken(t *testing.T){
 for _,large:=range []bool{false,true}{
  name:="ordinary";if large{name="large"}
  t.Run(name,func(t *testing.T){testPublicationReplay(t,large)})
 }
}
func testPublicationReplay(t *testing.T,large bool){
 suffix:="";if large{suffix="-large"}
 dir:=t.TempDir()
 m,e:=gpucontrol.Initialize(filepath.Join(dir,"db"),[]gpucontrol.Identity{{UUID:"GPU-a",Slot:0}})
 if e!=nil{t.Fatal(e)};defer m.Close()
 var mu sync.Mutex
 var rec origingrant.Record
 available:=true
 publishCalls:=0
 loseResponse:=true
 id,secret:=strings.Repeat("1",32),strings.Repeat("ab",32)
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  mu.Lock();defer mu.Unlock()
  if r.Method!="POST"||r.Header.Get("Authorization")!="Bearer "+secret{t.Error("wrong route")}
  var in origingrant.ClaimRequest
  if e:=json.NewDecoder(r.Body).Decode(&in);e!=nil||in.OperationID!=rec.Request.OperationID||in.GPU!=rec.Request.GPU||in.OriginID!=id{t.Error("wrong identity",in,e)}
  switch r.URL.Path{
  case "/gmag/v1/query":
  case "/gmag/v1/verify-pending-publication"+suffix:
   if !available||rec.State==origingrant.Completed{http.Error(w,"unverified",503);return}
  case "/gmag/v1/publish":
   publishCalls++
   rec.State=origingrant.Completed
   if loseResponse{http.Error(w,"simulated response loss",503);return}
  case "/gmag/v1/verify-publication"+suffix:
   if rec.State!=origingrant.Completed{http.Error(w,"unverified",503);return}
  default:t.Error("unexpected route",r.URL.Path);http.Error(w,"unexpected",400);return
  }
  _=json.NewEncoder(w).Encode(origingrant.Reply{OriginID:id,Found:true,Record:&rec})
 }))
 defer server.Close()
 cfg:=Config{Origin:strings.TrimPrefix(server.URL,"http://"),OriginID:id,Worker:"worker",Credential:secret,RequestTimeout:time.Second,Contain:true}
 if large{cfg.BulkTimeout=30*time.Second}
 i:=NewRecoveryInspector(m,dir,[]Config{cfg})
 peer:=i.peers[0];raw,_:=json.Marshal(peer)
 if e=m.SetEnabled("GPU-a",true);e!=nil{t.Fatal(e)}
 tok,e:=m.BeginClaim("GPU-a",string(raw));if e!=nil{t.Fatal(e)}
 job:="user/job.mx3"
 if e=m.ResolveClaim(tok,gpucontrol.Granted,job);e!=nil{t.Fatal(e)}
 if e=m.Start(tok);e!=nil{t.Fatal(e)}
 intent,e:=newContainmentIntent(m.ObserveRecovery(),tok,peer,job,simprocess.ContainmentIdentity{Kind:"windows-job-object-lifetime"});if e!=nil{t.Fatal(e)}
 if e=m.Finish(tok);e!=nil{t.Fatal(e)}
 if e=m.MarkUncertain(tok,"lost publish response");e!=nil{t.Fatal(e)}
 if e=m.SetEnabled("GPU-a",false);e!=nil{t.Fatal(e)}
 log:=[]byte("synthetic terminal log")
 digest:=sha256.Sum256(log)
 ev:=origingrant.TerminalEvidence{StartNS:time.Unix(100,0).UnixNano(),DurationNS:int64(time.Second),ExitCode:0,LogSHA256:hex.EncodeToString(digest[:]),LogBytes:int64(len(log))}
 req:=origingrant.Request{OriginID:id,OperationID:tok.OperationID,Worker:cfg.Worker,GPU:tok.UUID}
 rp:=report{Version:1,Peer:peer,Request:req,Job:job,Child:simprocess.Result{StartedAt:time.Unix(100,0).UTC(),Duration:time.Second,ExitCode:0},LogSHA256:ev.LogSHA256,LogBytes:ev.LogBytes}
 mu.Lock()
 rec=origingrant.Record{Request:req,Job:job,State:origingrant.Sealed,ExitStatus:0,HeartbeatNS:1,Manifest:origingrant.Manifest{SHA256:strings.Repeat("a",64),Files:1,Bytes:2},Terminal:ev}
 mu.Unlock()
 op:=tok.OperationID
 if e=os.WriteFile(filepath.Join(dir,op+".log"),log,0600);e!=nil{t.Fatal(e)}
 if e=writeJSON(filepath.Join(dir,op+".report.json"),rp);e!=nil{t.Fatal(e)}
 if e=writeContainment(dir,op+".containment-start.json",intent);e!=nil{t.Fatal(e)}
 before:=m.ObserveRecovery()
 if !large{
  disabled:=i.ReplayPublicationLarge(context.Background(),tok.UUID,op,before.Revision,false)
  if disabled.Result!="large_recovery_disabled"{t.Fatal(disabled)}
 }
 run:=func(apply bool)PublicationReplayResult{
  if large{return i.ReplayPublicationLarge(context.Background(),tok.UUID,op,before.Revision,apply)}
  return i.ReplayPublication(context.Background(),tok.UUID,op,before.Revision,apply)
 }
 if got:=run(true);got.Result!="terminal_evidence_unverified"{t.Fatal(got)}
 if e=writeContainment(dir,op+".containment-empty.json",containmentTerminal{Version:1,Intent:intent,Terminal:ev});e!=nil{t.Fatal(e)}
 if got:=run(false);got.Result!="proposal_ready"||got.PublicationVerified{t.Fatal(got)}
 if !reflect.DeepEqual(before,m.ObserveRecovery()){t.Fatal("preview mutated authority")}
 mu.Lock();available=false;mu.Unlock()
 if got:=run(true);got.Result!="publication_not_verified"{t.Fatal(got)}
 mu.Lock();available=true;mu.Unlock()
 if got:=run(true);got.Result!="publication_outcome_unknown"||got.PublicationVerified{t.Fatal(got)}
 if !reflect.DeepEqual(before,m.ObserveRecovery()){t.Fatal("replay cleared retained token")}
 if got:=run(true);got.Result!="already_published"||!got.PublicationVerified{t.Fatal(got)}
 mu.Lock();calls:=publishCalls;mu.Unlock()
 if calls!=1{t.Fatal("duplicate publish",calls)}
 if !reflect.DeepEqual(before,m.ObserveRecovery()){t.Fatal("verification cleared retained token")}
 var got CompletedRecoveryResult
 if large{got=i.ReconcileCompletedLarge(context.Background(),tok.UUID,op,before.Revision,true)}else{got=i.ReconcileCompleted(context.Background(),tok.UUID,op,before.Revision,true)}
 if !got.Committed||got.Result!="committed"{t.Fatal(got)}
 if !m.Snapshot()[0].Drained()||m.Snapshot()[0].Eligible(){t.Fatal(m.Snapshot())}
}
