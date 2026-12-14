package origingrant

import (
 "encoding/hex"
 "math"
 "strings"
 "time"
)

// TerminalEvidence is reported by the authenticated worker. The origin
// separately verifies the uploaded log; it cannot measure the remote child.
type TerminalEvidence struct {
 StartNS, DurationNS int64
 ExitCode int
 LogSHA256 string
 LogBytes int64
 Disposition string `json:",omitempty"`
}

const OperatorAbort = "operator_abort"

// Storage-only discriminant outside the unsigned 32-bit native exit-code
// range. Never expose it as an actual process exit or in a receipt.
const abortStorageCode int64 = 4294967296

func(e TerminalEvidence) Valid(exit int)bool{
 b,err:=hex.DecodeString(e.LogSHA256)
 if err!=nil||len(b)!=32||hex.EncodeToString(b)!=e.LogSHA256||e.StartNS<=0||e.DurationNS<=0||e.LogBytes<0{return false}
 if e.Disposition==OperatorAbort{return exit==1&&e.ExitCode==-1}
 return e.Disposition==""&&e.ExitCode>=0&&int64(e.ExitCode)<abortStorageCode&&((exit==0&&e.ExitCode==0)||(exit==1&&e.ExitCode>0))
}

// Shares projects exactly one start and (if successful) one completion
// charge per durable grant. Time is supplied by the origin, not the worker.
// Exponential decay includes downtime, without a periodic database writer.
func(l *Ledger) Shares(now time.Time,halfLife time.Duration)(map[string]float64,error){
 l.mu.Lock();defer l.mu.Unlock()
 if l.closed||l.fault!=nil{return nil,ErrPersistence}
 if halfLife<=0||now.UnixNano()<=0{return nil,ErrState}
 rows,e:=l.conn.SQL.Query("SELECT job_path,grant_ns,completed_ns,exit_status,terminal_duration_ns,terminal_log_sha256,state FROM grants WHERE job_path IS NOT NULL")
 if e!=nil{return nil,l.fail(e)}
 defer rows.Close()
 shares:=map[string]float64{}
 decay:=func(at int64)float64{
  age:=float64(now.UnixNano())-float64(at)
  if age<0{age=0}
  return math.Exp2(-age/float64(halfLife))
 }
 for rows.Next(){
  var job,digest string
  var start,complete,duration int64
  var exit *int
  var state State
  if e=rows.Scan(&job,&start,&complete,&exit,&duration,&digest,&state);e!=nil{return nil,l.fail(e)}
  user,_,ok:=strings.Cut(job,"/")
  if !ok||user==""||start<=0{return nil,l.fail(ErrState)}
  shares[user]+=decay(start)
  if state==Completed&&exit!=nil&&*exit==0&&digest!=""{
   if complete<=0||duration<=0{return nil,l.fail(ErrState)}
   shares[user]+=float64(duration/int64(time.Second))*decay(complete)
  }
 }
 if e=rows.Err();e!=nil{return nil,l.fail(e)}
 return shares,nil
}
