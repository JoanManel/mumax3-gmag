package simprocess

import (
 "errors"
 "os"
 "os/exec"
 "path/filepath"
 "runtime"
 "strings"
 "testing"
 "time"
)

type abortFixture struct{
 emptyTree bool
 killed int
}
func(a *abortFixture) configure(*exec.Cmd)error{return nil}
func(a *abortFixture) attach(int)error{return nil}
func(a *abortFixture) empty()(bool,error){return a.emptyTree,nil}
func(a *abortFixture) close()error{return nil}
func(a *abortFixture) identity()(ContainmentIdentity,error){return ContainmentIdentity{},nil}
func(a *abortFixture) terminate()error{a.killed++;return nil}

func TestAbortIntentBeforeOneShotTermination(t *testing.T){
 a:=&abortFixture{}
 c:=&AbortControl{}
 if c.Request()==nil{t.Fatal("unarmed abort")}
 c.arm(a,func()error{return errors.New("fixture disk failure")})
 if c.Request()==nil||a.killed!=0||c.Observe().Requested||c.Ready(){t.Fatal("kill after failed intent")}
 if c.Request()==nil||a.killed!=0{t.Fatal("failed intent replay")}
 c=&AbortControl{}
 recorded:=false
 c.arm(a,func()error{
  if a.killed!=0{t.Fatal("kill before intent")}
  recorded=true;return nil
 })
 if !c.Ready()||c.Request()!=nil||!recorded||a.killed!=1{t.Fatal("missing explicit kill")}
 if c.Request()==nil||a.killed!=1||c.Observe().TreeEmpty{t.Fatal("repeated kill or fabricated empty evidence")}
 c.disarm()
 if c.Request()==nil{t.Fatal("stale authority")}
 c.closedEmpty()
 if obs:=c.Observe();!obs.Requested||!obs.Issued||!obs.TreeEmpty{t.Fatal(obs)}
}

func TestNativeOperatorAbortContainsDescendants(t *testing.T){
 root:=os.Getenv("GMAG_CGROUP_TEST_ROOT")
 if runtime.GOOS=="linux"&&root==""{t.Skip("requires disposable cgroup")}
 if runtime.GOOS!="linux"&&runtime.GOOS!="windows"{t.Skip("unsupported")}
 dir:=t.TempDir()
 self,e:=os.Executable();if e!=nil{t.Fatal(e)}
 f,e:=os.Create(filepath.Join(dir,"stdout"));if e!=nil{t.Fatal(e)}
 defer f.Close()
 env:=append(os.Environ(),"GMAG_CONTAIN_TEST_ROLE=abort-child","GMAG_CONTAIN_TEST_BARRIER="+dir)
 c:=&AbortControl{}
 type outcome struct{r Result;e error}
 done:=make(chan outcome,1)
 finished:=make(chan struct{})
 go func(){
  defer close(finished)
  r,e:=RunContainedWithOperatorAbort(root,strings.Repeat("c",32),self,dir,"","","http://127.0.0.1:12345/user/job.mx3",env,f,
   func(ContainmentIdentity)error{return nil},nil,c,func()error{
    return os.WriteFile(filepath.Join(dir,"abort-intent"),[]byte("explicit"),0600)
   })
  done<-outcome{r,e}
 }()
 defer func(){
  _=os.WriteFile(filepath.Join(dir,"release"),nil,0600)
  select{case <-finished:case <-time.After(30*time.Second):t.Error("abort fixture did not finish")}
 }()
 until:=time.Now().Add(10*time.Second)
 for{
  if _,e=os.Stat(filepath.Join(dir,"descendant-started"));e==nil&&c.Ready(){break}
  if time.Now().After(until){t.Fatal("native descendant not ready")}
  select{case x:=<-done:t.Fatal("premature exit",x);case <-time.After(10*time.Millisecond):}
 }
 if e=c.Request();e!=nil{t.Fatal(e)}
 if c.Request()==nil{t.Fatal("duplicate termination")}
 select{
 case x:=<-done:
  if !errors.Is(x.e,ErrOperatorAbort)||!c.Observe().TreeEmpty||!c.Observe().Issued||x.r.ExitCode!=-1{t.Fatal(x,c.Observe())}
 case <-time.After(10*time.Second):t.Fatal("native abort did not return")
 }
 if _,e=os.Stat(filepath.Join(dir,"abort-intent"));e!=nil{t.Fatal(e)}
}
