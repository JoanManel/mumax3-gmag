package protectedworker

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "os"
 "path/filepath"
 "reflect"
 "strings"
 "testing"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
 "github.com/mumax/3/cmd/mumax3-server/internal/simprocess"
)

func TestRecoverySpoolConsistencyAndNoMutation(t *testing.T){
 dir:=t.TempDir()
 path:=filepath.Join(dir,"db")
 m,e:=gpucontrol.Initialize(path,[]gpucontrol.Identity{{UUID:"GPU-a",Slot:0}});if e!=nil{t.Fatal(e)}
 defer m.Close()
 cfg:=Config{Origin:"127.0.0.1:8123",OriginID:strings.Repeat("1",32),Worker:"private-worker",Credential:strings.Repeat("ab",32)}
 i:=NewRecoveryInspector(m,dir,[]Config{cfg})
 peer:=i.peers[0]
 raw,_:=json.Marshal(peer)
 if e=m.SetEnabled("GPU-a",true);e!=nil{t.Fatal(e)}
 tok,e:=m.BeginClaim("GPU-a",string(raw));if e!=nil{t.Fatal(e)}
 job:="private-user/job.mx3"
 if e=m.ResolveClaim(tok,gpucontrol.Granted,job);e!=nil{t.Fatal(e)}
 if e=m.Start(tok);e!=nil{t.Fatal(e)}
 if got:=i.ObserveSpool(context.Background(),tok.UUID,tok.OperationID);got.Result!="not_eligible"{t.Fatal(got)}
 if e=m.Finish(tok);e!=nil{t.Fatal(e)}
 if e=m.MarkUncertain(tok,"synthetic lost receipt");e!=nil{t.Fatal(e)}
 prefix:=filepath.Join(dir,tok.OperationID)
 log:=[]byte("private log")
 hash:=sha256.Sum256(log)
 req:=origingrant.Request{OriginID:cfg.OriginID,OperationID:tok.OperationID,Worker:cfg.Worker,GPU:tok.UUID}
 child:=simprocess.Result{StartedAt:time.Unix(100,0).UTC(),Duration:time.Second,ExitCode:0}
 r:=report{Version:1,Peer:peer,Request:req,Job:job,Child:child,LogSHA256:hex.EncodeToString(hash[:]),LogBytes:int64(len(log))}
 ev:=origingrant.TerminalEvidence{StartNS:child.StartedAt.UnixNano(),DurationNS:int64(child.Duration),ExitCode:0,LogSHA256:r.LogSHA256,LogBytes:r.LogBytes}
 receipt:=origingrant.Record{Request:req,Job:job,State:origingrant.Completed,ExitStatus:0,HeartbeatNS:1,
 Manifest:origingrant.Manifest{SHA256:strings.Repeat("a",64),Files:1,Bytes:2},Terminal:ev}
 observe:=func()SpoolObservation{return i.ObserveSpool(context.Background(),tok.UUID,tok.OperationID)}
 if got:=observe();got.Report!="missing"||got.Receipt!="missing"{t.Fatal(got)}
 if e=os.WriteFile(prefix+".log",log,0600);e!=nil{t.Fatal(e)}
 if e=writeJSON(prefix+".report.json",r);e!=nil{t.Fatal(e)}
 got:=observe()
 if got.Log!="matches_report"||got.Report!="terminal_fields_consistent"||got.Receipt!="missing"||got.Result!="incomplete_or_inconsistent"{t.Fatal(got)}
 if e=writeJSON(prefix+".receipt.json",receipt);e!=nil{t.Fatal(e)}
 before:=m.ObserveRecovery()
 originals:=map[string][]byte{}
 for _,p:=range []string{path,prefix+".log",prefix+".report.json",prefix+".receipt.json"}{b,e:=os.ReadFile(p);if e!=nil{t.Fatal(e)};originals[p]=b}
 got=observe()
 if got.Result!="local_artifacts_consistent"||got.CrossCheck!="matches_report"||got.OriginEvidence!="not_checked"||got.ProcessEvidence!="unknown"||got.ContainmentStart!="missing"||got.ContainmentEmpty!="missing"||got.StateChanged{t.Fatal(got)}
 if !reflect.DeepEqual(before,m.ObserveRecovery()){t.Fatal("state mutated")}
 for p,b:=range originals{after,e:=os.ReadFile(p);if e!=nil||string(b)!=string(after){t.Fatal("file changed",e)}}
 encoded,_:=json.Marshal(got)
 for _,secret:=range []string{cfg.Worker,cfg.Credential,job,string(log),dir}{if strings.Contains(string(encoded),secret){t.Fatal("private evidence exposed")}}
 if e=os.WriteFile(prefix+".log",[]byte("Private log"),0600);e!=nil{t.Fatal(e)}
 if got=observe();got.Log!="mismatch"||got.Result=="local_artifacts_consistent"{t.Fatal(got)}
 if e=os.WriteFile(prefix+".log",log,0600);e!=nil{t.Fatal(e)}
 // A historical receipt can be internally valid but contradict the report.
 receipt.Terminal.DurationNS++
 if e=os.Remove(prefix+".receipt.json");e!=nil{t.Fatal(e)}
 if e=writeJSON(prefix+".receipt.json",receipt);e!=nil{t.Fatal(e)}
 if got=observe();got.CrossCheck!="mismatch"||got.Result=="local_artifacts_consistent"{t.Fatal(got)}
 if e=os.WriteFile(prefix+".report.json",[]byte("{}\n"),0600);e!=nil{t.Fatal(e)}
 if got=observe();got.Report!="invalid_json"{t.Fatal(got)}
 if e=os.Remove(prefix+".report.json");e!=nil{t.Fatal(e)}
 if e=os.Mkdir(prefix+".report.json",0700);e!=nil{t.Fatal(e)}
 if got=observe();got.Report!="invalid_type"{t.Fatal(got)}
 if _,e=m.BeginClaim(tok.UUID,"other");e==nil{t.Fatal("inspection released uncertain GPU")}
}

func TestRecoveryEvidenceBounds(t *testing.T){
 dir:=t.TempDir()
 root,e:=os.OpenRoot(dir);if e!=nil{t.Fatal(e)};defer root.Close()
 if e=os.WriteFile(filepath.Join(dir,"big"),make([]byte,maxEvidenceJSON+1),0600);e!=nil{t.Fatal(e)}
 if _,status:=readCanonicalEvidence[report](root,"big");status!="oversized"{t.Fatal(status)}
 if e=os.WriteFile(filepath.Join(dir,"duplicate"),[]byte("{\"Version\":1,\"Version\":1}\n"),0600);e!=nil{t.Fatal(e)}
 if _,status:=readCanonicalEvidence[report](root,"duplicate");status!="invalid_json"{t.Fatal(status)}
 f,e:=os.Create(filepath.Join(dir,"large.log"));if e!=nil{t.Fatal(e)}
 if e=f.Truncate(maxEvidenceLog+1);e!=nil{f.Close();t.Fatal(e)}
 if e=f.Close();e!=nil{t.Fatal(e)}
 if status:=checkEvidenceLog(context.Background(),root,"large.log",origingrant.TerminalEvidence{});status!="oversized"{t.Fatal(status)}
 if e=os.WriteFile(filepath.Join(dir,"small.log"),[]byte("x"),0600);e!=nil{t.Fatal(e)}
 ctx,cancel:=context.WithCancel(context.Background());cancel()
 if status:=checkEvidenceLog(ctx,root,"small.log",origingrant.TerminalEvidence{LogBytes:1});status!="cancelled"{t.Fatal(status)}
 if e=os.Symlink(filepath.Join(dir,"big"),filepath.Join(dir,"link"));e==nil{
  if _,status:=readCanonicalEvidence[report](root,"link");status!="invalid_type"{t.Fatal(status)}
 }
}
