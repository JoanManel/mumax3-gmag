package protectedworker

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "os"
 "path/filepath"
 "strings"
 "testing"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
 "github.com/mumax/3/cmd/mumax3-server/internal/simprocess"
)

func TestHistoricalContainmentEvidenceSurvivesStandaloneRestart(t *testing.T){
 dir:=t.TempDir()
 path:=filepath.Join(dir,"db")
 ids:=[]gpucontrol.Identity{{UUID:"GPU-a",Slot:0}}
 m,e:=gpucontrol.Initialize(path,ids);if e!=nil{t.Fatal(e)}
 cfg:=Config{Origin:"127.0.0.1:8123",OriginID:strings.Repeat("1",32),Worker:"worker"}
 i:=NewRecoveryInspector(m,dir,[]Config{cfg})
 peer:=i.peers[0]
 raw,_:=json.Marshal(peer)
 if e=m.SetEnabled("GPU-a",true);e!=nil{t.Fatal(e)}
 token,e:=m.BeginClaim("GPU-a",string(raw));if e!=nil{t.Fatal(e)}
 job:="user/job.mx3"
 if e=m.ResolveClaim(token,gpucontrol.Granted,job);e!=nil{t.Fatal(e)}
 if e=m.Start(token);e!=nil{t.Fatal(e)}
 native:=simprocess.ContainmentIdentity{Kind:"linux-cgroup-v2",BootID:"11111111-2222-3333-4444-555555555555",Device:"2",Inode:"3"}
 intent,e:=newContainmentIntent(m.ObserveRecovery(),token,peer,job,native);if e!=nil{t.Fatal(e)}
 start:=token.OperationID+".containment-start.json"
 end:=token.OperationID+".containment-empty.json"
 if e=writeContainment(dir,start,intent);e!=nil{t.Fatal(e)}
 if e=writeContainment(dir,start,intent);e==nil{t.Fatal("intent replaced")}
 if e=m.Finish(token);e!=nil{t.Fatal(e)}
 if e=m.MarkUncertain(token,"synthetic publication response loss");e!=nil{t.Fatal(e)}
 child:=simprocess.Result{StartedAt:time.Unix(100,0).UTC(),Duration:time.Second,ExitCode:0}
 log:=[]byte("synthetic log")
 hash:=sha256.Sum256(log)
 evidence:=origingrant.TerminalEvidence{StartNS:child.StartedAt.UnixNano(),DurationNS:int64(child.Duration),ExitCode:0,LogSHA256:hex.EncodeToString(hash[:]),LogBytes:int64(len(log))}
 r:=report{Version:1,Peer:peer,Request:origingrant.Request{OriginID:cfg.OriginID,OperationID:token.OperationID,Worker:cfg.Worker,GPU:token.UUID},Job:job,Child:child,LogSHA256:evidence.LogSHA256,LogBytes:evidence.LogBytes}
 if e=os.WriteFile(filepath.Join(dir,token.OperationID+".log"),log,0600);e!=nil{t.Fatal(e)}
 if e=writeJSON(filepath.Join(dir,token.OperationID+".report.json"),r);e!=nil{t.Fatal(e)}
 observe:=func()SpoolObservation{return i.ObserveSpool(context.Background(),token.UUID,token.OperationID)}
 if got:=observe();got.ContainmentStart!="launch_intent_recorded"||got.ContainmentEmpty!="missing"||got.ProcessEvidence!="unknown"{t.Fatal(got)}
 terminal:=containmentTerminal{Version:1,Intent:intent,Terminal:evidence}
 if e=writeContainment(dir,end,terminal);e!=nil{t.Fatal(e)}
 if got:=observe();got.ProcessEvidence!="historical_empty_tree_recorded"||got.Receipt!="missing"||got.PublicationEvidence!="not_checked"{t.Fatal(got)}
 if e=m.Close();e!=nil{t.Fatal(e)}
 m,e=gpucontrol.Open(path,ids);if e!=nil{t.Fatal(e)}
 defer m.Close()
 i=NewRecoveryInspector(m,dir,[]Config{cfg})
 if got:=observe();got.ProcessEvidence!="historical_empty_tree_recorded"||got.StateChanged{t.Fatal(got)}
 // Store identity is not interchangeable even for an otherwise valid token.
 root,e:=os.OpenRoot(dir);if e!=nil{t.Fatal(e)};defer root.Close()
 snapshot:=m.ObserveRecovery()
 device:=snapshot.Devices[0]
 snapshot.StoreID=strings.Repeat("f",32)
 if s,_,v:=observeContainment(root,snapshot,device,peer,evidence,true);s!="identity_mismatch"||v!="unknown"{t.Fatal(s,v)}
 if e=os.Remove(filepath.Join(dir,end));e!=nil{t.Fatal(e)}
 terminal.Intent.Token.Sequence++
 if e=writeContainment(dir,end,terminal);e!=nil{t.Fatal(e)}
 if got:=observe();got.ContainmentEmpty!="inconsistent"||got.ProcessEvidence!="unknown"{t.Fatal(got)}
 if _,e=m.BeginClaim(token.UUID,"new");e==nil{t.Fatal("diagnosis released blocked device")}
}
