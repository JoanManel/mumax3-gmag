package controlhttp

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
	"github.com/mumax/3/cmd/mumax3-server/internal/protectedworker"
)

func TestRecoveryEndpointReadOnlyAndDirtyRestart(t *testing.T) {
	dir:=t.TempDir()
	path:=filepath.Join(dir,"worker.db")
	ids:=[]gpucontrol.Identity{{UUID:"GPU-a",Slot:0}}
	m,e:=gpucontrol.Initialize(path,ids);if e!=nil{t.Fatal(e)}
	if e=m.SetEnabled("GPU-a",true);e!=nil{t.Fatal(e)}
	tok,e:=m.BeginClaim("GPU-a","private malformed peer");if e!=nil{t.Fatal(e)}
	if e=m.ResolveClaim(tok,gpucontrol.Ambiguous,"");e!=nil{t.Fatal(e)}
	if e=m.Close();e!=nil{t.Fatal(e)}
	m,e=gpucontrol.Open(path,ids);if e!=nil{t.Fatal(e)}
	defer m.Close()
	secret:=strings.Repeat("a",64)
	addr:="127.0.0.1:12345"
	h,e:=NewWithRecovery(m,addr,secret,dir,nil);if e!=nil{t.Fatal(e)}
	call:=func(method,path,token,host,origin string,want int)[]byte{
		t.Helper()
		req:=httptest.NewRequest(method,"http://"+addr+path,nil)
		if host!=""{req.Host=host}
		if origin!=""{req.Header.Set("Origin",origin)}
		if token!=""{req.Header.Set("Authorization","Bearer "+token)}
		w:=httptest.NewRecorder();h.ServeHTTP(w,req)
		if w.Code!=want{t.Fatal(w.Code,want,w.Body.String())}
		if w.Header().Get("Cache-Control")!="no-store"||strings.Contains(w.Body.String(),secret)||strings.Contains(w.Body.String(),"private malformed"){t.Fatal("unsafe diagnostic response")}
		return w.Body.Bytes()
	}
	const route="/control/v1/recovery"
	before:=m.ObserveRecovery()
	db,e:=os.ReadFile(path);if e!=nil{t.Fatal(e)}
	call("GET",route,"","","",401)
	call("GET",route,secret,"evil.example","",403)
	call("GET",route,secret,"","http://evil.example",403)
	call("GET",route+"?gpu=other",secret,"","",400)
	call("POST",route,secret,"","",405)
	var v protectedworker.RecoveryReport
	if e=json.Unmarshal(call("GET",route,secret,"","",200),&v);e!=nil{t.Fatal(e)}
	if !v.Devices[0].Uncertain||v.Devices[0].OperationID!=tok.OperationID||v.ProcessEvidence!="not_checked"{t.Fatal(v)}
	if !reflect.DeepEqual(before,m.ObserveRecovery()){t.Fatal("diagnostic endpoint mutated manager")}
	after,e:=os.ReadFile(path);if e!=nil||string(db)!=string(after){t.Fatal("diagnostic endpoint changed database",e)}
	if _,e=m.BeginClaim("GPU-a","peer");e==nil{t.Fatal("diagnostic released uncertain GPU")}
}

func TestRecoveryOriginEndpointAuthorization(t *testing.T){
 m,e:=gpucontrol.Initialize(filepath.Join(t.TempDir(),"state.db"),[]gpucontrol.Identity{{UUID:"GPU-a",Slot:0}})
 if e!=nil{t.Fatal(e)}
 defer m.Close()
 secret:=strings.Repeat("a",64)
 h,e:=NewWithRecovery(m,"127.0.0.1:12345",secret,t.TempDir(),nil);if e!=nil{t.Fatal(e)}
 for _,tc:=range []struct{method,token,body string;want int}{
  {"POST","","{}",401},
  {"GET",secret,"",405},
  {"POST",secret,"{}",400},
  {"POST",secret,`{"UUID":"GPU-a","OperationID":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","Origin":"127.0.0.1:9"}`,400},
  {"POST",secret,`{"UUID":"GPU-a","OperationID":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`,200},
 }{
  r:=httptest.NewRequest(tc.method,"http://127.0.0.1:12345/control/v1/recovery-origin",bytes.NewBufferString(tc.body))
  if tc.token!=""{r.Header.Set("Authorization","Bearer "+tc.token)}
  w:=httptest.NewRecorder();h.ServeHTTP(w,r)
  if w.Code!=tc.want{t.Fatal(tc,w.Code,w.Body.String())}
  if tc.want==200{
   var out protectedworker.OriginObservation
   if e=json.Unmarshal(w.Body.Bytes(),&out);e!=nil||out.Result!="not_eligible"{t.Fatal(out,e)}
  }
 }
}

func TestRecoverySpoolEndpointAuthorization(t *testing.T){
 m,e:=gpucontrol.Initialize(filepath.Join(t.TempDir(),"state.db"),[]gpucontrol.Identity{{UUID:"GPU-a",Slot:0}})
 if e!=nil{t.Fatal(e)}
 defer m.Close()
 secret:=strings.Repeat("a",64)
 h,e:=NewWithRecovery(m,"127.0.0.1:12345",secret,t.TempDir(),nil);if e!=nil{t.Fatal(e)}
 for _,tc:=range []struct{method,token,body string;want int}{
  {"POST","","{}",401},
  {"GET",secret,"",405},
  {"POST",secret,"{}",400},
  {"POST",secret,`{"UUID":"GPU-a","OperationID":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","Path":"../../private"}`,400},
  {"POST",secret,`{"UUID":"GPU-a","OperationID":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`,200},
 }{
  r:=httptest.NewRequest(tc.method,"http://127.0.0.1:12345/control/v1/recovery-spool",bytes.NewBufferString(tc.body))
  if tc.token!=""{r.Header.Set("Authorization","Bearer "+tc.token)}
  w:=httptest.NewRecorder();h.ServeHTTP(w,r)
  if w.Code!=tc.want{t.Fatal(tc,w.Code,w.Body.String())}
  if tc.want==200{
   var out protectedworker.SpoolObservation
   if e=json.Unmarshal(w.Body.Bytes(),&out);e!=nil||out.Result!="not_eligible"{t.Fatal(out,e)}
  }
 }
}

func TestRecoveryProcessEndpointAuthorization(t *testing.T){
 m,e:=gpucontrol.Initialize(filepath.Join(t.TempDir(),"state.db"),[]gpucontrol.Identity{{UUID:"GPU-a",Slot:0}})
 if e!=nil{t.Fatal(e)}
 defer m.Close()
 secret:=strings.Repeat("a",64)
 h,e:=NewWithRecovery(m,"127.0.0.1:12345",secret,t.TempDir(),nil);if e!=nil{t.Fatal(e)}
 for _,tc:=range []struct{method,token,body string;want int}{
  {"POST","","{}",401},
  {"GET",secret,"",405},
  {"POST",secret,"{}",400},
  {"POST",secret,`{"UUID":"GPU-a","OperationID":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","CgroupRoot":"/arbitrary"}`,400},
  {"POST",secret,`{"UUID":"GPU-a","OperationID":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`,200},
 }{
  r:=httptest.NewRequest(tc.method,"http://127.0.0.1:12345/control/v1/recovery-process",bytes.NewBufferString(tc.body))
  if tc.token!=""{r.Header.Set("Authorization","Bearer "+tc.token)}
  w:=httptest.NewRecorder();h.ServeHTTP(w,r)
  if w.Code!=tc.want{t.Fatal(tc,w.Code,w.Body.String())}
  if tc.want==200{
   var out protectedworker.ProcessObservation
   if e=json.Unmarshal(w.Body.Bytes(),&out);e!=nil||out.Result!="not_eligible"||out.ProcessEvidence!="unknown"{t.Fatal(out,e)}
  }
 }
}

func TestReconcileDeniedRequiresLocalSessionAndNoCallerProof(t *testing.T){
 m,e:=gpucontrol.Initialize(filepath.Join(t.TempDir(),"state.db"),[]gpucontrol.Identity{{UUID:"GPU-a",Slot:0}})
 if e!=nil{t.Fatal(e)}
 defer m.Close()
 secret:=strings.Repeat("a",64)
 h,e:=NewWithRecovery(m,"127.0.0.1:12345",secret,t.TempDir(),nil);if e!=nil{t.Fatal(e)}
 body:=map[string]any{"UUID":"GPU-a","OperationID":strings.Repeat("b",32),"Session":h.session,"Revision":"0"}
 for _,route:=range []string{"reconcile-denied-preview","reconcile-denied-commit","reconcile-completed-preview","reconcile-completed-commit","replay-publication-preview","replay-publication-commit"}{
  call:=func(method,token string,want int){
   t.Helper()
   b,_:=json.Marshal(body)
   r:=httptest.NewRequest(method,"http://127.0.0.1:12345/control/v1/"+route,bytes.NewReader(b))
   if token!=""{r.Header.Set("Authorization","Bearer "+token)}
   w:=httptest.NewRecorder();h.ServeHTTP(w,r)
   if w.Code!=want{t.Fatal(w.Code,want,w.Body.String())}
  }
  call("POST","",401)
  call("GET",secret,405)
  body["Session"]="old";call("POST",secret,409);body["Session"]=h.session
  body["Proof"]=true;call("POST",secret,400);delete(body,"Proof")
  call("POST",secret,200)
 }
}

func TestEpochRecoveryRequiresExplicitSession(t *testing.T){
 m,e:=gpucontrol.Initialize(filepath.Join(t.TempDir(),"state.db"),[]gpucontrol.Identity{{UUID:"GPU-a",Slot:0}})
 if e!=nil{t.Fatal(e)}
 defer m.Close()
 secret:=strings.Repeat("a",64)
 h,e:=NewWithRecovery(m,"127.0.0.1:12345",secret,t.TempDir(),nil);if e!=nil{t.Fatal(e)}
 for _,route:=range []string{"reconcile-epoch-preview","reconcile-epoch-disable-all-commit"}{
  for _,tc:=range []struct{method,token,session string;want int}{
   {"POST","","",401},{"GET",secret,h.session,405},{"POST",secret,"old",409},{"POST",secret,h.session,200},
  }{
   b,_:=json.Marshal(map[string]string{"Session":tc.session,"Revision":"0"})
   r:=httptest.NewRequest(tc.method,"http://127.0.0.1:12345/control/v1/"+route,bytes.NewReader(b))
   if tc.token!=""{r.Header.Set("Authorization","Bearer "+tc.token)}
   w:=httptest.NewRecorder();h.ServeHTTP(w,r)
   if w.Code!=tc.want{t.Fatal(w.Code,tc.want,w.Body.String())}
  }
 }
}
