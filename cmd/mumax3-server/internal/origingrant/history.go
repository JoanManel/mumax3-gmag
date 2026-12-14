package origingrant

import (
 "context"
 "database/sql"
)

// HistoryEntry is an administrative read projection, not an authority receipt.
type HistoryEntry struct{
 Job string
 State State
 ExitStatus int
 DurationNS int64
 Interrupted bool
}

// History observes retained reservations in one read statement. No no-grant
// records, credentials, worker identity, diagnostics or internal DB paths.
// A diagnostic failure cannot mutate the ledger or latch a new fault.
func(l *Ledger) History(ctx context.Context,limit int)([]HistoryEntry,error){
 if limit<1||limit>100000{return nil,ErrState}
 l.mu.Lock();defer l.mu.Unlock()
 if l.closed||l.fault!=nil{return nil,ErrPersistence}
 rows,e:=l.conn.SQL.QueryContext(ctx,"SELECT job_path,job_key,state,exit_status,terminal_duration_ns,terminal_exit_code FROM grants WHERE job_path IS NOT NULL ORDER BY job_key LIMIT ?",limit+1)
 if e!=nil{return nil,e}
 defer rows.Close()
 out:=[]HistoryEntry{}
 for rows.Next(){
  var r HistoryEntry
  var key string
  var exit sql.NullInt64
  var terminalCode int64
  if e=rows.Scan(&r.Job,&key,&r.State,&exit,&r.DurationNS,&terminalCode);e!=nil{return nil,e}
  k,e:=jobKey(r.Job)
  if e!=nil||k!=key||len(r.Job)>1024||r.DurationNS<0||len(out)>=limit{return nil,ErrState}
  switch r.State{
  case Active,Uncertain,Sealed,Installing,Completed:
  default:return nil,ErrState
  }
  r.ExitStatus=-1
  if exit.Valid{
   if exit.Int64!=0&&exit.Int64!=1{return nil,ErrState}
   r.ExitStatus=int(exit.Int64)
  }
  if r.State==Completed&&r.ExitStatus<0{return nil,ErrState}
  r.Interrupted=terminalCode==abortStorageCode
  if terminalCode<0||terminalCode>abortStorageCode||r.Interrupted&&(r.ExitStatus!=1||r.State!=Completed&&r.State!=Sealed&&r.State!=Installing){return nil,ErrState}
  out=append(out,r)
 }
 if e=rows.Err();e!=nil{return nil,e}
 return out,nil
}
