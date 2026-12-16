package main

import (
 "bytes"
 "context"
 "crypto/rand"
 "crypto/subtle"
 "crypto/tls"
 "crypto/x509"
 "encoding/hex"
 "encoding/json"
 "fmt"
 "net"
 "net/http"
 "os"
 "strconv"
 "strings"
 "time"
)
type nodeInfo struct {
 Mode string `json:"mode"`
 Authority string `json:"authority"`
 GPUs []struct{
  UUID string `json:"uuid"`
  Model string `json:"model"`
  MemoryMiB int `json:"memory_mib"`
 } `json:"gpus"`
}
func (n *node) attachInfo(info nodeInfo) {
 if (info.Mode=="standalone" && info.Authority=="manual") ||
  (info.Mode=="managed" && (info.Authority=="local" || info.Authority=="remote")) {
  n.Mode=info.Mode;n.Authority=info.Authority
 }
 if n.GPUs==nil{return}
 for i,g:=range *n.GPUs {
  for _,h:=range info.GPUs {if strings.EqualFold(g.UUID,h.UUID) && h.MemoryMiB>0 {
   (*n.GPUs)[i].Model=h.Model;(*n.GPUs)[i].MemoryMiB=h.MemoryMiB;break
  }}
 }
}
type remoteClient struct {
 http *http.Client
 port int
}
func newRemoteClient(caPath,certPath,keyPath string,port int,timeout time.Duration)(*remoteClient,error) {
 if caPath=="" && certPath=="" && keyPath=="" {return nil,nil}
 if caPath=="" || certPath=="" || keyPath=="" || port<1 || port>65535 {return nil,fmt.Errorf("control requires CA, client certificate, key and valid port")}
 cert,err:=tls.LoadX509KeyPair(certPath,keyPath);if err!=nil{return nil,err}
 pem,err:=os.ReadFile(caPath);if err!=nil{return nil,err}
 ca:=x509.NewCertPool();if !ca.AppendCertsFromPEM(pem){return nil,fmt.Errorf("invalid server CA")}
 c:=client(timeout)
 c.Transport.(*http.Transport).TLSClientConfig=&tls.Config{MinVersion:tls.VersionTLS13,RootCAs:ca,Certificates:[]tls.Certificate{cert}}
 return &remoteClient{c,port},nil
}
func (c *remoteClient) base(addr string)(string,error) {
 host,_,err:=net.SplitHostPort(addr)
 if err!=nil || net.ParseIP(host)==nil{return "",fmt.Errorf("invalid peer address")}
 return "https://"+net.JoinHostPort(host,strconv.Itoa(c.port)),nil
}
func (c *remoteClient) verify(ctx context.Context,n *node) {
 base,err:=c.base(n.Address)
 if err!=nil {n.RemoteError=err.Error();return}
 var info nodeInfo
 var gs []gpu
 if err=requestJSON(ctx,c.http,http.MethodGet,base+"/node/info",nil,&info);err==nil {
  if info.Mode!="managed" || info.Authority!="remote" {err=fmt.Errorf("not remotely managed")} else {
   err=requestJSON(ctx,c.http,http.MethodGet,base+"/gpu-control/status",nil,&gs)
   if err==nil {err=validateGPUs(gs)}
  }
 }
 if err!=nil {n.RemoteError=err.Error();return}
 n.GPUs=&gs;n.GPUError="";n.attachInfo(info);n.RemoteVerified=true
}
func (c *remoteClient) change(ctx context.Context,addr,uuid string,enabled bool)([]gpu,error) {
 base,err:=c.base(addr);if err!=nil{return nil,err}
 path:="/gpu-control/permission"
 payload:=map[string]any{"enabled":enabled}
 if uuid=="" {path="/gpu-control/all"}else{payload["uuid"]=uuid}
 b,err:=json.Marshal(payload);if err!=nil{return nil,err}
 var gs []gpu
 err=requestJSON(ctx,c.http,http.MethodPost,base+path,bytes.NewReader(b),&gs)
 if err==nil {err=validateGPUs(gs)}
 if err==nil {
  count:=0
  for _,g:=range gs {if uuid=="" || g.UUID==uuid {count++;if *g.Enabled!=enabled {err=fmt.Errorf("permission not confirmed")}}}
  if count==0 {err=fmt.Errorf("no matching GPU in response")}
 }
 return gs,err
}
func newCSRF()(string,error) {
 b:=make([]byte,32);_,err:=rand.Read(b);return hex.EncodeToString(b),err
}
func localDashboardRequest(r *http.Request,host string) bool {
 peer,_,err:=net.SplitHostPort(r.RemoteAddr)
 if err!=nil || net.ParseIP(peer)==nil || !net.ParseIP(peer).IsLoopback() || r.Host!=host {return false}
 if origin:=r.Header.Get("Origin");origin!="" && origin!="http://"+host{return false}
 return true
}
func (i *inventory) control(w http.ResponseWriter,r *http.Request) {
 if r.Method!=http.MethodPost {w.Header().Set("Allow","POST");http.Error(w,"POST required",405);return}
 r.Body=http.MaxBytesReader(w,r.Body,4096)
 if r.ParseForm()!=nil || i.csrf=="" || subtle.ConstantTimeCompare([]byte(r.PostForm.Get("csrf")),[]byte(i.csrf))!=1 {
  http.Error(w,"invalid control request",403);return
 }
 addr,uuid,action:=r.PostForm.Get("address"),r.PostForm.Get("uuid"),r.PostForm.Get("action")
 if action!="enable" && action!="disable" {http.Error(w,"invalid action",400);return}
 i.controlMu.Lock();defer i.controlMu.Unlock()
 // Only currently authenticated, discovered nodes qualify; never accept arbitrary URLs.
 i.mu.RLock();n,ok:=i.nodes[addr];i.mu.RUnlock()
 if !ok || !n.RemoteVerified || n.GPUs==nil || len(*n.GPUs)==0 {http.Error(w,"peer is not verified for control",403);return}
 if uuid!="" {
  found:=false;for _,g:=range *n.GPUs {if g.UUID==uuid {found=true;break}}
  if !found {http.Error(w,"unknown GPU",400);return}
 }
 gs,err:=i.remote.change(r.Context(),addr,uuid,action=="enable")
 if err!=nil {http.Error(w,"permission not confirmed; refresh and check the node",502);return}
 // Update the displayed authenticated snapshot; periodic polls reconcile it.
 for j,g:=range gs {for _,old:=range *n.GPUs {if g.UUID==old.UUID {gs[j].Model=old.Model;gs[j].MemoryMiB=old.MemoryMiB;break}}}
 i.mu.Lock()
 current:=i.nodes[addr]
 if current.RemoteVerified {current.GPUs=&gs;current.observed=time.Now();i.nodes[addr]=current}
 i.mu.Unlock()
 http.Redirect(w,r,"/",http.StatusSeeOther)
}
