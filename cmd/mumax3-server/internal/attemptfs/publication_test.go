package attemptfs

import (
	"context"
	"database/sql"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

func publicationFixture(t *testing.T,exit int)(Store,*origingrant.Ledger,origingrant.Record,string){
	t.Helper()
	s:=Store{InputRoot:t.TempDir(),StageRoot:t.TempDir()}
	if e:=os.MkdirAll(filepath.Join(s.InputRoot,"user","nested"),0700);e!=nil{t.Fatal(e)}
	if e:=os.WriteFile(filepath.Join(s.InputRoot,filepath.FromSlash(job)),[]byte("original"),0600);e!=nil{t.Fatal(e)}
	db:=filepath.Join(t.TempDir(),"origin.sqlite3")
	l,e:=origingrant.Initialize(db,s.InputRoot);if e!=nil{t.Fatal(e)}
	t.Cleanup(func(){_ = l.Close()})
	req:=origingrant.Request{OriginID:l.ID(),OperationID:op,Worker:"fixture",GPU:"GPU-11111111-1111-1111-1111-111111111111"}
	_,e=l.Decide(req,job);if e!=nil{t.Fatal(e)}
	d:=filepath.Join(s.StageRoot,op)
	if e=os.MkdirAll(filepath.Join(d,"empty"),0700);e!=nil{t.Fatal(e)}
	if e=os.WriteFile(filepath.Join(d,"result.txt"),[]byte("synthetic"),0600);e!=nil{t.Fatal(e)}
	m,e:=s.Manifest(job,op);if e!=nil{t.Fatal(e)}
	log:=[]byte("synthetic process log")
	if _,e=s.WriteWorkerLog(op,strings.NewReader(string(log)),int64(len(log)));e!=nil{t.Fatal(e)}
	ev:=origingrant.TerminalEvidence{StartNS:1,DurationNS:2500000000,ExitCode:exit,LogSHA256:fmt.Sprintf("%x",sha256.Sum256(log)),LogBytes:int64(len(log))}
	r,e:=l.Seal(req,job,exit,m,ev);if e!=nil{t.Fatal(e)}
	return s,l,r,db
}

func TestPublicationNormalAndReplay(t *testing.T){
	for _,exit:=range []int{0,1}{
		t.Run(fmt.Sprint(exit),func(t *testing.T){
			s,l,r,_:=publicationFixture(t,exit)
			complete,e:=s.Publish(l,r)
			if e!=nil||complete.State!=origingrant.Completed||complete.Manifest!=r.Manifest{t.Fatal(complete,e)}
			again,e:=s.Publish(l,complete);if e!=nil||again!=complete{t.Fatal(again,e)}
			out:=filepath.Join(s.InputRoot,"user","nested","job.out")
			for name,want:=range map[string]string{"result.txt":"synthetic","exitstatus":fmt.Sprint(exit),"stdout.txt":"synthetic process log","duration":"2500000000",receiptName:string(receipt(r))}{
				b,e:=os.ReadFile(filepath.Join(out,name));if e!=nil||string(b)!=want{t.Fatal(name,string(b),e)}
			}
			if i,e:=os.Stat(filepath.Join(out,"empty"));e!=nil||!i.IsDir(){t.Fatal(i,e)}
			if m,e:=s.Manifest(job,op);e!=nil||m!=r.Manifest{t.Fatal(m,e)}
			if e=os.WriteFile(filepath.Join(out,"result.txt"),[]byte("corrupted"),0600);e!=nil{t.Fatal(e)}
			if _,e=s.Publish(l,complete);e==nil{t.Fatal("corrupt published output accepted")}
		})
	}
}

func TestNoReplaceExistingDirectory(t *testing.T){
	root:=t.TempDir()
	a,b:=filepath.Join(root,"a"),filepath.Join(root,"b")
	for _,p:=range []string{a,b}{if e:=os.Mkdir(p,0700);e!=nil{t.Fatal(e)}}
	if e:=os.WriteFile(filepath.Join(a,"source"),[]byte("keep"),0600);e!=nil{t.Fatal(e)}
	if e:=installNoReplace(a,b);e==nil{t.Fatal("replaced existing empty directory")}
	if _,e:=os.Stat(filepath.Join(a,"source"));e!=nil{t.Fatal(e)}
	if names,e:=os.ReadDir(b);e!=nil||len(names)!=0{t.Fatal(names,e)}
	if e:=installNoReplace(a,filepath.Join(root,"c"));e!=nil{t.Fatal(e)}
}

func TestPublicationRecoveryAfterInstall(t *testing.T){
	s,l,r,db:=publicationFixture(t,0)
	injected:=errors.New("stop after install")
	pending,e:=s.publish(l,r,func()error{return injected})
	if !errors.Is(e,injected)||pending.State!=origingrant.Installing{t.Fatal(pending,e)}
	if e=l.Close();e!=nil{t.Fatal(e)}
	l,e=origingrant.Open(db,s.InputRoot);if e!=nil{t.Fatal(e)}
	defer l.Close()
	current,found,e:=l.Lookup(r.Request);if e!=nil||!found||current!=pending{t.Fatal(current,e)}
	complete,e:=s.Publish(l,current);if e!=nil||complete.State!=origingrant.Completed{t.Fatal(complete,e)}
}

func TestPublicationPreservesConflicts(t *testing.T){
	for _,kind:=range []string{"existing","source changed","partial","both","bad receipt"}{
		t.Run(kind,func(t *testing.T){
			s,l,r,_:=publicationFixture(t,0)
			parent:=filepath.Join(s.InputRoot,"user","nested")
			out:=filepath.Join(parent,"job.out")
			tmp:=filepath.Join(parent,".gmag-install-"+op+".out")
			if kind=="existing"||kind=="both"||kind=="bad receipt"{
				if e:=os.Mkdir(out,0700);e!=nil{t.Fatal(e)}
				if e:=os.WriteFile(filepath.Join(out,"sentinel"),[]byte("preserve"),0600);e!=nil{t.Fatal(e)}
			}
			if kind=="source changed"{
				if e:=os.WriteFile(filepath.Join(s.StageRoot,op,"result.txt"),[]byte("changed"),0600);e!=nil{t.Fatal(e)}
			}
			if kind=="partial"||kind=="both"||kind=="bad receipt"{
				var e error
				r,e=l.BeginPublication(r.Request,r.Job,r.Manifest);if e!=nil{t.Fatal(e)}
				if kind!="bad receipt"{if e=os.Mkdir(tmp,0700);e!=nil{t.Fatal(e)}}
			}
			if _,e:=s.Publish(l,r);e==nil{t.Fatal("conflict accepted")}
			current,found,e:=l.Lookup(r.Request);if e!=nil||!found||current!=r{t.Fatal(current,e)}
			if kind=="existing"||kind=="both"||kind=="bad receipt"{
				b,e:=os.ReadFile(filepath.Join(out,"sentinel"));if e!=nil||string(b)!="preserve"{t.Fatal(string(b),e)}
			}
			if kind=="partial"||kind=="both"{if _,e:=os.Stat(tmp);e!=nil{t.Fatal(e)}}
			if _,e:=os.Stat(filepath.Join(s.StageRoot,op,"result.txt"));e!=nil{t.Fatal(e)}
		})
	}
}

func TestPublicationBeforeCopyAndAfterCopy(t *testing.T){
	for _,copyFirst:=range []bool{false,true}{
		t.Run(fmt.Sprint(copyFirst),func(t *testing.T){
			s,l,r,db:=publicationFixture(t,1)
			r,e:=l.BeginPublication(r.Request,r.Job,r.Manifest);if e!=nil{t.Fatal(e)}
			if copyFirst{
				parent,e:=os.OpenRoot(filepath.Join(s.InputRoot,"user","nested"));if e!=nil{t.Fatal(e)}
				e=s.copyForPublication(parent,".gmag-install-"+op+".out",r)
				_ = parent.Close()
				if e!=nil{t.Fatal(e)}
			}
			if e=l.Close();e!=nil{t.Fatal(e)}
			l,e=origingrant.Open(db,s.InputRoot);if e!=nil{t.Fatal(e)}
			defer l.Close()
			current,found,e:=l.Lookup(r.Request);if e!=nil||!found||current!=r{t.Fatal(current,e)}
			final,e:=s.Publish(l,current);if e!=nil||final.State!=origingrant.Completed{t.Fatal(final,e)}
		})
	}
}

func TestReceiptNameReserved(t *testing.T){
	_,_,e:=Scope(job,"put",strings.TrimSuffix(job,".mx3")+".out/"+strings.ToUpper(receiptName))
	if !errors.Is(e,ErrScope){t.Fatal(e)}
}

func TestPublicationCrashHelper(t *testing.T){
	db:=os.Getenv("GMAG_PUBLICATION_CRASH_DB")
	if db==""{return}
	s:=Store{InputRoot:os.Getenv("GMAG_PUBLICATION_CRASH_ROOT"),StageRoot:os.Getenv("GMAG_PUBLICATION_CRASH_STAGE")}
	l,e:=origingrant.Open(db,s.InputRoot);if e!=nil{t.Fatal(e)}
	req:=origingrant.Request{OriginID:l.ID(),OperationID:op,Worker:"fixture",GPU:"GPU-11111111-1111-1111-1111-111111111111"}
	r,found,e:=l.Lookup(req);if e!=nil||!found{t.Fatal(r,e)}
	_,e=s.publish(l,r,func()error{os.Exit(19);return nil})
	t.Fatal("crash boundary not reached",e)
}

func TestAbruptPublicationProcessExit(t *testing.T){
	s,l,r,db:=publicationFixture(t,0)
	if e:=l.Close();e!=nil{t.Fatal(e)}
	cmd:=exec.Command(os.Args[0],"-test.run=^TestPublicationCrashHelper$")
	cmd.Env=append(os.Environ(),"GMAG_PUBLICATION_CRASH_DB="+db,"GMAG_PUBLICATION_CRASH_ROOT="+s.InputRoot,"GMAG_PUBLICATION_CRASH_STAGE="+s.StageRoot)
	b,e:=cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(e,&exit)||exit.ExitCode()!=19{t.Fatal(string(b),e)}
	l,e=origingrant.Open(db,s.InputRoot);if e!=nil{t.Fatal(e)}
	defer l.Close()
	current,found,e:=l.Lookup(r.Request)
	if e!=nil||!found||current.State!=origingrant.Installing{t.Fatal(current,e)}
	final,e:=s.Publish(l,current)
	if e!=nil||final.State!=origingrant.Completed{t.Fatal(final,e)}
}

func TestPublicationCompletionPersistenceFailure(t *testing.T){
	s,l,r,db:=publicationFixture(t,0)
	conn,e:=sql.Open("sqlite",db);if e!=nil{t.Fatal(e)}
	_,e=conn.Exec("CREATE TRIGGER reject_complete BEFORE UPDATE ON grants WHEN NEW.state='completed' BEGIN SELECT RAISE(ABORT,'injected error'); END")
	if e!=nil{_ = conn.Close();t.Fatal(e)}
	if e=conn.Close();e!=nil{t.Fatal(e)}
	_,e=s.Publish(l,r)
	if !errors.Is(e,origingrant.ErrPersistence){t.Fatal(e)}
	if _,e=os.Stat(filepath.Join(s.InputRoot,"user","nested","job.out","result.txt"));e!=nil{t.Fatal(e)}
	if e=l.Close();!errors.Is(e,origingrant.ErrPersistence){t.Fatal(e)}
	conn,e=sql.Open("sqlite",db);if e!=nil{t.Fatal(e)}
	_,e=conn.Exec("DROP TRIGGER reject_complete")
	if e!=nil{_ = conn.Close();t.Fatal(e)}
	if e=conn.Close();e!=nil{t.Fatal(e)}
	l,e=origingrant.Open(db,s.InputRoot);if e!=nil{t.Fatal(e)}
	defer l.Close()
	current,found,e:=l.Lookup(r.Request);if e!=nil||!found||current.State!=origingrant.Installing{t.Fatal(current,e)}
	final,e:=s.Publish(l,current);if e!=nil||final.State!=origingrant.Completed{t.Fatal(final,e)}
}

func TestObserveCompletedReadOnly(t *testing.T){
 s,l,r,db:=publicationFixture(t,0)
 ctx:=context.Background()
 if e:=s.ObserveCompleted(ctx,r);e==nil{t.Fatal("sealed accepted")}
 r,e:=s.Publish(l,r);if e!=nil{t.Fatal(e)}
 final:=filepath.Join(s.InputRoot,"user","nested","job.out")
 before,e:=os.ReadFile(db);if e!=nil{t.Fatal(e)}
 if e=s.ObserveCompleted(ctx,r);e!=nil{t.Fatal(e)}
 after,e:=os.ReadFile(db);if e!=nil||string(before)!=string(after){t.Fatal("ledger modified",e)}
 cancelled,cancel:=context.WithCancel(ctx);cancel()
 if e=s.ObserveCompleted(cancelled,r);e==nil{t.Fatal("cancelled accepted")}
 tooBig:=r;tooBig.Manifest.Bytes=observationMaxBytes+1
 if e=s.ObserveCompleted(ctx,tooBig);!errors.Is(e,ErrObservationBudget){t.Fatal(e)}
 for _,name:=range []string{"result.txt","stdout.txt","duration",receiptName}{
  p:=filepath.Join(final,name);b,e:=os.ReadFile(p);if e!=nil{t.Fatal(e)}
  if e=os.WriteFile(p,[]byte("altered"),0600);e!=nil{t.Fatal(e)}
  if e=s.ObserveCompleted(ctx,r);e==nil{t.Fatal("modified file accepted",name)}
  if e=os.WriteFile(p,b,0600);e!=nil{t.Fatal(e)}
 }
 temp:=filepath.Join(filepath.Dir(final),".gmag-install-"+r.Request.OperationID+".out")
 if e=os.Mkdir(temp,0700);e!=nil{t.Fatal(e)}
 if e=s.ObserveCompleted(ctx,r);e==nil{t.Fatal("conflicting installation accepted")}
 if _,e=os.Stat(temp);e!=nil{t.Fatal("evidence removed",e)}
 current,found,e:=l.Lookup(r.Request);if e!=nil||!found||current!=r{t.Fatal(current,e)}
 after,e=os.ReadFile(db);if e!=nil||string(before)!=string(after){t.Fatal("ledger modified",e)}
}

func TestPendingPublicationObservationPreservesEvidence(t *testing.T){
 for _,kind:=range []string{"sealed","installing","complete-copy","renamed","partial","both","bad-log","bad-metadata"}{
  t.Run(kind,func(t *testing.T){
   s,l,r,db:=publicationFixture(t,0)
   parentPath:=filepath.Join(s.InputRoot,"user","nested")
   temp:=".gmag-install-"+op+".out"
   parent,e:=os.OpenRoot(parentPath);if e!=nil{t.Fatal(e)};defer parent.Close()
   if kind!="sealed"&&kind!="bad-log"{r,e=l.BeginPublication(r.Request,r.Job,r.Manifest);if e!=nil{t.Fatal(e)}}
   switch kind{
   case "complete-copy","renamed","both","bad-metadata":
    if e=s.copyForPublication(parent,temp,r);e!=nil{t.Fatal(e)}
    if kind=="renamed"{if e=installNoReplace(filepath.Join(parentPath,temp),filepath.Join(parentPath,"job.out"));e!=nil{t.Fatal(e)}}
    if kind=="both"{if e=parent.Mkdir("job.out",0700);e!=nil{t.Fatal(e)}}
    if kind=="bad-metadata"{if e=os.WriteFile(filepath.Join(parentPath,temp,"duration"),[]byte("altered"),0600);e!=nil{t.Fatal(e)}}
   case "partial":
    if e=parent.Mkdir(temp,0700);e!=nil{t.Fatal(e)}
    if e=os.WriteFile(filepath.Join(parentPath,temp,"sentinel"),[]byte("preserve"),0600);e!=nil{t.Fatal(e)}
   case "bad-log":
    if e=os.WriteFile(filepath.Join(s.StageRoot,op+".stdout"),[]byte("partial"),0600);e!=nil{t.Fatal(e)}
   }
   before,e:=os.ReadFile(db);if e!=nil{t.Fatal(e)}
   names,e:=os.ReadDir(parentPath);if e!=nil{t.Fatal(e)}
   e=s.ObservePendingPublication(context.Background(),r)
   eligible:=kind=="sealed"||kind=="installing"||kind=="complete-copy"||kind=="renamed"
   if (e==nil)!=eligible{t.Fatal(kind,e)}
   after,e:=os.ReadFile(db);if e!=nil||string(before)!=string(after){t.Fatal("observation changed ledger",e)}
   now,e:=os.ReadDir(parentPath);if e!=nil||len(names)!=len(now){t.Fatal("observation changed destination",e)}
   if kind=="partial"{b,e:=os.ReadFile(filepath.Join(parentPath,temp,"sentinel"));if e!=nil||string(b)!="preserve"{t.Fatal("partial evidence changed",e)}}
   if eligible{
    complete,e:=s.Publish(l,r);if e!=nil||complete.State!=origingrant.Completed{t.Fatal(complete,e)}
    if e=s.ObservePendingPublication(context.Background(),complete);e==nil{t.Fatal("completed accepted as pending")}
    if e=s.ObserveCompleted(context.Background(),complete);e!=nil{t.Fatal(e)}
   }
  })
 }
}
