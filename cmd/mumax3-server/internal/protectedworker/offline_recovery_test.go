package protectedworker

import (
 "bytes"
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

func TestOfflineArtifactInspectionWithoutAuthority(t *testing.T){
 dir:=t.TempDir()
 db:=filepath.Join(dir,"worker.sqlite3")
 spool:=filepath.Join(dir,"spool")
 if e:=os.Mkdir(spool,0700);e!=nil{t.Fatal(e)}
 source:=filepath.Join(t.TempDir(),"source.db")
 m,e:=gpucontrol.Initialize(source,[]gpucontrol.Identity{{UUID:"GPU-a",Slot:0}})
 if e!=nil{t.Fatal(e)}
 peer:=peerDescriptor{Protocol:"protected-v1",Address:"127.0.0.1:8123",OriginID:strings.Repeat("1",32),Worker:"private-worker",Scheme:"http"}
 raw,_:=json.Marshal(peer)
 if e=m.SetEnabled("GPU-a",true);e!=nil{t.Fatal(e)}
 tok,e:=m.BeginClaim("GPU-a",string(raw));if e!=nil{t.Fatal(e)}
 job:="private-user/job.mx3"
 if e=m.ResolveClaim(tok,gpucontrol.Granted,job);e!=nil{t.Fatal(e)}
 if e=m.Start(tok);e!=nil{t.Fatal(e)}
 intent,e:=newContainmentIntent(m.ObserveRecovery(),tok,peer,job,simprocess.ContainmentIdentity{Kind:"windows-named-job-v1",ObjectNonce:strings.Repeat("b",32)})
 if e!=nil{t.Fatal(e)}
 if e=m.Finish(tok);e!=nil{t.Fatal(e)}
 if e=m.MarkUncertain(tok,"lost response");e!=nil{t.Fatal(e)}
 if e=m.Close();e!=nil{t.Fatal(e)}
 copied,e:=os.ReadFile(source);if e!=nil{t.Fatal(e)}
 if e=os.WriteFile(db,copied,0600);e!=nil{t.Fatal(e)}
 op:=tok.OperationID
 log:=[]byte("private log")
 h:=sha256.Sum256(log)
 child:=simprocess.Result{StartedAt:time.Unix(100,0).UTC(),Duration:time.Second,ExitCode:0}
 req:=origingrant.Request{OriginID:peer.OriginID,OperationID:op,Worker:peer.Worker,GPU:tok.UUID}
 ev:=origingrant.TerminalEvidence{StartNS:child.StartedAt.UnixNano(),DurationNS:int64(child.Duration),ExitCode:0,LogSHA256:hex.EncodeToString(h[:]),LogBytes:int64(len(log))}
 r:=report{Version:1,Peer:peer,Request:req,Job:job,Child:child,LogSHA256:ev.LogSHA256,LogBytes:ev.LogBytes}
 if e=os.WriteFile(filepath.Join(spool,op+".log"),log,0600);e!=nil{t.Fatal(e)}
 if e=writeJSON(filepath.Join(spool,op+".report.json"),r);e!=nil{t.Fatal(e)}
 if e=writeContainment(spool,op+".containment-start.json",intent);e!=nil{t.Fatal(e)}
 if e=writeContainment(spool,op+".containment-empty.json",containmentTerminal{Version:1,Intent:intent,Terminal:ev});e!=nil{t.Fatal(e)}
 before,e:=os.ReadFile(db);if e!=nil{t.Fatal(e)}
 got,e:=InspectOfflineRecovery(dir);if e!=nil{t.Fatal(e)}
 if got.Source!="detached_snapshot_unverified"||got.ArtifactSource!="detached_spool_unverified"||len(got.Artifacts)!=1{t.Fatal(got)}
 a:=got.Artifacts[0]
 if a.ProcessEvidence!="historical_empty_tree_record_consistent_with_snapshot"||a.Receipt!="missing"||a.PublicationEvidence!="not_checked"||a.OriginEvidence!="not_checked"{t.Fatal(a)}
 var b bytes.Buffer
 if e=WriteOfflineRecovery(&b,dir);e!=nil{t.Fatal(e)}
 for _,secret:=range []string{peer.Worker,peer.Address,job,string(log),intent.Native.ObjectNonce,intent.StoreID}{if strings.Contains(b.String(),secret){t.Fatal("private evidence exposed")}}
 after,e:=os.ReadFile(db);if e!=nil||!bytes.Equal(before,after){t.Fatal("database changed",e)}
 if e=os.WriteFile(filepath.Join(spool,op+".log"),[]byte("Private log"),0600);e!=nil{t.Fatal(e)}
 got,e=InspectOfflineRecovery(dir);if e!=nil||got.Artifacts[0].ProcessEvidence!="unknown"||got.Artifacts[0].Log!="mismatch"{t.Fatal(got,e)}
 if e=os.Rename(spool,filepath.Join(dir,"saved"));e!=nil{t.Fatal(e)}
 got,e=InspectOfflineRecovery(dir);if e!=nil||got.ArtifactSource!="detached_spool_unavailable"||len(got.Artifacts)!=0{t.Fatal(got,e)}
}
