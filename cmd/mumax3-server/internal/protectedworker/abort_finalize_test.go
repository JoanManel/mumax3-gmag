package protectedworker

import (
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "os"
 "path/filepath"
 "strings"
 "testing"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
 "github.com/mumax/3/cmd/mumax3-server/internal/peertransport"
 "github.com/mumax/3/cmd/mumax3-server/internal/simprocess"
)

func TestAbortFinalizationDoesNotReleaseOnBadPublication(t *testing.T){
 for _,kind:=range []string{"seal rejected","publication lost","publication mismatched"}{
  t.Run(kind,func(t *testing.T){
   var sealedRecord origingrant.Record
   server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
    switch r.URL.Path{
    case "/gmag/v1/worker-log":
     w.Header().Set("Content-Length","0");w.WriteHeader(200)
    case "/gmag/v1/seal-abort":
     if kind=="seal rejected"{http.Error(w,"fixture failure",503);return}
     var in origingrant.TerminalRequest
     if e:=json.NewDecoder(r.Body).Decode(&in);e!=nil||in.Evidence==nil||in.Evidence.Disposition!=origingrant.OperatorAbort||in.Evidence.ExitCode!=-1{
      t.Error("wrong abort seal",in,e);http.Error(w,"invalid",400);return
     }
     sealedRecord=origingrant.Record{Request:origingrant.Request{OriginID:in.OriginID,OperationID:in.OperationID,Worker:worker,GPU:in.GPU},Job:"user/job.mx3",State:origingrant.Sealed,ExitStatus:1,HeartbeatNS:1,Manifest:origingrant.Manifest{SHA256:strings.Repeat("b",64)},Terminal:*in.Evidence}
     _=json.NewEncoder(w).Encode(origingrant.Reply{OriginID:in.OriginID,Found:true,Record:&sealedRecord})
    case "/gmag/v1/publish":
     if kind=="publication lost"{http.Error(w,"response unavailable",503);return}
     rec:=sealedRecord;rec.State=origingrant.Completed;rec.Manifest.SHA256=strings.Repeat("c",64)
     _=json.NewEncoder(w).Encode(origingrant.Reply{OriginID:rec.Request.OriginID,Found:true,Record:&rec})
    default:t.Error("unexpected route",r.URL.Path);http.Error(w,"invalid",400)
    }
   }))
   defer server.Close()
   m,_,cfg:=fixture(t,server);cfg.Contain=true;cfg.OperatorKill=true
   scheme,tr,e:=peertransport.New(cfg.Origin,nil);if e!=nil{t.Fatal(e)}
   defer tr.CloseIdleConnections()
   peer:=peerDescriptor{Protocol:"protected-v1",Address:cfg.Origin,OriginID:cfg.OriginID,Worker:cfg.Worker,Scheme:scheme}
   raw,_:=json.Marshal(peer)
   tok,e:=m.BeginClaim(gpu,string(raw));if e!=nil{t.Fatal(e)}
   job:="user/job.mx3"
   if e=m.ResolveClaim(tok,gpucontrol.Granted,job);e!=nil{t.Fatal(e)}
   if e=m.Start(tok);e!=nil{t.Fatal(e)}
   intent,e:=newContainmentIntent(m.ObserveRecovery(),tok,peer,job,simprocess.ContainmentIdentity{Kind:"windows-job-object-lifetime"});if e!=nil{t.Fatal(e)}
   req:=origingrant.Request{OriginID:cfg.OriginID,OperationID:tok.OperationID,Worker:cfg.Worker,GPU:gpu}
   log:=filepath.Join(cfg.SpoolDir,tok.OperationID+".log")
   if e=os.WriteFile(log,[]byte("synthetic partial log"),0600);e!=nil{t.Fatal(e)}
   obs:=simprocess.AbortObservation{Requested:true,Issued:true,TreeEmpty:true,StartNS:time.Now().UnixNano(),DurationNS:1}
   res,e:=finalizeOperatorAbort(m,client{cfg:cfg,scheme:scheme,http:peertransport.Client(tr,cfg.RequestTimeout)},cfg,Result{Token:tok,LogPath:log,Interrupted:true},intent,req,job,obs)
   if e==nil||res.Released||res.Published||res.ReceiptPath!=""{t.Fatal(res,e)}
   state:=m.Snapshot()[0]
   if state.Token!=tok||state.Activity!=gpucontrol.Finishing||state.Eligible()||state.Drained(){t.Fatal(state)}
   if _,e=os.Stat(filepath.Join(cfg.SpoolDir,tok.OperationID+".receipt.json"));!os.IsNotExist(e){t.Fatal("unverified receipt written",e)}
   if _,e=os.Stat(filepath.Join(cfg.SpoolDir,tok.OperationID+".abort-terminal.json"));e!=nil{t.Fatal(e)}
  })
 }
}
