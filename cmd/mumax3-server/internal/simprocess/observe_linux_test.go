package simprocess

import (
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "testing"
 "time"
)

func TestContainedObserveRetainedCgroup(t *testing.T){
 op:=strings.Repeat("c",32)
 root:=os.Getenv("GMAG_CGROUP_TEST_ROOT")
 if got:=ObserveRetainedContainment(t.TempDir(),op,ContainmentIdentity{Kind:"linux-cgroup-v2"});got!="authority_unavailable"{t.Fatal(got)}
 if root==""{t.Skip("requires disposable cgroup v2 parent")}
 raw,e:=newAuthority(root,op);if e!=nil{t.Fatal(e)}
 a:=raw.(*linuxAuthority)
 defer func(){if e:=a.close();e!=nil{t.Error(e)}}()
 id,e:=a.identity();if e!=nil{t.Fatal(e)}
 observe:=func()string{return ObserveRetainedContainment(root,op,id)}
 if got:=observe();got!="matching_cgroup_empty_at_query"{t.Fatal(got)}
 wrong:=id;wrong.BootID="00000000-0000-0000-0000-000000000000"
 if got:=ObserveRetainedContainment(root,op,wrong);got!="identity_unverified"{t.Fatal(got)}
 wrong=id;wrong.Inode="0"
 if got:=ObserveRetainedContainment(root,op,wrong);got!="identity_unverified"{t.Fatal(got)}
 if got:=ObserveRetainedContainment(root,strings.Repeat("d",32),id);got!="authority_unavailable"{t.Fatal(got)}
 dir:=t.TempDir()
 self,e:=os.Executable();if e!=nil{t.Fatal(e)}
 cmd:=exec.Command(self,"--fixture-grandchild")
 cmd.Env=append(os.Environ(),"GMAG_CONTAIN_TEST_ROLE=grandchild","GMAG_CONTAIN_TEST_BARRIER="+dir)
 if e=a.configure(cmd);e!=nil{t.Fatal(e)}
 if e=cmd.Start();e!=nil{t.Fatal(e)}
 done:=make(chan error,1)
 go func(){done<-cmd.Wait()}()
 defer func(){
  _=os.WriteFile(filepath.Join(dir,"release"),nil,0600)
  select{case e:=<-done:if e!=nil{t.Error(e)};case <-time.After(30*time.Second):t.Error("fixture did not finish")}
 }()
 until:=time.Now().Add(5*time.Second)
 for {
  if _,e=os.Stat(filepath.Join(dir,"descendant-started"));e==nil{break}
  if time.Now().After(until){t.Fatal("child did not start")}
  time.Sleep(10*time.Millisecond)
 }
 if got:=observe();got!="matching_cgroup_populated_at_query"{t.Fatal(got)}
 if e=os.WriteFile(filepath.Join(dir,"release"),nil,0600);e!=nil{t.Fatal(e)}
 until=time.Now().Add(5*time.Second)
 for{
  if observe()=="matching_cgroup_empty_at_query"{break}
  if time.Now().After(until){t.Fatal("retained cgroup not observed empty")}
  time.Sleep(10*time.Millisecond)
 }
 if _,e=os.Stat(a.path);e!=nil{t.Fatal("observation removed the group",e)}
}
