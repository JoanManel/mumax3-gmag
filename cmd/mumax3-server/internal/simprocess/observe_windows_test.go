package simprocess

import (
 "strings"
 "testing"
)

func TestContainedObserveUnnamedJobIsUnknown(t *testing.T){
 op:=strings.Repeat("a",32)
 id:=ContainmentIdentity{Kind:"windows-job-object-lifetime"}
 if got:=ObserveRetainedContainment("",op,id);got!="unnamed_job_not_reopenable"{t.Fatal(got)}
 if got:=ObserveRetainedContainment("arbitrary",op,id);got!="identity_unverified"{t.Fatal(got)}
 if got:=ObserveRetainedContainment("",op,ContainmentIdentity{Kind:"linux-cgroup-v2"});got!="identity_unverified"{t.Fatal(got)}
}
