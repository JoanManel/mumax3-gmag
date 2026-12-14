package main

// Protected origin is intentionally an isolated, loopback-only queue service.
// It exposes scoped simulator transport, but no legacy mutation or compute loop.

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/mumax/3/cmd/mumax3-server/internal/attemptfs"
	"github.com/mumax/3/cmd/mumax3-server/internal/browseraccess"
	"github.com/mumax/3/cmd/mumax3-server/internal/localdb"
	"github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

var (
	dashboardJobActions = flag.Bool("dashboard-job-actions",false,"Enable ordinary protected dashboard queue reload and frozen-input rerun")
	simulationGUIWorkers = flag.String("simulation-gui-workers","","Explicit comma-separated worker=IP:port TLS GUI endpoint mapping")
	trustedDashboardClients = flag.String("trusted-dashboard-clients","","Explicit comma-separated client CIDRs for ordinary read-only browser access")
	protectedCert = flag.String("protected-origin-cert","","External TLS certificate chain PEM")
	protectedKey = flag.String("protected-origin-key","","External TLS private key PEM")
	protectedBulkTimeout = flag.Duration("protected-origin-bulk-timeout",0,"Optional longer authenticated file/seal/publication I/O deadline")
	protectedIOTimeout = flag.Duration("protected-origin-io-timeout",30*time.Second,"Protected origin HTTP request I/O deadline")
	protectedDB = flag.String("protected-origin", "", "Experimental loopback-only protected origin database (absolute path)")
	protectedInit = flag.Bool("protected-origin-init", false, "Explicitly initialize a fresh protected root; requires verified legacy quiescence")
	protectedCredentials = flag.String("protected-origin-credentials", "", "Absolute external credential JSON file")
)

const rootMarker = ".gmag-origin.json"
const rootLock = ".gmag-origin.lock"

type rootBinding struct {
	Database string
	OriginID string
}
type originCredentials struct {
	Admin string
	Workers map[string]string
}
type protectedOrigin struct {
	ledger *origingrant.Ledger
	creds originCredentials
	files attemptfs.Store
	fileLocks sync.Map // operation ID -> *sync.Mutex
 observation sync.Mutex // at most one explicit re-verification per origin
 bulkTimeout time.Duration
 historyObservation sync.Mutex
 resultObservation sync.Mutex
 dashboardAccess *browseraccess.Access
 guiWorkers map[string]string
 dashboardJobActions bool
 jobAction sync.Mutex
}

func decodeOne(r io.Reader,dst any)error{
	d:=json.NewDecoder(r)
	d.DisallowUnknownFields()
	if err:=d.Decode(dst);err!=nil{return err}
	if err:=d.Decode(new(any));err!=io.EOF{return errors.New("extra JSON data")}
	return nil
}

func externalPath(root,p string)(string,error){
	if !filepath.IsAbs(p){return "",errors.New("absolute external path required")}
	parent,e:=filepath.EvalSymlinks(filepath.Dir(p));if e!=nil{return "",e}
	p=filepath.Join(parent,filepath.Base(p))
	if info,e:=os.Lstat(p);e==nil{
		if !info.Mode().IsRegular(){return "",errors.New("regular external file required")}
	}else if !os.IsNotExist(e){return "",e}
	rel,e:=filepath.Rel(root,p)
	if e==nil&&rel!=".."&&!strings.HasPrefix(rel,".."+string(os.PathSeparator)){return "",errors.New("state and credentials must be outside job root")}
	return p,nil
}
func validSecret(s string)bool{
	b,e:=hex.DecodeString(s)
	return e==nil&&len(b)==32&&hex.EncodeToString(b)==s
}
func readCredentials(root,p string)(originCredentials,error){
	var c originCredentials
	p,e:=externalPath(root,p);if e!=nil{return c,e}
	f,e:=os.Open(p);if e!=nil{return c,e};defer f.Close()
	if e=decodeOne(io.LimitReader(f,65537),&c);e!=nil{return c,errors.New("invalid credential configuration")}
	if !validSecret(c.Admin)||len(c.Workers)==0{return c,errors.New("invalid credential configuration")}
	seen:=map[string]bool{c.Admin:true}
	for worker,secret:=range c.Workers{
		if worker==""||strings.TrimSpace(worker)!=worker||strings.IndexFunc(worker,unicode.IsControl)>=0||!validSecret(secret)||seen[secret]{return c,errors.New("invalid or duplicate credential")}
		seen[secret]=true
	}
	return c,nil
}

// All modified server modes acquire the same root lock before opening a queue.
// The marker persists even after process exit. Never remove these files
// automatically. Unmodified older servers do not cooperate with this lock.
func acquireJobRoot()(*os.File,string,error){
	root,e:=os.Getwd();if e!=nil{return nil,"",e}
	root,e=filepath.EvalSymlinks(root);if e!=nil{return nil,"",e}
	f,e:=localdb.AcquireLock(filepath.Join(root,rootLock))
	return f,root,e
}
func rejectProtectedRoot(root string)error{
	_,e:=os.Lstat(filepath.Join(root,rootMarker))
	if e==nil{return errors.New("protected root cannot start in legacy mode")}
	if !os.IsNotExist(e){return e}
	return nil
}

func openProtected(root,dbPath,credentialPath string,initialize bool)(*protectedOrigin,error){
	dbPath,e:=externalPath(root,dbPath);if e!=nil{return nil,e}
	creds,e:=readCredentials(root,credentialPath);if e!=nil{return nil,e}
	marker:=filepath.Join(root,rootMarker)
	var l *origingrant.Ledger
	if initialize{
		// Install the fail-closed marker before creating the database.
		f,e:=os.OpenFile(marker,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600);if e!=nil{return nil,e}
		defer f.Close()
		if e=f.Sync();e!=nil{return nil,e}
		l,e=origingrant.Initialize(dbPath,root);if e!=nil{return nil,e}
		if e=json.NewEncoder(f).Encode(rootBinding{Database:dbPath,OriginID:l.ID()});e==nil{e=f.Sync()}
		if e!=nil{_ = l.Close();return nil,e}
	}else{
		info,e:=os.Lstat(marker);if e!=nil{return nil,e}
		if !info.Mode().IsRegular(){return nil,errors.New("invalid root marker")}
		f,e:=os.Open(marker);if e!=nil{return nil,e}
		var binding rootBinding
		e=decodeOne(io.LimitReader(f,65537),&binding);_ = f.Close()
		if e!=nil||binding.Database!=dbPath||binding.OriginID==""{return nil,errors.New("protected root binding mismatch")}
		l,e=origingrant.Open(dbPath,root);if e!=nil{return nil,e}
		if l.ID()!=binding.OriginID{_ = l.Close();return nil,errors.New("origin identity mismatch")}
	}
	stage:=dbPath+".attempts"
	if initialize{
		if e=os.Mkdir(stage,0700);e!=nil{_ = l.Close();return nil,e}
	}
	info,e:=os.Lstat(stage)
	if e!=nil||!info.IsDir()||info.Mode()&os.ModeSymlink!=0{_ = l.Close();return nil,errors.New("invalid or missing private attempt staging directory")}
	p:=&protectedOrigin{ledger:l,creds:creds,files:attemptfs.Store{InputRoot:root,StageRoot:stage}}
	WLock()
	e=p.reload()
	WUnlock()
	if e!=nil{_ = l.Close();return nil,e}
	return p,nil
}

// Reload reuses native Job/User records and selector, but scans conservatively:
// no following symlinks, no reading or interpreting legacy completion files.
// The output directory's existence excludes a job, regardless of its contents.
func(p *protectedOrigin) reload()error{
	reserved,e:=p.ledger.Reservations();if e!=nil{return e}
	entries,e:=os.ReadDir(".");if e!=nil{return e}
	shares,e:=p.ledger.Shares(time.Now(),*flag_halflife);if e!=nil{return e}
	next:=map[string]*User{}
	for _,entry:=range entries{
		if entry.Type()&os.ModeSymlink!=0{return errors.New("symlink in protected root")}
		if !entry.IsDir(){continue}
		name:=entry.Name()
		if strings.HasPrefix(name,".")||strings.HasSuffix(strings.ToLower(name),".out"){continue}
		u:=NewUser()
		u.FairShare=shares[name]
		e=filepath.WalkDir(name,func(native string,d os.DirEntry,err error)error{
			if err!=nil{return err}
			if d.Type()&os.ModeSymlink!=0{return errors.New("symlink in protected job tree")}
			if d.IsDir(){
				if native!=name&&(strings.HasPrefix(d.Name(),".")||strings.HasSuffix(strings.ToLower(d.Name()),".out")){return filepath.SkipDir}
				return nil
			}
			if !strings.HasSuffix(d.Name(),".mx3")||strings.HasPrefix(d.Name(),"."){return nil}
			info,e:=d.Info();if e!=nil{return e}
			if !info.Mode().IsRegular(){return errors.New("nonregular simulation input")}
			rel:=filepath.ToSlash(native)
			key,e:=origingrant.PathKey(rel);if e!=nil{return e}
			j:=&Job{ID:thisAddr+"/"+rel}
			// Cache only selection exclusion, not fabricated completion state.
			_,e=os.Lstat(filepath.FromSlash(strings.TrimSuffix(rel,".mx3")+".out"))
			if e==nil{j.Output=OutputDir(j.ID)}else if !os.IsNotExist(e){return e}
			if _,ok:=reserved[key];ok{j.Output=OutputDir(j.ID)}
			u.Jobs=append(u.Jobs,j)
			return nil
		})
		if e!=nil{return e}
		ordered:=joblist(u.Jobs)
		sort.Sort(&ordered)
		next[name]=u
	}
	Users=next
	return nil
}

type originRequest = origingrant.ClaimRequest
type originReply = origingrant.Reply

func(p *protectedOrigin) authenticate(r *http.Request)(string,bool,bool){
	h:=r.Header.Get("Authorization")
	if !strings.HasPrefix(h,"Bearer "){return "",false,false}
	token:=strings.TrimPrefix(h,"Bearer ")
	if subtle.ConstantTimeCompare([]byte(token),[]byte(p.creds.Admin))==1{return "",true,true}
	for worker,secret:=range p.creds.Workers{
		if subtle.ConstantTimeCompare([]byte(token),[]byte(secret))==1{return worker,false,true}
	}
	return "",false,false
}
func sendOrigin(w http.ResponseWriter,v any){
	w.Header().Set("Content-Type","application/json")
	w.Header().Set("Cache-Control","no-store")
	_ = json.NewEncoder(w).Encode(v)
}

func(p *protectedOrigin) ServeHTTP(w http.ResponseWriter,r *http.Request){
	// A separate handler (not DefaultServeMux) prevents legacy bypasses.
	switch r.URL.Path{
 case "/dashboard","/dashboard.js","/gmag/v1/dashboard-history","/gmag/v1/dashboard-results","/gmag/v1/dashboard-download","/gmag/v1/dashboard-reload","/gmag/v1/dashboard-rerun":p.serveDashboard(w,r);return
	case "/gmag/v1/grant","/gmag/v1/query","/gmag/v1/verify-publication","/gmag/v1/verify-pending-publication","/gmag/v1/verify-publication-large","/gmag/v1/verify-pending-publication-large","/gmag/v1/status","/gmag/v1/reload","/gmag/v1/heartbeat","/gmag/v1/seal","/gmag/v1/seal-abort","/gmag/v1/publish","/gmag/v1/worker-log",attemptfs.Route:
	default:http.NotFound(w,r);return
	}
	if r.Method!=http.MethodPost{http.Error(w,"POST required",405);return}
	worker,admin,ok:=p.authenticate(r)
	if !ok{http.Error(w,"unauthorized",401);return}
 // Extend only authenticated worker data routes, never headers, grants,
 // heartbeat, status or recovery observation. HTTP/1.1 native deadlines.
 if !admin&&p.bulkTimeout>0&&isBulkOriginRoute(r.URL.Path){
  ctl:=http.NewResponseController(w)
  deadline:=time.Now().Add(p.bulkTimeout)
  if e:=ctl.SetReadDeadline(deadline);e!=nil{http.Error(w,"bulk deadline unavailable",503);return}
  if e:=ctl.SetWriteDeadline(deadline);e!=nil{http.Error(w,"bulk deadline unavailable",503);return}
 }
 if r.URL.Path==attemptfs.Route||r.URL.Path=="/gmag/v1/worker-log"{
		if admin{http.Error(w,"worker credential required",403);return}
		p.serveFile(w,r,worker);return
	}
	if r.URL.Path=="/gmag/v1/verify-publication"||r.URL.Path=="/gmag/v1/verify-pending-publication"||r.URL.Path=="/gmag/v1/verify-publication-large"||r.URL.Path=="/gmag/v1/verify-pending-publication-large"{
  if admin{http.Error(w,"worker credential required",403);return}
  p.observePublication(w,r,worker);return
 }
	if r.URL.Path=="/gmag/v1/heartbeat"||r.URL.Path=="/gmag/v1/seal"||r.URL.Path=="/gmag/v1/seal-abort"||r.URL.Path=="/gmag/v1/publish"{
		if admin{http.Error(w,"worker credential required",403);return}
		p.serveTerminal(w,r,worker);return
	}
	WLock();defer WUnlock()
	if r.URL.Path=="/gmag/v1/status"{
		if _,e:=p.ledger.Reservations();e!=nil{http.Error(w,"origin unavailable",503);return}
		sendOrigin(w,originReply{OriginID:p.ledger.ID()});return
	}
	if r.URL.Path=="/gmag/v1/reload"{
		if !admin{http.Error(w,"administrator required",403);return}
		if e:=p.reload();e!=nil{http.Error(w,"reload failed",503);return}
		sendOrigin(w,originReply{OriginID:p.ledger.ID()});return
	}
	if admin{http.Error(w,"worker credential required",403);return}
	var in originRequest
	if e:=decodeOne(http.MaxBytesReader(w,r.Body,8192),&in);e!=nil{http.Error(w,"invalid request",400);return}
	req:=origingrant.Request{OriginID:in.OriginID,OperationID:in.OperationID,Worker:worker,GPU:in.GPU}
	rec,found,e:=p.ledger.Lookup(req)
	if e!=nil{p.replyError(w,e);return}
	if found||r.URL.Path=="/gmag/v1/query"{
		reply:=originReply{OriginID:p.ledger.ID(),Found:found}
		if found{reply.Record=&rec}
		sendOrigin(w,reply);return
	}
	// Rescan before each new decision. Native fair-share chooses the user;
	// its nextJobPtr chooses the job. No network I/O under this queue lock.
	if e=p.reload();e!=nil{http.Error(w,"queue unavailable",503);return}
	user:=nextUser()
	var candidate string
	if user!=""{
		u:=Users[user]
		candidate=u.Jobs[u.nextJobPtr()].LocalPath()
	}
	rec,e=p.ledger.Decide(req,candidate)
	if e!=nil{p.replyError(w,e);return}
	if rec.State==origingrant.Active&&user!=""{
		Users[user].giveJob(worker)
	}
	sendOrigin(w,originReply{OriginID:p.ledger.ID(),Found:true,Record:&rec})
}
func(p *protectedOrigin) replyError(w http.ResponseWriter,e error){
	if errors.Is(e,origingrant.ErrIdentity){http.Error(w,"request identity conflict",409);return}
	if errors.Is(e,origingrant.ErrReserved){http.Error(w,"reservation conflict",409);return}
	http.Error(w,"origin unavailable",503)
}

func isBulkOriginRoute(route string)bool{
 switch route{case attemptfs.Route,"/gmag/v1/worker-log","/gmag/v1/seal","/gmag/v1/seal-abort","/gmag/v1/publish":return true}
 return false
}

func runProtected(root string)error{
 host,port,e:=net.SplitHostPort(thisAddr)
 ip:=net.ParseIP(host)
 if e!=nil||ip==nil||ip.IsUnspecified()||port=="0"||!*flag_listenOnly||*protectedIOTimeout<=0{return errors.New("protected origin requires explicit IP -listen-only and positive I/O deadline")}
 if *protectedBulkTimeout<0||(*protectedBulkTimeout!=0&&*protectedBulkTimeout<*protectedIOTimeout){return errors.New("bulk deadline must be at least I/O deadline")}
 tlsEnabled:=*protectedCert!=""||*protectedKey!=""
 if !tlsEnabled&&!ip.IsLoopback(){return errors.New("protected origin TLS required outside loopback")}
 var tlsConfig *tls.Config
 if tlsEnabled{
  if *protectedCert==""||*protectedKey==""{return errors.New("complete origin TLS key pair required")}
  certPath,e:=externalPath(root,*protectedCert);if e!=nil{return e}
  keyPath,e:=externalPath(root,*protectedKey);if e!=nil{return e}
  pair,e:=tls.LoadX509KeyPair(certPath,keyPath);if e!=nil{return e}
  if pair.Leaf==nil{return errors.New("origin leaf certificate unavailable")}
  if e=pair.Leaf.VerifyHostname(host);e!=nil{return e}
  now:=time.Now()
  if now.Before(pair.Leaf.NotBefore)||now.After(pair.Leaf.NotAfter){return errors.New("origin certificate outside validity")}
  tlsConfig=&tls.Config{MinVersion:tls.VersionTLS13,Certificates:[]tls.Certificate{pair}}
 }
 if *flag_halflife<100*time.Millisecond{return errors.New("invalid share decay half-life")}
 dashboardAccess,e:=browseraccess.New(*trustedDashboardClients);if e!=nil{return e}
 // Validate mapping against configured worker credentials before touching DB.
 var guiWorkers map[string]string
 if *simulationGUIWorkers!=""{
  creds,ce:=readCredentials(root,*protectedCredentials);if ce!=nil{return ce}
  guiWorkers,e=parseGUIWorkers(*simulationGUIWorkers,creds.Workers,thisAddr);if e!=nil{return e}
 }
 p,e:=openProtected(root,*protectedDB,*protectedCredentials,*protectedInit);if e!=nil{return e}
 defer p.ledger.Close()
 p.bulkTimeout=*protectedBulkTimeout
 p.dashboardAccess=dashboardAccess
 p.dashboardJobActions=*dashboardJobActions
 p.guiWorkers=guiWorkers
 for worker:=range guiWorkers{if p.creds.Workers[worker]==""{return errors.New("GUI worker mapping changed during startup")}}
 server:=&http.Server{Addr:thisAddr,Handler:p,ReadHeaderTimeout:5*time.Second,ReadTimeout:*protectedIOTimeout,WriteTimeout:*protectedIOTimeout,IdleTimeout:30*time.Second,TLSConfig:tlsConfig,TLSNextProto:map[string]func(*http.Server,*tls.Conn,http.Handler){}}
 fmt.Println("protected origin listening",thisAddr,"TLS",tlsEnabled)
 if tlsEnabled{return server.ListenAndServeTLS("","")}
 return server.ListenAndServe()
}

func(p *protectedOrigin) serveFile(w http.ResponseWriter,r *http.Request,worker string){
	req:=origingrant.Request{OriginID:r.Header.Get(attemptfs.OriginHeader),OperationID:r.Header.Get(attemptfs.OperationHeader),GPU:r.Header.Get(attemptfs.GPUHeader),Worker:worker}
	rec,found,e:=p.ledger.Lookup(req)
	if e!=nil{p.replyError(w,e);return}
	if !found||rec.State!=origingrant.Active{http.Error(w,"active grant required",409);return}
	// Recheck after acquiring the per-attempt lock. No global queue lock is
	// held while streaming results. Future finalization must share this lock.
	v,_:=p.fileLocks.LoadOrStore(req.OperationID,&sync.Mutex{})
	lock:=v.(*sync.Mutex)
	lock.Lock();defer lock.Unlock()
	rec,found,e=p.ledger.Lookup(req)
	if e!=nil{p.replyError(w,e);return}
	if !found||rec.State!=origingrant.Active{http.Error(w,"active grant required",409);return}
	if r.URL.Path=="/gmag/v1/worker-log"{
		if r.URL.RawQuery!=""{http.Error(w,"invalid log request",400);return}
		dirty,err:=p.files.WriteWorkerLog(req.OperationID,r.Body,r.ContentLength)
		if err==nil{return}
		if dirty{_,markErr:=p.ledger.MarkUncertain(req,rec.Job,"worker log upload failed");if markErr!=nil{p.replyError(w,markErr);return}}
		http.Error(w,"worker log upload incomplete",503);return
	}
	q,e:=url.ParseQuery(r.URL.RawQuery)
	if e!=nil{http.Error(w,"invalid file request",400);return}
	for k,values:=range q{
		if (k!="action"&&k!="path"&&k!="size")||len(values)!=1{http.Error(w,"invalid file request",400);return}
	}
	if q.Get("action")==""{http.Error(w,"invalid file request",400);return}
	w.Header().Set("Cache-Control","no-store")
	dirty,e:=p.files.Do(w,r,rec.Job,req.OperationID,q.Get("action"),q.Get("path"),q.Get("size"))
	if e==nil{return}
	if dirty{
		_,markErr:=p.ledger.MarkUncertain(req,rec.Job,"attempt file mutation failed")
		if markErr!=nil{http.Error(w,"attempt persistence unavailable",503);return}
		http.Error(w,"attempt write uncertain",503);return
	}
	switch{
	case errors.Is(e,attemptfs.ErrScope):http.Error(w,"file operation outside scope",403)
	case errors.Is(e,attemptfs.ErrConflict):http.Error(w,"attempt file conflict",409)
	case os.IsNotExist(e):http.Error(w,"file not found",404)
	default:http.Error(w,"attempt file operation failed",500)
	}
}

type terminalRequest = origingrant.TerminalRequest

func(p *protectedOrigin) serveTerminal(w http.ResponseWriter,r *http.Request,worker string){
	var in terminalRequest
	if e:=decodeOne(http.MaxBytesReader(w,r.Body,8192),&in);e!=nil{http.Error(w,"invalid request",400);return}
 abortSeal:=r.URL.Path=="/gmag/v1/seal-abort"
 seal:=r.URL.Path=="/gmag/v1/seal"||abortSeal
 if seal&&(in.ExitStatus==nil||in.Evidence==nil||!in.Evidence.Valid(*in.ExitStatus)||abortSeal!=(in.Evidence.Disposition==origingrant.OperatorAbort))||!seal&&(in.ExitStatus!=nil||in.Evidence!=nil){
		http.Error(w,"invalid exit report",400);return
	}
	req:=origingrant.Request{OriginID:in.OriginID,OperationID:in.OperationID,Worker:worker,GPU:in.GPU}
 // Heartbeat only updates an active ledger row transactionally. It does
 // not touch staging and must not wait behind multi-GiB file I/O. The
 // ledger serializes it against Seal/MarkUncertain and rejects nonactive.
 if r.URL.Path=="/gmag/v1/heartbeat"{
  rec,e:=p.ledger.Heartbeat(req)
  if e!=nil{if errors.Is(e,origingrant.ErrState){http.Error(w,"active grant required",409)}else{p.replyError(w,e)};return}
  sendOrigin(w,originReply{OriginID:p.ledger.ID(),Found:true,Record:&rec});return
 }
	rec,found,e:=p.ledger.Lookup(req)
	if e!=nil{p.replyError(w,e);return}
	if !found{http.Error(w,"unknown grant",409);return}
	v,_:=p.fileLocks.LoadOrStore(req.OperationID,&sync.Mutex{})
	lock:=v.(*sync.Mutex)
	lock.Lock();defer lock.Unlock()
	rec,found,e=p.ledger.Lookup(req)
	if e!=nil{p.replyError(w,e);return}
	if !found{http.Error(w,"unknown grant",409);return}
	if r.URL.Path=="/gmag/v1/publish"{
		if rec.State!=origingrant.Sealed&&rec.State!=origingrant.Installing&&rec.State!=origingrant.Completed{http.Error(w,"sealed grant required",409);return}
		rec,e=p.files.Publish(p.ledger,rec)
		if e!=nil{http.Error(w,"publication incomplete; evidence retained",503);return}
		sendOrigin(w,originReply{OriginID:p.ledger.ID(),Found:true,Record:&rec});return
	}
	if seal&&rec.State==origingrant.Sealed{
		if rec.ExitStatus!=*in.ExitStatus||rec.Terminal!=*in.Evidence{http.Error(w,"conflicting seal",409);return}
		sendOrigin(w,originReply{OriginID:p.ledger.ID(),Found:true,Record:&rec});return
	}
	if rec.State!=origingrant.Active{http.Error(w,"active grant required",409);return}
	if !seal{
		rec,e=p.ledger.Heartbeat(req)
	}else{
		err:=p.files.VerifyWorkerLog(req.OperationID,*in.Evidence)
		if err==nil{err=p.files.BindInputs(rec)}
		var manifest origingrant.Manifest
		if err==nil{manifest,err=p.files.Manifest(rec.Job,req.OperationID)}
		if err!=nil{
			_,markErr:=p.ledger.MarkUncertain(req,rec.Job,"staged manifest verification failed")
			if markErr!=nil{p.replyError(w,markErr);return}
			http.Error(w,"staged output uncertain",503);return
		}
  if abortSeal{rec,e=p.ledger.SealAbort(req,rec.Job,manifest,*in.Evidence)}else{rec,e=p.ledger.Seal(req,rec.Job,*in.ExitStatus,manifest,*in.Evidence)}
	}
	if e!=nil{p.replyError(w,e);return}
	sendOrigin(w,originReply{OriginID:p.ledger.ID(),Found:true,Record:&rec})
}

 // An explicitly requested observation, never a publication replay.
 func(p *protectedOrigin) observePublication(w http.ResponseWriter,r *http.Request,worker string){
  if r.URL.RawQuery!=""{http.Error(w,"query not allowed",400);return}
  var in originRequest
  if e:=decodeOne(http.MaxBytesReader(w,r.Body,8192),&in);e!=nil{http.Error(w,"invalid request",400);return}
  req:=origingrant.Request{OriginID:in.OriginID,OperationID:in.OperationID,Worker:worker,GPU:in.GPU}
  rec,found,e:=p.ledger.Lookup(req)
  if e!=nil{p.replyError(w,e);return}
  pending:=r.URL.Path=="/gmag/v1/verify-pending-publication"||r.URL.Path=="/gmag/v1/verify-pending-publication-large"
  large:=strings.HasSuffix(r.URL.Path,"-large")
  if large&&p.bulkTimeout<=0{http.Error(w,"large verification disabled",403);return}
  if !found||(!pending&&rec.State!=origingrant.Completed)||(pending&&rec.State!=origingrant.Sealed&&rec.State!=origingrant.Installing){http.Error(w,"publication state not eligible",409);return}
  if !p.observation.TryLock(){http.Error(w,"observation busy",503);return}
  defer p.observation.Unlock()
  v,_:=p.fileLocks.LoadOrStore(req.OperationID,&sync.Mutex{})
  lock:=v.(*sync.Mutex)
  if !lock.TryLock(){http.Error(w,"attempt busy",503);return}
  defer lock.Unlock()
  current,found,e:=p.ledger.Lookup(req)
  if e!=nil{p.replyError(w,e);return}
  if !found||current!=rec{http.Error(w,"record changed",409);return}
  timeout:=5*time.Second
  if large{
   timeout=min(p.bulkTimeout,2*time.Hour)
   // Body is already authenticated and decoded. Only this response
   // deadline is extended, never the default header/read budget.
   if e=http.NewResponseController(w).SetWriteDeadline(time.Now().Add(timeout+time.Second));e!=nil{http.Error(w,"large deadline unavailable",503);return}
  }
  ctx,cancel:=context.WithTimeout(r.Context(),timeout);defer cancel()
  if large{
   if pending{e=p.files.ObservePendingPublicationLarge(ctx,rec)}else{e=p.files.ObserveCompletedLarge(ctx,rec)}
  }else if pending{e=p.files.ObservePendingPublication(ctx,rec)}else{e=p.files.ObserveCompleted(ctx,rec)}
  if e!=nil{http.Error(w,"publication not verified",503);return}
  current,found,e=p.ledger.Lookup(req)
  if e!=nil{p.replyError(w,e);return}
  if !found||current!=rec||ctx.Err()!=nil{http.Error(w,"observation invalidated",503);return}
  sendOrigin(w,originReply{OriginID:p.ledger.ID(),Found:true,Record:&rec})
 }
