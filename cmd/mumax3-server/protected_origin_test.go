package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mumax/3/cmd/mumax3-server/internal/attemptfs"
	"github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
	"github.com/mumax/3/cmd/mumax3-server/internal/protectedworker"
	"github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
	"github.com/mumax/3/httpfs"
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
		a:=[]string{"-listen-only","-l","127.0.0.1:"+port,"-scan","127.0.0.1","-ports",port,"-protected-origin",dbPath,"-protected-origin-credentials",credentials,"-exec",mock,"-protected-origin-io-timeout","5s","-protected-origin-bulk-timeout","30s"}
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
 history:=func(token string,in historyRequest,want int)historyPage{
  t.Helper()
  raw,_:=json.Marshal(in)
  q,e:=http.NewRequest("POST","http://"+addr+"/gmag/v1/dashboard-history",bytes.NewReader(raw));if e!=nil{t.Fatal(e)}
  if token!=""{q.Header.Set("Authorization","Bearer "+token)}
  resp,e:=hostedHTTP.Do(q);if e!=nil{t.Fatal(e)};defer resp.Body.Close()
  if resp.StatusCode!=want{t.Fatal(resp.StatusCode,want)}
  var page historyPage
  if want==200{if e=json.NewDecoder(resp.Body).Decode(&page);e!=nil{t.Fatal(e)}}
  return page
 }
 history("",historyRequest{Limit:2},401)
 history(testWorker,historyRequest{Limit:2},403)
 history(testAdmin,historyRequest{Limit:201},400)
 history(testAdmin,historyRequest{After:"../invalid.mx3",Limit:2},400)
 hp:=history(testAdmin,historyRequest{Limit:2},200)
 if hp.Total!=3||len(hp.Jobs)!=2||hp.Next==""||hp.Counts["queued_candidate"]!=2||hp.Counts["output_unverified"]!=1{t.Fatal(hp)}
 nextPage:=history(testAdmin,historyRequest{After:hp.Next,Limit:2},200)
 if len(nextPage.Jobs)!=1||nextPage.Next!=""{t.Fatal(nextPage)}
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
 if hp=history(testAdmin,historyRequest{Limit:20},200);hp.Counts["active"]!=1{t.Fatal(hp)}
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
	// Exercise the real mock executable through the unchanged httpfs client
	// and authenticated protected origin, not through the legacy file routes.
	cfg:=attemptfs.Config{Origin:addr,OriginID:id,OperationID:req(4).OperationID,GPU:fixtureGPU,Credential:testWorker,Job:r.Record.Job,Timeout:5*time.Second}
	ctx,cancel:=context.WithTimeout(context.Background(),15*time.Second)
	defer cancel()
	aux:=filepath.Join(root,"user","nested","initial.ovf")
 if e=os.WriteFile(aux,[]byte("synthetic auxiliary"),0600);e!=nil{t.Fatal(e)}
 copyScientificFixtures(t,filepath.Join(root,"user","nested"))
 if e=os.WriteFile(filepath.Join(root,"user","nested","c.mx3.inputs.json"),[]byte(`{"Files":["initial.ovf","fixture.ovf","fixture.png"]}`),0600);e!=nil{t.Fatal(e)}
 proxy,e:=attemptfs.Start(ctx,cfg)
	if e!=nil{t.Fatal(e)}
	defer proxy.Shutdown(context.Background())
	if duplicate,e:=attemptfs.Start(ctx,cfg);e==nil{_ = duplicate.Shutdown(ctx);t.Fatal("duplicate prepare accepted")}
	input:=proxy.InputURL()
	data,e:=httpfs.Read(input)
	if e!=nil||!strings.Contains(string(data),"synthetic fixture"){t.Fatal(string(data),e)}
	if e=os.WriteFile(aux,[]byte("edited after preparation"),0600);e!=nil{t.Fatal(e)}
 httpfs.SetWD(strings.TrimSuffix(input,"c.mx3"))
 data,e=httpfs.Read("initial.ovf")
 checkScientificFormats(t,filepath.Join(root,"user","nested"))
 httpfs.SetWD("")
 if e!=nil||string(data)!="synthetic auxiliary"{t.Fatal("relative frozen input",string(data),e)}
 output:=strings.TrimSuffix(input,".mx3")+".out"
	if e=httpfs.Mkdir(output);e!=nil{t.Fatal(e)}
	cmd:=exec.Command(mock,"-gpu=0","-http=","-cache=","-f=0",input)
	cmd.Dir=t.TempDir()
	cmd.Env=hostedEnv(fixtureGPU,"")
	if b,e:=cmd.CombinedOutput();e!=nil{t.Fatal(string(b),e)}
	w,e:=httpfs.Create(output+"/table.txt")
	if e!=nil{t.Fatal(e)}
	if _,e=w.Write([]byte("row1\n"));e!=nil{t.Fatal(e)}
	if e=w.Close();e!=nil{t.Fatal(e)}
	if e=httpfs.AppendSize(output+"/table.txt",[]byte("row2\n"),5);e!=nil{t.Fatal(e)}
	if e=httpfs.AppendSize(output+"/table.txt",[]byte("bad"),0);e==nil{t.Fatal("wrong offset accepted")}
	if data,e=httpfs.Read(output+"/table.txt");e!=nil||string(data)!="row1\nrow2\n"{t.Fatal(string(data),e)}
	for _,target:=range []string{input,output+"/exitstatus",output+"/STDOUT.TXT",output+"/NUL.txt",strings.Replace(input,"c.mx3","a.mx3",1),output+"/../other.txt"}{
		if e=httpfs.Put(target,[]byte("must not write"));e==nil{t.Fatal("scope violation",target)}
	}
	if e=httpfs.Remove(output);e==nil{t.Fatal("attempt directory removal accepted")}
	stage:=filepath.Join(db+".attempts",req(4).OperationID)
	data,e=os.ReadFile(filepath.Join(stage,"mock-result.txt"))
	if e!=nil||!strings.Contains(string(data),"SYNTHETIC TEST ONLY"){t.Fatal(string(data),e)}
	fileCall:=func(token string,identity originRequest,action,name string,want int){
		t.Helper()
		u:=url.URL{Scheme:"http",Host:addr,Path:attemptfs.Route,RawQuery:url.Values{"action":{action},"path":{name}}.Encode()}
		q,e:=http.NewRequest("POST",u.String(),nil);if e!=nil{t.Fatal(e)}
		q.Header.Set("Authorization","Bearer "+token)
		q.Header.Set(attemptfs.OriginHeader,identity.OriginID)
		q.Header.Set(attemptfs.OperationHeader,identity.OperationID)
		q.Header.Set(attemptfs.GPUHeader,identity.GPU)
		resp,e:=hostedHTTP.Do(q);if e!=nil{t.Fatal(e)}
		defer resp.Body.Close();_,_=io.Copy(io.Discard,resp.Body)
		if resp.StatusCode!=want{t.Fatal(action,name,resp.StatusCode,want)}
	}
	fileCall("",req(4),"read",r.Record.Job,401)
	fileCall(testOther,req(4),"read",r.Record.Job,409)
	fileCall(testAdmin,req(4),"read",r.Record.Job,403)
	fileCall(testWorker,req(4),"read","user/nested/a.mx3",403)
	fileCall(testWorker,req(4),"read","user/nested/c.out/../../a.mx3",403)
	fileCall(testWorker,req(4),"read","user/nested/c.out/../c.mx3",403)
	fileCall(testWorker,req(1),"read","user/nested/a.mx3",409)
 // Hold a real origin write open after it has acquired the attempt lock.
 // A heartbeat must complete before we send the remainder of the body.
 const bulkBytes=20*1024*1024
 bulkPath:=filepath.Join(stage,"large.ovf")
 conn,e:=net.DialTimeout("tcp",addr,5*time.Second);if e!=nil{t.Fatal(e)}
 defer conn.Close()
 if e=conn.SetDeadline(time.Now().Add(20*time.Second));e!=nil{t.Fatal(e)}
 bulkQuery:=url.Values{"action":{"put"},"path":{"user/nested/c.out/large.ovf"}}.Encode()
 if _,e=fmt.Fprintf(conn,"POST %s?%s HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer %s\r\n%s: %s\r\n%s: %s\r\n%s: %s\r\nContent-Length: %d\r\nConnection: close\r\n\r\n",attemptfs.Route,bulkQuery,addr,testWorker,attemptfs.OriginHeader,id,attemptfs.OperationHeader,req(4).OperationID,attemptfs.GPUHeader,fixtureGPU,bulkBytes);e!=nil{t.Fatal(e)}
 chunk:=bytes.Repeat([]byte{0x5a},64*1024)
 if _,e=conn.Write(chunk);e!=nil{t.Fatal(e)}
 eventually(t,"bulk file opened",5*time.Second,func()bool{fi,e:=os.Stat(bulkPath);return e==nil&&fi.Size()>0})
 pulse:=call("POST","/gmag/v1/heartbeat",testWorker,req(4),200)
 if pulse.Record==nil||pulse.Record.State!=origingrant.Active{t.Fatal(pulse)}
 for sent:=len(chunk);sent<bulkBytes;sent+=len(chunk){
  if n,e:=conn.Write(chunk);e!=nil||n!=len(chunk){t.Fatal(n,e)}
 }
 bulkReply,e:=http.ReadResponse(bufio.NewReader(conn),&http.Request{Method:"POST"})
 if e!=nil{t.Fatal(e)}
 _,e=io.Copy(io.Discard,bulkReply.Body);bulkReply.Body.Close();conn.Close()
 if e!=nil||bulkReply.StatusCode!=200{t.Fatal(bulkReply.StatusCode,e)}

	beat:=call("POST","/gmag/v1/heartbeat",testWorker,req(4),200)
	if beat.Record==nil||beat.Record.HeartbeatNS<=0||beat.Record.State!=origingrant.Active{t.Fatal(beat)}
	call("POST","/gmag/v1/heartbeat",testOther,req(4),409)
	call("POST","/gmag/v1/heartbeat",testAdmin,req(4),403)
	call("POST","/gmag/v1/heartbeat","",req(4),401)
	call("POST","/gmag/v1/heartbeat",testWorker,req(3),409)
	if e=proxy.Shutdown(ctx);e!=nil{t.Fatal(e)}
	exit:=0
	logBytes:=[]byte("synthetic worker stdout")
	logReq,e:=http.NewRequest("POST","http://"+addr+"/gmag/v1/worker-log",bytes.NewReader(logBytes));if e!=nil{t.Fatal(e)}
	logReq.Header.Set("Authorization","Bearer "+testWorker)
	logReq.Header.Set(attemptfs.OriginHeader,id)
	logReq.Header.Set(attemptfs.OperationHeader,req(4).OperationID)
	logReq.Header.Set(attemptfs.GPUHeader,fixtureGPU)
	logResp,e:=hostedHTTP.Do(logReq);if e!=nil{t.Fatal(e)}
	_ = logResp.Body.Close()
	if logResp.StatusCode!=200{t.Fatal(logResp.StatusCode)}
	evidence:=origingrant.TerminalEvidence{StartNS:time.Now().UnixNano(),DurationNS:2500000000,ExitCode:0,LogSHA256:fmt.Sprintf("%x",sha256.Sum256(logBytes)),LogBytes:int64(len(logBytes))}
	sealReq:=terminalRequest{OriginID:id,OperationID:req(4).OperationID,GPU:fixtureGPU,ExitStatus:&exit,Evidence:&evidence}
	call("POST","/gmag/v1/seal",testOther,sealReq,409)
	sealed:=call("POST","/gmag/v1/seal",testWorker,sealReq,200)
	if sealed.Record==nil||sealed.Record.State!=origingrant.Sealed||sealed.Record.ExitStatus!=0||sealed.Record.Manifest.Files!=4||sealed.Record.Manifest.Bytes<=10||len(sealed.Record.Manifest.SHA256)!=64{t.Fatal(sealed)}
	replaySeal:=call("POST","/gmag/v1/seal",testWorker,sealReq,200)
	if replaySeal.Record==nil||*replaySeal.Record!=*sealed.Record{t.Fatal(replaySeal)}
	exit=1
	evidence.ExitCode=7
	call("POST","/gmag/v1/seal",testWorker,sealReq,409)
	exit=0
	evidence.ExitCode=0
	call("POST","/gmag/v1/heartbeat",testWorker,req(4),409)
	fileCall(testWorker,req(4),"read",r.Record.Job,409)
	fileCall(testWorker,req(4),"put","user/nested/c.out/table.txt",409)
	stop()
	addr,stop=launch(false)
	defer stop()
	fileCall(testWorker,req(4),"read",r.Record.Job,409)
	after:=call("POST","/gmag/v1/seal",testWorker,sealReq,200)
	if after.Record==nil||*after.Record!=*sealed.Record{t.Fatal(after)}
	noNew:=call("POST","/gmag/v1/grant",testWorker,req(5),200)
	if noNew.Record==nil||noNew.Record.State!=origingrant.NoGrant{t.Fatal(noNew)}
	t.Log("durable seal: heartbeat, exact manifest receipt, replay, restart and write rejection verified")
	call("POST","/gmag/v1/publish",testOther,req(4),409)
	call("POST","/gmag/v1/publish",testAdmin,req(4),403)
	call("POST","/gmag/v1/publish",testWorker,req(1),409)
	call("POST","/gmag/v1/verify-pending-publication",testOther,req(4),409)
 call("POST","/gmag/v1/verify-pending-publication",testAdmin,req(4),403)
 call("POST","/gmag/v1/verify-pending-publication",testWorker,req(1),409)
 call("POST","/gmag/v1/verify-pending-publication-large",testOther,req(4),409)
 call("POST","/gmag/v1/verify-pending-publication-large",testAdmin,req(4),403)
 pendingLarge:=call("POST","/gmag/v1/verify-pending-publication-large",testWorker,req(4),200)
 if pendingLarge.Record==nil||*pendingLarge.Record!=*sealed.Record{t.Fatal(pendingLarge)}
 pendingCheck:=call("POST","/gmag/v1/verify-pending-publication",testWorker,req(4),200)
 if pendingCheck.Record==nil||*pendingCheck.Record!=*sealed.Record{t.Fatal(pendingCheck)}
 if _,e=os.Stat(filepath.Join(root,"user","nested","c.out"));!os.IsNotExist(e){t.Fatal("preview published files",e)}
 published:=call("POST","/gmag/v1/publish",testWorker,req(4),200)
 call("POST","/gmag/v1/verify-pending-publication",testWorker,req(4),409)
	if published.Record==nil||published.Record.State!=origingrant.Completed||published.Record.Manifest!=sealed.Record.Manifest{t.Fatal(published)}
 if hp=history(testAdmin,historyRequest{Limit:20},200);hp.Counts["completed"]!=1||hp.Counts["uncertain"]!=2{t.Fatal(hp)}
	again:=call("POST","/gmag/v1/publish",testWorker,req(4),200)
	if again.Record==nil||*again.Record!=*published.Record{t.Fatal(again)}
	call("POST","/gmag/v1/verify-publication",testOther,req(4),409)
 call("POST","/gmag/v1/verify-publication",testAdmin,req(4),403)
 call("POST","/gmag/v1/verify-publication",testWorker,req(1),409)
 call("POST","/gmag/v1/verify-publication-large","",req(4),401)
 call("POST","/gmag/v1/verify-publication-large",testOther,req(4),409)
 call("POST","/gmag/v1/verify-publication-large",testAdmin,req(4),403)
 verifiedLarge:=call("POST","/gmag/v1/verify-publication-large",testWorker,req(4),200)
 if verifiedLarge.Record==nil||*verifiedLarge.Record!=*published.Record{t.Fatal(verifiedLarge)}
 verified:=call("POST","/gmag/v1/verify-publication",testWorker,req(4),200)
 if verified.Record==nil||*verified.Record!=*published.Record{t.Fatal(verified)}
 resultCall:=func(route,token string,in resultRequest,want int)[]byte{
  t.Helper()
  raw,_:=json.Marshal(in)
  q,e:=http.NewRequest("POST","http://"+addr+"/gmag/v1/dashboard-"+route,bytes.NewReader(raw));if e!=nil{t.Fatal(e)}
  if token!=""{q.Header.Set("Authorization","Bearer "+token)}
  resp,e:=hostedHTTP.Do(q);if e!=nil{t.Fatal(e)};defer resp.Body.Close()
  if resp.StatusCode!=want{t.Fatal(route,resp.StatusCode,want)}
  data,e:=io.ReadAll(resp.Body);if e!=nil{t.Fatal(e)}
  if route=="download"&&want==200&&(!strings.HasPrefix(resp.Header.Get("Content-Disposition"),"attachment")||resp.Header.Get("Content-Type")!="application/octet-stream"){t.Fatal(resp.Header)}
  return data
 }
 listing:=resultRequest{Job:"user/nested/c.mx3",Limit:200}
 resultCall("results","",listing,401)
 resultCall("results",testWorker,listing,403)
 resultCall("results",testAdmin,resultRequest{Job:"user/nested/a.mx3",Limit:10},409)
 var resultList resultPage
 if e=json.Unmarshal(resultCall("results",testAdmin,listing,200),&resultList);e!=nil||resultList.Evidence!="recorded_completion_metadata_matches_bytes_not_reverified"{t.Fatal(resultList,e)}
 if len(resultList.Entries)==0{t.Fatal("missing results")}
 if e=json.Unmarshal(resultCall("results",testAdmin,resultRequest{Job:"user/nested/existing.mx3",Limit:10},200),&resultList);e!=nil||resultList.Evidence!="unverified_legacy_output"{t.Fatal(resultList,e)}
 download:=resultRequest{Job:"user/nested/c.mx3",File:"table.txt"}
 resultCall("download",testWorker,download,403)
 if string(resultCall("download",testAdmin,download,200))!="row1\nrow2\n"{t.Fatal("download bytes")}
 for _,name:=range []string{"../existing.out/sentinel.txt",".gmag-publication.json","TABLE.txt","/table.txt"}{
  resultCall("download",testAdmin,resultRequest{Job:download.Job,File:name},409)
 }
 finalOut:=filepath.Join(root,"user","nested","c.out")
 receiptPath:=filepath.Join(finalOut,".gmag-publication.json")
 receiptBytes,e:=os.ReadFile(receiptPath);if e!=nil{t.Fatal(e)}
 if e=os.WriteFile(receiptPath,[]byte("{}"),0600);e!=nil{t.Fatal(e)}
 resultCall("results",testAdmin,listing,409)
 if e=os.WriteFile(receiptPath,receiptBytes,0600);e!=nil{t.Fatal(e)}
 resultCall("results",testAdmin,listing,200)
 provenancePath:=filepath.Join(finalOut,".gmag-inputs.json")
 provenanceBytes,e:=os.ReadFile(provenancePath);if e!=nil{t.Fatal(e)}
 if !strings.Contains(string(provenanceBytes),fmt.Sprintf("%x",sha256.Sum256([]byte("synthetic auxiliary"))))||!strings.Contains(string(provenanceBytes),req(4).OperationID){t.Fatal("missing original input provenance")}
 if e=os.WriteFile(provenancePath,[]byte("{}"),0600);e!=nil{t.Fatal(e)}
 call("POST","/gmag/v1/verify-publication",testWorker,req(4),503)
 if e=os.WriteFile(provenancePath,provenanceBytes,0600);e!=nil{t.Fatal(e)}
 call("POST","/gmag/v1/verify-publication",testWorker,req(4),200)
 large,e:=os.Open(filepath.Join(finalOut,"large.ovf"));if e!=nil{t.Fatal(e)}
 gotHash,wantHash:=sha256.New(),sha256.New()
 n,e:=io.Copy(gotHash,large);large.Close()
 for sent:=0;sent<bulkBytes;sent+=len(chunk){wantHash.Write(chunk)}
 if e!=nil||n!=bulkBytes||!bytes.Equal(gotHash.Sum(nil),wantHash.Sum(nil)){t.Fatal("bulk publication mismatch",n,e)}
 file:=filepath.Join(finalOut,"table.txt")
 original,readErr:=os.ReadFile(file);if readErr!=nil{t.Fatal(readErr)}
 if e=os.WriteFile(file,[]byte("tampered"),0600);e!=nil{t.Fatal(e)}
 call("POST","/gmag/v1/verify-publication",testWorker,req(4),503)
 historical:=call("POST","/gmag/v1/query",testWorker,req(4),200)
 if historical.Record==nil||*historical.Record!=*published.Record{t.Fatal(historical)}
 if e=os.WriteFile(file,original,0600);e!=nil{t.Fatal(e)}
 call("POST","/gmag/v1/verify-publication",testWorker,req(4),200)
	for name,want:=range map[string]string{"table.txt":"row1\nrow2\n","exitstatus":"0","stdout.txt":string(logBytes),"duration":"2500000000"}{
		b,e:=os.ReadFile(filepath.Join(finalOut,name));if e!=nil||string(b)!=want{t.Fatal(name,string(b),e)}
	}
	if b,e:=os.ReadFile(filepath.Join(finalOut,"mock-result.txt"));e!=nil||!strings.Contains(string(b),"SYNTHETIC TEST ONLY"){t.Fatal(string(b),e)}
	if _,e:=os.Stat(filepath.Join(stage,"mock-result.txt"));e!=nil{t.Fatal(e)}
	fileCall(testWorker,req(4),"put","user/nested/c.out/table.txt",409)
	t.Log("publication: real protected origin installed verified .out, retained staging and rejected late writes")


	// Interrupt an actual origin file upload with a body shorter than
	// Content-Length. The origin must persist uncertainty, not just error.
	writeJob(t,root,"d.mx3")
	faultGrant:=call("POST","/gmag/v1/grant",testWorker,req(6),200)
	if faultGrant.Record==nil||faultGrant.Record.Job!="user/nested/d.mx3"{t.Fatal(faultGrant)}
	fileCall(testWorker,req(6),"prepare","",200)
	tcp,e:=net.DialTimeout("tcp",addr,5*time.Second)
	if e!=nil{t.Fatal(e)}
	defer tcp.Close()
	if e=tcp.SetDeadline(time.Now().Add(5*time.Second));e!=nil{t.Fatal(e)}
	query:=url.Values{"action":{"put"},"path":{"user/nested/d.out/partial.txt"}}.Encode()
	_,e=fmt.Fprintf(tcp,"POST %s?%s HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer %s\r\n%s: %s\r\n%s: %s\r\n%s: %s\r\nContent-Length: 100\r\nConnection: close\r\n\r\npartial",attemptfs.Route,query,addr,testWorker,attemptfs.OriginHeader,id,attemptfs.OperationHeader,req(6).OperationID,attemptfs.GPUHeader,fixtureGPU)
	if e!=nil{t.Fatal(e)}
	if e=tcp.(*net.TCPConn).CloseWrite();e!=nil{t.Fatal(e)}
	resp,e:=http.ReadResponse(bufio.NewReader(tcp),nil)
	if e!=nil{t.Fatal(e)}
	_,e=io.Copy(io.Discard,resp.Body)
	if e!=nil{t.Fatal(e)}
	_ = resp.Body.Close()
	if resp.StatusCode!=503{t.Fatal("partial upload status",resp.StatusCode)}
	uncertain:=call("POST","/gmag/v1/query",testWorker,req(6),200)
	if uncertain.Record==nil||uncertain.Record.State!=origingrant.Uncertain{t.Fatal(uncertain)}
	partial,e:=os.ReadFile(filepath.Join(db+".attempts",req(6).OperationID,"partial.txt"))
	if e!=nil||string(partial)!="partial"{t.Fatal(string(partial),e)}
	fileCall(testWorker,req(6),"read",faultGrant.Record.Job,409)
	stop()
	addr,stop=launch(false)
	defer stop()
	afterFault:=call("POST","/gmag/v1/query",testWorker,req(6),200)
	if afterFault.Record==nil||*afterFault.Record!=*uncertain.Record{t.Fatal(afterFault)}
	fileCall(testWorker,req(6),"read",faultGrant.Record.Job,409)
	t.Log("interrupted actual upload: partial bytes retained and persistent uncertainty verified after restart")
	afterPublish:=call("POST","/gmag/v1/publish",testWorker,req(4),200)
	if afterPublish.Record==nil||*afterPublish.Record!=*published.Record{t.Fatal(afterPublish)}

	if data,e=os.ReadFile(filepath.Join(root,"user","nested","c.mx3"));e!=nil||!strings.Contains(string(data),"synthetic fixture"){t.Fatal(string(data),e)}
	t.Log("attempt transport: actual mock, checked append, isolated staging, scope/auth rejection and restart denial verified")
	b,e:=os.ReadFile(sentinel)
	if e!=nil||string(b)!="preserve"{t.Fatal(string(b),e)}
	for _,name:=range []string{"a.out","b.out","d.out"}{
		if _,e:=os.Stat(filepath.Join(root,"user","nested",name));!os.IsNotExist(e){t.Fatal("unexpected output",name,e)}
	}
	t.Log("protected origin: authenticated durable claims, reload/restart exclusion, legacy route rejection, root lock and marker verified")
	t.Run("worker_success",func(t *testing.T){testHostedWorker(t,root,addr,id,mock,"e",0,nil)})
	t.Run("worker_failed_exit",func(t *testing.T){testHostedWorker(t,root,addr,id,mock,"f",7,nil)})
	t.Run("worker_no_grant",func(t *testing.T){
		m,b,cfg:=hostedWorker(t,addr,id,mock,"",0)
		res,e:=protectedworker.RunOnce(m,b,cfg)
		if e!=nil||!res.NoGrant||!m.Snapshot()[0].Eligible()||res.LogPath!=""{t.Fatal(res,e,m.Snapshot())}
	})
	if canTestContainment(){
		t.Run("contained_worker_success",func(t *testing.T){testHostedWorker(t,root,addr,id,mock,"h",0,nil,true)})
		t.Run("contained_worker_failed_exit",func(t *testing.T){testHostedWorker(t,root,addr,id,mock,"i",7,nil,true)})
	}
	var lost gpucontrol.Token
	t.Run("worker_origin_loss",func(t *testing.T){lost=testHostedWorker(t,root,addr,id,mock,"g",0,stop)})
	if lost.OperationID==""{t.Fatal("missing failed worker token")}
	addr,stop=launch(false)
	defer stop()
	lostReceipt:=call("POST","/gmag/v1/query",testWorker,originRequest{OriginID:id,OperationID:lost.OperationID,GPU:fixtureGPU},200)
	if lostReceipt.Record==nil||lostReceipt.Record.State!=origingrant.Uncertain{t.Fatal(lostReceipt)}

	if canTestContainment(){
		t.Run("controlled_worker_service",func(t *testing.T){testControlledWorkerService(t,root,addr,id,server,mock)})
	}
}
