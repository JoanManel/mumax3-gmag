package protectedworker

import (
 "context"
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
)

func TestRecoveryOriginExactQueryOnly(t *testing.T){
 dir:=t.TempDir()
 path:=filepath.Join(dir,"db")
 m,e:=gpucontrol.Initialize(path,[]gpucontrol.Identity{{UUID:"GPU-a",Slot:0}});if e!=nil{t.Fatal(e)}
 defer m.Close()
 id:=strings.Repeat("1",32)
 secret:=strings.Repeat("ab",32)
 var expected origingrant.Request
 response:="absent"
 calls:=0
 var mu sync.Mutex
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  mu.Lock();defer mu.Unlock()
  calls++
  if r.Method!="POST"||r.URL.Path!="/gmag/v1/query"||r.Header.Get("Authorization")!="Bearer "+secret{t.Error("wrong query")}
  var in origingrant.ClaimRequest
  if e:=json.NewDecoder(r.Body).Decode(&in);e!=nil||in.OriginID!=id||in.OperationID!=expected.OperationID||in.GPU!=expected.GPU{t.Error("wrong identity",in,e)}
  if response=="absent"{_ = json.NewEncoder(w).Encode(origingrant.Reply{OriginID:id});return}
  rec:=origingrant.Record{Request:expected,State:origingrant.NoGrant,ExitStatus:-1}
  if response=="wrong"{rec.Request.Worker="other"}
  if response=="invalid"{rec.Job="unexpected.mx3"}
  _=json.NewEncoder(w).Encode(origingrant.Reply{OriginID:id,Found:true,Record:&rec})
 }))
 defer server.Close()
 cfg:=Config{Origin:strings.TrimPrefix(server.URL,"http://"),OriginID:id,Worker:"worker",Credential:secret,RequestTimeout:time.Second}
 i:=NewRecoveryInspector(m,dir,[]Config{cfg})
 raw,_:=json.Marshal(i.peers[0])
 if e=m.SetEnabled("GPU-a",true);e!=nil{t.Fatal(e)}
 tok,e:=m.BeginClaim("GPU-a",string(raw));if e!=nil{t.Fatal(e)}
 expected=origingrant.Request{OriginID:id,OperationID:tok.OperationID,Worker:cfg.Worker,GPU:tok.UUID}
 if got:=i.ObserveOrigin(context.Background(),tok.UUID,tok.OperationID);got.Result!="not_eligible"||calls!=0{t.Fatal(got)}
 if e=m.ResolveClaim(tok,gpucontrol.Ambiguous,"");e!=nil{t.Fatal(e)}
 before:=m.ObserveRecovery()
 db,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
 for _,tc:=range []struct{input,want,state string}{
  {"absent","unavailable_or_unverified",""},
  {"wrong","unavailable_or_unverified",""},
  {"invalid","invalid_record",""},
  {"valid","historical_record_observed","no_grant"},
 }{
  mu.Lock();response=tc.input;mu.Unlock()
  got:=i.ObserveOrigin(context.Background(),tok.UUID,tok.OperationID)
  if got.Result!=tc.want||got.OriginState!=tc.state||got.StateChanged||got.ProcessEvidence!="not_checked"{t.Fatal(got,tc)}
 }
 mu.Lock();count:=calls;mu.Unlock()
 if count!=4{t.Fatal(count)}
 if !reflect.DeepEqual(before,m.ObserveRecovery()){t.Fatal("query mutated authority")}
 after,e:=os.ReadFile(path);if e!=nil||string(db)!=string(after){t.Fatal("query modified database",e)}
 if _,e=m.BeginClaim(tok.UUID,"other");e==nil{t.Fatal("historical record released uncertain GPU")}
 i.querySlot<-struct{}{}
 if got:=i.ObserveOrigin(context.Background(),tok.UUID,tok.OperationID);got.Result!="busy"{t.Fatal(got)}
 <-i.querySlot
}

func TestObservedTerminalRecordIsHistorical(t *testing.T){
 s:=gpucontrol.Status{JobID:"user/job.mx3"}
 r:=origingrant.Record{Job:s.JobID,ExitStatus:0,HeartbeatNS:1,
  Manifest:origingrant.Manifest{SHA256:strings.Repeat("a",64),Files:1,Bytes:2},
  Terminal:origingrant.TerminalEvidence{StartNS:1,DurationNS:1,ExitCode:0,LogSHA256:strings.Repeat("b",64),LogBytes:1}}
 for _,state:=range []origingrant.State{origingrant.Sealed,origingrant.Installing,origingrant.Completed}{
  r.State=state
  if !validObservedRecord(r,s){t.Fatal("valid historical record rejected",state)}
 }
 r.Job="other/job.mx3"
 if validObservedRecord(r,s){t.Fatal("wrong job accepted")}
}

func TestRecoveryPublicationExactReadOnlyRoute(t *testing.T){
 m,e:=gpucontrol.Initialize(filepath.Join(t.TempDir(),"state.db"),[]gpucontrol.Identity{{UUID:"GPU-a",Slot:0}})
 if e!=nil{t.Fatal(e)};defer m.Close()
 id:=strings.Repeat("1",32)
 secret:=strings.Repeat("ab",32)
 var rec origingrant.Record
 var mu sync.Mutex
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  mu.Lock();defer mu.Unlock()
  if r.Method!="POST"||r.URL.Path!="/gmag/v1/verify-publication"||r.Header.Get("Authorization")!="Bearer "+secret{t.Error("wrong route")}
  var in origingrant.ClaimRequest
  d:=json.NewDecoder(r.Body);d.DisallowUnknownFields()
  if e:=d.Decode(&in);e!=nil||in.OperationID!=rec.Request.OperationID||in.OriginID!=id||in.GPU!=rec.Request.GPU{t.Error("wrong request",in,e)}
  _=json.NewEncoder(w).Encode(origingrant.Reply{OriginID:id,Found:true,Record:&rec})
 }))
 defer server.Close()
 cfg:=Config{Origin:strings.TrimPrefix(server.URL,"http://"),OriginID:id,Worker:"worker",Credential:secret,RequestTimeout:time.Second}
 i:=NewRecoveryInspector(m,t.TempDir(),[]Config{cfg})
 raw,_:=json.Marshal(i.peers[0])
 if e=m.SetEnabled("GPU-a",true);e!=nil{t.Fatal(e)}
 tok,e:=m.BeginClaim("GPU-a",string(raw));if e!=nil{t.Fatal(e)}
 job:="user/job.mx3"
 if e=m.ResolveClaim(tok,gpucontrol.Granted,job);e!=nil{t.Fatal(e)}
 if e=m.Start(tok);e!=nil{t.Fatal(e)}
 if e=m.Finish(tok);e!=nil{t.Fatal(e)}
 if e=m.MarkUncertain(tok,"lost publication response");e!=nil{t.Fatal(e)}
 mu.Lock()
 rec=origingrant.Record{Request:origingrant.Request{OriginID:id,OperationID:tok.OperationID,Worker:cfg.Worker,GPU:tok.UUID},
 Job:job,State:origingrant.Completed,ExitStatus:0,HeartbeatNS:1,
 Manifest:origingrant.Manifest{SHA256:strings.Repeat("a",64),Files:1,Bytes:2},
 Terminal:origingrant.TerminalEvidence{StartNS:1,DurationNS:1,ExitCode:0,LogSHA256:strings.Repeat("b",64),LogBytes:1}}
 mu.Unlock()
 before:=m.ObserveRecovery()
 got:=i.ObservePublication(context.Background(),tok.UUID,tok.OperationID)
 if got.Result!="publication_observed"||got.PublicationEvidence!="origin_verified_at_query"||got.ProcessEvidence!="not_checked"{t.Fatal(got)}
 mu.Lock();rec.State=origingrant.Sealed;mu.Unlock()
 got=i.ObservePublication(context.Background(),tok.UUID,tok.OperationID)
 if got.Result!="invalid_record"||got.PublicationEvidence!="not_checked"{t.Fatal(got)}
 if !reflect.DeepEqual(before,m.ObserveRecovery()){t.Fatal("observation changed manager")}
}
