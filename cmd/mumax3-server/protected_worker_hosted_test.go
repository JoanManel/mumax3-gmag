package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mumax/3/cmd/mumax3-server/internal/gpubinding"
	"github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
	"github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
	"github.com/mumax/3/cmd/mumax3-server/internal/protectedworker"
	"github.com/mumax/3/cmd/mumax3-server/internal/simprocess"
)

func hostedWorker(t *testing.T,addr,id,mock,barrier string,exit int)(*gpucontrol.DurableManager,gpubinding.Binding,protectedworker.Config){
	t.Helper()
	m,e:=gpucontrol.Initialize(filepath.Join(t.TempDir(),"worker.sqlite3"),[]gpucontrol.Identity{{UUID:fixtureGPU,Slot:0}})
	if e!=nil{t.Fatal(e)}
	t.Cleanup(func(){_ = m.Close()})
	if e=m.SetEnabled(fixtureGPU,true);e!=nil{t.Fatal(e)}
	cfg:=protectedworker.Config{
		Origin:addr,OriginID:id,Worker:"worker-a",Credential:testWorker,Executable:mock,WorkDir:t.TempDir(),SpoolDir:t.TempDir(),
		ParentEnv:append(hostedEnv(fixtureGPU,barrier),fmt.Sprintf("GMAG_MOCK_EXIT=%d",exit)),
		RequestTimeout:5*time.Second,HeartbeatInterval:25*time.Millisecond,
	}
	return m,gpubinding.Binding{UUID:fixtureGPU,Slot:0},cfg
}

// Exercise one real protected worker execution against the actual origin
// executable. failOrigin is only used in the isolated fault test.
func testHostedWorker(t *testing.T,root,addr,id,mock,job string,exit int,failOrigin func(),contained ...bool)gpucontrol.Token{
	t.Helper()
	writeJob(t,root,job+".mx3")
	barrier:=t.TempDir()
	m,b,cfg:=hostedWorker(t,addr,id,mock,barrier,exit)
	if len(contained)>0&&contained[0]{cfg.Contain=true;cfg.CgroupRoot=os.Getenv("GMAG_CGROUP_TEST_ROOT")}
	type outcome struct{r protectedworker.Result;e error}
	done:=make(chan outcome,1)
	finished:=make(chan struct{})
	go func(){defer close(finished);r,e:=protectedworker.RunOnce(m,b,cfg);done<-outcome{r,e}}()
	defer func(){
		_ = os.WriteFile(filepath.Join(barrier,"release"),nil,0600)
		select{case <-finished:case <-time.After(35*time.Second):t.Error("worker failed to finish")}
	}()
	eventually(t,"protected worker child start",10*time.Second,func()bool{
		_,e:=os.Stat(filepath.Join(barrier,"started"))
		return e==nil
	})
	state:=m.Snapshot()[0]
	token:=state.Token
	if state.Activity!=gpucontrol.Running||token.OperationID==""||state.JobID!="user/nested/"+job+".mx3"{t.Fatal(state)}
	query:=func()(origingrant.Record,error){
		code,reply,e:=protectedRequest(addr,"POST","/gmag/v1/query",testWorker,originRequest{OriginID:id,OperationID:token.OperationID,GPU:fixtureGPU})
		if e!=nil{return origingrant.Record{},e}
		if code!=200||reply.Record==nil{return origingrant.Record{},fmt.Errorf("query status %d",code)}
		return *reply.Record,nil
	}
	initial,e:=query()
	if e!=nil||initial.HeartbeatNS<=0||initial.State!=origingrant.Active{t.Fatal(initial,e)}
	eventually(t,"protected worker periodic heartbeat",5*time.Second,func()bool{
		r,e:=query()
		return e==nil&&r.HeartbeatNS>initial.HeartbeatNS
	})
	if e=m.SetEnabled(fixtureGPU,false);e!=nil{t.Fatal(e)}
	if m.Snapshot()[0].Drained(){t.Fatal("premature drain")}
	if _,e=protectedworker.RunOnce(m,b,cfg);!errors.Is(e,gpucontrol.ErrBlocked){t.Fatal(e)}
	select{case x:=<-done:t.Fatal("premature completion",x);default:}
	if failOrigin!=nil{failOrigin()}
	if e=os.WriteFile(filepath.Join(barrier,"release"),nil,0600);e!=nil{t.Fatal(e)}
	var x outcome
	select{case x=<-done:case <-time.After(15*time.Second):t.Fatal("protected worker did not finish")}
	s:=m.Snapshot()[0]
	if cfg.Contain&&failOrigin==nil{
		if s.Enabled||!s.Drained()||s.Eligible()||s.Token!=(gpucontrol.Token{})||s.Activity!=gpucontrol.Idle||!x.r.Released{t.Fatal(s,x)}
	}else if s.Enabled||s.Drained()||s.Eligible()||s.Token!=token||s.Activity!=gpucontrol.Finishing||x.r.Released{t.Fatal(s,x)}
	if x.r.Child.StartedAt.IsZero()||x.r.Child.Duration<=0||x.r.LogPath==""||x.r.ReportPath==""{t.Fatal(x)}
	log,e:=os.ReadFile(x.r.LogPath)
	if e!=nil||!strings.Contains(string(log),"SYNTHETIC TEST ONLY"){t.Fatal(string(log),e)}
	reportBytes,e:=os.ReadFile(x.r.ReportPath)
	if e!=nil||!json.Valid(reportBytes)||!strings.Contains(string(reportBytes),token.OperationID)||strings.Contains(string(reportBytes),testWorker){t.Fatal(string(reportBytes),e)}
	out:=filepath.Join(root,"user","nested",job+".out")
	if failOrigin!=nil{
		if x.e==nil||x.r.Published||!s.Uncertain||x.r.ReceiptPath!=""{t.Fatal(x,s)}
		if _,e=os.Stat(out);!os.IsNotExist(e){t.Fatal("unexpected publication",e)}
		t.Log("protected worker retained GPU and evidence after actual origin loss")
		return token
	}
	if x.e!=nil||!x.r.Published||s.Uncertain||x.r.Child.ExitCode!=exit||x.r.Receipt.State!=origingrant.Completed{t.Fatal(x,s)}
	rec,e:=query()
	if e!=nil||rec!=x.r.Receipt{t.Fatal(rec,e)}
	receiptBytes,e:=os.ReadFile(x.r.ReceiptPath)
	var receipt origingrant.Record
	if e!=nil||json.Unmarshal(receiptBytes,&receipt)!=nil||receipt!=rec{t.Fatal(string(receiptBytes),e)}
	status:="0"
	if exit!=0{status="1"}
	data,e:=os.ReadFile(filepath.Join(out,"exitstatus"))
	if e!=nil||string(data)!=status{t.Fatal(string(data),e)}
	if rec.Terminal.LogSHA256!=fmt.Sprintf("%x",sha256.Sum256(log))||rec.Terminal.LogBytes!=int64(len(log))||
		rec.Terminal.DurationNS!=int64(x.r.Child.Duration)||rec.Terminal.StartNS!=x.r.Child.StartedAt.UnixNano()||rec.Terminal.ExitCode!=exit{t.Fatal(rec.Terminal,x.r.Child)}
	data,e=os.ReadFile(filepath.Join(out,"stdout.txt"))
	if e!=nil||string(data)!=string(log){t.Fatal(string(data),e)}
	data,e=os.ReadFile(filepath.Join(out,"duration"))
	if e!=nil||string(data)!=strconv.FormatInt(int64(x.r.Child.Duration),10){t.Fatal(string(data),e)}
	if exit==0{
		data,e=os.ReadFile(filepath.Join(out,"mock-result.txt"))
		if e!=nil||!strings.Contains(string(data),"SYNTHETIC TEST ONLY"){t.Fatal(string(data),e)}
	}
	t.Logf("protected worker: exit %d, heartbeat and disable verified, receipt completed, released=%t",exit,x.r.Released)
	return token
}

func TestMain(m *testing.M){
 if len(os.Args)==2&&os.Args[1]==simprocess.LauncherArg{os.Exit(simprocess.LauncherMain())}
 os.Exit(m.Run())
}

func canTestContainment()bool{
 return runtime.GOOS=="windows"||(runtime.GOOS=="linux"&&os.Getenv("GMAG_CGROUP_TEST_ROOT")!="")
}
