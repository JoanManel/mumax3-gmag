package simprocess

import (
 "strings"
 "os"
 "os/exec"
 "path/filepath"
 "time"

 "golang.org/x/sys/windows"
 "testing"
)

func TestContainedObserveUnnamedJobIsUnknown(t *testing.T){
 op:=strings.Repeat("a",32)
 id:=ContainmentIdentity{Kind:"windows-job-object-lifetime"}
 if got:=ObserveRetainedContainment("",op,id);got!="unnamed_job_not_reopenable"{t.Fatal(got)}
 if got:=ObserveRetainedContainment("arbitrary",op,id);got!="identity_unverified"{t.Fatal(got)}
 if got:=ObserveRetainedContainment("",op,ContainmentIdentity{Kind:"linux-cgroup-v2"});got!="identity_unverified"{t.Fatal(got)}
}

func TestContainedNamedJobSurvivesOwnerHandleClose(t *testing.T){
 op:=strings.Repeat("c",32)
 raw,e:=newAuthority("",op);if e!=nil{t.Fatal(e)}
 a:=raw.(*windowsAuthority)
 defer func(){if a.job!=0{_ = windows.CloseHandle(a.job)}}()
 id,e:=a.identity();if e!=nil{t.Fatal(e)}
 if id.Kind!="windows-named-job-v1"||!validOperation(id.ObjectNonce){t.Fatal(id)}
 if existing,e:=newNamedJob(op,id.ObjectNonce);e==nil{windows.CloseHandle(existing);t.Fatal("existing name adopted")}
 observe:=func()string{return ObserveRetainedContainment("",op,id)}
 if got:=observe();got!="matching_named_job_empty_at_query"{t.Fatal(got)}
 wrong:=id;wrong.ObjectNonce=strings.Repeat("0",32)
 if got:=ObserveRetainedContainment("",op,wrong);got!="authority_unavailable"{t.Fatal(got)}
 dir:=t.TempDir()
 self,e:=os.Executable();if e!=nil{t.Fatal(e)}
 cmd:=exec.Command(self,"--fixture-grandchild")
 cmd.Env=append(os.Environ(),"GMAG_CONTAIN_TEST_ROLE=grandchild","GMAG_CONTAIN_TEST_BARRIER="+dir)
 if e=cmd.Start();e!=nil{t.Fatal(e)}
 done:=make(chan error,1)
 go func(){done<-cmd.Wait()}()
 waited:=false
 defer func(){
  _=os.WriteFile(filepath.Join(dir,"release"),nil,0600)
  if !waited{select{case e:=<-done:if e!=nil{t.Error(e)};case <-time.After(30*time.Second):t.Error("fixture did not finish")}}
 }()
 if e=a.attach(cmd.Process.Pid);e!=nil{t.Fatal(e)}
 until:=time.Now().Add(5*time.Second)
 for {
  if _,e=os.Stat(filepath.Join(dir,"descendant-started"));e==nil{break}
  if time.Now().After(until){t.Fatal("fixture did not start")}
  time.Sleep(10*time.Millisecond)
 }
 if got:=observe();got!="matching_named_job_populated_at_query"{t.Fatal(got)}
 // Simulate loss of the owner handle, without killing the test process.
 if e=windows.CloseHandle(a.job);e!=nil{t.Fatal(e)}
 a.job=0
 if got:=observe();got!="matching_named_job_populated_at_query"&&got!="authority_unavailable"{t.Fatal(got)}else{t.Log("after owner handle close:",got)}
 select{case e:=<-done:waited=true;t.Fatal("owner close stopped the process",e);default:}
 if e=os.WriteFile(filepath.Join(dir,"release"),nil,0600);e!=nil{t.Fatal(e)}
 select{case e:=<-done:waited=true;if e!=nil{t.Fatal(e)};case <-time.After(10*time.Second):t.Fatal("fixture not finished")}
 until=time.Now().Add(5*time.Second)
 for {
  if got:=observe();got=="authority_unavailable"{break}
  if time.Now().After(until){t.Fatal("job remained after last process and handle exited")}
  time.Sleep(10*time.Millisecond)
 }
}
