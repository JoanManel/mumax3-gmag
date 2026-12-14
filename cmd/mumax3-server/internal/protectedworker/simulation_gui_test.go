package protectedworker

import (
 "io"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "sync/atomic"
 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
 "github.com/mumax/3/cmd/mumax3-server/internal/browseraccess"
)
func TestSimulationGUIExactAttemptGateway(t *testing.T){
 var calls atomic.Int32
 backend:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  calls.Add(1)
  if r.Header.Get("Authorization")!=""||r.Header.Get("Cookie")!=""{t.Error("credential forwarded")}
  if r.URL.Path!="/"&&r.URL.Path!="/plot/1"{t.Error("wrong target path",r.URL.Path)}
  _,_=io.WriteString(w,"synthetic GUI "+r.Method)
 }))
 defer backend.Close()
 views:=NewSimulationViews()
 tok:=gpucontrol.Token{UUID:"GPU-fixture",Sequence:1,OperationID:strings.Repeat("a",32)}
 s:=gpucontrol.DurableStatus{Status:gpucontrol.Status{Identity:gpucontrol.Identity{UUID:tok.UUID},Activity:gpucontrol.Running,Token:tok,JobID:"user/job.mx3"},Healthy:true}
 report,closeView:=views.open(tok,s.JobID);defer closeView()
 if views.URL(s)!=""{t.Fatal("unobserved link")}
 for _,invalid:=range []string{"0.0.0.0:123","127.0.0.1:0","127.0.0.1:0123","127.0.0.1:65536","localhost:123","http://127.0.0.1:123"}{
  if e:=report(invalid);e==nil{t.Fatal("invalid address",invalid)}
 }
 addr:=strings.TrimPrefix(backend.URL,"http://")
 if e:=report(addr);e!=nil{t.Fatal(e)}
 if e:=report(addr);e!=nil{t.Fatal(e)}
 if e:=report("127.0.0.1:1");e==nil{t.Fatal("changed target")}
 link:=views.URL(s)
 if link==""||link==backend.URL||!strings.HasSuffix(link,tok.OperationID){t.Fatal(link)}
 other:=s;other.Token.Sequence++;if views.URL(other)!=""{t.Fatal("stale token")}
 other=s;other.JobID="different";if views.URL(other)!=""{t.Fatal("wrong job")}
 other=s;other.Uncertain=true;if views.URL(other)!=""{t.Fatal("uncertain link")}
 origin:=strings.TrimSuffix(link,"/gmag-open/"+tok.OperationID)
 client:=&http.Client{Transport:&http.Transport{Proxy:nil,DisableKeepAlives:true}}
 call:=func(method,address,requestOrigin,referer string,want int){
  t.Helper()
  req,e:=http.NewRequest(method,address,strings.NewReader("fixture"));if e!=nil{t.Fatal(e)}
  if requestOrigin!=""{req.Header.Set("Origin",requestOrigin)}
  if referer!=""{req.Header.Set("Referer",referer)}
  req.Header.Set("Authorization","Bearer fixture")
  req.Header.Set("Cookie","fixture=private")
  resp,e:=client.Do(req);if e!=nil{t.Fatal(e)}
  defer resp.Body.Close();_,_=io.Copy(io.Discard,resp.Body)
  if resp.StatusCode!=want{t.Fatal(method,address,resp.StatusCode,want)}
 }
 call("GET",link,"","",200)
 call("GET",origin+"/gmag-open/"+strings.Repeat("b",32),"","",404)
 call("PUT",link,"http://evil.example","",403)
 call("PUT",link,"","",403)
 call("PUT",link,origin,link,200)
 call("POST",link,origin,link,200)
 call("GET",origin+"/plot/1","","",404)
 call("GET",origin+"/plot/1","",link,200)
 if calls.Load()!=4{t.Fatal("unexpected backend calls",calls.Load())}
 closeView()
 if views.URL(s)!=""||report(addr)==nil{t.Fatal("closed view reopened")}
}

func TestRemoteGUIExactOperationAndClient(t *testing.T){
 backend:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if r.Header.Get("Authorization")!=""||r.Header.Get("Cookie")!=""{t.Error("credential forwarded")}
  _,_=io.WriteString(w,"synthetic remote "+r.Method+" "+r.URL.Path)
 }))
 defer backend.Close()
 views:=NewSimulationViews()
 tok:=gpucontrol.Token{UUID:"GPU-fixture",Sequence:1,OperationID:strings.Repeat("c",32)}
 report,closeView:=views.open(tok,"user/job.mx3");defer closeView()
 if e:=report(strings.TrimPrefix(backend.URL,"http://"));e!=nil{t.Fatal(e)}
 access,e:=browseraccess.New("127.0.0.1/32");if e!=nil{t.Fatal(e)}
 origin:="https://192.0.2.1:35500"
 entry:="/gmag-open/"+tok.OperationID
 handler:=views.remoteHandler(origin,access)
 call:=func(method,path,peer,requestOrigin,referer string,want int){
  t.Helper()
  r:=httptest.NewRequest(method,origin+path,strings.NewReader("fixture"))
  r.RemoteAddr=peer
  r.Header.Set("X-Forwarded-For","127.0.0.1")
  if requestOrigin!=""{r.Header.Set("Origin",requestOrigin)}
  if referer!=""{r.Header.Set("Referer",referer)}
  r.Header.Set("Authorization","Bearer fixture")
  r.Header.Set("Cookie","fixture=private")
  w:=httptest.NewRecorder();handler.ServeHTTP(w,r)
  if w.Code!=want{t.Fatal(method,path,w.Code,want,w.Body.String())}
  if want==200&&!strings.HasPrefix(w.Body.String(),"synthetic remote"){t.Fatal(w.Body.String())}
 }
 local:="127.0.0.1:4567"
 call("GET",entry,"192.0.2.2:4567","","",403)
 call("GET","/control/v1/status",local,"","",404)
 call("GET","/coordination/v1/status",local,"","",404)
 call("GET",entry,local,"","",200)
 call("PUT",entry,local,origin,"",200)
 call("PUT",entry,local,"https://evil.example","",403)
 call("POST",entry,local,"","",403)
 call("GET","/plot/1",local,"",origin+entry,200)
 call("GET","/plot/1",local,"",origin+"/gmag-open/"+strings.Repeat("d",32),404)
 call("GET","/gmag-open/"+strings.Repeat("d",32),local,"","",404)
 closeView()
 call("GET",entry,local,"","",404)
}
