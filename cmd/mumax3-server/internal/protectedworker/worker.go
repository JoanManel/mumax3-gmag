// Package protectedworker integrates one protected grant with the existing
// GPU admission manager, simulator process and origin publication protocol.
// It is not a scheduler or automatic recovery/release authority.
package protectedworker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/mumax/3/cmd/mumax3-server/internal/attemptfs"
	"github.com/mumax/3/cmd/mumax3-server/internal/gpubinding"
	"github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
	"github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
	"github.com/mumax/3/cmd/mumax3-server/internal/peertransport"
	"github.com/mumax/3/cmd/mumax3-server/internal/simprocess"
)

type Config struct {
	Origin, OriginID, Worker, Credential string
	CAPEM []byte
	Executable, WorkDir, SpoolDir, GUI, Cache string
	ParentEnv []string
	Contain bool
 GUIViews *SimulationViews
 OperatorKill bool
	CgroupRoot string
	RequestTimeout, HeartbeatInterval time.Duration
 BulkTimeout time.Duration // zero inherits RequestTimeout
}

type Result struct {
	Token gpucontrol.Token
	NoGrant bool
	Child simprocess.Result
	LogPath, ReportPath, ReceiptPath string
	Published bool
	Released bool
 Interrupted bool
	Receipt origingrant.Record
}

type peerDescriptor struct {
	Protocol, Address, OriginID, Worker string
	Scheme, TrustSHA256 string
}
type report struct {
	Version int
	Peer peerDescriptor
	Request origingrant.Request
	Job string
	Child simprocess.Result
	LogSHA256 string
	LogBytes int64
}

func validHex(s string,n int)bool{
	b,e:=hex.DecodeString(s)
	return e==nil&&len(b)==n&&hex.EncodeToString(b)==s
}

func(c Config) bulkTimeout()time.Duration{
 if c.BulkTimeout>0{return c.BulkTimeout};return c.RequestTimeout
}

func CheckConfig(cfg Config)error{
 if cfg.OperatorKill&&(!cfg.Contain||cfg.GUIViews==nil){return errors.New("operator kill requires contained simulation GUI")}

 if cfg.Contain&&((cfg.GUI!=""&&cfg.GUI!=simprocess.LoopbackGUI)||(cfg.GUI==simprocess.LoopbackGUI)!=(cfg.GUIViews!=nil)){return errors.New("invalid contained simulation GUI policy")}
	if _,tr,e:=peertransport.New(cfg.Origin,cfg.CAPEM);e!=nil{return e}else{tr.CloseIdleConnections()}
	if !validHex(cfg.OriginID,16)||!validHex(cfg.Credential,32)||cfg.Worker==""||
		strings.TrimSpace(cfg.Worker)!=cfg.Worker||strings.IndexFunc(cfg.Worker,unicode.IsControl)>=0||
		cfg.RequestTimeout<=0||cfg.BulkTimeout<0||(cfg.BulkTimeout!=0&&cfg.BulkTimeout<cfg.RequestTimeout)||cfg.HeartbeatInterval<=0||!filepath.IsAbs(cfg.Executable)||
		!filepath.IsAbs(cfg.WorkDir)||!filepath.IsAbs(cfg.SpoolDir){
		return errors.New("invalid protected worker configuration")
	}
	for _,dir:=range []string{cfg.WorkDir,cfg.SpoolDir}{
		info,e:=os.Stat(dir);if e!=nil{return e}
		if !info.IsDir(){return errors.New("worker directory required")}
	}
	return nil
}

func validate(cfg Config,b gpubinding.Binding)([]string,error){
 if e:=CheckConfig(cfg);e!=nil{return nil,e}
 return b.ChildEnv(cfg.ParentEnv)
}

type client struct {
	cfg Config
	http *http.Client
	scheme string
}

// Copy the client, not the shared transport. Recovery observations continue
// using their own bounded callContext client and never inherit this budget.
func(c client) bulkClient()*http.Client{
 h:=*c.http;h.Timeout=c.cfg.bulkTimeout();return &h
}

func(c client) call(route string,req origingrant.Request,exit *int,evidence ...origingrant.TerminalEvidence)(origingrant.Record,error){
 if route=="seal"||route=="seal-abort"||route=="publish"{c.http=c.bulkClient()}
 return c.callContext(context.Background(),route,req,exit,evidence...)
}
func(c client) callContext(ctx context.Context,route string,req origingrant.Request,exit *int,evidence ...origingrant.TerminalEvidence)(origingrant.Record,error){
	var out origingrant.Reply
	in:=origingrant.TerminalRequest{OriginID:req.OriginID,OperationID:req.OperationID,GPU:req.GPU,ExitStatus:exit}
	if len(evidence)==1{in.Evidence=&evidence[0]}
	body,e:=json.Marshal(in)
	if e!=nil{return origingrant.Record{},e}
	// Grant/query have a smaller strict wire schema without ExitStatus.
	if route=="grant"||route=="query"||route=="verify-publication"||route=="verify-pending-publication"||route=="verify-publication-large"||route=="verify-pending-publication-large"{
		body,e=json.Marshal(origingrant.ClaimRequest{OriginID:req.OriginID,OperationID:req.OperationID,GPU:req.GPU})
		if e!=nil{return origingrant.Record{},e}
	}
	u:=url.URL{Scheme:c.scheme,Host:c.cfg.Origin,Path:"/gmag/v1/"+route}
	r,e:=http.NewRequestWithContext(ctx,http.MethodPost,u.String(),bytes.NewReader(body))
	if e!=nil{return origingrant.Record{},e}
	r.Header.Set("Authorization","Bearer "+c.cfg.Credential)
	r.Header.Set("Content-Type","application/json")
	resp,e:=c.http.Do(r)
	if e!=nil{return origingrant.Record{},e}
	defer resp.Body.Close()
	if resp.StatusCode!=200{return origingrant.Record{},fmt.Errorf("protected %s HTTP %d",route,resp.StatusCode)}
	if resp.ContentLength<0&&len(resp.TransferEncoding)==0{return origingrant.Record{},errors.New("unframed protected response")}
	data,e:=io.ReadAll(io.LimitReader(resp.Body,65537))
	if e!=nil{return origingrant.Record{},e}
	if len(data)>65536{return origingrant.Record{},errors.New("oversized protected response")}
	d:=json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if e=d.Decode(&out);e!=nil{return origingrant.Record{},errors.New("invalid protected response")}
	if e=d.Decode(new(any));e!=io.EOF{return origingrant.Record{},errors.New("extra protected response data")}
	if out.OriginID!=req.OriginID||!out.Found||out.Record==nil||out.Record.Request!=req{
		return origingrant.Record{},errors.New("protected response identity mismatch")
	}
	return *out.Record,nil
}

func noGrant(r origingrant.Record)bool{
	return r.State==origingrant.NoGrant&&r.Job==""&&r.ExitStatus==-1&&r.HeartbeatNS==0&&r.Diagnostic==""&&r.Manifest==(origingrant.Manifest{})&&r.Terminal==(origingrant.TerminalEvidence{})
}
func active(r origingrant.Record,job string)bool{
	return r.State==origingrant.Active&&r.Job==job&&r.ExitStatus==-1&&r.Diagnostic==""&&r.Manifest==(origingrant.Manifest{})
}
func sealed(r origingrant.Record,job string,exit int)bool{
	return r.State==origingrant.Sealed&&r.Job==job&&r.ExitStatus==exit&&r.HeartbeatNS>0&&r.Diagnostic==""&&
		validHex(r.Manifest.SHA256,32)&&r.Manifest.Files>=0&&r.Manifest.Bytes>=0
}

// RunOnce is synchronous and never kills a child on disable or heartbeat loss.
// Uncontained diagnostic mode retains Finishing. Contained mode can complete
// only after kernel tree quiescence and verified publication.
func RunOnce(m *gpucontrol.DurableManager,b gpubinding.Binding,cfg Config)(result Result,err error){
	result.Child.ExitCode=-1
	if m==nil{return result,errors.New("manager required")}
	env,err:=validate(cfg,b)
	if err!=nil{return result,err}
	if cfg.Contain{if err=simprocess.CheckContainment(cfg.CgroupRoot);err!=nil{return result,err}}else if cfg.CgroupRoot!=""{return result,errors.New("cgroup parent requires contained mode")}
	var matches bool
	for _,s:=range m.Snapshot(){if s.Identity.UUID==b.UUID&&s.Identity.Slot==b.Slot{matches=true;break}}
	if !matches{return result,gpucontrol.ErrIdentity}
	scheme,tr,err:=peertransport.New(cfg.Origin,cfg.CAPEM)
	if err!=nil{return result,err}
	defer tr.CloseIdleConnections()
	peer:=peerDescriptor{Protocol:"protected-v1",Address:cfg.Origin,OriginID:cfg.OriginID,Worker:cfg.Worker,Scheme:scheme,TrustSHA256:peertransport.Digest(cfg.CAPEM)}
	peerJSON,err:=json.Marshal(peer)
	if err!=nil{return result,err}
	c:=client{cfg:cfg,scheme:scheme,http:peertransport.Client(tr,cfg.RequestTimeout)}
	token,err:=m.BeginClaim(b.UUID,string(peerJSON))
	if err!=nil{return result,err}
	result.Token=token
	req:=origingrant.Request{OriginID:cfg.OriginID,OperationID:token.OperationID,Worker:cfg.Worker,GPU:b.UUID}
	grant,err:=c.call("grant",req,nil)
	if err!=nil{return result,errors.Join(err,m.ResolveClaim(token,gpucontrol.Ambiguous,""))}
	if noGrant(grant){
		err=m.ResolveClaim(token,gpucontrol.NoGrant,"")
		result.NoGrant=err==nil
		return result,err
	}
	_,_,scopeErr:=attemptfs.Scope(grant.Job,"prepare","")
	if !active(grant,grant.Job)||grant.HeartbeatNS!=0||scopeErr!=nil{
		return result,errors.Join(errors.New("invalid protected grant disposition"),m.ResolveClaim(token,gpucontrol.Ambiguous,""))
	}
	if err=m.ResolveClaim(token,gpucontrol.Granted,grant.Job);err!=nil{return result,err}
 var abort *simprocess.AbortControl
 if cfg.OperatorKill{abort=&simprocess.AbortControl{}}
	defer func(){
		if err!=nil{
			// Do not persist arbitrary HTTP response bodies or credentials.
			diagnostic:="protected worker attempt incomplete"
            if abort.Observe().Requested{diagnostic="operator abort: retained operation requires reconciliation"}
			err=errors.Join(err,m.MarkUncertain(token,diagnostic))
		}
	}()
	if err=m.Start(token);err!=nil{return result,err}
	prefix:=filepath.Join(cfg.SpoolDir,token.OperationID)
	f,err:=os.OpenFile(prefix+".log",os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600)
	if err!=nil{return result,err}
	result.LogPath=f.Name()
	defer func(){if f!=nil{err=errors.Join(err,f.Sync(),f.Close())}}()
 var reportGUI func(string)error
 closeGUI:=func(){}
 if cfg.GUIViews!=nil{
  reportGUI,closeGUI=cfg.GUIViews.open(token,grant.Job)
  defer closeGUI()
  cfg.GUIViews.setAbort(token,abort)
 }
	proxy,err:=attemptfs.Start(context.Background(),attemptfs.Config{
		Origin:cfg.Origin,OriginID:cfg.OriginID,OperationID:token.OperationID,GPU:b.UUID,
		Credential:cfg.Credential,Job:grant.Job,Timeout:cfg.bulkTimeout(),CAPEM:cfg.CAPEM,ReportGUI:reportGUI,
	})
	if err!=nil{return result,err}
	proxyClosed:=false
	closeProxy:=func()error{
		if proxyClosed{return nil}
		proxyClosed=true
		ctx,cancel:=context.WithTimeout(context.Background(),cfg.bulkTimeout())
		defer cancel()
		return proxy.Shutdown(ctx)
	}
	defer func(){err=errors.Join(err,closeProxy())}()
	heartbeat:=func()error{
		r,e:=c.call("heartbeat",req,nil)
		if e!=nil{return e}
		if !active(r,grant.Job)||r.HeartbeatNS<=0{return errors.New("invalid heartbeat receipt")}
		return nil
	}
	if err=heartbeat();err!=nil{return result,err}
	stop:=make(chan struct{})
	joined:=make(chan error,1)
	go func(){
		ticker:=time.NewTicker(cfg.HeartbeatInterval)
		defer ticker.Stop()
		for{
			select{
			case <-stop:joined<-nil;return
			case <-ticker.C:
				if e:=heartbeat();e!=nil{joined<-e;return}
			}
		}
	}()
	var containment *containmentIntent
 if cfg.Contain{
  beforeGate:=func(native simprocess.ContainmentIdentity)error{
   snapshot:=m.ObserveRecovery()
   intent,e:=newContainmentIntent(snapshot,token,peer,grant.Job,native)
   if e!=nil{return e}
   if e=writeContainment(cfg.SpoolDir,token.OperationID+".containment-start.json",intent);e!=nil{return e}
   containment=&intent
   return nil
  }
  if abort==nil{
   result.Child,err=simprocess.RunContainedWithEvidenceAndExit(cfg.CgroupRoot,token.OperationID,cfg.Executable,cfg.WorkDir,cfg.GUI,cfg.Cache,proxy.InputURL(),env,f,beforeGate,closeGUI)
  }else{
   result.Child,err=simprocess.RunContainedWithOperatorAbort(cfg.CgroupRoot,token.OperationID,cfg.Executable,cfg.WorkDir,cfg.GUI,cfg.Cache,proxy.InputURL(),env,f,beforeGate,closeGUI,abort,func()error{
    if containment==nil{return errors.New("missing containment intent")}
    return writeContainment(cfg.SpoolDir,token.OperationID+".abort-intent.json",operatorAbortIntent{Version:1,Intent:*containment,RequestedAt:time.Now().UTC()})
   })
  }
	}else{
		result.Child,err=simprocess.Run(cfg.Executable,cfg.WorkDir,cfg.GUI,cfg.Cache,proxy.InputURL(),env,f)
	}
 closeGUI()
	close(stop)
	hbErr:=<-joined
	closeErr:=closeProxy()
	logErr:=errors.Join(f.Sync(),f.Close())
	f=nil
 childErr:=err
 if observation:=abort.Observe();observation.Requested{
  result.Interrupted=true
  if containment==nil{return result,errors.New("missing abort containment evidence")}
  persistErr:=writeContainment(cfg.SpoolDir,token.OperationID+".abort-observation.json",operatorAbortObservation{Version:1,Intent:*containment,Observation:observation,ObservedAt:time.Now().UTC()})
  // Never reuse the normal child report or its recovery evidence for a kill.
  if !errors.Is(childErr,simprocess.ErrOperatorAbort)||!observation.Issued||!observation.TreeEmpty||observation.StartNS<=0||observation.DurationNS<=0{
   return result,errors.Join(childErr,persistErr,errors.New("operator abort not verified"))
  }
  if e:=errors.Join(persistErr,hbErr,closeErr,logErr,proxy.Err());e!=nil{return result,e}
  return finalizeOperatorAbort(m,c,cfg,result,*containment,req,grant.Job,observation)
 }
	if childErr==nil{err=m.Finish(token)}
	// Keep the report even when a heartbeat or a transport request failed.
	var evidence origingrant.TerminalEvidence
	if logErr==nil&&!result.Child.StartedAt.IsZero(){
		var h string
		var n int64
		h,n,logErr=hashFile(result.LogPath)
		if logErr==nil{
			evidence=origingrant.TerminalEvidence{StartNS:result.Child.StartedAt.UnixNano(),DurationNS:int64(result.Child.Duration),ExitCode:result.Child.ExitCode,LogSHA256:h,LogBytes:n}
			logErr=writeJSON(prefix+".report.json",report{1,peer,req,grant.Job,result.Child,h,n})
			if logErr==nil{result.ReportPath=prefix+".report.json"}
		}
	}
	// A failed transport/heartbeat can leave a retained token even though the
 // kernel already proved an empty tree. Persist that historical fact before
 // returning these errors. Never write it for an uncontained/failed child.
 var containmentErr error
 if cfg.Contain&&childErr==nil&&logErr==nil&&containment!=nil&&result.ReportPath!=""{
  containmentErr=writeContainment(cfg.SpoolDir,token.OperationID+".containment-empty.json",containmentTerminal{Version:1,Intent:*containment,Terminal:evidence})
 }
 if err=errors.Join(err,childErr,hbErr,closeErr,logErr,containmentErr,proxy.Err());err!=nil{return result,err}
	exit:=0
	if result.Child.ExitCode!=0{exit=1}
	if !evidence.Valid(exit){return result,errors.New("invalid measured terminal evidence")}
	if err=c.uploadLog(req,result.LogPath,evidence.LogBytes);err!=nil{return result,err}
	seal,err:=c.call("seal",req,&exit,evidence)
	if err!=nil{return result,err}
	if !sealed(seal,grant.Job,exit)||seal.Terminal!=evidence{return result,errors.New("invalid protected seal receipt")}
	done,err:=c.call("publish",req,nil)
	if err!=nil{return result,err}
	expected:=seal
	expected.State=origingrant.Completed
	if done!=expected{return result,errors.New("protected publication receipt mismatch")}
	result.Receipt=done
	if err=writeJSON(prefix+".receipt.json",done);err!=nil{return result,err}
	result.ReceiptPath=prefix+".receipt.json"
	result.Published=true
	if cfg.Contain{
		if err=m.Complete(token);err!=nil{return result,err}
		result.Released=true
	}
	return result,nil
}

func hashFile(name string)(string,int64,error){
	f,e:=os.Open(name);if e!=nil{return "",0,e}
	h:=sha256.New()
	n,e:=io.Copy(h,f)
	return hex.EncodeToString(h.Sum(nil)),n,errors.Join(e,f.Close())
}

func writeJSON(name string,v any)error{
	f,e:=os.OpenFile(name,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600)
	if e!=nil{return e}
	e=json.NewEncoder(f).Encode(v)
	return errors.Join(e,f.Sync(),f.Close())
}

func(c client) uploadLog(req origingrant.Request,name string,size int64)error{
 f,e:=os.Open(name);if e!=nil{return e};defer f.Close()
 u:=url.URL{Scheme:c.scheme,Host:c.cfg.Origin,Path:"/gmag/v1/worker-log"}
 var body io.Reader=f
 if size==0{body=http.NoBody}
 r,e:=http.NewRequestWithContext(context.Background(),http.MethodPost,u.String(),body)
 if e!=nil{return e}
 r.ContentLength=size
 r.Header.Set("Authorization","Bearer "+c.cfg.Credential)
 r.Header.Set(attemptfs.OriginHeader,req.OriginID)
 r.Header.Set(attemptfs.OperationHeader,req.OperationID)
 r.Header.Set(attemptfs.GPUHeader,req.GPU)
 resp,e:=c.bulkClient().Do(r);if e!=nil{return e}
 defer resp.Body.Close()
 n,e:=io.Copy(io.Discard,io.LimitReader(resp.Body,8193))
 if e!=nil{return e}
 if resp.StatusCode!=200||n!=0{return errors.New("worker log upload not acknowledged")}
 return nil
}

// Ready is a nonmutating preflight. It is not grant evidence; a subsequent
// ambiguous grant is still retained as uncertain. Never send credentials
// until the local configuration is validated.
func Ready(cfg Config,b gpubinding.Binding)error{
 if _,e:=validate(cfg,b);e!=nil{return e}
 scheme,tr,e:=peertransport.New(cfg.Origin,cfg.CAPEM);if e!=nil{return e}
 defer tr.CloseIdleConnections()
 client:=peertransport.Client(tr,cfg.RequestTimeout)
 u:=url.URL{Scheme:scheme,Host:cfg.Origin,Path:"/gmag/v1/status"}
 req,e:=http.NewRequest(http.MethodPost,u.String(),nil);if e!=nil{return e}
 req.Header.Set("Authorization","Bearer "+cfg.Credential)
 resp,e:=client.Do(req);if e!=nil{return e}
 defer resp.Body.Close()
 if resp.StatusCode!=200{return errors.New("origin status unavailable")}
 if resp.ContentLength<0&&len(resp.TransferEncoding)==0{return errors.New("unframed origin status")}
 data,e:=io.ReadAll(io.LimitReader(resp.Body,65537));if e!=nil||len(data)>65536{return errors.New("invalid origin status")}
 var out origingrant.Reply
 d:=json.NewDecoder(bytes.NewReader(data));d.DisallowUnknownFields()
 if e=d.Decode(&out);e!=nil{return e}
 if e=d.Decode(new(any));e!=io.EOF||out.OriginID!=cfg.OriginID||out.Found||out.Record!=nil{return errors.New("origin status identity mismatch")}
 return nil
}
