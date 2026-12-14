package simprocess

import (
 "errors"
 "sync"
 "time"
)

var ErrOperatorAbort=errors.New("explicit operator abort; normal terminal evidence unavailable")

// AbortObservation is not a normal child exit or a release authorization.
// Issued means the native termination API returned success. TreeEmpty
// additionally requires the original held authority to verify empty and
// close successfully. Neither proves physical GPU availability.
type AbortObservation struct{
 Requested, Issued, TreeEmpty bool
 StartNS, DurationNS int64
}

// AbortControl holds a live, one-shot operation-specific authority. It is
// never reconstructed from a PID, cgroup name, or historical Job Object.
type AbortControl struct{
 mu sync.Mutex
 target authority
 record func()error
 used bool
 observation AbortObservation
 armedAt time.Time
}
func(c *AbortControl) arm(a authority,record func()error){
 if c==nil{return}
 c.mu.Lock();defer c.mu.Unlock()
 c.target=a;c.record=record;c.armedAt=time.Now()
}
func(c *AbortControl) disarm(){
 if c==nil{return}
 c.mu.Lock();defer c.mu.Unlock()
 c.target=nil;c.record=nil
}
func(c *AbortControl) Ready()bool{
 if c==nil{return false}
 c.mu.Lock();defer c.mu.Unlock()
 return c.target!=nil&&c.record!=nil&&!c.used
}
func(c *AbortControl) Observe()AbortObservation{
 if c==nil{return AbortObservation{}}
 c.mu.Lock();defer c.mu.Unlock()
 return c.observation
}
func(c *AbortControl) closedEmpty(){
 if c==nil{return}
 c.mu.Lock();defer c.mu.Unlock()
 if c.observation.Requested{
  c.observation.TreeEmpty=true
  c.observation.StartNS=c.armedAt.UnixNano()
  c.observation.DurationNS=int64(time.Since(c.armedAt))
 }
}

// Request records exclusive durable intent before any destructive native
// call. The same lock prevents authority close/reuse during the request.
// No retry, even after a failed intent or ambiguous termination call.
func(c *AbortControl) Request()error{
 if c==nil{return errors.New("operator abort disabled")}
 c.mu.Lock();defer c.mu.Unlock()
 if c.target==nil||c.record==nil||c.used{return errors.New("no live abort authority")}
 empty,e:=c.target.empty()
 if e!=nil||empty{return errors.New("active contained tree not confirmed")}
 c.used=true
 if e=c.record();e!=nil{return errors.New("abort intent not persisted")}
 c.observation.Requested=true
 if e=c.target.terminate();e!=nil{return errors.New("native termination not confirmed")}
 c.observation.Issued=true
 return nil
}
