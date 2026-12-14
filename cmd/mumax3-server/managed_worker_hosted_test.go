package main

// Synthetic, native-process acceptance. No GPUadmin software, physical GPU
// or production origin is contacted by this test.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mumax/3/cmd/mumax3-server/internal/coordwire"
	"github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
	"github.com/mumax/3/cmd/mumax3-server/internal/peertransport"
	"github.com/mumax/3/cmd/mumax3-server/internal/protectedworker"
)

func testManagedWorkerService(t *testing.T, root, origin, id, server, mock, caFile string) {
	t.Helper()
	if !canTestContainment() {
		t.Skip("requires native containment fixture")
	}
	private := t.TempDir()
	barrier := t.TempDir()
	credentials := filepath.Join(private, "coord-credentials")
	witness := filepath.Join(private, "witness")
	db := filepath.Join(private, "db")
	for _, dir := range []string{credentials, witness, db} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	coordToken := strings.Repeat("a3", 32)
	tokenFile := filepath.Join(credentials, "token")
	if err := os.WriteFile(tokenFile, []byte(coordToken+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		// Provision restricted ACLs on these disposable fixture paths only.
		system32 := filepath.Join(os.Getenv("SystemRoot"), "System32")
		out, err := exec.Command(filepath.Join(system32, "whoami.exe"), "/user", "/fo", "csv", "/nh").CombinedOutput()
		if err != nil {
			t.Fatalf("native account SID lookup: %v %s", err, out)
		}
		fields := strings.Split(strings.TrimSpace(string(out)), ",")
		if len(fields) != 2 {
			t.Fatal("cannot resolve synthetic test account SID")
		}
		sid := strings.Trim(fields[1], "\" ")
		if !strings.HasPrefix(sid, "S-1-") {
			t.Fatal("invalid synthetic test account SID")
		}
		for _, name := range []string{credentials, tokenFile} {
			if b, err := exec.Command(filepath.Join(system32, "icacls.exe"), name, "/inheritance:r", "/grant:r", "*"+sid+":(F)").CombinedOutput(); err != nil {
				t.Fatalf("private test ACL: %v %s", err, b)
			}
		}
	}
	admin, coord := "127.0.0.1:"+freePort(t), "127.0.0.1:"+freePort(t)
	for admin == coord {
		coord = "127.0.0.1:"+freePort(t)
	}
	remoteAddr:="127.0.0.1:"+freePort(t)
 for remoteAddr==admin||remoteAddr==coord{remoteAddr="127.0.0.1:"+freePort(t)}
 remoteCA,remoteCert,remoteKey:=testCertificates(t,net.ParseIP("127.0.0.1"))
 trust,e:=peertransport.ReadCA(remoteCA);if e!=nil{t.Fatal(e)}
 _,remoteTransport,e:=peertransport.New(remoteAddr,trust);if e!=nil{t.Fatal(e)}
 defer remoteTransport.CloseIdleConnections()
 remoteClient:=peertransport.Client(remoteTransport,5*time.Second)
	keys := []any{[]any{"ci-host", fixtureGPU}}
	mapping := []any{"gmag-gpu-mapping/1", "ci-recipient", "ci-profile", "1", keys, []any{[]any{"ci-scope", keys}}}
	mp, err := coordwire.NewMapping(mapping)
	if err != nil {
		t.Fatal(err)
	}
	env := []string{"GMAG_MOCK_UUIDS="+fixtureGPU, "CUDA_VISIBLE_DEVICES="+fixtureGPU, "GMAG_MOCK_CONTROL_DIR="+barrier,"GMAG_MOCK_PARTIAL_OUTPUT=1"}
	if runtime.GOOS == "windows" {
		env = append(env, "SystemRoot="+os.Getenv("SystemRoot"))
	}
	settings := workerSettings{
		Mode: "managed", SimulationGUI:true,SimulationKill:true,
  SimulationGUIRemote:&protectedworker.RemoteGUIConfig{Listen:remoteAddr,Clients:"127.0.0.1/32",Certificate:remoteCert,Key:remoteKey},
  Database: filepath.Join(db, "worker.sqlite3"), NvidiaSMI: mock, Executable: mock,
		WorkDir: t.TempDir(), SpoolDir: t.TempDir(), CgroupRoot: os.Getenv("GMAG_CGROUP_TEST_ROOT"),
		Listen: admin, AdminToken: strings.Repeat("e",64), UUIDs: []string{fixtureGPU}, Environment: env,
		Origins: []configuredOrigin{{Address: origin, OriginID: id, Worker: "worker-a", Credential: testWorker, CAFile: caFile}},
		ProbeTimeout:"5s", RequestTimeout:"5s", HeartbeatInterval:"25ms", PollInterval:"1s",
		Coordination: &gpucontrol.CoordinationOptions{
			Marker: filepath.Join(witness,"continuity.json"), Listen:coord, CredentialFile:tokenFile,
			AuthorityID:"ci-authority", AuthorityLineage:"11111111-2222-3333-4444-555555555555", RecipientID:"ci-recipient", HostID:"ci-host",
			Profiles:[][]any{mapping}, Access:[]gpucontrol.CoordinationProfileAccess{{ProfileID:"ci-profile",Grant:true,Deny:true}},
			NativeEnabledUUIDs:[]string{fixtureGPU}, MaxBodyBytes:8192,MaxIdentifierBytes:128,
		},
	}
	cfg := filepath.Join(private,"worker.json")
	raw,err := json.Marshal(settings)
	if err != nil {t.Fatal(err)}
	if err=os.WriteFile(cfg,raw,0600);err!=nil{t.Fatal(err)}
	if out,err:=exec.Command(server,"-worker-config",cfg,"-worker-init").CombinedOutput();err!=nil{t.Fatal(string(out),err)}
	writeJob(t,root,"m.mx3")
	writeJob(t,root,"n.mx3")
	logfile:=filepath.Join(private,"service.log")
	f,err:=os.Create(logfile);if err!=nil{t.Fatal(err)}
	cmd:=exec.Command(server,"-worker-config",cfg)
	cmd.Stdout=f;cmd.Stderr=f
	if err=cmd.Start();err!=nil{_ = f.Close();t.Fatal(err)}
	_ = f.Close()
	t.Cleanup(func(){
		_ = os.WriteFile(filepath.Join(barrier,"release"),nil,0600)
		_ = cmd.Process.Kill();_ = cmd.Wait()
		if t.Failed(){b,_:=os.ReadFile(logfile);t.Log(string(b))}
	})
	call:=func(address,method,path,token string,in any)(int,map[string]any,error){
		var body io.Reader
		if in!=nil{b,e:=json.Marshal(in);if e!=nil{return 0,nil,e};body=bytes.NewReader(b)}
		req,e:=http.NewRequest(method,"http://"+address+path,body);if e!=nil{return 0,nil,e}
		req.Header.Set("Authorization","Bearer "+token)
		req.Header.Set("Content-Type","application/json")
		resp,e:=hostedHTTP.Do(req);if e!=nil{return 0,nil,e}
		defer resp.Body.Close()
		var result map[string]any
		if resp.StatusCode==200{e=json.NewDecoder(resp.Body).Decode(&result)}else{_,e=io.Copy(io.Discard,resp.Body)}
		return resp.StatusCode,result,e
	}
	const prefix="/coordination/v1/"
	var status map[string]any
	eventually(t,"managed worker initial deny",15*time.Second,func()bool{
		code,s,e:=call(coord,"GET",prefix+"status",coordToken,nil)
		status=s;return e==nil&&code==200
	})
	profile:=func(s map[string]any)map[string]any{return s["profiles"].([]any)[0].(map[string]any)}
	if profile(status)["logical_drained"]!=true{t.Fatal(status)}
 checkLocal:=func(allowed,drained bool){
  t.Helper()
  code,v,e:=call(admin,"GET","/control/v1/status",settings.AdminToken,nil)
  if e!=nil||code!=200||v["Mode"]!="managed"||v["ManualReadOnly"]!=true{t.Fatal(code,v,e)}
  g:=v["GPUs"].([]any)[0].(map[string]any)
  if g["ExternalAllowed"]!=allowed||g["LocalDrained"]!=drained||g["Enabled"]!=true{t.Fatal(g)}
 }
 checkLocal(false,true)
	if code,_,e:=call(admin,"POST","/control/v1/permission",settings.AdminToken,map[string]any{});e!=nil||code!=403{t.Fatal(code,e)}
	if code,_,e:=call(admin,"POST","/control/v1/drain-all",settings.AdminToken,map[string]any{});e!=nil||code!=403{t.Fatal(code,e)}
	post:=func(action,op,rev string)map[string]any{
		t.Helper()
		in:=map[string]any{"protocol":"gmag-gpu-control/1","action":action,"operation_id":op,"reservation_id":"22222222-3333-4444-5555-666666666666",
			"authority_id":"ci-authority","authority_lineage":settings.Coordination.AuthorityLineage,"recipient_id":"ci-recipient","recipient_lineage":status["recipient_lineage"],"expected_control_revision":rev,
			"profile_id":"ci-profile","profile_revision":"1","mapping_digest":mp.Digest(),"gpu_keys":keys,"scope":[]any{"ci-scope"}}
		code,r,e:=call(coord,"POST",prefix+"permission",coordToken,in)
		if e!=nil||code!=200||r["result"]!="committed"{t.Fatal(code,r,e)}
		return r
	}
	grantID:="33333333-4444-5555-6666-777777777777"
	grant:=post("grant",grantID,"0")
	if grant["new_control_revision"]!="1"{t.Fatal(grant)}
	if code,r,e:=call(coord,"GET",prefix+"operations/"+grantID,coordToken,nil);e!=nil||code!=200||r["semantic_sha256"]!=grant["semantic_sha256"]{t.Fatal(code,r,e)}
	eventually(t,"managed contained synthetic simulation starts",15*time.Second,func()bool{
		_,e:=os.Stat(filepath.Join(barrier,"started"));return e==nil
	})
	// The new local route must report an accepted token without changing
	// authority. The external coordination endpoint must not expose it.
	code,diag,e:=call(admin,"GET","/control/v1/recovery",settings.AdminToken,nil)
	if e!=nil||code!=200||diag["Mode"]!="managed"||diag["ProcessEvidence"]!="not_checked"{t.Fatal(code,diag,e)}
	devices:=diag["Devices"].([]any)
	d:=devices[0].(map[string]any)
	if d["Activity"]!="running"||d["PeerMatch"]!="configured"||d["OriginID"]!=id||d["OperationID"]==""||d["Log"]!="present_unverified"{t.Fatal(d)}
	checkLocal(true,false)
 firstOp:=d["OperationID"].(string)
 remoteLink:="https://"+remoteAddr+"/gmag-open/"+firstOp
 remoteCheck:=func(address string,want int){
  t.Helper()
  resp,e:=remoteClient.Get(address);if e!=nil{t.Fatal(e)}
  b,e:=io.ReadAll(resp.Body);_ = resp.Body.Close()
  if e!=nil||resp.StatusCode!=want||want==200&&string(b)!="SYNTHETIC TEST GUI GET"{t.Fatal(address,resp.StatusCode,string(b),e)}
 }
 remoteCheck(remoteLink,200)
 remoteCheck("https://"+remoteAddr+"/coordination/v1/status",404)
 remoteCheck("https://"+remoteAddr+"/control/v1/status",404)
 if d["ContainmentStart"]!="present_unverified"||d["ContainmentEmpty"]!="missing"{t.Fatal(d)}
 if code,_,e=call(coord,"GET","/control/v1/recovery",coordToken,nil);e!=nil||code!=404{t.Fatal(code,e)}
	deny:=post("deny","44444444-5555-6666-7777-888888888888","1")
	if deny["new_control_revision"]!="2"{t.Fatal(deny)}
 checkLocal(false,false)
 remoteCheck(remoteLink,200)
	code,s,e:=call(coord,"GET",prefix+"status",coordToken,nil)
	if e!=nil||code!=200||profile(s)["logical_drained"]!=false{t.Fatal(code,s,e)}
	if e=os.WriteFile(filepath.Join(barrier,"release"),nil,0600);e!=nil{t.Fatal(e)}
	eventually(t,"managed publication and logical drain",15*time.Second,func()bool{
		code,s,e:=call(coord,"GET",prefix+"status",coordToken,nil)
		return e==nil&&code==200&&profile(s)["logical_drained"]==true
	})
	checkLocal(false,true)
 verifyHostedContainmentRecords(t,settings.SpoolDir,firstOp,true)
 remoteCheck(remoteLink,404)
 data,e:=os.ReadFile(filepath.Join(root,"user","nested","m.out","mock-result.txt"))
	if e!=nil||!strings.Contains(string(data),"SYNTHETIC TEST ONLY"){t.Fatal(string(data),e)}
	time.Sleep(1200*time.Millisecond)
	if _,e=os.Stat(filepath.Join(root,"user","nested","n.out"));!os.IsNotExist(e){t.Fatal("managed deny admitted second job",e)}
	// The single-job mock barrier is reset only after verified drain.
	if e=os.Remove(filepath.Join(barrier,"started"));e!=nil{t.Fatal(e)}
	if e=os.Remove(filepath.Join(barrier,"release"));e!=nil{t.Fatal(e)}
	post("grant","55555555-6666-7777-8888-999999999999","2")
	eventually(t,"managed second mock starts",10*time.Second,func()bool{_,e:=os.Stat(filepath.Join(barrier,"started"));return e==nil})
	if e=os.WriteFile(filepath.Join(barrier,"release"),nil,0600);e!=nil{t.Fatal(e)}
	eventually(t,"managed regrant publishes second job",15*time.Second,func()bool{
		b,e:=os.ReadFile(filepath.Join(root,"user","nested","n.out","mock-result.txt"))
		if e!=nil||!strings.Contains(string(b),"SYNTHETIC TEST ONLY"){return false}
		code,s,e:=call(coord,"GET",prefix+"status",coordToken,nil)
		if e!=nil||code!=200{return false}
		q:=profile(s)["permissions"].([]any)[0].(map[string]any)
		return q["effective_allowed"]==true
	})
	post("deny","66666666-7777-8888-9999-aaaaaaaaaaaa","3")
	eventually(t,"managed final drain",5*time.Second,func()bool{
		code,s,e:=call(coord,"GET",prefix+"status",coordToken,nil)
		return e==nil&&code==200&&profile(s)["logical_drained"]==true
	})
 // A third job is interrupted explicitly while the GPU has an external
 // deny. The abort publication may discharge only the accepted token.
 for _,name:=range []string{"started","release"}{
  if e=os.Remove(filepath.Join(barrier,name));e!=nil{t.Fatal(e)}
 }
 writeJob(t,root,"o.mx3")
 writeJob(t,root,"p.mx3")
 post("grant","77777777-8888-9999-aaaa-bbbbbbbbbbbb","4")
 var abortOp string
 eventually(t,"managed third abort ready",10*time.Second,func()bool{
  code,v,e:=call(admin,"GET","/control/v1/status",settings.AdminToken,nil)
  if e!=nil||code!=200{return false}
  g:=v["GPUs"].([]any)[0].(map[string]any)
  if g["SimulationKill"]==nil{return false}
  abortOp,_=g["Token"].(map[string]any)["OperationID"].(string)
  _,e=os.Stat(filepath.Join(barrier,"started"))
  return e==nil&&abortOp!=""
 })
 post("deny","88888888-9999-aaaa-bbbb-cccccccccccc","5")
 checkLocal(false,false)
 killOrigin:="https://"+remoteAddr
 killLink:=killOrigin+"/gmag-kill/"+abortOp
 req,e:=http.NewRequest("POST",killLink,strings.NewReader("confirm=kill"));if e!=nil{t.Fatal(e)}
 req.Header.Set("Content-Type","application/x-www-form-urlencoded");req.Header.Set("Origin",killOrigin)
 response,e:=remoteClient.Do(req);if e!=nil{t.Fatal(e)}
 response.Body.Close()
 if response.StatusCode!=202{t.Fatal(response.StatusCode)}
 eventually(t,"managed abort partial publication and denied drain",15*time.Second,func()bool{
  code,s,e:=call(coord,"GET",prefix+"status",coordToken,nil)
  return e==nil&&code==200&&profile(s)["logical_drained"]==true
 })
 checkLocal(false,true)
 verifyHostedAbortPublication(t,settings.SpoolDir,abortOp,filepath.Join(root,"user","nested","o.out"))
 time.Sleep(1200*time.Millisecond)
 if _,e=os.Stat(filepath.Join(root,"user","nested","p.out"));!os.IsNotExist(e){t.Fatal("abort bypassed deny",e)}
 if e=os.Remove(filepath.Join(barrier,"started"));e!=nil{t.Fatal(e)}
 post("grant","99999999-aaaa-bbbb-cccc-dddddddddddd","6")
 eventually(t,"managed next job after abort and grant",10*time.Second,func()bool{_,e:=os.Stat(filepath.Join(barrier,"started"));return e==nil})
 if e=os.WriteFile(filepath.Join(barrier,"release"),nil,0600);e!=nil{t.Fatal(e)}
 eventually(t,"managed post-abort next publication",15*time.Second,func()bool{
  _,e:=os.Stat(filepath.Join(root,"user","nested","p.out","mock-result.txt"));return e==nil
 })
 post("deny","aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee","7")
 eventually(t,"managed final post-abort drain",10*time.Second,func()bool{
  code,s,e:=call(coord,"GET",prefix+"status",coordToken,nil)
  return e==nil&&code==200&&profile(s)["logical_drained"]==true
 })
	t.Log("actual managed worker: grant, running deny, protected publication, drain, regrant and second publication; manual routes rejected")
}
