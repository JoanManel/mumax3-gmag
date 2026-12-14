// Package origingrant is a durable reservation ledger, not a job scheduler.
// No network endpoint, requeue, or release authority is implemented here.
package origingrant

import (
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/mumax/3/cmd/mumax3-server/internal/localdb"
)

//go:embed schema.sql
var schema string

var (
	ErrIdentity=errors.New("invalid or conflicting origin request identity")
	ErrReserved=errors.New("job path already reserved")
	ErrState=errors.New("invalid origin grant transition")
	ErrPersistence=errors.New("origin grant store unavailable")
)

type State string
const (
	NoGrant State="no_grant"
	Active State="active"
	Uncertain State="uncertain"
	Completed State="completed"
	Sealed State="sealed"
	Installing State="installing"
)

type Request struct {
	OriginID, OperationID, Worker, GPU string
}

type Record struct {
	Request Request
	Job string
	State State
	ExitStatus int // -1 when no terminal disposition exists
	Diagnostic string
	HeartbeatNS int64
	Manifest Manifest
	Terminal TerminalEvidence
}

type Ledger struct {
	mu sync.Mutex
	conn *localdb.DB
	id string
	fault error
	closed bool
}

var gpuPattern=regexp.MustCompile("^GPU-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

func validID(s string)bool{
	b,e:=hex.DecodeString(s)
	return e==nil&&len(b)==16&&hex.EncodeToString(b)==s
}

func cleanText(s string)bool{
	return s!=""&&strings.TrimSpace(s)==s&&strings.IndexFunc(s,unicode.IsControl)<0
}

// Job is a canonical origin-relative path; it is not a host-dependent ID.
// Case folding is deliberately conservative across platforms, but does not
// prove filesystem identity. The caller must enforce root/path containment.
func jobKey(job string)(string,error){
	if path.Clean(job)!=job||strings.HasPrefix(job,"/")||!strings.HasSuffix(job,".mx3")||strings.ContainsAny(job,"\\%?#:<>|*\"")||strings.IndexFunc(job,unicode.IsControl)>=0{return "",ErrIdentity}
	parts:=strings.Split(job,"/")
	if len(parts)<2{return "",ErrIdentity}
	for _,p:=range parts{
		if !cleanText(p)||p=="."||p==".."||strings.HasSuffix(p,"."){return "",ErrIdentity}
	}
	return strings.ToLower(job),nil
}

func canonicalPaths(db,root string)(string,string,error){
	if !filepath.IsAbs(db)||!filepath.IsAbs(root){return "","",ErrIdentity}
	r,e:=filepath.EvalSymlinks(root);if e!=nil{return "","",e}
	info,e:=os.Stat(r);if e!=nil{return "","",e};if !info.IsDir(){return "","",ErrIdentity}
	parent,e:=filepath.EvalSymlinks(filepath.Dir(db));if e!=nil{return "","",e}
	db=filepath.Join(parent,filepath.Base(db))
	rel,e:=filepath.Rel(r,db)
	if e==nil&&rel!=".."&&!strings.HasPrefix(rel,".."+string(os.PathSeparator)){return "","",errors.New("database must be outside job root")}
	return db,r,nil
}

func open(db,root string,initialize bool)(*Ledger,error){
	db,root,e:=canonicalPaths(db,root);if e!=nil{return nil,e}
	conn,e:=localdb.Open(db,initialize);if e!=nil{return nil,fmt.Errorf("%w: %v",ErrPersistence,e)}
	ok:=false
	defer func(){if !ok{_ = conn.Close()}}()
	var id string
	if initialize{
		var random [16]byte
		if _,e=rand.Read(random[:]);e!=nil{return nil,e}
		id=hex.EncodeToString(random[:])
		tx,e:=conn.SQL.Begin();if e!=nil{return nil,e}
		defer tx.Rollback()
		if _,e=tx.Exec(schema);e!=nil{return nil,e}
		if _,e=tx.Exec("INSERT INTO origin_metadata VALUES(1,4,?,?)",id,root);e!=nil{return nil,e}
		if e=tx.Commit();e!=nil{return nil,e}
	}else{
		var version,count int
		var check,storedRoot string
		if e=conn.SQL.QueryRow("PRAGMA quick_check").Scan(&check);e!=nil||check!="ok"{return nil,fmt.Errorf("%w: integrity check %q: %v",ErrPersistence,check,e)}
		if e=conn.SQL.QueryRow("SELECT count(*) FROM origin_metadata").Scan(&count);e!=nil{return nil,e}
		if e=conn.SQL.QueryRow("SELECT version,origin_id,job_root FROM origin_metadata WHERE singleton=1").Scan(&version,&id,&storedRoot);e!=nil{return nil,e}
		if count!=1||version!=4||!validID(id)||storedRoot!=root{return nil,ErrIdentity}
		// All active reservations survive a restart and become uncertain.
		if _,e=conn.SQL.Exec("UPDATE grants SET state='uncertain',diagnostic='origin restarted before completion' WHERE state='active'");e!=nil{return nil,e}
	}
	ok=true
	return &Ledger{conn:conn,id:id},nil
}

func Initialize(db,root string)(*Ledger,error){return open(db,root,true)}
func Open(db,root string)(*Ledger,error){return open(db,root,false)}
func (l *Ledger) ID()string{return l.id}

func(l *Ledger) validate(req Request)error{
	if l.closed||l.fault!=nil{return ErrPersistence}
	if req.OriginID!=l.id||!validID(req.OperationID)||!cleanText(req.Worker)||!gpuPattern.MatchString(req.GPU){return ErrIdentity}
	return nil
}
func(l *Ledger) fail(e error)error{
	l.fault=fmt.Errorf("%w: %v",ErrPersistence,e)
	return l.fault
}

type queryer interface{QueryRow(string,...any)*sql.Row}

func lookup(q queryer,req Request)(Record,bool,error){
	var r Record
	r.Request=req
	r.ExitStatus=-1
	var worker,gpu string
	var job sql.NullString
	var exit sql.NullInt64
 var terminalCode int64
	e:=q.QueryRow("SELECT worker,gpu_uuid,job_path,state,exit_status,diagnostic,heartbeat_ns,manifest_sha256,manifest_files,manifest_bytes,terminal_start_ns,terminal_duration_ns,terminal_exit_code,terminal_log_sha256,terminal_log_bytes FROM grants WHERE operation_id=?",req.OperationID).Scan(&worker,&gpu,&job,&r.State,&exit,&r.Diagnostic,&r.HeartbeatNS,&r.Manifest.SHA256,&r.Manifest.Files,&r.Manifest.Bytes,&r.Terminal.StartNS,&r.Terminal.DurationNS,&terminalCode,&r.Terminal.LogSHA256,&r.Terminal.LogBytes)
	if e==sql.ErrNoRows{return Record{},false,nil}
	if e!=nil{return Record{},false,e}
	if worker!=req.Worker||gpu!=req.GPU{return Record{},false,ErrIdentity}
	r.Job=job.String
	if exit.Valid{r.ExitStatus=int(exit.Int64)}
 if terminalCode==abortStorageCode{
  r.Terminal.Disposition=OperatorAbort;r.Terminal.ExitCode=-1
  if !r.Terminal.Valid(r.ExitStatus){return Record{},false,ErrState}
 }else{
  if terminalCode<0||terminalCode>=abortStorageCode||int64(int(terminalCode))!=terminalCode{return Record{},false,ErrState}
  r.Terminal.ExitCode=int(terminalCode)
 }
	return r,true,nil
}

func(l *Ledger) Lookup(req Request)(Record,bool,error){
	l.mu.Lock();defer l.mu.Unlock()
	if e:=l.validate(req);e!=nil{return Record{},false,e}
	r,found,e:=lookup(l.conn.SQL,req)
	if e!=nil&&!errors.Is(e,ErrIdentity){e=l.fail(e)}
	return r,found,e
}

// Decide receives the native scheduler's candidate (empty only when it has
// verified no candidate). Replay never selects a different job. A reservation
// conflict is not recorded as a no-grant decision.
func(l *Ledger) Decide(req Request,candidate string)(Record,error){
	l.mu.Lock();defer l.mu.Unlock()
	if e:=l.validate(req);e!=nil{return Record{},e}
	tx,e:=l.conn.SQL.Begin();if e!=nil{return Record{},l.fail(e)}
	defer tx.Rollback()
	r,found,e:=lookup(tx,req)
	if e!=nil{if errors.Is(e,ErrIdentity){return Record{},e};return Record{},l.fail(e)}
	if found{return r,nil}
	var job,key any
	state:=NoGrant
	var grantNS int64
	if candidate!=""{
		k,e:=jobKey(candidate);if e!=nil{return Record{},e}
		var existing string
		e=tx.QueryRow("SELECT operation_id FROM grants WHERE job_key=?",k).Scan(&existing)
		if e==nil{return Record{},ErrReserved}
		if e!=sql.ErrNoRows{return Record{},l.fail(e)}
		job,key,state=candidate,k,Active
		grantNS=time.Now().UnixNano()
	}
	if _,e=tx.Exec("INSERT INTO grants(operation_id,worker,gpu_uuid,job_path,job_key,state,grant_ns) VALUES(?,?,?,?,?,?,?)",req.OperationID,req.Worker,req.GPU,job,key,state,grantNS);e!=nil{return Record{},l.fail(e)}
	if e=tx.Commit();e!=nil{return Record{},l.fail(e)}
	return Record{Request:req,Job:candidate,State:state,ExitStatus:-1},nil
}

// MarkUncertain does not release a path, even if the worker has disappeared.
func(l *Ledger) MarkUncertain(req Request,job,reason string)(Record,error){
	if !cleanText(reason){return Record{},ErrState}
	return l.transition(req,job,Uncertain,-1,reason)
}

// RecordCompletion is for a future trusted origin finalizer AFTER verifying
// terminal evidence. It does not itself verify process or publication facts.
// It cannot resolve uncertain records and never releases the reserved path.
func(l *Ledger) RecordCompletion(req Request,job string,exit int)(Record,error){
	if exit!=0&&exit!=1{return Record{},ErrState}
	return l.transition(req,job,Completed,exit,"")
}

func(l *Ledger) transition(req Request,job string,to State,exit int,reason string)(Record,error){
	l.mu.Lock();defer l.mu.Unlock()
	if e:=l.validate(req);e!=nil{return Record{},e}
	tx,e:=l.conn.SQL.Begin();if e!=nil{return Record{},l.fail(e)}
	defer tx.Rollback()
	r,found,e:=lookup(tx,req)
	if e!=nil{if errors.Is(e,ErrIdentity){return Record{},e};return Record{},l.fail(e)}
	if !found||r.Job==""||r.Job!=job{return Record{},ErrState}
	if r.State==to&&r.ExitStatus==exit{return r,nil}
	if r.State!=Active{return Record{},ErrState}
	var terminal any
	var completedNS int64
	if to==Completed{terminal=exit;completedNS=time.Now().UnixNano()}
	res,e:=tx.Exec("UPDATE grants SET state=?,exit_status=?,diagnostic=?,completed_ns=? WHERE operation_id=? AND state='active'",to,terminal,reason,completedNS,req.OperationID)
	if e!=nil{return Record{},l.fail(e)}
	n,e:=res.RowsAffected();if e!=nil||n!=1{return Record{},l.fail(fmt.Errorf("transition affected %d: %v",n,e))}
	if e=tx.Commit();e!=nil{return Record{},l.fail(e)}
	r.State,r.ExitStatus,r.Diagnostic=to,exit,reason
	return r,nil
}

func(l *Ledger) Close()error{
	l.mu.Lock();defer l.mu.Unlock()
	if l.closed{return ErrPersistence}
	l.closed=true
	return errors.Join(l.fault,l.conn.Close())
}

// Reservations returns a copy of the durable path reservations for queue
// projection. No-grant requests have no path. Errors must block selection.
func(l *Ledger) Reservations()(map[string]State,error){
	l.mu.Lock();defer l.mu.Unlock()
	if l.closed||l.fault!=nil{return nil,ErrPersistence}
	rows,e:=l.conn.SQL.Query("SELECT job_path,job_key,state FROM grants WHERE job_path IS NOT NULL")
	if e!=nil{return nil,l.fail(e)}
	defer rows.Close()
	out:=map[string]State{}
	for rows.Next(){
		var job,key string
		var state State
		if e=rows.Scan(&job,&key,&state);e!=nil{return nil,l.fail(e)}
		k,e:=jobKey(job)
		if e!=nil||k!=key||(state!=Active&&state!=Uncertain&&state!=Completed&&state!=Sealed&&state!=Installing){return nil,l.fail(ErrState)}
		if _,ok:=out[key];ok{return nil,l.fail(ErrState)}
		out[key]=state
	}
	if e=rows.Err();e!=nil{return nil,l.fail(e)}
	return out,nil
}

// PathKey applies the same conservative reservation identity as Decide.
func PathKey(job string)(string,error){return jobKey(job)}

type Manifest struct {
	SHA256 string
	Files, Bytes int64
}

func(m Manifest) valid()bool{
	b,e:=hex.DecodeString(m.SHA256)
	return e==nil&&len(b)==32&&hex.EncodeToString(b)==m.SHA256&&m.Files>=0&&m.Bytes>=0
}

// Heartbeat records origin receipt time, not worker time or a lease.
func(l *Ledger) Heartbeat(req Request)(Record,error){
	l.mu.Lock();defer l.mu.Unlock()
	if e:=l.validate(req);e!=nil{return Record{},e}
	tx,e:=l.conn.SQL.Begin();if e!=nil{return Record{},l.fail(e)}
	defer tx.Rollback()
	r,found,e:=lookup(tx,req)
	if e!=nil{if errors.Is(e,ErrIdentity){return Record{},e};return Record{},l.fail(e)}
	if !found||r.State!=Active{return Record{},ErrState}
	now:=time.Now().UnixNano()
	if now<r.HeartbeatNS{now=r.HeartbeatNS}
	if _,e=tx.Exec("UPDATE grants SET heartbeat_ns=? WHERE operation_id=?",now,req.OperationID);e!=nil{return Record{},l.fail(e)}
	if e=tx.Commit();e!=nil{return Record{},l.fail(e)}
	r.HeartbeatNS=now
	return r,nil
}

// Seal freezes the staged output; it is not completion or release authority.
func(l *Ledger) Seal(req Request,job string,exit int,manifest Manifest,evidence TerminalEvidence)(Record,error){
 if evidence.Disposition!=""{return Record{},ErrState}
 return l.seal(req,job,exit,manifest,evidence)
}

// SealAbort is a separate explicit disposition, never an ordinary child exit.
func(l *Ledger) SealAbort(req Request,job string,manifest Manifest,evidence TerminalEvidence)(Record,error){
 if evidence.Disposition!=OperatorAbort{return Record{},ErrState}
 return l.seal(req,job,1,manifest,evidence)
}
func(l *Ledger) seal(req Request,job string,exit int,manifest Manifest,evidence TerminalEvidence)(Record,error){
 if (exit!=0&&exit!=1)||!manifest.valid()||!evidence.Valid(exit){return Record{},ErrState}
 code:=int64(evidence.ExitCode)
 if evidence.Disposition==OperatorAbort{code=abortStorageCode}
	l.mu.Lock();defer l.mu.Unlock()
	if e:=l.validate(req);e!=nil{return Record{},e}
	tx,e:=l.conn.SQL.Begin();if e!=nil{return Record{},l.fail(e)}
	defer tx.Rollback()
	r,found,e:=lookup(tx,req)
	if e!=nil{if errors.Is(e,ErrIdentity){return Record{},e};return Record{},l.fail(e)}
	if !found||r.Job==""||r.Job!=job{return Record{},ErrState}
	if r.State==Sealed&&r.ExitStatus==exit&&r.Manifest==manifest&&r.Terminal==evidence{return r,nil}
	if r.State!=Active{return Record{},ErrState}
	res,e:=tx.Exec("UPDATE grants SET state='sealed',exit_status=?,manifest_sha256=?,manifest_files=?,manifest_bytes=?,terminal_start_ns=?,terminal_duration_ns=?,terminal_exit_code=?,terminal_log_sha256=?,terminal_log_bytes=? WHERE operation_id=? AND state='active'",exit,manifest.SHA256,manifest.Files,manifest.Bytes,evidence.StartNS,evidence.DurationNS,code,evidence.LogSHA256,evidence.LogBytes,req.OperationID)
	if e!=nil{return Record{},l.fail(e)}
	n,e:=res.RowsAffected();if e!=nil||n!=1{return Record{},l.fail(fmt.Errorf("seal affected %d: %v",n,e))}
	if e=tx.Commit();e!=nil{return Record{},l.fail(e)}
	r.State,r.ExitStatus,r.Manifest,r.Terminal=Sealed,exit,manifest,evidence
	return r,nil
}

// BeginPublication commits an intent for the immutable job-derived destination.
// FinishPublication is called only after verified installation. Neither grants
// worker GPU release; the caller must serialize with attempt file operations.
func(l *Ledger) BeginPublication(req Request,job string,manifest Manifest)(Record,error){
	return l.publicationTransition(req,job,manifest,Sealed,Installing)
}
func(l *Ledger) FinishPublication(req Request,job string,manifest Manifest)(Record,error){
	return l.publicationTransition(req,job,manifest,Installing,Completed)
}
func(l *Ledger) publicationTransition(req Request,job string,manifest Manifest,from,to State)(Record,error){
	l.mu.Lock();defer l.mu.Unlock()
	if e:=l.validate(req);e!=nil{return Record{},e}
	tx,e:=l.conn.SQL.Begin();if e!=nil{return Record{},l.fail(e)}
	defer tx.Rollback()
	r,found,e:=lookup(tx,req)
	if e!=nil{if errors.Is(e,ErrIdentity){return Record{},e};return Record{},l.fail(e)}
	if !found||r.Job!=job||!manifest.valid()||r.Manifest!=manifest{return Record{},ErrState}
	if r.State==to{return r,nil}
	if r.State!=from{return Record{},ErrState}
	var completedNS int64
	if to==Completed{completedNS=time.Now().UnixNano()}
	res,e:=tx.Exec("UPDATE grants SET state=?,completed_ns=? WHERE operation_id=? AND state=?",to,completedNS,req.OperationID,from)
	if e!=nil{return Record{},l.fail(e)}
	n,e:=res.RowsAffected();if e!=nil||n!=1{return Record{},l.fail(fmt.Errorf("publication affected %d: %v",n,e))}
	if e=tx.Commit();e!=nil{return Record{},l.fail(e)}
	r.State=to
	return r,nil
}
