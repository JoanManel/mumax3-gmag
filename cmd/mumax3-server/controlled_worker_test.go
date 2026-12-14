package main

import (
 "bytes"
 "encoding/json"
 "io"
 "net"
 "github.com/mumax/3/cmd/mumax3-server/internal/peertransport"
 "github.com/mumax/3/cmd/mumax3-server/internal/protectedworker"
 "net/http"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "testing"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/controlhttp"
 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

func testControlledWorkerService(t *testing.T,root,origin,id,server,mock string,caFiles ...string){
 t.Helper()
 if !canTestContainment(){t.Skip("requires native containment fixture")}
 private:=t.TempDir()
 barrier:=t.TempDir()
 addr:="127.0.0.1:"+freePort(t)
 remoteAddr:="127.0.0.1:"+freePort(t)
 for remoteAddr==addr{remoteAddr="127.0.0.1:"+freePort(t)}
 remoteCA,remoteCert,remoteKey:=testCertificates(t,net.ParseIP("127.0.0.1"))
 trust,e:=peertransport.ReadCA(remoteCA);if e!=nil{t.Fatal(e)}
 _,remoteTransport,e:=peertransport.New(remoteAddr,trust);if e!=nil{t.Fatal(e)}
 defer remoteTransport.CloseIdleConnections()
 remoteClient:=peertransport.Client(remoteTransport,5*time.Second)
 settings:=workerSettings{
  Mode:"standalone",SimulationGUI:true,SimulationKill:true,
  SimulationGUIRemote:&protectedworker.RemoteGUIConfig{Listen:remoteAddr,Clients:"127.0.0.1/32",Certificate:remoteCert,Key:remoteKey},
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
 cmd.Env=append(hostedEnv(fixtureGPU,barrier),"GMAG_MOCK_FORBID_PROBE=1","GMAG_MOCK_PARTIAL_OUTPUT=1")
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
 firstGUI:=v.GPUs[0].SimulationGUI
 if firstGUI==""{t.Fatal("missing live simulation GUI")}
 response,e:=hostedHTTP.Get(firstGUI);if e!=nil{t.Fatal(e)}
 guiBody,e:=io.ReadAll(response.Body);_ = response.Body.Close()
 if e!=nil||response.StatusCode!=200||string(guiBody)!="SYNTHETIC TEST GUI GET"{t.Fatal(response.StatusCode,string(guiBody),e)}
 firstOp:=v.GPUs[0].Token.OperationID
 remoteLink:="https://"+remoteAddr+"/gmag-open/"+firstOp
 remoteCheck:=func(address string,want int){
  t.Helper()
  resp,e:=remoteClient.Get(address);if e!=nil{t.Fatal(e)}
  b,e:=io.ReadAll(resp.Body);_ = resp.Body.Close()
  if e!=nil||resp.StatusCode!=want||want==200&&string(b)!="SYNTHETIC TEST GUI GET"{t.Fatal(address,resp.StatusCode,string(b),e)}
 }
 remoteCheck(remoteLink,200)
 remoteCheck("https://"+remoteAddr+"/control/v1/status",404)
 remoteCheck("https://"+remoteAddr+"/coordination/v1/status",404)
 if firstOp==""{t.Fatal("missing operation")}
 if _,e=os.Stat(filepath.Join(settings.SpoolDir,firstOp+".containment-start.json"));e!=nil{t.Fatal(e)}
 if _,e=os.Stat(filepath.Join(settings.SpoolDir,firstOp+".containment-empty.json"));!os.IsNotExist(e){t.Fatal("premature empty record",e)}
 disable:=false
 code,v,e=call("POST","/control/v1/permission",settings.AdminToken,controlhttp.Command{Session:v.Session,Revision:v.Revision,UUID:fixtureGPU,Enabled:&disable})
 if e!=nil||code!=200||v.GPUs[0].Drained||v.GPUs[0].Enabled||v.GPUs[0].SimulationGUI!=firstGUI{t.Fatal(code,v,e)}
 remoteCheck(remoteLink,200)
 if e=os.WriteFile(filepath.Join(barrier,"release"),nil,0600);e!=nil{t.Fatal(e)}
 eventually(t,"automatic worker publication and drain",15*time.Second,func()bool{
  code,r,e:=call("GET","/control/v1/status",settings.AdminToken,nil)
  return e==nil&&code==200&&r.GPUs[0].Drained
 })
 verifyHostedContainmentRecords(t,settings.SpoolDir,firstOp,false)
 remoteCheck(remoteLink,404)
 if _,e=os.Stat(filepath.Join(root,"user","nested","j.out","gui"));!os.IsNotExist(e){t.Fatal("ephemeral GUI metadata published",e)}
 if response,e=hostedHTTP.Get(firstGUI);e==nil{response.Body.Close();t.Fatal("finished GUI still listening")}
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

 // A separate third job is explicitly interrupted. Ordinary deny above
 // never writes abort evidence or stops the child.
 for _,name:=range []string{"started","release"}{
  if e=os.Remove(filepath.Join(barrier,name));e!=nil{t.Fatal(e)}
 }
 writeJob(t,root,"z.mx3")
 code,v,e=call("GET","/control/v1/status",settings.AdminToken,nil)
 if e!=nil||code!=200{t.Fatal(code,e)}
 code,v,e=call("POST","/control/v1/permission",settings.AdminToken,controlhttp.Command{Session:v.Session,Revision:v.Revision,UUID:fixtureGPU,Enabled:&enable})
 if e!=nil||code!=200{t.Fatal(code,e)}
 eventually(t,"explicit abort job ready",10*time.Second,func()bool{
  code,r,e:=call("GET","/control/v1/status",settings.AdminToken,nil)
  v=r
  if e!=nil||code!=200||len(v.GPUs)!=1||v.GPUs[0].SimulationKill==""{return false}
  _,e=os.Stat(filepath.Join(barrier,"started"));return e==nil
 })
 killedOp:=v.GPUs[0].Token.OperationID
 if killedOp==firstOp||killedOp==""{t.Fatal("wrong abort token")}
 killOrigin:="https://"+remoteAddr
 killLink:=killOrigin+"/gmag-kill/"+killedOp
 remoteCheck(killOrigin+"/gmag-kill/"+firstOp,404)
 response,e=remoteClient.Get(killLink);if e!=nil{t.Fatal(e)}
 confirmBody,e:=io.ReadAll(response.Body);response.Body.Close()
 if e!=nil||response.StatusCode!=200||!strings.Contains(string(confirmBody),"Confirm Kill")||!strings.Contains(string(confirmBody),killedOp){t.Fatal(response.StatusCode,string(confirmBody),e)}
 postKill:=func(origin,value string,want int){
  t.Helper()
  req,e:=http.NewRequest("POST",killLink,strings.NewReader(value));if e!=nil{t.Fatal(e)}
  req.Header.Set("Content-Type","application/x-www-form-urlencoded")
  if origin!=""{req.Header.Set("Origin",origin)}
  response,e:=remoteClient.Do(req);if e!=nil{t.Fatal(e)}
  defer response.Body.Close()
  if response.StatusCode!=want{t.Fatal(response.StatusCode,want)}
 }
 postKill("https://evil.example","confirm=kill",403)
 postKill("","confirm=kill",403)
 postKill(killOrigin,"confirm=no",400)
 if _,e=os.Stat(filepath.Join(settings.SpoolDir,killedOp+".abort-intent.json"));!os.IsNotExist(e){t.Fatal("rejected action persisted",e)}
 postKill(killOrigin,"confirm=kill",202)
 eventually(t,"explicit termination publishes partial results and releases token",15*time.Second,func()bool{
  code,r,e:=call("GET","/control/v1/status",settings.AdminToken,nil)
  v=r
  return e==nil&&code==200&&len(r.GPUs)==1&&r.GPUs[0].Eligible&&r.GPUs[0].Token==(gpucontrol.Token{})
 })
 g:=v.GPUs[0]
 if g.Uncertain||!g.Enabled||g.SimulationKill!=""{t.Fatal(g)}
 remoteCheck(killLink,404)
 for _,suffix:=range []string{".report.json",".containment-empty.json"}{
  if _,e=os.Stat(filepath.Join(settings.SpoolDir,killedOp+suffix));!os.IsNotExist(e){t.Fatal("abort fabricated normal evidence",suffix,e)}
 }
 var observation struct{Observation struct{Requested,Issued,TreeEmpty bool}}
 b,e:=os.ReadFile(filepath.Join(settings.SpoolDir,killedOp+".abort-observation.json"));if e!=nil{t.Fatal(e)}
 if e=json.Unmarshal(b,&observation);e!=nil||!observation.Observation.Requested||!observation.Observation.Issued||!observation.Observation.TreeEmpty{t.Fatal(string(b),e)}
 verifyHostedAbortPublication(t,settings.SpoolDir,killedOp,filepath.Join(root,"user","nested","z.out"))
 // Reuse the still-enabled GPU for a new job, without granting again.
 if e=os.Remove(filepath.Join(barrier,"started"));e!=nil{t.Fatal(e)}
 writeJob(t,root,"zz.mx3")
 eventually(t,"standalone next job after explicit interruption",10*time.Second,func()bool{
  code,r,e:=call("GET","/control/v1/status",settings.AdminToken,nil)
  v=r
  if e!=nil||code!=200||r.GPUs[0].Activity!=gpucontrol.Running||r.GPUs[0].Token.OperationID==killedOp{return false}
  _,e=os.Stat(filepath.Join(barrier,"started"));return e==nil
 })
 if e=os.WriteFile(filepath.Join(barrier,"release"),nil,0600);e!=nil{t.Fatal(e)}
 eventually(t,"standalone post-abort job published",15*time.Second,func()bool{
  code,r,e:=call("GET","/control/v1/status",settings.AdminToken,nil)
  if e!=nil||code!=200||!r.GPUs[0].Eligible{return false}
  _,e=os.Stat(filepath.Join(root,"user","nested","zz.out","mock-result.txt"));return e==nil
 })
 t.Log("actual controlled worker service: explicit initialization, disabled startup without probe, API admission, contained simulation, per-GPU disable, verified publication, drain and re-enable verified")
}

func verifyHostedContainmentRecords(t *testing.T,spool,op string,managed bool){
 t.Helper()
 var start map[string]any
 var end struct{Version int;Intent map[string]any;Terminal map[string]any}
 b,e:=os.ReadFile(filepath.Join(spool,op+".containment-start.json"));if e!=nil{t.Fatal(e)}
 if e=json.Unmarshal(b,&start);e!=nil{t.Fatal(e)}
 b,e=os.ReadFile(filepath.Join(spool,op+".containment-empty.json"));if e!=nil{t.Fatal(e)}
 if e=json.Unmarshal(b,&end);e!=nil{t.Fatal(e)}
 a,_:=json.Marshal(start);z,_:=json.Marshal(end.Intent)
 if string(a)!=string(z)||end.Version!=1||start["StoreID"]==""||start["Token"].(map[string]any)["OperationID"]!=op||
  (start["CheckpointID"]!="")!=managed||end.Terminal["LogSHA256"]==""{t.Fatal("invalid containment evidence")}
 t.Log("actual contained worker persisted matching pre-gate and terminal evidence")
}

func verifyHostedAbortPublication(t *testing.T,spool,op,out string){
 t.Helper()
 var rec origingrant.Record
 raw,e:=os.ReadFile(filepath.Join(spool,op+".receipt.json"));if e!=nil{t.Fatal(e)}
 if e=json.Unmarshal(raw,&rec);e!=nil||rec.Request.OperationID!=op||rec.State!=origingrant.Completed||rec.ExitStatus!=1||rec.Terminal.Disposition!=origingrant.OperatorAbort||rec.Terminal.ExitCode!=-1||!rec.Terminal.Valid(1){t.Fatal(rec,e)}
 var terminal struct{Terminal origingrant.TerminalEvidence}
 b,e:=os.ReadFile(filepath.Join(spool,op+".abort-terminal.json"));if e!=nil{t.Fatal(e)}
 if e=json.Unmarshal(b,&terminal);e!=nil||terminal.Terminal!=rec.Terminal{t.Fatal(terminal,e)}
 b,e=os.ReadFile(filepath.Join(out,"mock-partial.txt"));if e!=nil||string(b)!="SYNTHETIC PARTIAL OUTPUT\n"{t.Fatal(string(b),e)}
 if _,e=os.Stat(filepath.Join(out,"mock-result.txt"));!os.IsNotExist(e){t.Fatal("fabricated successful result",e)}
 b,e=os.ReadFile(filepath.Join(out,".gmag-publication.json"));if e!=nil||!strings.Contains(string(b),`"Disposition":"operator_abort"`){t.Fatal(string(b),e)}
}
