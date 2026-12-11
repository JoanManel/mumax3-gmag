package main

// Hosted integration tests run real server and mock executables in disposable
// directories, with explicit loopback listeners and loopback-only peer scans.
// They never use CUDA or laboratory addresses.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mumax/3/cmd/mumax3-server/internal/claimrpc"
	"github.com/mumax/3/cmd/mumax3-server/internal/checkedexec"
	"github.com/mumax/3/cmd/mumax3-server/internal/gpubinding"
	"github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
)

const fixtureGPU = "GPU-11111111-1111-1111-1111-111111111111"

var hostedHTTP = &http.Client{Timeout: 2*time.Second, Transport:&http.Transport{Proxy:nil}}

func hostedBinaries(t *testing.T)(string,string) {
	t.Helper()
	server,mock:=os.Getenv("GMAG_SERVER_BIN"),os.Getenv("GMAG_MOCK_BIN")
	if server==""||mock=="" {t.Skip("requires hosted integration executables")}
	if !filepath.IsAbs(server)||!filepath.IsAbs(mock){t.Fatal("absolute paths required")}
	return server,mock
}

func freePort(t *testing.T) string {
	t.Helper()
	l,err:=net.Listen("tcp4","127.0.0.1:0")
	if err!=nil{t.Fatal(err)}
	_,p,err:=net.SplitHostPort(l.Addr().String())
	if err!=nil{t.Fatal(err)}
	if err=l.Close();err!=nil{t.Fatal(err)}
	return p
}

func hostedEnv(mask,control string) []string {
	env:=[]string{}
	for _,entry:=range os.Environ(){
		k,_,_:=strings.Cut(entry,"=")
		k=strings.ToUpper(k)
		if strings.HasPrefix(k,"GMAG_MOCK_")||k=="CUDA_VISIBLE_DEVICES"||k=="HTTP_PROXY"||k=="HTTPS_PROXY"||k=="ALL_PROXY"||k=="NO_PROXY"{continue}
		env=append(env,entry)
	}
	return append(env,"GMAG_MOCK_UUIDS="+fixtureGPU,"CUDA_VISIBLE_DEVICES="+mask,"GMAG_MOCK_CONTROL_DIR="+control,"NO_PROXY=127.0.0.1")
}

func request(method,addr,route string)(string,error) {
	req,err:=http.NewRequest(method,"http://"+addr+route,nil)
	if err!=nil{return "",err}
	resp,err:=hostedHTTP.Do(req)
	if err!=nil{return "",err}
	defer resp.Body.Close()
	b,err:=io.ReadAll(io.LimitReader(resp.Body,1024*1024))
	if err!=nil{return "",err}
	if resp.StatusCode!=200{return "",fmt.Errorf("HTTP %d: %s",resp.StatusCode,b)}
	return string(b),nil
}

func eventually(t *testing.T,what string, timeout time.Duration, condition func()bool) {
	t.Helper()
	deadline:=time.Now().Add(timeout)
	for {
		if condition(){return}
		if time.Now().After(deadline){t.Fatalf("timeout: %s",what)}
		time.Sleep(50*time.Millisecond)
	}
}

func launchHosted(t *testing.T,server,mock,root,port,scanPort,mask,control string) string {
	t.Helper()
	addr:="127.0.0.1:"+port
	logPath:=filepath.Join(t.TempDir(),"server.log")
	logFile,err:=os.Create(logPath)
	if err!=nil{t.Fatal(err)}
	cmd:=exec.Command(server,"-listen-only","-l",addr,"-scan","127.0.0.1","-ports",scanPort,"-exec",mock)
	cmd.Dir=root
	cmd.Env=hostedEnv(mask,control)
	cmd.Stdout=logFile
	cmd.Stderr=logFile
	if err=cmd.Start();err!=nil{_ = logFile.Close();t.Fatal(err)}
	_ = logFile.Close()
	t.Cleanup(func(){
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if t.Failed(){b,_:=os.ReadFile(logPath);t.Logf("server %s log:\n%s",addr,b)}
	})
	eventually(t,"server HTTP startup",15*time.Second,func()bool{
		s,e:=request("GET",addr,"/do/WhatsTheTime/")
		return e==nil&&strings.TrimSpace(s)!=""
	})
	return addr
}

func writeJob(t *testing.T,root,name string) {
	t.Helper()
	dir:=filepath.Join(root,"user","nested")
	if err:=os.MkdirAll(dir,0700);err!=nil{t.Fatal(err)}
	if err:=os.WriteFile(filepath.Join(dir,name),[]byte("// synthetic fixture, not evaluated\n"),0600);err!=nil{t.Fatal(err)}
}

func TestHostedCanonicalOriginClaim(t *testing.T) {
	server,mock:=hostedBinaries(t)
	root:=t.TempDir()
	writeJob(t,root,"a.mx3")
	writeJob(t,root,"b.mx3")
	port:=freePort(t)
	addr:=launchHosted(t,server,mock,root,port,port,"","")
	body,err:=request("POST",addr,"/do/GiveJob/127.0.0.1:12345")
	if err!=nil{t.Fatal(err)}
	want:=addr+"/user/nested/a.mx3"
	if body!=want{t.Fatalf("canonical origin ID %q, want %q",body,want)}
	t.Logf("observed canonical origin ID: %q",body)
	m,err:=gpucontrol.Initialize(filepath.Join(t.TempDir(),"state.sqlite3"),[]gpucontrol.Identity{{UUID:fixtureGPU,Slot:0}})
	if err!=nil{t.Fatal(err)}
	defer m.Close()
	if err=m.SetEnabled(fixtureGPU,true);err!=nil{t.Fatal(err)}
	c,err:=claimrpc.New(m,2*time.Second)
	if err!=nil{t.Fatal(err)}
	r,err:=c.Claim(context.Background(),fixtureGPU,addr,"127.0.0.1:12345")
	if err!=nil||r.Outcome!=gpucontrol.Granted||r.JobID!=addr+"/user/nested/b.mx3"{t.Fatal(r,err,m.Snapshot())}
	if m.Snapshot()[0].JobID!=r.JobID{t.Fatal("grant not retained")}
	t.Log("guarded POST claim accepted by original queue/RPC handler")
	body,err=request("POST",addr,"/do/GiveJob/127.0.0.1:12345")
	if err!=nil||body!=""{t.Fatal(body,err)}
}

func TestHostedTwoNodeExecution(t *testing.T) {
	server,mock:=hostedBinaries(t)
	origin,compute,barrier:=t.TempDir(),t.TempDir(),t.TempDir()
	writeJob(t,origin,"job.mx3")
	port:=freePort(t)
	addr:=launchHosted(t,server,mock,origin,port,port,"","")
	workerPort:=freePort(t)
	worker:=launchHosted(t,server,mock,compute,workerPort,port,fixtureGPU,barrier)
	eventually(t,"mock subprocess start",15*time.Second,func()bool{
		_,e:=os.Stat(filepath.Join(barrier,"started"))
		return e==nil
	})
	// The original server has created the output directory and launched the
	// real fixture subprocess; it must not report successful completion yet.
	out:=filepath.Join(origin,"user","nested","job.out")
	if _,err:=os.Stat(filepath.Join(out,"exitstatus"));!errors.Is(err,os.ErrNotExist){t.Fatal("premature exitstatus",err)}
	if err:=os.WriteFile(filepath.Join(barrier,"release"),nil,0600);err!=nil{t.Fatal(err)}
	eventually(t,"origin exitstatus and queue completion",15*time.Second,func()bool{
		b,e:=os.ReadFile(filepath.Join(out,"exitstatus"))
		page,h:=request("GET",addr,"/")
		return e==nil&&string(b)=="0"&&h==nil&&strings.Contains(page,"class=FINISHED")&&strings.Contains(page," OK ")
	})
	for _,name:=range []string{"host","start","alive","duration","stdout.txt","mock-result.txt"}{
		b,e:=os.ReadFile(filepath.Join(out,name))
		if e!=nil||len(b)==0{t.Fatal(name,e,string(b))}
		if name=="host"&&string(b)!=worker{t.Fatal("wrong compute node",string(b),worker)}
		if name=="mock-result.txt"&&!strings.Contains(string(b),"SYNTHETIC TEST ONLY\nGPU="+fixtureGPU){t.Fatal(string(b))}
	}
	body,err:=request("POST",addr,"/do/GiveJob/127.0.0.1:12345")
	if err!=nil||body!=""{t.Fatal("completed job offered again",body,err)}
	t.Logf("origin %s, compute %s: synthetic result, exitstatus 0 and FINISHED verified",addr,worker)
}

func TestHostedCheckedExecution(t *testing.T) {
    server,mock:=hostedBinaries(t)
    for _,code:=range []string{"0","7"}{
        t.Run(code,func(t *testing.T){
            root:=t.TempDir()
            writeJob(t,root,"job.mx3")
            port:=freePort(t)
            addr:=launchHosted(t,server,mock,root,port,port,"","")
            m,err:=gpucontrol.Initialize(filepath.Join(t.TempDir(),"state.sqlite3"),[]gpucontrol.Identity{{UUID:fixtureGPU,Slot:0}})
            if err!=nil{t.Fatal(err)}
            defer m.Close()
            if err=m.SetEnabled(fixtureGPU,true);err!=nil{t.Fatal(err)}
            c,err:=claimrpc.New(m,2*time.Second)
            if err!=nil{t.Fatal(err)}
            node:="127.0.0.1:12345"
            grant,err:=c.Claim(context.Background(),fixtureGPU,addr,node)
            if err!=nil||grant.Outcome!=gpucontrol.Granted{t.Fatal(grant,err)}
            cfg:=checkedexec.Config{Executable:mock,WorkDir:t.TempDir(),SpoolDir:t.TempDir(),Node:node,GUI:"127.0.0.1:35367",ParentEnv:append(hostedEnv(fixtureGPU,""),"GMAG_MOCK_EXIT="+code),RequestTimeout:2*time.Second,HeartbeatInterval:100*time.Millisecond}
            result,err:=checkedexec.Execute(m,grant.Token,gpubinding.Binding{UUID:fixtureGPU,Slot:0},cfg)
            if err!=nil||!result.Published{t.Fatal(result,err)}
            out:=filepath.Join(root,"user","nested","job.out")
            status:="0";pageStatus:="class=FINISHED"
            if code!="0"{status="1";pageStatus="class=FAILED"}
            b,err:=os.ReadFile(filepath.Join(out,"exitstatus"))
            if err!=nil||string(b)!=status{t.Fatal(string(b),err)}
            page,err:=request("GET",addr,"/")
            if err!=nil||!strings.Contains(page,pageStatus){t.Fatal(page,err)}
            for _,name:=range []string{"host","start","alive","duration","stdout.txt"}{
                b,err=os.ReadFile(filepath.Join(out,name))
                if err!=nil||len(b)==0{t.Fatal(name,err)}
            }
            if code=="0"{
                b,err=os.ReadFile(filepath.Join(out,"mock-result.txt"))
                if err!=nil||!strings.Contains(string(b),"SYNTHETIC TEST ONLY"){t.Fatal(string(b),err)}
            }
            s:=m.Snapshot()[0]
            if s.Activity!=gpucontrol.Finishing||s.Uncertain||s.Eligible(){t.Fatal(s)}
            t.Logf("checked actual origin: mock exit %s, status %s, queue %s, token retained",code,status,pageStatus)
        })
    }
}
