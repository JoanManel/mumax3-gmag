// Package controlhttp provides a loopback-only administrative interface.
package controlhttp

import (
 "crypto/rand"
 "crypto/subtle"
 _ "embed"
 "encoding/hex"
 "encoding/json"
 "errors"
 "io"
 "net"
 "net/http"
 "strconv"
 "strings"
 "sync"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/browseraccess"
 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
 "github.com/mumax/3/cmd/mumax3-server/internal/protectedworker"
)

//go:embed index.html
var page string
//go:embed control.js
var script string

type Device struct {
 gpucontrol.DurableStatus
 Eligible,Drained bool
 ExternalAllowed *bool `json:",omitempty"`
 LocalDrained bool
 SimulationGUI string `json:",omitempty"`
 SimulationKill string `json:",omitempty"`
}
type View struct {
 Session string
 Revision string
 Stopping bool
 ManualReadOnly bool
 Mode string
 GPUs []Device
}
type Command struct {
 Session,Revision,UUID string
 Enabled *bool
}
type Handler struct {
 mu sync.Mutex
 manager *gpucontrol.DurableManager
 address,token,session string
 stopping bool
 recovery *protectedworker.RecoveryInspector
 browser *browseraccess.Access
 simulations *protectedworker.SimulationViews
}
func New(m *gpucontrol.DurableManager,address,token string)(*Handler,error){
 host,port,e:=net.SplitHostPort(address)
 p,pe:=strconv.Atoi(port)
 secret,se:=hex.DecodeString(token)
 if m==nil||e!=nil||pe!=nil||p<1||p>65535||net.ParseIP(host)==nil||!net.ParseIP(host).IsLoopback()||se!=nil||len(secret)!=32||hex.EncodeToString(secret)!=token{return nil,errors.New("invalid loopback control configuration")}
 var session [16]byte
 if _,e=rand.Read(session[:]);e!=nil{return nil,e}
 return &Handler{manager:m,address:address,token:token,session:hex.EncodeToString(session[:])},nil
}

// NewWithRecovery uses the same local authorization boundary as native
// status. The inspector is immutable and does not change allocation state.
func NewWithRecovery(m *gpucontrol.DurableManager,address,token,spool string,origins []protectedworker.Config)(*Handler,error){
 h,e:=New(m,address,token);if e!=nil{return nil,e}
 h.recovery=protectedworker.NewRecoveryInspector(m,spool,origins)
 if len(origins)>0{h.simulations=origins[0].GUIViews}
 return h,nil
}

// TrustLocalBrowser is explicitly selected during startup, before serving.
// The listener is already required to be literal loopback by New.
func(h *Handler) TrustLocalBrowser()error{
 host,_,e:=net.SplitHostPort(h.address);if e!=nil{return e}
 mask:="/32";if strings.Contains(host,":"){mask="/128"}
 h.browser,e=browseraccess.New(host+mask)
 return e
}

func(h *Handler) view()View{
 revision,states:=h.manager.View()
 v:=View{Session:h.session,Revision:strconv.FormatInt(revision,10),Stopping:h.stopping,ManualReadOnly:h.manager.ManualReadOnly(),GPUs:[]Device{}}
 v.Mode="standalone"
 if v.ManualReadOnly{v.Mode="managed"}
 for _,s:=range states{
  d:=Device{DurableStatus:s,Eligible:s.Eligible()&&!h.stopping,Drained:s.Drained(),LocalDrained:s.LocalDrainObserved()}
  if allowed,managed:=s.ExternalPermission();managed{d.ExternalAllowed=&allowed}
  d.SimulationGUI=h.simulations.URL(s)
  d.SimulationKill=h.simulations.KillURL(s)
  v.GPUs=append(v.GPUs,d)
 }
 return v
}
func(h *Handler) Stop()error{
 h.mu.Lock();defer h.mu.Unlock()
 h.stopping=true
 if h.manager.ManualReadOnly(){return h.manager.Quiesce()}
 return h.manager.DrainAll()
}

func(h *Handler) ServeHTTP(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Cache-Control","no-store")
 w.Header().Set("X-Content-Type-Options","nosniff")
 w.Header().Set("Content-Security-Policy","default-src 'none'; script-src 'self'; connect-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
 w.Header().Set("Referrer-Policy","no-referrer")
 if r.Host!=h.address||(r.Header.Get("Origin")!=""&&r.Header.Get("Origin")!="http://"+h.address){http.Error(w,"invalid local origin",403);return}
 if r.URL.RawQuery!=""{http.Error(w,"query not allowed",400);return}
 switch r.URL.Path{
 case "/","/control.js":
  if r.Method!="GET"{http.Error(w,"GET required",405);return}
  if r.URL.Path=="/"{w.Header().Set("Content-Type","text/html; charset=utf-8");_,_=io.WriteString(w,h.browser.Page(page,r))}else{w.Header().Set("Content-Type","text/javascript; charset=utf-8");_,_=io.WriteString(w,script)}
  return
 case "/control/v1/status","/control/v1/permission","/control/v1/drain-all","/control/v1/recovery","/control/v1/recovery-origin","/control/v1/recovery-spool","/control/v1/recovery-publication","/control/v1/recovery-process","/control/v1/reconcile-denied-preview","/control/v1/reconcile-denied-commit","/control/v1/reconcile-completed-preview","/control/v1/reconcile-completed-commit","/control/v1/reconcile-epoch-preview","/control/v1/reconcile-epoch-disable-all-commit","/control/v1/replay-publication-preview","/control/v1/replay-publication-commit":
 default:http.NotFound(w,r);return
 }
 auth:=r.Header.Get("Authorization")
 ordinary:=r.URL.Path=="/control/v1/status"||r.URL.Path=="/control/v1/permission"||r.URL.Path=="/control/v1/drain-all"
 bearer:=strings.HasPrefix(auth,"Bearer ")&&subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(auth,"Bearer ")),[]byte(h.token))==1
 if !bearer&&!(ordinary&&h.browser.Allows(r,"http://"+h.address)){http.Error(w,"unauthorized",401);return}
 // Standalone epoch recovery is an explicitly named deny-all action.
 if r.URL.Path=="/control/v1/reconcile-epoch-preview"||r.URL.Path=="/control/v1/reconcile-epoch-disable-all-commit"{
  if r.Method!="POST"{http.Error(w,"POST required",405);return}
  if h.manager.ManualReadOnly(){http.Error(w,"managed epoch recovery unavailable",403);return}
  if h.recovery==nil{http.Error(w,"recovery diagnostics unavailable",503);return}
  var in struct{Session,Revision string}
  d:=json.NewDecoder(http.MaxBytesReader(w,r.Body,1024));d.DisallowUnknownFields()
  if e:=d.Decode(&in);e!=nil{http.Error(w,"invalid epoch request",400);return}
  if e:=d.Decode(new(any));e!=io.EOF{http.Error(w,"invalid epoch request",400);return}
  rev,e:=strconv.ParseInt(in.Revision,10,64)
  if e!=nil||rev<0||strconv.FormatInt(rev,10)!=in.Revision{http.Error(w,"invalid revision",400);return}
  h.mu.Lock();defer h.mu.Unlock()
  if h.stopping{http.Error(w,"worker stopping",503);return}
  if in.Session!=h.session{http.Error(w,"stale session",409);return}
  w.Header().Set("Content-Type","application/json")
  _=json.NewEncoder(w).Encode(h.recovery.ReconcileStandaloneEpoch(r.Context(),rev,r.URL.Path=="/control/v1/reconcile-epoch-disable-all-commit"))
  return
 }
 // Explicit recovery is separate from allocation; managed allocation
 // remains read-only. No caller-supplied evidence or permission is accepted.
 if r.URL.Path=="/control/v1/reconcile-denied-preview"||r.URL.Path=="/control/v1/reconcile-denied-commit"||r.URL.Path=="/control/v1/reconcile-completed-preview"||r.URL.Path=="/control/v1/reconcile-completed-commit"||r.URL.Path=="/control/v1/replay-publication-preview"||r.URL.Path=="/control/v1/replay-publication-commit"{
  if r.Method!="POST"{http.Error(w,"POST required",405);return}
  if h.recovery==nil{http.Error(w,"recovery diagnostics unavailable",503);return}
  var in struct{UUID,OperationID,Session,Revision string;Large bool}
  d:=json.NewDecoder(http.MaxBytesReader(w,r.Body,1024));d.DisallowUnknownFields()
  if e:=d.Decode(&in);e!=nil{http.Error(w,"invalid recovery request",400);return}
  if e:=d.Decode(new(any));e!=io.EOF||len(in.UUID)==0||len(in.UUID)>256||len(in.OperationID)!=32{http.Error(w,"invalid recovery request",400);return}
  rev,e:=strconv.ParseInt(in.Revision,10,64)
  if e!=nil||rev<0||strconv.FormatInt(rev,10)!=in.Revision{http.Error(w,"invalid revision",400);return}
  h.mu.Lock()
  stopped:=h.stopping
  session:=h.session
  h.mu.Unlock()
  if stopped{http.Error(w,"worker stopping",503);return}
  if in.Session!=session{http.Error(w,"stale session",409);return}
  if in.Large{
   if r.URL.Path=="/control/v1/reconcile-denied-preview"||r.URL.Path=="/control/v1/reconcile-denied-commit"{http.Error(w,"large mode not applicable",400);return}
   timeout:=h.recovery.LargeRecoveryTimeout()
   if timeout<=0{http.Error(w,"large recovery disabled",403);return}
   if e=http.NewResponseController(w).SetWriteDeadline(time.Now().Add(timeout+time.Second));e!=nil{http.Error(w,"large deadline unavailable",503);return}
  }
  // Do not hold the handler lock across a remote observation.
  w.Header().Set("Content-Type","application/json")
  if r.URL.Path=="/control/v1/replay-publication-preview"||r.URL.Path=="/control/v1/replay-publication-commit"{
   if in.Large{_=json.NewEncoder(w).Encode(h.recovery.ReplayPublicationLarge(r.Context(),in.UUID,in.OperationID,rev,r.URL.Path=="/control/v1/replay-publication-commit"))}else{_=json.NewEncoder(w).Encode(h.recovery.ReplayPublication(r.Context(),in.UUID,in.OperationID,rev,r.URL.Path=="/control/v1/replay-publication-commit"))}
  }else if r.URL.Path=="/control/v1/reconcile-completed-preview"||r.URL.Path=="/control/v1/reconcile-completed-commit"{
   if in.Large{_=json.NewEncoder(w).Encode(h.recovery.ReconcileCompletedLarge(r.Context(),in.UUID,in.OperationID,rev,r.URL.Path=="/control/v1/reconcile-completed-commit"))}else{_=json.NewEncoder(w).Encode(h.recovery.ReconcileCompleted(r.Context(),in.UUID,in.OperationID,rev,r.URL.Path=="/control/v1/reconcile-completed-commit"))}
  }else{
   _=json.NewEncoder(w).Encode(h.recovery.ReconcileDeniedClaim(r.Context(),in.UUID,in.OperationID,rev,r.URL.Path=="/control/v1/reconcile-denied-commit"))
  }
  return
 }
 // Explicit, single-operation observation. POST carries identity in the
 // body, never a URL; it does not mutate permissions or origin jobs.
 if r.URL.Path=="/control/v1/recovery-origin"||r.URL.Path=="/control/v1/recovery-spool"||r.URL.Path=="/control/v1/recovery-publication"||r.URL.Path=="/control/v1/recovery-process"{
  if r.Method!="POST"{http.Error(w,"POST required",405);return}
  if h.recovery==nil{http.Error(w,"recovery diagnostics unavailable",503);return}
  var in struct{UUID,OperationID string}
  d:=json.NewDecoder(http.MaxBytesReader(w,r.Body,1024));d.DisallowUnknownFields()
  if e:=d.Decode(&in);e!=nil{http.Error(w,"invalid observation",400);return}
  if e:=d.Decode(new(any));e!=io.EOF||len(in.UUID)==0||len(in.UUID)>256||len(in.OperationID)!=32{http.Error(w,"invalid observation",400);return}
  w.Header().Set("Content-Type","application/json")
  if r.URL.Path=="/control/v1/recovery-spool"{
   _=json.NewEncoder(w).Encode(h.recovery.ObserveSpool(r.Context(),in.UUID,in.OperationID))
  }else if r.URL.Path=="/control/v1/recovery-process"{
   _=json.NewEncoder(w).Encode(h.recovery.ObserveProcess(r.Context(),in.UUID,in.OperationID))
  }else if r.URL.Path=="/control/v1/recovery-publication"{
   _=json.NewEncoder(w).Encode(h.recovery.ObservePublication(r.Context(),in.UUID,in.OperationID))
  }else{
   _=json.NewEncoder(w).Encode(h.recovery.ObserveOrigin(r.Context(),in.UUID,in.OperationID))
  }
  return
 }
 // No handler or manager lock spans the filesystem metadata inspection.
 if r.URL.Path=="/control/v1/recovery"{
  if r.Method!="GET"{http.Error(w,"GET required",405);return}
  if h.recovery==nil{http.Error(w,"recovery diagnostics unavailable",503);return}
  w.Header().Set("Content-Type","application/json")
  _=json.NewEncoder(w).Encode(h.recovery.Inspect())
  return
 }
 h.mu.Lock();defer h.mu.Unlock()
 if r.URL.Path=="/control/v1/status"{
  if r.Method!="GET"{http.Error(w,"GET required",405);return}
 }else{
  if r.Method!="POST"{http.Error(w,"POST required",405);return}
  if h.manager.ManualReadOnly(){http.Error(w,"managed allocation is read-only",403);return}
  if h.stopping{http.Error(w,"worker stopping",503);return}
  var c Command
  d:=json.NewDecoder(http.MaxBytesReader(w,r.Body,8192));d.DisallowUnknownFields()
  if e:=d.Decode(&c);e!=nil{http.Error(w,"invalid command",400);return}
  if e:=d.Decode(new(any));e!=io.EOF{http.Error(w,"invalid command",400);return}
  rev,e:=strconv.ParseInt(c.Revision,10,64)
  if e!=nil||rev<0||strconv.FormatInt(rev,10)!=c.Revision{http.Error(w,"invalid revision",400);return}
  if c.Session!=h.session{http.Error(w,"stale session",409);return}
  if r.URL.Path=="/control/v1/permission"{
   if c.UUID==""||c.Enabled==nil{http.Error(w,"invalid permission",400);return}
   e=h.manager.PermissionAt(rev,c.UUID,*c.Enabled)
  }else{
   if c.UUID!=""||c.Enabled!=nil{http.Error(w,"invalid drain command",400);return}
   e=h.manager.DrainAt(rev)
  }
  switch {
  case errors.Is(e,gpucontrol.ErrRevision):http.Error(w,"stale revision",409);return
  case errors.Is(e,gpucontrol.ErrIdentity):http.Error(w,"unknown GPU",404);return
  case e!=nil:http.Error(w,"control unavailable",503);return
  }
 }
 w.Header().Set("Content-Type","application/json")
 _ = json.NewEncoder(w).Encode(h.view())
}
