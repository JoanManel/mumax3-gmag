package main

import (
 "bytes"
 "context"
 "encoding/json"
 "os"
 "os/exec"
 "path/filepath"
 "testing"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
)

func TestHostedOfflineRecoverySnapshot(t *testing.T) {
 server,_:=hostedBinaries(t)
 source:=filepath.Join(t.TempDir(),"state.db")
 m,e:=gpucontrol.Initialize(source,[]gpucontrol.Identity{{UUID:"GPU-synthetic",Slot:0}})
 if e!=nil{t.Fatal(e)}
 if e=m.SetEnabled("GPU-synthetic",true);e!=nil{t.Fatal(e)}
 token,e:=m.BeginClaim("GPU-synthetic","private synthetic peer");if e!=nil{t.Fatal(e)}
 if e=m.ResolveClaim(token,gpucontrol.Ambiguous,"");e!=nil{t.Fatal(e)}
 if e=m.Close();e!=nil{t.Fatal(e)}
 dir:=filepath.Join(t.TempDir(),"evidence with spaces")
 if e=os.Mkdir(dir,0700);e!=nil{t.Fatal(e)}
 b,e:=os.ReadFile(source);if e!=nil{t.Fatal(e)}
 path:=filepath.Join(dir,"worker.sqlite3")
 if e=os.WriteFile(path,b,0600);e!=nil{t.Fatal(e)}
 startup:=t.TempDir()
 run:=func(args ...string)([]byte,error){
  t.Helper()
  ctx,cancel:=context.WithTimeout(context.Background(),25*time.Second);defer cancel()
  cmd:=exec.CommandContext(ctx,server,args...)
  cmd.Dir=startup
  cmd.Env=hostedEnv("","")
  out,e:=cmd.CombinedOutput()
  if ctx.Err()!=nil{t.Fatal("offline process did not exit",ctx.Err())}
  return out,e
 }
 out,e:=run("-recovery-snapshot",dir)
 if e!=nil{t.Fatal(e,string(out))}
 var report gpucontrol.OfflineRecoveryReport
 if e=json.Unmarshal(out,&report);e!=nil{t.Fatal(e,string(out))}
 if report.TotalDevices!=1||report.Devices[0].OperationID!=token.OperationID||!report.Devices[0].Uncertain||
  report.Source!="detached_snapshot_unverified"||report.ProcessEvidence!="not_checked"{t.Fatal(report)}
 for _,args:=range [][]string{
  {"-recovery-snapshot",""},
  {"-recovery-snapshot",dir,"-worker-config",filepath.Join(dir,"not-present")},
  {"-recovery-snapshot",dir,"-jobs-root",startup},
  {"-recovery-snapshot",dir,"-protected-origin-init"},
  {"-recovery-snapshot",dir,"extra"},
 }{
  if out,e=run(args...);e==nil{t.Fatal("conflicting flags accepted",args,string(out))}
 }
 got,e:=os.ReadFile(path);if e!=nil||!bytes.Equal(b,got){t.Fatal("snapshot changed",e)}
 original,e:=os.ReadFile(source);if e!=nil||!bytes.Equal(b,original){t.Fatal("source changed",e)}
 for _,d:=range []string{startup,dir}{
  files,e:=os.ReadDir(d);if e!=nil{t.Fatal(e)}
  if d==startup&&len(files)!=0||d==dir&&len(files)!=1{t.Fatal("unexpected startup or evidence files",files)}
 }
 for _,option:=range []string{"-recovery-bundle-seal","-recovery-bundle-verify"}{
  if out,e=run(option,dir,"-worker-config",filepath.Join(dir,"not-present"));e==nil{t.Fatal("bundle accepted runtime flag",string(out))}
  if out,e=run(option,"");e==nil{t.Fatal("empty bundle path accepted",string(out))}
  if out,e=run(option,dir);e!=nil{t.Fatal(option,e,string(out))}
 }
 if out,e=run("-recovery-bundle-seal",dir);e==nil{t.Fatal("bundle manifest replaced",string(out))}
 t.Log("offline executable: detached snapshot, exact token, conflicting flags rejected, source and snapshot unchanged")
}
