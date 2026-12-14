package protectedworker

import (
 "crypto/sha256"
 "crypto/tls"
 "encoding/hex"
 "errors"
 "log"
 "net"
 "net/http"
 "net/netip"
 "path/filepath"
 "strconv"
 "strings"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/browseraccess"
)

// RemoteGUIConfig is explicit, separate from the local administration and
// coordination listeners. Only trusted, direct clients may use this GUI.
// The engine itself remains on loopback.
type RemoteGUIConfig struct{
 Listen, Clients, Certificate, Key string
}

type RemoteGUI struct{
 address string
 descriptor []string
 server *http.Server
 listener net.Listener
}

// GUIEndpoint validates a literal, canonical IP endpoint and nonzero port.
// Shared with the origin's explicit worker-to-gateway address mapping.
func GUIEndpoint(addr string)(string,error){
 host,port,e:=net.SplitHostPort(addr)
 ip,ie:=netip.ParseAddr(host)
 n,pe:=strconv.Atoi(port)
 if e!=nil||ie!=nil||pe!=nil||ip.IsUnspecified()||ip.IsMulticast()||ip.Is4In6()||ip.Zone()!=""||n<1||n>65535||n==443||net.JoinHostPort(ip.String(),strconv.Itoa(n))!=addr{
  return "",errors.New("explicit canonical simulation GUI IP and port required")
 }
 return host,nil
}

func PrepareRemoteGUI(cfg RemoteGUIConfig,views *SimulationViews)(*RemoteGUI,error){
 if views==nil||cfg.Clients==""||!filepath.IsAbs(cfg.Certificate)||!filepath.IsAbs(cfg.Key){
  return nil,errors.New("remote GUI requires local GUI, explicit client CIDRs and absolute TLS paths")
 }
 host,e:=GUIEndpoint(cfg.Listen);if e!=nil{return nil,e}
 access,e:=browseraccess.New(cfg.Clients);if e!=nil{return nil,e}
 pair,e:=tls.LoadX509KeyPair(cfg.Certificate,cfg.Key)
 if e!=nil{return nil,errors.New("invalid remote GUI TLS key pair")}
 if pair.Leaf==nil||pair.Leaf.VerifyHostname(host)!=nil||time.Now().Before(pair.Leaf.NotBefore)||time.Now().After(pair.Leaf.NotAfter){
  return nil,errors.New("remote GUI TLS leaf must match the configured IP and be current")
 }
 // Freeze the loaded certificate chain and policy, not private key bytes.
 descriptor:=[]string{cfg.Listen,cfg.Clients,filepath.Clean(cfg.Certificate),filepath.Clean(cfg.Key)}
 for _,cert:=range pair.Certificate{h:=sha256.Sum256(cert);descriptor=append(descriptor,hex.EncodeToString(h[:]))}
 origin:="https://"+cfg.Listen
 srv:=&http.Server{
  Handler:views.remoteHandler(origin,access),ReadHeaderTimeout:5*time.Second,
  ReadTimeout:30*time.Second,WriteTimeout:30*time.Second,IdleTimeout:30*time.Second,
  MaxHeaderBytes:16*1024,TLSConfig:&tls.Config{MinVersion:tls.VersionTLS13,Certificates:[]tls.Certificate{pair}},
  TLSNextProto:map[string]func(*http.Server,*tls.Conn,http.Handler){},
 }
 return &RemoteGUI{address:cfg.Listen,descriptor:descriptor,server:srv},nil
}

func(g *RemoteGUI) Descriptor()[]string{
 if g==nil{return nil}
 return append([]string(nil),g.descriptor...)
}

// Start is called only for ordinary worker startup, before admission.
// A failed bind rejects startup; a later listener failure disables this
// optional UI without cancelling or reassigning accepted computations.
func(g *RemoteGUI) Start()error{
 if g==nil{return nil}
 if g.listener!=nil{return errors.New("remote GUI already started")}
 l,e:=net.Listen("tcp",g.address);if e!=nil{return e}
 g.listener=l
 go func(){
  if e:=g.server.ServeTLS(l,"","");e!=nil&&!errors.Is(e,http.ErrServerClosed){
   log.Print("remote simulation GUI unavailable")
  }
 }()
 return nil
}
func(g *RemoteGUI) Close(){
 if g==nil{return}
 _ = g.server.Close()
 if g.listener!=nil{_ = g.listener.Close()}
}

// An origin link selects one exact active operation. Native plot/render
// paths are absolute; their same-origin referer selects the same operation.
// No list of other jobs, admin token, worker RPC or generic proxy endpoint.
func(v *SimulationViews) remoteHandler(origin string,access *browseraccess.Access)http.Handler{
 host:=strings.TrimPrefix(origin,"https://")
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("Cache-Control","no-store")
  w.Header().Set("X-Content-Type-Options","nosniff")
  w.Header().Set("X-Frame-Options","DENY")
  if r.TLS==nil||r.Host!=host||!access.DirectClient(r){
   http.Error(w,"trusted TLS simulation GUI client required",403);return
  }
  entry:=r.URL.Path
  kill:=strings.HasPrefix(entry,"/gmag-kill/")
  if !kill&&!strings.HasPrefix(entry,"/gmag-open/"){
   if r.Method!="GET"||!(strings.HasPrefix(entry,"/plot/")||strings.HasPrefix(entry,"/render/"))||!strings.HasPrefix(r.Referer(),origin+"/gmag-open/"){
    http.NotFound(w,r);return
   }
   entry=strings.TrimPrefix(r.Referer(),origin)
  }
  op:=strings.TrimPrefix(entry,"/gmag-open/")
  if kill{op=strings.TrimPrefix(entry,"/gmag-kill/")}
  if !validHex(op,16){http.NotFound(w,r);return}
  v.mu.Lock()
  var selected *simulationView
  for t,s:=range v.active{
   if t.OperationID==op&&s.proxy!=nil{
    if selected!=nil{selected=nil;break}
    selected=s
   }
  }
  v.mu.Unlock()
  if selected==nil{http.NotFound(w,r);return}
  if kill{selected.serveKill(w,r,origin);return}
  selected.serve(w,r,origin,entry)
 })
}
