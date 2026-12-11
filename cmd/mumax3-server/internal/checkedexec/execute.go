// Package checkedexec executes one previously accepted grant. It is not a
// scheduler and does not release completed grants without origin fencing.
package checkedexec

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mumax/3/cmd/mumax3-server/internal/gpubinding"
	"github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
)

type Config struct {
	Executable, WorkDir, SpoolDir, Node, GUI, Cache string
	ParentEnv []string
	RequestTimeout, HeartbeatInterval time.Duration
}

type Result struct {
	Spool string
	ExitCode int
	Published bool
}

type wire struct {
	client *http.Client
	peer string
}

func (w wire) request(ctx context.Context, route string, query url.Values, body io.Reader) (string,error) {
	u:=url.URL{Scheme:"http",Host:w.peer,Path:route,RawQuery:query.Encode()}
	req,err:=http.NewRequestWithContext(ctx,http.MethodPost,u.String(),body)
	if err!=nil{return "",err}
	resp,err:=w.client.Do(req)
	if err!=nil{return "",err}
	defer resp.Body.Close()
	b,err:=io.ReadAll(io.LimitReader(resp.Body,65537))
	if err!=nil{return "",err}
	if len(b)>65536||resp.StatusCode!=200{return "",fmt.Errorf("publication request %s: HTTP %d or oversized response",route,resp.StatusCode)}
	if resp.ContentLength<0&&len(resp.TransferEncoding)==0{return "",errors.New("unframed response")}
	return string(b),nil
}

func (w wire) empty(ctx context.Context,route string,query url.Values,body io.Reader)error{
	reply,err:=w.request(ctx,route,query,body)
	if err==nil&&reply!=""{return errors.New("unexpected nonempty acknowledgement")}
	return err
}

func (w wire) put(ctx context.Context,out,name,value string)error{
	return w.empty(ctx,"/put/"+out+"/"+name,nil,strings.NewReader(value))
}

// Execute is deliberately not cancellable by disabling a GPU. The caller must
// join it before closing the manager. Only metadata requests have deadlines.
func Execute(m *gpucontrol.DurableManager, token gpucontrol.Token, binding gpubinding.Binding, cfg Config)(result Result,err error){
	result.ExitCode=-1
	if m==nil{return result,errors.New("manager required")}
	var grant gpucontrol.DurableStatus
	for _,s:=range m.Snapshot(){if s.Token==token&&token.OperationID!=""{grant=s;break}}
	if !grant.Healthy||grant.Uncertain||grant.Activity!=gpucontrol.Claiming||grant.JobID==""||grant.Identity.UUID!=binding.UUID||grant.Identity.Slot!=binding.Slot{return result,gpucontrol.ErrBlocked}
	// The committed Start transition is the single launch acceptance point.
	// Only the winning caller may make side effects or mark this operation.
	if err=m.Start(token);err!=nil{return result,err}
	defer func(){
		if err!=nil{
			diagnostic:=err.Error()
			if len(diagnostic)>2048{diagnostic=diagnostic[:2048]}
			err=errors.Join(err,m.MarkUncertain(token,diagnostic))
		}
	}()
	if !filepath.IsAbs(cfg.Executable)||!filepath.IsAbs(cfg.WorkDir)||!filepath.IsAbs(cfg.SpoolDir)||cfg.RequestTimeout<=0||cfg.HeartbeatInterval<=0||cfg.Node==""{return result,errors.New("invalid execution configuration")}
	env,err:=binding.ChildEnv(cfg.ParentEnv)
	if err!=nil{return result,err}
	if !strings.HasPrefix(grant.JobID,grant.Peer+"/"){return result,errors.New("invalid grant origin")}
	rel:=strings.TrimPrefix(grant.JobID,grant.Peer+"/")
	parts:=strings.Split(rel,"/")
	if len(parts)<2||!strings.HasSuffix(rel,".mx3")||strings.ContainsAny(rel,"\\?#%"){return result,errors.New("invalid job path")}
	for _,p:=range parts{if p==""||p=="."||p==".."{return result,errors.New("invalid job segment")}}
	out:=strings.TrimSuffix(rel,".mx3")+".out"
	u:=url.URL{Scheme:"http",Host:grant.Peer,Path:"/"+rel}
	// No global client settings, redirects, proxy or application retries.
	tr:=&http.Transport{DisableKeepAlives:true,Proxy:nil}
	defer tr.CloseIdleConnections()
	w:=wire{peer:grant.Peer,client:&http.Client{Transport:tr,Timeout:cfg.RequestTimeout,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}}
	ctx:=context.Background()
	f,err:=os.CreateTemp(cfg.SpoolDir,"mumax-*.log")
	if err!=nil{return result,err}
	result.Spool=f.Name()
	defer func(){if f!=nil{err=errors.Join(err,f.Close())}}()
	if err=w.empty(ctx,"/mkdir/"+out,nil,nil);err!=nil{return result,err}
	originClock,err:=w.request(ctx,"/do/WhatsTheTime/",nil,nil)
	if err!=nil{return result,err}
	start,err:=time.Parse(time.UnixDate,originClock)
	if err!=nil{return result,err}
	localStart:=time.Now()
	stamp:=func()string{return start.Add(time.Since(localStart)).Format(time.UnixDate)}
	for _,kv:=range [][2]string{{"host",cfg.Node},{"start",start.Format(time.UnixDate)},{"alive",stamp()}}{
		if err=w.put(ctx,out,kv[0],kv[1]);err!=nil{return result,err}
	}
	stop:=make(chan struct{})
	joined:=make(chan error,1)
	go func(){
		ticker:=time.NewTicker(cfg.HeartbeatInterval)
		defer ticker.Stop()
		for{
			select{
			case <-stop:joined<-nil;return
			case <-ticker.C:
				if e:=w.put(ctx,out,"alive",stamp());e!=nil{joined<-e;return}
			}
		}
	}()
	cmd:=exec.Command(cfg.Executable,"-gpu=0","-http="+cfg.GUI,"-cache="+cfg.Cache,"-f=0",u.String())
	cmd.Dir=cfg.WorkDir
	cmd.Env=env
	cmd.Stdout=f
	cmd.Stderr=f
	startErr:=cmd.Start()
	var waitErr error
	if startErr==nil{waitErr=cmd.Wait()}
	elapsed:=time.Since(localStart)
	var hbErr error
	heartbeatJoined:=false
	joinHeartbeat:=func(){if !heartbeatJoined{close(stop);hbErr=<-joined;heartbeatJoined=true}}
	defer joinHeartbeat()
	if startErr!=nil{joinHeartbeat();return result,errors.Join(startErr,hbErr)}
	if cmd.ProcessState==nil||!cmd.ProcessState.Exited()||cmd.ProcessState.ExitCode()<0{joinHeartbeat();return result,errors.Join(errors.New("no normal child exit"),waitErr,hbErr)}
	result.ExitCode=cmd.ProcessState.ExitCode()
	if err=m.Finish(token);err!=nil{return result,err}
	if err=errors.Join(f.Sync(),f.Close());err!=nil{f=nil;return result,err}
	f=nil
	if waitErr!=nil{
		var exitErr *exec.ExitError
		if !errors.As(waitErr,&exitErr){return result,waitErr}
	}
	// A clean simulator exit is not an independent validation of its results.
	logFile,err:=os.Open(result.Spool)
	if err!=nil{return result,err}
	defer logFile.Close()
	if err=w.empty(ctx,"/touch/"+out+"/stdout.txt",nil,nil);err!=nil{return result,err}
	buf:=make([]byte,64*1024)
	var offset int64
	for{
		n,e:=logFile.Read(buf)
		if n>0{
			query:=url.Values{"size":{strconv.FormatInt(offset,10)}}
			if err=w.empty(ctx,"/append/"+out+"/stdout.txt",query,strings.NewReader(string(buf[:n])));err!=nil{return result,err}
			offset+=int64(n)
		}
		if e==io.EOF{break}
		if e!=nil{return result,e}
	}
	if err=w.put(ctx,out,"duration",strconv.FormatInt(elapsed.Nanoseconds(),10));err!=nil{return result,err}
	joinHeartbeat()
	if hbErr!=nil{return result,hbErr}
	status:="0"
	if result.ExitCode!=0{status="1"}
	if err=w.put(ctx,out,"exitstatus",status);err!=nil{return result,err}
	if result.ExitCode==0{
		if err=w.empty(ctx,"/do/AddFairShare/"+parts[0]+"/"+strconv.FormatInt(int64(elapsed/time.Second),10),nil,nil);err!=nil{return result,err}
	}
	reply,err:=w.request(ctx,"/do/UpdateJob/"+grant.JobID,nil,nil)
	if err!=nil{return result,err}
	if reply!="updated "+grant.JobID{return result,errors.New("origin did not acknowledge job update")}
	result.Published=true
	// Keep the durable operation in Finishing. This slice deliberately has no
	// release authority: legacy origin fencing is not yet implemented.
	return result,nil
}
