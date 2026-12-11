package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

// All credentials below are public synthetic test fixtures, never deployed.
var testAdmin=strings.Repeat("a",64)
var testWorker=strings.Repeat("b",64)
var testOther=strings.Repeat("c",64)

func protectedRequest(addr,method,route,token string,in any)(int,originReply,error){
	var out originReply
	b,e:=json.Marshal(in);if e!=nil{return 0,out,e}
	req,e:=http.NewRequest(method,"http://"+addr+route,bytes.NewReader(b));if e!=nil{return 0,out,e}
	if token!=""{req.Header.Set("Authorization","Bearer "+token)}
	resp,e:=hostedHTTP.Do(req);if e!=nil{return 0,out,e}
	defer resp.Body.Close()
	if resp.StatusCode==200{e=json.NewDecoder(resp.Body).Decode(&out)}else{_,e=io.Copy(io.Discard,resp.Body)}
	return resp.StatusCode,out,e
}

func TestHostedProtectedOrigin(t *testing.T){
	server,mock:=hostedBinaries(t)
	root,private:=t.TempDir(),t.TempDir()
	writeJob(t,root,"a.mx3")
	writeJob(t,root,"b.mx3")
	writeJob(t,root,"existing.mx3")
	if e:=os.MkdirAll(filepath.Join(root,"user","nested","existing.out"),0700);e!=nil{t.Fatal(e)}
	sentinel:=filepath.Join(root,"user","nested","existing.out","sentinel.txt")
	if e:=os.WriteFile(sentinel,[]byte("preserve"),0600);e!=nil{t.Fatal(e)}
	db,credentials:=filepath.Join(private,"origin.sqlite3"),filepath.Join(private,"credentials.json")
	raw,e:=json.Marshal(originCredentials{Admin:testAdmin,Workers:map[string]string{"worker-a":testWorker,"worker-b":testOther}})
	if e!=nil{t.Fatal(e)}
	if e=os.WriteFile(credentials,raw,0600);e!=nil{t.Fatal(e)}
	args:=func(port,dbPath string,init bool)[]string{
		a:=[]string{"-listen-only","-l","127.0.0.1:"+port,"-scan","127.0.0.1","-ports",port,"-protected-origin",dbPath,"-protected-origin-credentials",credentials,"-exec",mock}
		if init{a=append(a,"-protected-origin-init")}
		return a
	}
	launch:=func(init bool)(string,func()){
		port:=freePort(t)
		addr:="127.0.0.1:"+port
		logPath:=filepath.Join(t.TempDir(),"origin.log")
		logFile,e:=os.Create(logPath);if e!=nil{t.Fatal(e)}
		cmd:=exec.Command(server,args(port,db,init)...)
		cmd.Dir=root;cmd.Stdout=logFile;cmd.Stderr=logFile
		if e=cmd.Start();e!=nil{_ = logFile.Close();t.Fatal(e)}
		_ = logFile.Close()
		stopped:=false
		stop:=func(){if !stopped{stopped=true;_ = cmd.Process.Kill();_ = cmd.Wait()}}
		t.Cleanup(func(){stop();if t.Failed(){b,_:=os.ReadFile(logPath);t.Logf("%s",b)}})
		eventually(t,"protected startup",15*time.Second,func()bool{
			code,reply,e:=protectedRequest(addr,"POST","/gmag/v1/status",testWorker,nil)
			return e==nil&&code==200&&reply.OriginID!=""
		})
		return addr,stop
	}
	rejectStartup:=func(a []string){
		cmd:=exec.Command(server,a...)
		cmd.Dir=root
		done:=make(chan error,1)
		if e:=cmd.Start();e!=nil{t.Fatal(e)}
		go func(){done<-cmd.Wait()}()
		select{
		case e:=<-done:if e==nil{t.Fatal("unexpected clean startup exit")}
		case <-time.After(5*time.Second):_ = cmd.Process.Kill();<-done;t.Fatal("unsafe startup succeeded")
		}
	}
	addr,stop:=launch(true)
	call:=func(method,route,token string,in any,want int)originReply{
		t.Helper()
		code,r,e:=protectedRequest(addr,method,route,token,in)
		if e!=nil||code!=want{t.Fatalf("%s %s got %d %v want %d",method,route,code,e,want)}
		return r
	}
	id:=call("POST","/gmag/v1/status",testWorker,nil,200).OriginID
	req:=func(n int)originRequest{return originRequest{OriginID:id,OperationID:fmt.Sprintf("%032x",n),GPU:fixtureGPU}}
	call("POST","/gmag/v1/grant","",req(1),401)
	call("POST","/gmag/v1/grant",strings.Repeat("d",64),req(1),401)
	call("GET","/gmag/v1/grant",testWorker,req(1),405)
	call("POST","/gmag/v1/reload",testWorker,nil,403)
	call("POST","/gmag/v1/grant",testAdmin,req(1),403)
	for _,route:=range []string{"/do/GiveJob/127.0.0.1:99","/do/LoadJobs/","/do/WakeupWatchdog/","/do/rm/x","/rm/user/nested/existing.out","/put/user/nested/a.mx3","/mkdir/user/nested/a.out","/append/user/nested/a.mx3","/touch/user/nested/a.mx3","/read/user/nested/a.mx3","/fs/user/nested/a.mx3"}{
		call("POST",route,testAdmin,nil,404)
	}
	first:=call("POST","/gmag/v1/grant",testWorker,req(1),200)
	if first.Record==nil||first.Record.Job!="user/nested/a.mx3"||first.Record.State!=origingrant.Active{t.Fatal(first)}
	replay:=call("POST","/gmag/v1/grant",testWorker,req(1),200)
	if replay.Record==nil||*replay.Record!=*first.Record{t.Fatal(replay)}
	call("POST","/gmag/v1/query",testOther,req(1),409)
	if r:=call("POST","/gmag/v1/query",testWorker,req(2),200);r.Found||r.Record!=nil{t.Fatal(r)}
	call("POST","/gmag/v1/reload",testAdmin,nil,200)
	second:=call("POST","/gmag/v1/grant",testWorker,req(2),200)
	if second.Record==nil||second.Record.Job!="user/nested/b.mx3"{t.Fatal(second)}
	empty:=call("POST","/gmag/v1/grant",testWorker,req(3),200)
	if empty.Record==nil||empty.Record.State!=origingrant.NoGrant{t.Fatal(empty)}
	rejectStartup(args(freePort(t),filepath.Join(private,"other.sqlite3"),true))
	stop()
	rejectStartup([]string{"-listen-only","-l","127.0.0.1:"+freePort(t),"-exec",mock})
	rejectStartup(args(freePort(t),filepath.Join(private,"other.sqlite3"),false))
	addr,stop=launch(false)
	defer stop()
	if r:=call("POST","/gmag/v1/status",testWorker,nil,200);r.OriginID!=id{t.Fatal(r)}
	for _,n:=range []int{1,2}{
		r:=call("POST","/gmag/v1/query",testWorker,req(n),200)
		if r.Record==nil||r.Record.State!=origingrant.Uncertain{t.Fatal(r)}
	}
	writeJob(t,root,"c.mx3")
	call("POST","/gmag/v1/reload",testAdmin,nil,200)
	r:=call("POST","/gmag/v1/grant",testWorker,req(3),200)
	if r.Record==nil||r.Record.State!=origingrant.NoGrant{t.Fatal(r)}
	r=call("POST","/gmag/v1/grant",testWorker,req(4),200)
	if r.Record==nil||r.Record.Job!="user/nested/c.mx3"{t.Fatal(r)}
	b,e:=os.ReadFile(sentinel)
	if e!=nil||string(b)!="preserve"{t.Fatal(string(b),e)}
	for _,name:=range []string{"a.out","b.out","c.out"}{
		if _,e:=os.Stat(filepath.Join(root,"user","nested",name));!os.IsNotExist(e){t.Fatal("unexpected output",name,e)}
	}
	t.Log("protected origin: authenticated durable claims, reload/restart exclusion, legacy route rejection, root lock and marker verified")
}
