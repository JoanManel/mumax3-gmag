package protectedworker

import (
 "context"
 "encoding/json"
 "os"
 "path/filepath"
 "reflect"
 "runtime"
 "strings"
 "testing"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
 "github.com/mumax/3/cmd/mumax3-server/internal/simprocess"
)

func TestRecoveryProcessWithoutTerminalReport(t *testing.T){
 dir:=t.TempDir()
 db:=filepath.Join(dir,"state.db")
 m,e:=gpucontrol.Initialize(db,[]gpucontrol.Identity{{UUID:"GPU-a",Slot:0}})
 if e!=nil{t.Fatal(e)}
 defer m.Close()
 cfg:=Config{Origin:"127.0.0.1:8123",OriginID:strings.Repeat("1",32),Worker:"private-worker",Contain:true}
 native:=simprocess.ContainmentIdentity{Kind:"windows-job-object-lifetime"}
 want:="unnamed_job_not_reopenable"
 if runtime.GOOS=="linux"{
  cfg.CgroupRoot=t.TempDir()
  native=simprocess.ContainmentIdentity{Kind:"linux-cgroup-v2",BootID:"11111111-2222-3333-4444-555555555555",Device:"2",Inode:"3"}
  want="authority_unavailable"
 }else if runtime.GOOS!="windows"{t.Skip("unsupported")}
 i:=NewRecoveryInspector(m,dir,[]Config{cfg})
 peer:=i.peers[0]
 raw,_:=json.Marshal(peer)
 if e=m.SetEnabled("GPU-a",true);e!=nil{t.Fatal(e)}
 tok,e:=m.BeginClaim("GPU-a",string(raw));if e!=nil{t.Fatal(e)}
 job:="user/job.mx3"
 if e=m.ResolveClaim(tok,gpucontrol.Granted,job);e!=nil{t.Fatal(e)}
 if e=m.Start(tok);e!=nil{t.Fatal(e)}
 intent,e:=newContainmentIntent(m.ObserveRecovery(),tok,peer,job,native);if e!=nil{t.Fatal(e)}
 observe:=func()ProcessObservation{return i.ObserveProcess(context.Background(),tok.UUID,tok.OperationID)}
 if got:=observe();got.Result!="not_eligible"{t.Fatal(got)}
 if e=m.MarkUncertain(tok,"synthetic interruption");e!=nil{t.Fatal(e)}
 if got:=observe();got.Result!="intent_unverified"||got.ContainmentStart!="missing"{t.Fatal(got)}
 name:=tok.OperationID+".containment-start.json"
 if e=writeContainment(dir,name,intent);e!=nil{t.Fatal(e)}
 before:=m.ObserveRecovery()
 data,e:=os.ReadFile(db);if e!=nil{t.Fatal(e)}
 saved,e:=os.ReadFile(filepath.Join(dir,name));if e!=nil{t.Fatal(e)}
 got:=observe()
 if got.Result!="native_observation"||got.NativeObservation!=want||got.ProcessEvidence!="unknown"||got.StateChanged{t.Fatal(got)}
 if !reflect.DeepEqual(before,m.ObserveRecovery()){t.Fatal("state changed")}
 after,e:=os.ReadFile(db);if e!=nil||string(data)!=string(after){t.Fatal("DB changed",e)}
 after,e=os.ReadFile(filepath.Join(dir,name));if e!=nil||string(saved)!=string(after){t.Fatal("intent changed",e)}
 ctx,cancel:=context.WithCancel(context.Background());cancel()
 if got=i.ObserveProcess(ctx,tok.UUID,tok.OperationID);got.Result!="cancelled"{t.Fatal(got)}
 if e=os.Remove(filepath.Join(dir,name));e!=nil{t.Fatal(e)}
 intent.StoreID=strings.Repeat("f",32)
 if e=writeContainment(dir,name,intent);e!=nil{t.Fatal(e)}
 if got=observe();got.Result!="intent_unverified"||got.ContainmentStart!="identity_mismatch"{t.Fatal(got)}
 if _,e=m.BeginClaim(tok.UUID,"new");e==nil{t.Fatal("observation released GPU")}
}

func TestNamedJobEvidenceShapePreservesOldRecords(t *testing.T){
 old:=simprocess.ContainmentIdentity{Kind:"windows-job-object-lifetime"}
 b,e:=json.Marshal(old);if e!=nil{t.Fatal(e)}
 if strings.Contains(string(b),"ObjectNonce")||!validNative(old){t.Fatal(string(b))}
 fresh:=simprocess.ContainmentIdentity{Kind:"windows-named-job-v1",ObjectNonce:strings.Repeat("b",32)}
 if !validNative(fresh){t.Fatal("named identity rejected")}
 fresh.ObjectNonce="bad"
 if validNative(fresh){t.Fatal("invalid nonce accepted")}
}
