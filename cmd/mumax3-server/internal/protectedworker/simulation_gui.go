package protectedworker

import (
 "context"
 "errors"
 "net"
 "net/http"
 "net/http/httputil"
 "net/url"
 "strconv"
 "strings"
 "sync"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
 "github.com/mumax/3/cmd/mumax3-server/internal/simprocess"
)

// SimulationViews is ephemeral; it never recovers GUI addresses from files,
// GPU ordinals or port scans. A report from the trusted engine is not proof
// of process ownership, liveness or physical release.
type SimulationViews struct {
 mu sync.Mutex
 active map[gpucontrol.Token]*simulationView
}
type simulationView struct {
 token gpucontrol.Token
 job,reported,address string
 server *http.Server
 transport *http.Transport
 ctx context.Context
 cancel context.CancelFunc
 proxy *httputil.ReverseProxy
 abort *simprocess.AbortControl
}
func NewSimulationViews()*SimulationViews{
 return &SimulationViews{active:map[gpucontrol.Token]*simulationView{}}
}
func(v *SimulationViews) open(t gpucontrol.Token,job string)(func(string)error,func()){
 ctx,cancel:=context.WithCancel(context.Background())
 entry:=&simulationView{token:t,job:job,ctx:ctx,cancel:cancel}
 v.mu.Lock();v.active[t]=entry;v.mu.Unlock()
 report:=func(addr string)error{
  v.mu.Lock();defer v.mu.Unlock()
  if v.active[t]!=entry{return errors.New("simulation view closed")}
  return entry.report(addr)
 }
 closeView:=func(){
  v.mu.Lock()
  if v.active[t]!=entry{v.mu.Unlock();return}
  entry.cancel()
  delete(v.active,t)
  server,tr:=entry.server,entry.transport
  v.mu.Unlock()
  if server!=nil{
   // Give a just-accepted local termination confirmation time to return.
   // The registry and event context are already revoked.
   ctx,cancel:=context.WithTimeout(context.Background(),time.Second)
   if e:=server.Shutdown(ctx);e!=nil{_ = server.Close()}
   cancel()
  }
  if tr!=nil{tr.CloseIdleConnections()}
 }
 return report,closeView
}
func(v *SimulationViews) setAbort(t gpucontrol.Token,abort *simprocess.AbortControl){
 v.mu.Lock();defer v.mu.Unlock()
 if entry:=v.active[t];entry!=nil{entry.abort=abort}
}
func(v *SimulationViews) KillURL(s gpucontrol.DurableStatus)string{
 if v==nil||!s.Healthy||s.Uncertain||s.Activity!=gpucontrol.Running{return ""}
 v.mu.Lock();defer v.mu.Unlock()
 if entry:=v.active[s.Token];entry!=nil&&entry.job==s.JobID&&entry.address!=""&&entry.abort.Ready(){
  return strings.Replace(entry.address,"/gmag-open/","/gmag-kill/",1)
 }
 return ""
}
func validGUIAddress(addr string)bool{
 host,port,e:=net.SplitHostPort(addr)
 n,pe:=strconv.Atoi(port)
 return e==nil&&pe==nil&&host=="127.0.0.1"&&n>0&&n<=65535&&strconv.Itoa(n)==port
}

// A separate gateway is scoped to the operation path; the unchanged GUI
// uses document.URL for POST updates and PUT events. No browser-selected
// proxy target. A stale operation path cannot open a different gateway.
func(s *simulationView) report(addr string)error{
 if !validGUIAddress(addr)||!validHex(s.token.OperationID,16){return errors.New("invalid engine GUI report")}
 if s.reported!=""{
  if s.reported==addr{return nil}
  return errors.New("conflicting engine GUI report")
 }
 l,e:=net.Listen("tcp4","127.0.0.1:0");if e!=nil{return e}
 target:=&url.URL{Scheme:"http",Host:addr}
 address:=l.Addr().String()
 entry:="/gmag-open/"+s.token.OperationID
 origin:="http://"+address
 tr:=&http.Transport{Proxy:nil,DisableKeepAlives:true,ResponseHeaderTimeout:30*time.Second}
 proxy:=&httputil.ReverseProxy{Transport:tr,Rewrite:func(r *httputil.ProxyRequest){
  r.SetURL(target)
  r.Out.Header.Del("Authorization")
  r.Out.Header.Del("Cookie")
  r.Out.Header.Del("Origin")
  r.Out.Header.Del("Referer")
  r.Out.Header.Del("Upgrade")
  r.Out.Header.Del("Connection")
  if r.Out.URL.Path==entry{r.Out.URL.Path="/";r.Out.URL.RawPath=""}
 },ModifyResponse:func(r *http.Response)error{
  r.Header.Del("Set-Cookie")
  r.Header.Del("Access-Control-Allow-Origin")
  r.Header.Set("Cache-Control","no-store")
  r.Header.Set("Referrer-Policy","same-origin")
  r.Header.Set("X-Frame-Options","DENY")
  r.Header.Set("X-Content-Type-Options","nosniff")
  if r.StatusCode==101||r.StatusCode>=300&&r.StatusCode<400{return errors.New("unexpected GUI redirect")}
  return nil
 }}
 handler:=http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("Cache-Control","no-store")
  host,_,e:=net.SplitHostPort(r.RemoteAddr)
  if e!=nil||host!="127.0.0.1"||r.Host!=address||r.URL.RawPath!=""||r.URL.RawQuery!=""{
   http.Error(w,"invalid simulation GUI target",403);return
  }
  if r.URL.Path=="/gmag-kill/"+s.token.OperationID{s.serveKill(w,r,origin);return}
  s.serve(w,r,origin,entry)
 })
 server:=&http.Server{Handler:handler,ReadHeaderTimeout:5*time.Second,ReadTimeout:30*time.Second,WriteTimeout:30*time.Second,IdleTimeout:30*time.Second}
 s.reported=addr;s.address=origin+entry;s.server=server;s.transport=tr;s.proxy=proxy
 go func(){_ = server.Serve(l)}()
 return nil
}
func(v *SimulationViews) URL(s gpucontrol.DurableStatus)string{
 if v==nil||!s.Healthy||s.Uncertain||s.Activity!=gpucontrol.Running{return ""}
 v.mu.Lock();defer v.mu.Unlock()
 if entry:=v.active[s.Token];entry!=nil&&entry.job==s.JobID&&entry.token.UUID==s.Identity.UUID{return entry.address}
 return ""
}

 // serve applies the same narrow native GUI route policy on either gateway.
 // Cancellation on launcher exit also cancels already forwarded remote events.
func(s *simulationView) serve(w http.ResponseWriter,r *http.Request,origin,entry string){
 w.Header().Set("Cache-Control","no-store")
 if s.ctx.Err()!=nil{http.NotFound(w,r);return}
 if r.URL.RawPath!=""||r.URL.RawQuery!=""||r.Header.Get("Upgrade")!=""{
  http.Error(w,"invalid simulation GUI target",403);return
 }
 if r.Header.Get("Origin")!=""&&r.Header.Get("Origin")!=origin{http.Error(w,"invalid simulation GUI origin",403);return}
 site:=r.Header.Get("Sec-Fetch-Site")
 switch r.Method{
 case "GET":
  if r.URL.Path!=entry{
   if !(strings.HasPrefix(r.URL.Path,"/plot/")||strings.HasPrefix(r.URL.Path,"/render/"))||r.Referer()!=origin+entry||(site!=""&&site!="same-origin"){
    http.NotFound(w,r);return
   }
  }
 case "POST","PUT":
  if r.URL.Path!=entry||r.Header.Get("Origin")!=origin||(site!=""&&site!="same-origin"){
   http.Error(w,"same-origin simulation event required",403);return
  }
  r.Body=http.MaxBytesReader(w,r.Body,64*1024)
 default:http.Error(w,"unsupported GUI method",405);return
 }
 ctx,cancel:=context.WithCancel(r.Context());defer cancel()
 stop:=context.AfterFunc(s.ctx,cancel);defer stop()
 if s.ctx.Err()!=nil{http.NotFound(w,r);return}
 s.proxy.ServeHTTP(w,r.WithContext(ctx))
}
