package origingrant

import (
	"bufio"
 "context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const gpu="GPU-11111111-1111-1111-1111-111111111111"

func check(t *testing.T,e error){t.Helper();if e!=nil{t.Fatal(e)}}
func expect(t *testing.T,e,w error){t.Helper();if !errors.Is(e,w){t.Fatalf("got %v want %v",e,w)}}
func fixture(t *testing.T)(*Ledger,string,string){
	t.Helper()
	root:=t.TempDir()
	db:=filepath.Join(t.TempDir(),"origin.sqlite3")
	l,e:=Initialize(db,root);check(t,e)
	t.Cleanup(func(){_ = l.Close()})
	return l,db,root
}
func request(l *Ledger,n int)Request{
	return Request{OriginID:l.ID(),OperationID:fmt.Sprintf("%032x",n),Worker:"worker-a",GPU:gpu}
}
func TestReplayAndIdentity(t *testing.T){
	l,_,_:=fixture(t)
	req:=request(l,1)
	a,e:=l.Decide(req,"user/a.mx3");check(t,e)
	b,e:=l.Decide(req,"user/b.mx3");check(t,e)
	if a!=b||a.State!=Active||a.Job!="user/a.mx3"{t.Fatal(a,b)}
	empty:=request(l,2)
	c,e:=l.Decide(empty,"");check(t,e)
	d,e:=l.Decide(empty,"user/b.mx3");check(t,e)
	if c!=d||c.State!=NoGrant||c.Job!=""{t.Fatal(c,d)}
	other:=req;other.Worker="worker-b"
	_,e=l.Decide(other,"user/b.mx3");expect(t,e,ErrIdentity)
	other=req;other.GPU="GPU-22222222-2222-2222-2222-222222222222"
	_,_,e=l.Lookup(other);expect(t,e,ErrIdentity)
	other=req;other.OriginID="00000000000000000000000000000000"
	_,e=l.Decide(other,"");expect(t,e,ErrIdentity)
	_,found,e:=l.Lookup(request(l,3));check(t,e)
	if found{t.Fatal("unknown request became a decision")}
}
func TestReservationAndPortablePath(t *testing.T){
	l,_,_:=fixture(t)
	_,e:=l.Decide(request(l,1),"user/Job.mx3");check(t,e)
	for _,p:=range []string{"user/Job.mx3","user/job.mx3"}{
		_,e=l.Decide(request(l,2),p);expect(t,e,ErrReserved)
	}
	_,found,e:=l.Lookup(request(l,2));check(t,e)
	if found{t.Fatal("conflict recorded as no grant")}
	for _,p:=range []string{"../a.mx3","/user/a.mx3","user/../a.mx3","user//a.mx3","user/a.txt","user/a%2f.mx3","user/a\\b.mx3","user /a.mx3"}{
		_,e=l.Decide(request(l,3),p);expect(t,e,ErrIdentity)
	}
}
func TestConcurrentReservations(t *testing.T){
	l,_,_:=fixture(t)
	var wg sync.WaitGroup
	results:=make(chan error,16)
	start:=make(chan struct{})
	for i:=1;i<=16;i++{
		wg.Add(1)
		go func(n int){defer wg.Done();<-start;_,e:=l.Decide(request(l,n),"user/job.mx3");results<-e}(i)
	}
	close(start);wg.Wait();close(results)
	granted:=0
	for e:=range results{if e==nil{granted++}else{expect(t,e,ErrReserved)}}
	if granted!=1{t.Fatal(granted)}
}
func TestRestartAndCompletion(t *testing.T){
	l,db,root:=fixture(t)
	a,b,c:=request(l,1),request(l,2),request(l,3)
	_,e:=l.Decide(a,"user/a.mx3");check(t,e)
	_,e=l.Decide(b,"user/b.mx3");check(t,e)
	_,e=l.Decide(c,"");check(t,e)
	final,e:=l.RecordCompletion(b,"user/b.mx3",1);check(t,e)
	again,e:=l.RecordCompletion(b,"user/b.mx3",1);check(t,e)
	if final!=again||final.State!=Completed||final.ExitStatus!=1{t.Fatal(final,again)}
	_,e=l.RecordCompletion(b,"user/b.mx3",0);expect(t,e,ErrState)
	_,e=l.RecordCompletion(a,"user/b.mx3",0);expect(t,e,ErrState)
	_,e=l.MarkUncertain(c,"","lost");expect(t,e,ErrState)
	check(t,l.Close())
	l,e=Open(db,root);check(t,e);defer l.Close()
	if l.ID()!=a.OriginID{t.Fatal("identity changed")}
	r,found,e:=l.Lookup(a);check(t,e)
	if !found||r.State!=Uncertain||r.Diagnostic==""{t.Fatal(r)}
	_,e=l.RecordCompletion(a,"user/a.mx3",0);expect(t,e,ErrState)
	_,e=l.Decide(request(l,4),"user/a.mx3");expect(t,e,ErrReserved)
	_,e=l.Decide(request(l,4),"user/b.mx3");expect(t,e,ErrReserved)
	r,e=l.Decide(b,"user/new.mx3");check(t,e)
	if r!=final{t.Fatal(r,final)}
	r,e=l.Decide(c,"user/new.mx3");check(t,e)
	if r.State!=NoGrant{t.Fatal(r)}
	_,e=l.Decide(request(l,4),"user/new.mx3");check(t,e)
}
func TestUncertaintyAndFailedPersistence(t *testing.T){
	l,db,root:=fixture(t)
	req:=request(l,1)
	_,e:=l.Decide(req,"user/job.mx3");check(t,e)
	r,e:=l.MarkUncertain(req,"user/job.mx3","heartbeat missing");check(t,e)
	if r.State!=Uncertain{t.Fatal(r)}
	_,e=l.Decide(request(l,2),"user/job.mx3");expect(t,e,ErrReserved)
	_,e=l.conn.SQL.Exec("CREATE TRIGGER reject_insert BEFORE INSERT ON grants BEGIN SELECT RAISE(ABORT,'injected error'); END");check(t,e)
	_,e=l.Decide(request(l,2),"user/new.mx3");expect(t,e,ErrPersistence)
	_,_,e=l.Lookup(req);expect(t,e,ErrPersistence)
	expect(t,l.Close(),ErrPersistence)
	l,e=Open(db,root);check(t,e);defer l.Close()
	_,found,e:=l.Lookup(request(l,2));check(t,e)
	if found{t.Fatal("failed commit became a grant")}
	r,found,e=l.Lookup(req);check(t,e)
	if !found||r.State!=Uncertain{t.Fatal(r)}
}
func TestOpenAndExclusiveOwnership(t *testing.T){
	l,db,root:=fixture(t)
	_,e:=Open(db,root);expect(t,e,ErrPersistence)
	_,e=Initialize(filepath.Join(root,"state.sqlite3"),root);if e==nil{t.Fatal("state in served root")}
	check(t,l.Close())
	_,e=Initialize(db,root);expect(t,e,ErrPersistence)
	_,e=Open(db,t.TempDir());expect(t,e,ErrIdentity)
	_,e=Open(filepath.Join(t.TempDir(),"missing.sqlite3"),root);expect(t,e,ErrPersistence)
	check(t,os.WriteFile(db,[]byte("corrupt database"),0600))
	_,e=Open(db,root);if e==nil{t.Fatal("opened corrupt store")}
}

func TestOriginCrashHelper(t *testing.T){
	db:=os.Getenv("GMAG_ORIGIN_CRASH_DB")
	if db==""{return}
	root:=os.Getenv("GMAG_ORIGIN_CRASH_ROOT")
	l,e:=Initialize(db,root);check(t,e)
	_,e=l.Decide(request(l,1),"user/job.mx3");check(t,e)
	_,e=l.Decide(request(l,2),"");check(t,e)
	fmt.Println("ORIGIN_READY")
	var b [1]byte
	_,_=os.Stdin.Read(b[:])
	os.Exit(19)
}

func TestAbruptOriginDeath(t *testing.T){
	root:=t.TempDir()
	db:=filepath.Join(t.TempDir(),"origin.sqlite3")
	cmd:=exec.Command(os.Args[0],"-test.run=^TestOriginCrashHelper$")
	cmd.Env=append(os.Environ(),"GMAG_ORIGIN_CRASH_DB="+db,"GMAG_ORIGIN_CRASH_ROOT="+root)
	input,e:=cmd.StdinPipe();check(t,e);defer input.Close()
	output,e:=cmd.StdoutPipe();check(t,e)
	cmd.Stderr=os.Stderr
	check(t,cmd.Start())
	waited:=false
	defer func(){if !waited{_ = cmd.Process.Kill();_ = cmd.Wait()}}()
	ready:=make(chan string,1)
	go func(){line,_:=bufio.NewReader(output).ReadString('\n');ready<-strings.TrimSpace(line)}()
	select{
	case line:=<-ready:if line!="ORIGIN_READY"{t.Fatal(line)}
	case <-time.After(30*time.Second):t.Fatal("origin helper did not commit")
	}
	_,e=Open(db,root);expect(t,e,ErrPersistence)
	check(t,cmd.Process.Kill())
	if e=cmd.Wait();e==nil{t.Fatal("expected abnormal exit")}
	waited=true
	l,e:=Open(db,root);check(t,e);defer l.Close()
	r,found,e:=l.Lookup(request(l,1));check(t,e)
	if !found||r.State!=Uncertain||r.Job!="user/job.mx3"{t.Fatal(r,found)}
	r,e=l.Decide(request(l,2),"user/new.mx3");check(t,e)
	if r.State!=NoGrant||r.Job!=""{t.Fatal(r)}
	_,e=l.Decide(request(l,3),"user/job.mx3");expect(t,e,ErrReserved)
}

func testEvidence(exit int)TerminalEvidence{return TerminalEvidence{StartNS:1,DurationNS:2500000000,ExitCode:exit,LogSHA256:strings.Repeat("a",64),LogBytes:3}}

func TestHeartbeatAndSeal(t *testing.T){
	l,db,root:=fixture(t)
	req:=request(l,1)
	_,e:=l.Decide(req,"user/job.mx3");check(t,e)
	b,e:=l.Heartbeat(req);check(t,e)
	if b.HeartbeatNS<=0||b.State!=Active{t.Fatal(b)}
	other:=req;other.Worker="other"
	_,e=l.Heartbeat(other);expect(t,e,ErrIdentity)
	manifest:=Manifest{SHA256:strings.Repeat("a",64),Files:2,Bytes:17}
	r,e:=l.Seal(req,"user/job.mx3",0,manifest,testEvidence(0));check(t,e)
	if r.State!=Sealed||r.ExitStatus!=0||r.Manifest!=manifest||r.HeartbeatNS!=b.HeartbeatNS{t.Fatal(r)}
	again,e:=l.Seal(req,"user/job.mx3",0,manifest,testEvidence(0));check(t,e)
	if r!=again{t.Fatal(r,again)}
	_,e=l.Seal(req,"user/job.mx3",1,manifest,testEvidence(7));expect(t,e,ErrState)
	manifest.Bytes++
	_,e=l.Seal(req,"user/job.mx3",0,manifest,testEvidence(0));expect(t,e,ErrState)
	_,e=l.Heartbeat(req);expect(t,e,ErrState)
	_,e=l.RecordCompletion(req,"user/job.mx3",0);expect(t,e,ErrState)
	_,e=l.Decide(request(l,2),"user/job.mx3");expect(t,e,ErrReserved)
	check(t,l.Close())
	l,e=Open(db,root);check(t,e);defer l.Close()
	after,found,e:=l.Lookup(req);check(t,e)
	if !found||after!=r{t.Fatal(after,r)}
	reservations,e:=l.Reservations();check(t,e)
	if reservations["user/job.mx3"]!=Sealed{t.Fatal(reservations)}
}
func TestSealPersistenceFailure(t *testing.T){
	l,db,root:=fixture(t)
	req:=request(l,1)
	_,e:=l.Decide(req,"user/job.mx3");check(t,e)
	_,e=l.conn.SQL.Exec("CREATE TRIGGER reject_seal BEFORE UPDATE ON grants WHEN NEW.state='sealed' BEGIN SELECT RAISE(ABORT,'injected error'); END");check(t,e)
	_,e=l.Seal(req,"user/job.mx3",0,Manifest{SHA256:strings.Repeat("a",64)},testEvidence(0));expect(t,e,ErrPersistence)
	_,_,e=l.Lookup(req);expect(t,e,ErrPersistence)
	expect(t,l.Close(),ErrPersistence)
	l,e=Open(db,root);check(t,e);defer l.Close()
	r,found,e:=l.Lookup(req);check(t,e)
	if !found||r.State!=Uncertain||r.Manifest.SHA256!=""{t.Fatal(r)}
}

func TestOperatorAbortDistinctDurableDisposition(t *testing.T){
 l,db,root:=fixture(t)
 req:=request(l,71)
 job:="user/interrupted.mx3"
 _,e:=l.Decide(req,job);check(t,e)
 _,e=l.Heartbeat(req);check(t,e)
 ev:=testEvidence(1)
 ev.ExitCode=-1;ev.Disposition=OperatorAbort
 if !ev.Valid(1)||ev.Valid(0){t.Fatal(ev)}
 manifest:=Manifest{SHA256:strings.Repeat("b",64)}
 _,e=l.Seal(req,job,1,manifest,ev);expect(t,e,ErrState)
 _,e=l.SealAbort(req,job,manifest,testEvidence(1));expect(t,e,ErrState)
 r,e:=l.SealAbort(req,job,manifest,ev);check(t,e)
 if r.State!=Sealed||r.Terminal!=ev{t.Fatal(r)}
 r,e=l.BeginPublication(req,job,manifest);check(t,e)
 r,e=l.FinishPublication(req,job,manifest);check(t,e)
 check(t,l.Close())
 l,e=Open(db,root);check(t,e);defer l.Close()
 again,found,e:=l.Lookup(req);check(t,e)
 if !found||again!=r||again.Terminal.ExitCode!=-1||again.Terminal.Disposition!=OperatorAbort{t.Fatal(again)}
 rows,e:=l.History(context.Background(),10);check(t,e)
 if len(rows)!=1||!rows[0].Interrupted||rows[0].State!=Completed||rows[0].ExitStatus!=1{t.Fatal(rows)}
 _,e=l.Decide(request(l,72),job);expect(t,e,ErrReserved)
}
