package simprocess

// The existing unnamed Job Object has no durable reopenable identity.
// Neither an absent PID nor an absent object is proof of empty containment.
func ObserveRetainedContainment(root,op string,expected ContainmentIdentity)string{
 if root!=""||!validOperation(op)||expected!=(ContainmentIdentity{Kind:"windows-job-object-lifetime"}){return "identity_unverified"}
 return "unnamed_job_not_reopenable"
}
