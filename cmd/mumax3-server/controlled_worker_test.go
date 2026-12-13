package main

import (
 "bytes"
 "encoding/json"
 "io"
 "net/http"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "testing"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/controlhttp"
 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
)

func testControlledWorkerService(t *testing.T,root,origin,id,server,mock string,caFiles ...string){
 t.Helper()
 if !canTestContainment(){t.Skip("requires native containment fixture")}
 private:=t.TempDir()
 barrier:=t.TempDir()
 addr:="127.0.0.1:"+freePort(t)
 settings:=workerSettings{
  Mode:"standalone",
  Database:filepath.Join(private,"worker.sqlite3"),NvidiaSMI:mock,Executable:mock,WorkDir:t.TempDir(),SpoolDir:t.TempDir(),CgroupRoot:os.Getenv("GMAG_CGROUP_TEST_ROOT"),
  Listen:addr,AdminToken:strings.Repeat("e",64),UUIDs:[]string{fixtureGPU},
  Origins:[]configuredOrigin{{Address:origin,OriginID:id,Worker:"worker-a",Credential:testWorker}},
  ProbeTimeout:"5s",RequestTimeout:"5s",HeartbeatInterval:"25ms",PollInterval:"1s",
 }
 if len(caFiles)==1{settings.Origins[0].CAFile=caFiles[0]}
 cfg:=filepath.Join(private,"worker.json")
 raw,e:=json.Marshal(settings);if e!=nil{t.Fatal(e)}
 if e=os.WriteFile(cfg,raw,0600);e!=nil{t.Fatal(e)}
 init:=exec.Command(server,"-worker-config",cfg,"-worker-init")
 init.Env=hostedEnv(fixtureGPU,"")
 if b,e:=init.CombinedOutput();e!=nil{t.Fatal(string(b),e)}
 writeJob(t,root,"j.mx3")
 writeJob(t,root,"k.mx3")
 logfile:=filepath.Join(private,"service.log")
 f,e:=os.Create(logfile);if e!=nil{t.Fatal(e)}
 cmd:=exec.Command(server,"-worker-config",cfg)
 cmd.Env=append(hostedEnv(fixtureGPU,barrier),"GMAG_MOCK_FORBID_PROBE=1")
 cmd.Stdout=f;cmd.Stderr=f
 if e=cmd.Start();e!=nil{_ = f.Close();t.Fatal(e)}
 _ = f.Close()
 t.Cleanup(func(){
  _ = os.WriteFile(filepath.Join(barrier,"release"),nil,0600)
  _ = cmd.Process.Kill();_ = cmd.Wait()
  if t.Failed(){b,_:=os.ReadFile(logfile);t.Log(string(b))}
 })
 call:=func(method,path,token string,in any)(int,controlhttp.View,error){
  var out controlhttp.View
  var body io.Reader
  if in!=nil{b,e:=json.Marshal(in);if e!=nil{return 0,out,e};body=bytes.NewReader(b)}
  req,e:=http.NewRequest(method,"http://"+addr+path,body);if e!=nil{return 0,out,e}
  if token!=""{req.Header.Set("Authorization","Bearer "+token)}
  resp,e:=hostedHTTP.Do(req);if e!=nil{return 0,out,e}
  defer resp.Body.Close()
  if resp.StatusCode==200{e=json.NewDecoder(resp.Body).Decode(&out)}else{_,e=io.Copy(io.Discard,resp.Body)}
  return resp.StatusCode,out,e
 }
 var v controlhttp.View
 eventually(t,"controlled worker startup without simulator probe",10*time.Second,func()bool{
  code,r,e:=call("GET","/control/v1/status",settings.AdminToken,nil)
  v=r
  return e==nil&&code==200&&len(v.GPUs)==1
 })
 if v.ManualReadOnly||!v.GPUs[0].Drained||v.GPUs[0].Enabled{t.Fatal(v)}
 if _,e=os.Stat(filepath.Join(barrier,"started"));!os.IsNotExist(e){t.Fatal("disabled worker started",e)}
 if code,_,e:=call("GET","/control/v1/status","",nil);e!=nil||code!=401{t.Fatal(code,e)}
 enable:=true
 code,_,e:=call("POST","/control/v1/permission",settings.AdminToken,controlhttp.Command{Session:v.Session,Revision:v.Revision,UUID:fixtureGPU,Enabled:&enable})
 if e!=nil||code!=200{t.Fatal(code,e)}
 eventually(t,"automatic contained child starts",10*time.Second,func()bool{
  _,e:=os.Stat(filepath.Join(barrier,"started"));return e==nil
 })
 code,v,e=call("GET","/control/v1/status",settings.AdminToken,nil)
 if e!=nil||code!=200||v.GPUs[0].Activity!=gpucontrol.Running{t.Fatal(code,v,e)}
 disable:=false
 code,v,e=call("POST","/control/v1/permission",settings.AdminToken,controlhttp.Command{Session:v.Session,Revision:v.Revision,UUID:fixtureGPU,Enabled:&disable})
 if e!=nil||code!=200||v.GPUs[0].Drained||v.GPUs[0].Enabled{t.Fatal(code,v,e)}
 if e=os.WriteFile(filepath.Join(barrier,"release"),nil,0600);e!=nil{t.Fatal(e)}
 eventually(t,"automatic worker publication and drain",15*time.Second,func()bool{
  code,r,e:=call("GET","/control/v1/status",settings.AdminToken,nil)
  return e==nil&&code==200&&r.GPUs[0].Drained
 })
 data,e:=os.ReadFile(filepath.Join(root,"user","nested","j.out","mock-result.txt"))
 if e!=nil||!strings.Contains(string(data),"SYNTHETIC TEST ONLY"){t.Fatal(string(data),e)}
 // Wait across a polling interval; no second job may start after drain.
 time.Sleep(1200*time.Millisecond)
 if _,e=os.Stat(filepath.Join(root,"user","nested","k.out"));!os.IsNotExist(e){t.Fatal("unexpected second publication",e)}
 code,v,e=call("GET","/control/v1/status",settings.AdminToken,nil)
 if e!=nil||code!=200||!v.GPUs[0].Drained||v.GPUs[0].Token!=(gpucontrol.Token{}){t.Fatal(code,v,e)}
 // The second input must remain available, and re-enabling the same GPU
 // must permit a new protected execution with verified result publication.
 // The mock's single-job barrier must be re-armed only after verified drain.
 if e=os.Remove(filepath.Join(barrier,"started"));e!=nil{t.Fatal(e)}
 if e=os.Remove(filepath.Join(barrier,"release"));e!=nil{t.Fatal(e)}
 code,v,e=call("POST","/control/v1/permission",settings.AdminToken,controlhttp.Command{Session:v.Session,Revision:v.Revision,UUID:fixtureGPU,Enabled:&enable})
 if e!=nil||code!=200{t.Fatal(code,v,e)}
 eventually(t,"standalone second mock starts",10*time.Second,func()bool{_,e:=os.Stat(filepath.Join(barrier,"started"));return e==nil})
 if e=os.WriteFile(filepath.Join(barrier,"release"),nil,0600);e!=nil{t.Fatal(e)}
 eventually(t,"standalone re-enabled worker publishes second job",15*time.Second,func()bool{
  data,e:=os.ReadFile(filepath.Join(root,"user","nested","k.out","mock-result.txt"))
  if e!=nil||!strings.Contains(string(data),"SYNTHETIC TEST ONLY"){return false}
  code,r,e:=call("GET","/control/v1/status",settings.AdminToken,nil)
  return e==nil&&code==200&&r.GPUs[0].Eligible
 })
 eventually(t,"standalone second disable",5*time.Second,func()bool{
  code,r,e:=call("GET","/control/v1/status",settings.AdminToken,nil)
  if e!=nil||code!=200{return false}
  code,r,e=call("POST","/control/v1/permission",settings.AdminToken,controlhttp.Command{Session:r.Session,Revision:r.Revision,UUID:fixtureGPU,Enabled:&disable})
  return e==nil&&code==200&&r.GPUs[0].Drained
 })

 t.Log("actual controlled worker service: explicit initialization, disabled startup without probe, API admission, contained simulation, per-GPU disable, verified publication, drain and re-enable verified")
}
