package simprocess

import "golang.org/x/sys/windows"

// Report the state of a matching name with a private ACL only. An absent
// object is unknown, never proof that the original processes have exited.
func ObserveRetainedContainment(root,op string,expected ContainmentIdentity)string{
 if root!=""||!validOperation(op){return "identity_unverified"}
 if expected==(ContainmentIdentity{Kind:"windows-job-object-lifetime"}){return "unnamed_job_not_reopenable"}
 if expected.Kind!="windows-named-job-v1"||!validOperation(expected.ObjectNonce)||expected.BootID!=""||expected.Device!=""||expected.Inode!=""{return "identity_unverified"}
 job,e:=queryNamedJob(op,expected.ObjectNonce);if e!=nil{return "authority_unavailable"}
 defer windows.CloseHandle(job)
 a:=windowsAuthority{job:job}
 empty,e:=a.empty()
 if e!=nil||noJobLimits(job)!=nil{return "authority_unavailable"}
 if empty{return "matching_named_job_empty_at_query"}
 return "matching_named_job_populated_at_query"
}
