package main

import (
 "context"
 "net"
 "net/http"
 "net/http/httptest"
 "net/url"
 "strconv"
 "strings"
 "sync/atomic"
 "testing"
 "time"
)
func TestRemoteControlDashboard(t *testing.T) {
 var enabled atomic.Bool
 var writes atomic.Int32
 srv:=httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  switch r.URL.Path {
  case "/node/info":w.Write([]byte(`{"mode":"managed","authority":"remote","gpus":[{"uuid":"GPU-test","model":"Example GPU","memory_mib":8192}]}`));return
  case "/gpu-control/permission":
   if r.Method!="POST"{t.Error("wrong mutation method")};writes.Add(1);enabled.Store(true)
  case "/gpu-control/status":
  default:t.Error("unexpected route");http.NotFound(w,r);return
  }
  state:="false";if enabled.Load(){state="true"}
  w.Write([]byte(`[{"slot":0,"uuid":"GPU-test","enabled":`+state+`,"busy":false}]`))
 }))
 defer srv.Close()
 host,ps,e:=net.SplitHostPort(strings.TrimPrefix(srv.URL,"https://"));if e!=nil{t.Fatal(e)}
 port,e:=strconv.Atoi(ps);if e!=nil{t.Fatal(e)}
 c:=&remoteClient{srv.Client(),port}
 addr:=net.JoinHostPort(host,"35360")
 n:=node{Address:addr,Mode:"managed",Authority:"remote",observed:time.Now()}
 c.verify(context.Background(),&n)
 if !n.RemoteVerified || (*n.GPUs)[0].Model!="Example GPU"{t.Fatalf("%+v",n)}
 i:=&inventory{nodes:map[string]node{addr:n},remote:c,host:"127.0.0.1:35362",csrf:"test-secret"}
 h:=handler(i,"127.0.0.1","35360")
 request:=func(method,path,hostname,csrf,origin,address string)*httptest.ResponseRecorder{
  form:=url.Values{"csrf":{csrf},"address":{address},"uuid":{"GPU-test"},"action":{"enable"}}
  r:=httptest.NewRequest(method,"http://"+hostname+path,strings.NewReader(form.Encode()))
  r.RemoteAddr="127.0.0.1:12345";r.Header.Set("Content-Type","application/x-www-form-urlencoded")
  if origin!=""{r.Header.Set("Origin",origin)}
  w:=httptest.NewRecorder();h.ServeHTTP(w,r);return w
 }
 rr:=request("GET","/",i.host,"","",addr)
 if rr.Code!=200||!strings.Contains(rr.Body.String(),"Enable all")||!strings.Contains(rr.Body.String(),"Example GPU")||!strings.Contains(rr.Body.String(),"</html>"){t.Fatal(rr.Body.String())}
 if rr.Header().Get("Referrer-Policy")!="same-origin" {t.Fatal("form navigation must preserve same-origin Origin header")}
 if request("POST","/control",i.host,i.csrf,"null",addr).Code!=403 {t.Fatal("opaque origin accepted")}
 if request("GET","/control",i.host,i.csrf,"",addr).Code!=405 {t.Fatal("GET mutated")}
 if request("POST","/control",i.host,"wrong","",addr).Code!=403 {t.Fatal("bad CSRF accepted")}
 if request("POST","/control","evil.example",i.csrf,"",addr).Code!=403 {t.Fatal("bad host accepted")}
 if request("POST","/control",i.host,i.csrf,"http://evil.example",addr).Code!=403 {t.Fatal("bad origin accepted")}
 if request("POST","/control",i.host,i.csrf,"","192.0.2.1:35360").Code!=403 {t.Fatal("unknown node accepted")}
 if writes.Load()!=0 {t.Fatal("unexpected mutations")}
 if request("POST","/control",i.host,i.csrf,"http://"+i.host,addr).Code!=303 {t.Fatal("valid control rejected")}
 if writes.Load()!=1||!enabled.Load() {t.Fatal("mutation failed")}
 rr=request("GET","/api/status",i.host,"","",addr)
 if strings.Contains(rr.Body.String(),i.csrf){t.Fatal("csrf leaked via API")}
}
