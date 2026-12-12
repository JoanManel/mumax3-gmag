package attemptfs

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync/atomic"
	"time"
)

type Config struct {
	Origin, OriginID, OperationID, GPU, Credential, Job string
	Timeout time.Duration
}

type Proxy struct {
	cfg Config
	server *http.Server
	transport *http.Transport
	client *http.Client
	base string
	failed atomic.Bool
}

// Start prepares one exclusive staging directory before returning a local
// simulator input URL. It never retries a failed or ambiguous preparation.
func Start(ctx context.Context,cfg Config)(*Proxy,error){
	host,port,e:=net.SplitHostPort(cfg.Origin)
	n,portErr:=strconv.Atoi(port)
	if e!=nil||portErr!=nil||n<=0||n>65535||net.ParseIP(host)==nil||!net.ParseIP(host).IsLoopback()||cfg.Timeout<=0||
		!validID(cfg.OriginID)||!validID(cfg.OperationID)||len(cfg.Credential)!=64{
		return nil,errors.New("invalid loopback attempt transport configuration")
	}
	if _,_,e=Scope(cfg.Job,"prepare","");e!=nil{return nil,e}
	tr:=&http.Transport{DisableKeepAlives:true,Proxy:nil}
	p:=&Proxy{cfg:cfg,transport:tr,client:&http.Client{Transport:tr,Timeout:cfg.Timeout,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}}
	resp,e:=p.call(ctx,"prepare","","",nil,0)
	if e!=nil{tr.CloseIdleConnections();return nil,errors.New("attempt preparation uncertain")}
	received,readErr:=io.Copy(io.Discard,io.LimitReader(resp.Body,8193))
	closeErr:=resp.Body.Close()
	if resp.StatusCode!=http.StatusOK||received!=0||readErr!=nil||closeErr!=nil||(resp.ContentLength<0&&len(resp.TransferEncoding)==0){tr.CloseIdleConnections();return nil,errors.New("attempt preparation rejected or uncertain")}
	l,e:=net.Listen("tcp4","127.0.0.1:0")
	if e!=nil{tr.CloseIdleConnections();return nil,e}
	p.base="http://"+l.Addr().String()
	p.server=&http.Server{Handler:p,ReadHeaderTimeout:5*time.Second,ReadTimeout:cfg.Timeout,WriteTimeout:cfg.Timeout,IdleTimeout:30*time.Second}
	go func(){_ = p.server.Serve(l)}()
	return p,nil
}

func(p *Proxy) InputURL()string{
	u,_:=url.Parse(p.base)
	u.Path="/"+p.cfg.Job
	return u.String()
}

// Shutdown stops admission and waits for active handlers. On error the caller
// must retain uncertainty and not infer quiescence. It does not kill a child.
func(p *Proxy) Shutdown(ctx context.Context)error{
	e:=p.server.Shutdown(ctx)
	p.transport.CloseIdleConnections()
	return e
}

func(p *Proxy) call(ctx context.Context,action,name,size string,body io.Reader,length int64)(*http.Response,error){
	u:=url.URL{Scheme:"http",Host:p.cfg.Origin,Path:Route}
	q:=url.Values{"action":{action},"path":{name}}
	if size!=""{q.Set("size",size)}
	u.RawQuery=q.Encode()
	if length==0{body=nil}
	req,e:=http.NewRequestWithContext(ctx,http.MethodPost,u.String(),body)
	if e!=nil{return nil,e}
	req.ContentLength=length
	req.Header.Set("Authorization","Bearer "+p.cfg.Credential)
	req.Header.Set(OriginHeader,p.cfg.OriginID)
	req.Header.Set(OperationHeader,p.cfg.OperationID)
	req.Header.Set(GPUHeader,p.cfg.GPU)
	return p.client.Do(req)
}

func(p *Proxy) ServeHTTP(w http.ResponseWriter,r *http.Request){
	action,name,size,e:=ParseHTTPFS(r,p.cfg.Job)
	if e!=nil{p.failed.Store(true);http.Error(w,"file operation outside scope",403);return}
	resp,e:=p.call(r.Context(),action,name,size,r.Body,r.ContentLength)
	if e!=nil{p.failed.Store(true);http.Error(w,"origin file transport failed",502);return}
	defer resp.Body.Close()
	if resp.StatusCode!=http.StatusOK||(resp.ContentLength<0&&len(resp.TransferEncoding)==0){p.failed.Store(true)}
	if resp.ContentLength>=0{w.Header().Set("Content-Length",strconv.FormatInt(resp.ContentLength,10))}
	if ct:=resp.Header.Get("Content-Type");ct!=""{w.Header().Set("Content-Type",ct)}
	w.Header().Set("Cache-Control","no-store")
	w.WriteHeader(resp.StatusCode)
	n,e:=io.Copy(w,resp.Body)
	if e!=nil||(resp.ContentLength>=0&&n!=resp.ContentLength){p.failed.Store(true);panic(http.ErrAbortHandler)}
}

// Err reports any rejected or failed proxied request observed during the
// attempt. A clean process exit cannot erase transport failures.
func(p *Proxy) Err()error{
 if p.failed.Load(){return errors.New("attempt proxy observed a failed request")}
 return nil
}
