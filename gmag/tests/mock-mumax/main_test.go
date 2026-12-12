package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const gpuA = "GPU-11111111-1111-1111-1111-111111111111"
const gpuB = "GPU-22222222-2222-2222-2222-222222222222"

func env(values map[string]string) func(string)(string,bool) {
	return func(key string)(string,bool){ v,ok:=values[key]; return v,ok }
}
func TestProbeCLI(t *testing.T) {
	e:=env(map[string]string{"GMAG_MOCK_UUIDS":gpuA+","+gpuB,"CUDA_VISIBLE_DEVICES":gpuB})
	var out, errOut bytes.Buffer
	if code:=run([]string{"-test","-gpu=0"},e,&out,&errOut);code!=0 || !strings.Contains(out.String(),gpuB) { t.Fatal(code,out.String(),errOut.String()) }
	if code:=run([]string{"-test","-gpu=1"},e,io.Discard,io.Discard);code==0 {t.Fatal("hidden ordinal accepted")}
	if code:=run([]string{"-test","-v"},env(map[string]string{"GMAG_MOCK_UUIDS":"","CUDA_VISIBLE_DEVICES":""}),io.Discard,io.Discard);code==0 {t.Fatal("empty inventory accepted")}
}
func TestRejectNonLoopback(t *testing.T) {
	for _, raw:=range []string{"http://example.invalid:80/a.mx3","http://localhost:80/a.mx3","https://127.0.0.1:80/a.mx3","http://127.0.0.1:80/a/../b.mx3","http://127.0.0.1:80/a.mx3?x=1"} {
		if _,err:=loopbackURL(raw);err==nil {t.Fatal(raw)}
	}
}
func TestSyntheticJobAndBarrier(t *testing.T) {
	dir:=t.TempDir()
	results:=make(chan string,1)
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		switch r.URL.Path {
		case "/read/user/job.mx3": io.WriteString(w,"ignored input")
		case "/put/user/job.out/mock-result.txt":
			b,err:=io.ReadAll(r.Body);if err!=nil {http.Error(w,err.Error(),500);return};results<-string(b)
		default: http.Error(w,"unexpected path",404)
		}
	}))
	defer server.Close()
	done:=make(chan int,1)
	go func(){done<-run([]string{"-gpu=0","-http=127.0.0.1:35367","-cache=","-f=0",server.URL+"/user/job.mx3"},env(map[string]string{"GMAG_MOCK_UUIDS":gpuA,"GMAG_MOCK_CONTROL_DIR":dir}),io.Discard,io.Discard)}()
	deadline:=time.Now().Add(5*time.Second)
	for {
		if _,err:=os.Stat(filepath.Join(dir,"started"));err==nil {break}
		if time.Now().After(deadline){t.Fatal("no start marker")}
		time.Sleep(10*time.Millisecond)
	}
	select {case <-results:t.Fatal("result before release");default:}
	if err:=os.WriteFile(filepath.Join(dir,"release"),nil,0600);err!=nil {t.Fatal(err)}
	select {case code:=<-done: if code!=0{t.Fatal(code)};case <-time.After(5*time.Second):t.Fatal("mock did not finish")}
	select {case result:=<-results:if !strings.Contains(result,"SYNTHETIC TEST ONLY")||!strings.Contains(result,gpuA){t.Fatal(result)};default:t.Fatal("missing result")}
}
func TestInjectedFailureAndReadError(t *testing.T) {
	server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if r.URL.Path=="/read/user/job.mx3" {io.WriteString(w,"ignored");return}
		if strings.HasPrefix(r.URL.Path,"/put/") {t.Error("unexpected output write",r.URL.Path)}
		http.Error(w,"unexpected",404)
	}))
	defer server.Close()
	if code:=run([]string{server.URL+"/user/job.mx3"},env(map[string]string{"GMAG_MOCK_UUIDS":gpuA,"GMAG_MOCK_EXIT":"7"}),io.Discard,io.Discard);code!=7 {t.Fatal(code)}
	if code:=run([]string{server.URL+"/user/missing.mx3"},env(map[string]string{"GMAG_MOCK_UUIDS":gpuA}),io.Discard,io.Discard);code==0 {t.Fatal("read error accepted")}
}
