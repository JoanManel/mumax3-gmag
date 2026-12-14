package simprocess

import (
 "fmt"
 "errors"
 "os"
 "os/exec"
 "path/filepath"
 "runtime"
 "strings"
 "testing"
 "time"
)

func TestMain(m *testing.M){
 if len(os.Args)==2&&os.Args[1]==LauncherArg{os.Exit(LauncherMain())}
 switch os.Getenv("GMAG_CONTAIN_TEST_ROLE"){
 case "child","abort-child":
  self,e:=os.Executable();if e!=nil{os.Exit(8)}
  cmd:=exec.Command(self,"--fixture-grandchild")
  cmd.Env=append(os.Environ(),"GMAG_CONTAIN_TEST_ROLE=grandchild")
  // The descendant does not hold the launcher's report pipe.
  if e=cmd.Start();e!=nil{os.Exit(9)}
  _ = cmd.Process.Release()
  if os.Getenv("GMAG_CONTAIN_TEST_ROLE")=="abort-child"{
   until:=time.Now().Add(25*time.Second)
   for time.Now().Before(until){
    if _,e=os.Stat(filepath.Join(os.Getenv("GMAG_CONTAIN_TEST_BARRIER"),"release"));e==nil{os.Exit(0)}
    time.Sleep(10*time.Millisecond)
   }
  }
  os.Exit(7)
 case "grandchild":
  dir:=os.Getenv("GMAG_CONTAIN_TEST_BARRIER")
  if e:=os.WriteFile(filepath.Join(dir,"descendant-started"),nil,0600);e!=nil{os.Exit(10)}
  until:=time.Now().Add(25*time.Second)
  for time.Now().Before(until){
   if _,e:=os.Stat(filepath.Join(dir,"release"));e==nil{os.Exit(0)}
   time.Sleep(10*time.Millisecond)
  }
  os.Exit(11)
 }
 os.Exit(m.Run())
}

func TestContainedDescendant(t *testing.T){
 root:=os.Getenv("GMAG_CGROUP_TEST_ROOT")
 if runtime.GOOS=="linux"&&root==""{t.Skip("requires explicit disposable cgroup v2 parent")}
 if runtime.GOOS!="windows"&&runtime.GOOS!="linux"{t.Skip("unsupported")}
 dir:=t.TempDir()
 self,e:=os.Executable();if e!=nil{t.Fatal(e)}
 f,e:=os.Create(filepath.Join(dir,"stdout"));if e!=nil{t.Fatal(e)}
 defer f.Close()
 env:=append(os.Environ(),"GMAG_CONTAIN_TEST_ROLE=child","GMAG_CONTAIN_TEST_BARRIER="+dir)
 waited:=make(chan struct{})
 type outcome struct{r Result;e error}
 done:=make(chan outcome,1)
 finished:=make(chan struct{})
 go func(){
  defer close(finished)
  r,e:=runContained(root,strings.Repeat("a",32),self,dir,"","","http://127.0.0.1:12345/user/job.mx3",env,f,func(){close(waited)})
  done<-outcome{r,e}
 }()
 defer func(){
  _ = os.WriteFile(filepath.Join(dir,"release"),nil,0600)
  select{case <-finished:case <-time.After(30*time.Second):t.Error("contained fixture did not finish")}
 }()
 select{
 case <-waited:
 case x:=<-done:t.Fatal("contained launch failed before wait",x)
 case <-time.After(10*time.Second):t.Fatal("launcher did not exit")
 }
 until:=time.Now().Add(5*time.Second)
 for{
  if _,e=os.Stat(filepath.Join(dir,"descendant-started"));e==nil{break}
  if time.Now().After(until){t.Fatal("descendant not observed")}
  time.Sleep(10*time.Millisecond)
 }
 select{
 case x:=<-done:t.Fatal("released while descendant active",x)
 case <-time.After(250*time.Millisecond):
 }
 if e=os.WriteFile(filepath.Join(dir,"release"),nil,0600);e!=nil{t.Fatal(e)}
 select{
 case x:=<-done:
  if x.e!=nil||x.r.ExitCode!=7||x.r.Duration<=0{t.Fatal(x)}
  t.Log("launcher exited with child code 7; kernel held release until descendant exited")
 case <-time.After(10*time.Second):t.Fatal("empty tree not recognized")
 }
}

func TestClosedLauncherGate(t *testing.T){
 self,e:=os.Executable();if e!=nil{t.Fatal(e)}
 for _,body:=range []string{"","{","{}"}{
  cmd:=exec.Command(self,LauncherArg)
  cmd.Stdin=strings.NewReader(body)
  b,e:=cmd.CombinedOutput()
  if e==nil||len(b)!=0{t.Fatal(fmt.Sprintf("%q: %q %v",body,b,e))}
 }
}

func TestInvalidContainmentConfiguration(t *testing.T){
 f,e:=os.CreateTemp(t.TempDir(),"log");if e!=nil{t.Fatal(e)}
 defer f.Close()
 self,e:=os.Executable();if e!=nil{t.Fatal(e)}
 if _,e=RunContained(t.TempDir(),"invalid",self,t.TempDir(),"","","http://127.0.0.1:12345/user/job.mx3",os.Environ(),f);e==nil{t.Fatal("invalid operation accepted")}
 if runtime.GOOS=="linux"{
  if _,e=RunContained(t.TempDir(),strings.Repeat("a",32),self,t.TempDir(),"","","http://127.0.0.1:12345/user/job.mx3",os.Environ(),f);e==nil{t.Fatal("ordinary directory accepted as cgroup")}
 }
}

func TestContainedRecorderFailureDoesNotOpenGate(t *testing.T){
 root:=os.Getenv("GMAG_CGROUP_TEST_ROOT")
 if runtime.GOOS=="linux"&&root==""{t.Skip("requires disposable cgroup v2 parent")}
 if runtime.GOOS!="windows"&&runtime.GOOS!="linux"{t.Skip("unsupported")}
 dir:=t.TempDir()
 self,e:=os.Executable();if e!=nil{t.Fatal(e)}
 f,e:=os.Create(filepath.Join(dir,"stdout"));if e!=nil{t.Fatal(e)};defer f.Close()
 env:=append(os.Environ(),"GMAG_CONTAIN_TEST_ROLE=child","GMAG_CONTAIN_TEST_BARRIER="+dir)
 injected:=errors.New("synthetic evidence persistence failure")
 called:=false
 r,e:=RunContainedWithEvidence(root,strings.Repeat("b",32),self,dir,"","","http://127.0.0.1:12345/user/job.mx3",env,f,func(id ContainmentIdentity)error{
  called=true
  if id.Kind==""{t.Error("missing native identity")}
  if runtime.GOOS=="linux"&&(id.BootID==""||id.Inode==""){t.Error("missing cgroup identity")}
  return injected
 })
 if !called||!errors.Is(e,injected)||!r.StartedAt.IsZero(){t.Fatal(called,r,e)}
 if _,e=os.Stat(filepath.Join(dir,"descendant-started"));!os.IsNotExist(e){t.Fatal("simulator started after rejected gate",e)}
}

func TestContainedPreflight(t *testing.T){
 root:=os.Getenv("GMAG_CGROUP_TEST_ROOT")
 if runtime.GOOS=="linux"&&root==""{t.Skip("requires explicit disposable cgroup v2 parent")}
 if runtime.GOOS!="windows"&&runtime.GOOS!="linux"{t.Skip("unsupported")}
 dir:=t.TempDir()
 env:=append(os.Environ(),"GMAG_CONTAIN_TEST_ROLE=child","GMAG_CONTAIN_TEST_BARRIER="+dir)
 if e:=ProbeContainment(root,dir,env);e!=nil{t.Fatal(e)}
 if _,e:=os.Stat(filepath.Join(dir,"descendant-started"));!os.IsNotExist(e){t.Fatal("preflight launched fixture",e)}
}
