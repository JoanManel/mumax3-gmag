package controlhttp

import (
 "bytes"
 "encoding/json"
 "net/http/httptest"
 "path/filepath"
 "strings"
 "testing"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
)

func TestControlAuthorizationAndRevision(t *testing.T){
 m,e:=gpucontrol.Initialize(filepath.Join(t.TempDir(),"state.sqlite3"),[]gpucontrol.Identity{{UUID:"gpu",Slot:0}})
 if e!=nil{t.Fatal(e)};defer m.Close()
 secret:=strings.Repeat("a",64)
 h,e:=New(m,"127.0.0.1:12345",secret);if e!=nil{t.Fatal(e)}
 call:=func(method,path,token,host,origin string,c any,want int)View{
  t.Helper()
  body,_:=json.Marshal(c)
  req:=httptest.NewRequest(method,"http://127.0.0.1:12345"+path,bytes.NewReader(body))
  if host!=""{req.Host=host}
  if origin!=""{req.Header.Set("Origin",origin)}
  if token!=""{req.Header.Set("Authorization","Bearer "+token)}
  w:=httptest.NewRecorder();h.ServeHTTP(w,req)
  if w.Code!=want{t.Fatal(path,w.Code,want,w.Body.String())}
  var v View
  if want==200&&strings.HasPrefix(path,"/control/"){if e:=json.Unmarshal(w.Body.Bytes(),&v);e!=nil{t.Fatal(e)}}
  if strings.Contains(w.Body.String(),secret){t.Fatal("secret disclosure")}
  return v
 }
 call("GET","/","", "", "",nil,200)
 call("GET","/control/v1/status","", "", "",nil,401)
 call("GET","/control/v1/status",secret,"evil.example","",nil,403)
 call("GET","/control/v1/status",secret,"","http://evil.example",nil,403)
 call("GET","/control/v1/permission",secret,"","",nil,405)
 initial:=call("GET","/control/v1/status",secret,"","",nil,200)
 if initial.Mode!="standalone"||initial.ManualReadOnly||len(initial.GPUs)!=1||!initial.GPUs[0].Drained||!initial.GPUs[0].LocalDrained||initial.GPUs[0].Eligible||initial.GPUs[0].ExternalAllowed!=nil{t.Fatal(initial)}
 enabled:=true
 cmd:=Command{Session:initial.Session,Revision:initial.Revision,UUID:"gpu",Enabled:&enabled}
 stale:=cmd;stale.Session="old"
 call("POST","/control/v1/permission",secret,"","",stale,409)
 after:=call("POST","/control/v1/permission",secret,"","",cmd,200)
 if !after.GPUs[0].Eligible{t.Fatal(after)}
 call("POST","/control/v1/permission",secret,"","",cmd,409)
 tok,e:=m.BeginClaim("gpu","origin");if e!=nil{t.Fatal(e)}
 call("POST","/control/v1/drain-all",secret,"","",Command{Session:after.Session,Revision:after.Revision},409)
 running:=call("GET","/control/v1/status",secret,"","",nil,200)
 drained:=call("POST","/control/v1/drain-all",secret,"","",Command{Session:running.Session,Revision:running.Revision},200)
 if drained.GPUs[0].Enabled||drained.GPUs[0].Drained{t.Fatal(drained)}
 if e=m.ResolveClaim(tok,gpucontrol.NoGrant,"");e!=nil{t.Fatal(e)}
 if e=h.Stop();e!=nil{t.Fatal(e)}
 end:=call("GET","/control/v1/status",secret,"","",nil,200)
 if !end.Stopping||!end.GPUs[0].Drained{t.Fatal(end)}
 call("POST","/control/v1/permission",secret,"","",Command{Session:end.Session,Revision:end.Revision,UUID:"gpu",Enabled:&enabled},503)
}

func TestTrustedBrowserOnlyOrdinaryRoutes(t *testing.T){
 m,e:=gpucontrol.Initialize(filepath.Join(t.TempDir(),"state.sqlite3"),[]gpucontrol.Identity{{UUID:"gpu",Slot:0}})
 if e!=nil{t.Fatal(e)};defer m.Close()
 secret:=strings.Repeat("a",64)
 h,e:=New(m,"127.0.0.1:12345",secret);if e!=nil{t.Fatal(e)}
 if e=h.TrustLocalBrowser();e!=nil{t.Fatal(e)}
 call:=func(method,path,cap,origin,remote string,body any,want int)string{
  t.Helper()
  raw,_:=json.Marshal(body)
  r:=httptest.NewRequest(method,"http://127.0.0.1:12345"+path,bytes.NewReader(raw))
  r.RemoteAddr=remote;r.Header.Set("Content-Type","application/json")
  if cap!=""{r.Header.Set("X-GMAG-Browser",cap)}
  if origin!=""{r.Header.Set("Origin",origin)}
  w:=httptest.NewRecorder();h.ServeHTTP(w,r)
  if w.Code!=want{t.Fatal(path,w.Code,want,w.Body.String())}
  if strings.Contains(w.Body.String(),secret){t.Fatal("persistent secret disclosed")}
  return w.Body.String()
 }
 remote:="127.0.0.1:4567";origin:="http://127.0.0.1:12345"
 html:=call("GET","/","","",remote,nil,200)
 marker:="name=\"gmag-browser-access\" content=\""
 _,part,ok:=strings.Cut(html,marker);if !ok{t.Fatal("no browser capability")}
 cap,_,ok:=strings.Cut(part,"\"");if !ok||len(cap)!=64{t.Fatal("invalid capability")}
 call("GET","/control/v1/status","","",remote,nil,401)
 raw:=call("GET","/control/v1/status",cap,"",remote,nil,200)
 call("GET","/control/v1/status",cap,"","192.0.2.1:4567",nil,401)
 call("GET","/control/v1/recovery",cap,"",remote,nil,401)
 call("POST","/control/v1/reconcile-epoch-disable-all-commit",cap,origin,remote,nil,401)
 var v View;if e=json.Unmarshal([]byte(raw),&v);e!=nil{t.Fatal(e)}
 enabled:=true;cmd:=Command{Session:v.Session,Revision:v.Revision,UUID:"gpu",Enabled:&enabled}
 call("POST","/control/v1/permission",cap,"",remote,cmd,401)
 call("POST","/control/v1/permission",cap,origin,remote,cmd,200)
 call("POST","/control/v1/permission",cap,origin,remote,cmd,409)
}
