package origingrant

import "database/sql"

// LookupHistoryJob resolves an exact job for the origin administrator.
// Never expose this internal record directly to a browser.
func(l *Ledger) LookupHistoryJob(job string)(Record,bool,error){
 key,e:=jobKey(job);if e!=nil{return Record{},false,e}
 l.mu.Lock();defer l.mu.Unlock()
 if l.closed||l.fault!=nil{return Record{},false,ErrPersistence}
 req:=Request{OriginID:l.id}
 var stored string
 e=l.conn.SQL.QueryRow("SELECT operation_id,worker,gpu_uuid,job_path FROM grants WHERE job_key=?",key).Scan(&req.OperationID,&req.Worker,&req.GPU,&stored)
 if e==sql.ErrNoRows{return Record{},false,nil}
 if e!=nil{return Record{},false,e}
 if stored!=job{return Record{},false,ErrIdentity}
 if e=l.validate(req);e!=nil{return Record{},false,e}
 return lookup(l.conn.SQL,req)
}
