package main

import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "sync/atomic"
 "time"
)
func TestTargets(t *testing.T) {
 got,e:=targets("192.0.2.1-3,192.0.2.2","35360-35361")
 if e!=nil || len(got)!=6 || got[0]!="192.0.2.1:35360" {t.Fatalf("%v %v",got,e)}
 for _,s:=range []string{"","192.0.2.256","192.0.2.9-1","1-255.1-255.0.1"} {
  if _,e:=targets(s,"35360");e==nil{t.Fatalf("accepted %q",s)}
 }
}
func TestProbeAndInventory(t *testing.T) {
 var mode atomic.Value
 mode.Store("ok")
 srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if r.Method!="GET" {t.Error("unexpected mutation")}
  switch r.URL.Path {
  case "/gpu-control/status":
   if mode.Load()=="offline" {http.Error(w,"unavailable",503);return}
   if mode.Load()=="partial" {w.Write([]byte(`[{"slot":0,"uuid":"GPU-test","enabled":false}]`));return}
   w.Write([]byte(`[{"slot":0,"uuid":"GPU-test","enabled":false,"busy":true}]`))
  case "/queue/status":
   if mode.Load()=="offline" {http.Error(w,"unavailable",503);return}
   w.Write([]byte(`{"queued":3,"running":2,"completed":1,"failed":0,"unknown":0}`))
  case "/node/info":http.NotFound(w,r)
  default:t.Errorf("unexpected route %s",r.URL.Path);http.NotFound(w,r)
  }
 }))
 defer srv.Close()
 addr:=strings.TrimPrefix(srv.URL,"http://")
 c:=client(time.Second)
 i:=&inventory{nodes:map[string]node{}}
 i.poll(context.Background(),c,[]string{addr})
 v:=i.snapshot()
 if v.Online!=1 || v.GPUCount!=1 || v.Busy!=1 || v.Enabled!=0 || v.Queued!=3 {t.Fatalf("%+v",v)}
 h:=handler(i,"127.0.0.1","35360")
 rr:=httptest.NewRecorder()
 h.ServeHTTP(rr,httptest.NewRequest("GET","/",nil))
 if rr.Code!=200 || !strings.Contains(rr.Body.String(),"Draining") || !strings.Contains(rr.Body.String(),"GPU-test") || !strings.Contains(rr.Body.String(),"</html>"){t.Fatalf("dashboard: %s",rr.Body.String())}
 rr=httptest.NewRecorder();h.ServeHTTP(rr,httptest.NewRequest("POST","/api/status",nil))
 if rr.Code!=405 {t.Fatal(rr.Code)}
 rr=httptest.NewRecorder();h.ServeHTTP(rr,httptest.NewRequest("GET","/api/status",nil))
 var reported view; if json.Unmarshal(rr.Body.Bytes(),&reported)!=nil || reported.Queued!=3 {t.Fatal(rr.Body.String())}
 mode.Store("partial");i.poll(context.Background(),c,[]string{addr})
 v=i.snapshot()
 if v.Online!=0 || v.GPUCoverage!=0 || v.QueueCoverage!=1 || v.Nodes[0].State()!="Partial" {t.Fatalf("%+v",v)}
 last:=v.Nodes[0].LastSeen
 mode.Store("offline");i.poll(context.Background(),c,[]string{addr})
 v=i.snapshot()
 if v.QueueCoverage!=0 || v.GPUCount!=0 || v.Queued!=0 || v.Nodes[0].State()!="Unavailable" || !last.Equal(v.Nodes[0].LastSeen) {t.Fatalf("%+v",v)}
}
func TestNoRedirectOrFalsePositive(t *testing.T) {
 target:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){t.Error("redirect followed")}))
 defer target.Close()
 srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){http.Redirect(w,r,target.URL,302)}))
 defer srv.Close()
 i:=&inventory{nodes:map[string]node{}}
 i.poll(context.Background(),client(time.Second),[]string{strings.TrimPrefix(srv.URL,"http://")})
 if len(i.snapshot().Nodes)!=0 {t.Fatal("unrecognized node added")}
}

func TestResolveName(t *testing.T) {
 ctx:=context.Background()
 addr:="192.0.2.10:35360"
 got:=resolveName(ctx,addr,func(_ context.Context,ip string)([]string,error){
  if ip!="192.0.2.10" {t.Fatalf("unexpected address %s",ip)}
  return []string{"compute.example."},nil
 })
 if got!="compute.example" {t.Fatalf("name %q",got)}
 got=resolveName(ctx,addr,func(_ context.Context,_ string)([]string,error){return nil,nil})
 if got!="" {t.Fatalf("unresolved name %q",got)}
}
func TestDashboardNames(t *testing.T) {
 i:=&inventory{nodes:map[string]node{
  "192.0.2.1:35360":{Address:"192.0.2.1:35360",Name:"compute.example"},
  "192.0.2.2:35360":{Address:"192.0.2.2:35360"},
 }}
 rr:=httptest.NewRecorder()
 handler(i,"192.0.2.1-2","35360").ServeHTTP(rr,httptest.NewRequest("GET","/",nil))
 for _,want:=range []string{"compute.example","192.0.2.1:35360","192.0.2.2:35360","</html>"} {
  if !strings.Contains(rr.Body.String(),want) {t.Fatalf("missing %q",want)}
 }
}
