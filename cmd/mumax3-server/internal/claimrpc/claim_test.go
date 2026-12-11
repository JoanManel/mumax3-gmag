package claimrpc

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
)

const gpu="GPU-fixture"
const node="127.0.0.1:12345"

func setup(t *testing.T, timeout time.Duration)(*gpucontrol.DurableManager,*Client,string){
	t.Helper()
	p:=filepath.Join(t.TempDir(),"state.sqlite3")
	m,e:=gpucontrol.Initialize(p,[]gpucontrol.Identity{{UUID:gpu,Slot:0}})
	if e!=nil{t.Fatal(e)}
	t.Cleanup(func(){_ = m.Close()})
	if e=m.SetEnabled(gpu,true);e!=nil{t.Fatal(e)}
	c,e:=New(m,timeout);if e!=nil{t.Fatal(e)}
	return m,c,p
}
func peerOf(s *httptest.Server)string{return strings.TrimPrefix(s.URL,"http://")}
func TestNoGrantAndDisabled(t *testing.T){
	m,c,_:=setup(t,time.Second)
	var calls atomic.Int32
	s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		calls.Add(1)
		if r.Method!="POST"||r.URL.Path!="/do/GiveJob/"+node{t.Error(r.Method,r.URL.Path)}
		w.WriteHeader(200)
	}))
	defer s.Close()
	r,e:=c.Claim(context.Background(),gpu,peerOf(s),node)
	if e!=nil||r.Outcome!=gpucontrol.NoGrant||!m.Snapshot()[0].Eligible(){t.Fatal(r,e,m.Snapshot())}
	if e=m.SetEnabled(gpu,false);e!=nil{t.Fatal(e)}
	_,e=c.Claim(context.Background(),gpu,peerOf(s),node)
	if !errors.Is(e,gpucontrol.ErrBlocked)||calls.Load()!=1{t.Fatal(e,calls.Load())}
}
func TestDisableDuringGrantedClaim(t *testing.T){
	m,c,p:=setup(t,5*time.Second)
	entered,release:=make(chan struct{}),make(chan struct{})
	s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		close(entered)
		<-release
		fmt.Fprint(w,r.Host+"/user/job.mx3")
	}))
	defer s.Close()
	defer func(){select{case <-release:default:close(release)}}()
	type response struct{r Result;e error}
	done:=make(chan response,1)
	go func(){r,e:=c.Claim(context.Background(),gpu,peerOf(s),node);done<-response{r,e}}()
	select{case <-entered:case <-time.After(5*time.Second):t.Fatal("request did not arrive")}
	if e:=m.SetEnabled(gpu,false);e!=nil{t.Fatal(e)}
	if m.Snapshot()[0].Drained(){t.Fatal("premature drain")}
	_,e:=c.Claim(context.Background(),gpu,peerOf(s),node)
	if !errors.Is(e,gpucontrol.ErrBlocked){t.Fatal(e)}
	close(release)
	got:=<-done
	if got.e!=nil||got.r.Outcome!=gpucontrol.Granted||got.r.JobID!=peerOf(s)+"/user/job.mx3"{t.Fatal(got)}
	if e=m.Close();e!=nil{t.Fatal(e)}
	restored,e:=gpucontrol.Open(p,[]gpucontrol.Identity{{UUID:gpu,Slot:0}})
	if e!=nil{t.Fatal(e)}
	defer restored.Close()
	state:=restored.Snapshot()[0]
	if !state.Uncertain||state.JobID!=got.r.JobID||state.Token!=got.r.Token||state.Enabled||state.Drained(){t.Fatal(state)}
}
func TestAmbiguousResponses(t *testing.T){
	for _,kind:=range []string{"status","redirect","oversize","foreign","truncated","timeout","windows-path","whitespace"}{
		t.Run(kind,func(t *testing.T){
			m,c,_:=setup(t,200*time.Millisecond)
			var calls atomic.Int32
			s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				calls.Add(1)
				switch kind{
				case "status":http.Error(w,"error",500)
				case "redirect":http.Redirect(w,r,"/other",302)
				case "oversize":fmt.Fprint(w,strings.Repeat("x",maxReply+1))
				case "foreign":fmt.Fprint(w,"other:99/user/job.mx3")
				case "truncated":w.Header().Set("Content-Length","100");fmt.Fprint(w,r.Host+"/user/job.mx3")
				case "timeout":<-r.Context().Done()
				case "windows-path":fmt.Fprint(w,r.Host+"/user\\job.mx3")
				case "whitespace":fmt.Fprint(w," ")
				}
			}))
			defer s.Close()
			r,e:=c.Claim(context.Background(),gpu,peerOf(s),node)
			if e==nil||r.Outcome!=gpucontrol.Ambiguous||!m.Snapshot()[0].Uncertain||calls.Load()!=1{t.Fatal(r,e,m.Snapshot(),calls.Load())}
			_,e=c.Claim(context.Background(),gpu,peerOf(s),node)
			if !errors.Is(e,gpucontrol.ErrBlocked)||calls.Load()!=1{t.Fatal(e,calls.Load())}
		})
	}
}
func TestPreDispatchValidation(t *testing.T){
	m,c,_:=setup(t,time.Second)
	ctx,cancel:=context.WithCancel(context.Background());cancel()
	if _,e:=c.Claim(ctx,gpu,"127.0.0.1:99",node);!errors.Is(e,context.Canceled){t.Fatal(e)}
	if _,e:=c.Claim(context.Background(),gpu,"bad/path",node);e==nil{t.Fatal("invalid address accepted")}
	if !m.Snapshot()[0].Eligible(){t.Fatal(m.Snapshot())}
}

func TestGrantPersistenceFailure(t *testing.T) {
	m,c,p:=setup(t,time.Second)
	// Test-only injection using a separate connection, not a supported
	// production writer. Fail only the transaction recording the grant.
	db,e:=sql.Open("sqlite",p)
	if e!=nil{t.Fatal(e)}
	_,e=db.Exec("CREATE TRIGGER reject_grant BEFORE INSERT ON operations WHEN NEW.job_id IS NOT NULL BEGIN SELECT RAISE(ABORT,'injected grant persistence failure'); END")
	if e!=nil{_ = db.Close();t.Fatal(e)}
	if e=db.Close();e!=nil{t.Fatal(e)}
	s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){fmt.Fprint(w,r.Host+"/user/job.mx3")}))
	defer s.Close()
	result,e:=c.Claim(context.Background(),gpu,peerOf(s),node)
	if !errors.Is(e,gpucontrol.ErrPersistence)||result.Outcome!=gpucontrol.Granted||result.JobID==""{t.Fatal(result,e)}
	state:=m.Snapshot()[0]
	if state.Healthy||state.Eligible()||state.Drained()||state.Activity!=gpucontrol.Claiming||state.JobID!=""||state.Token!=result.Token{t.Fatal(state)}
	if e=m.Close();!errors.Is(e,gpucontrol.ErrPersistence){t.Fatal(e)}
	reopened,e:=gpucontrol.Open(p,[]gpucontrol.Identity{{UUID:gpu,Slot:0}})
	if e!=nil{t.Fatal(e)}
	defer reopened.Close()
	state=reopened.Snapshot()[0]
	if !state.Uncertain||!state.RecoveryRequired||state.Eligible()||state.Token!=result.Token{t.Fatal(state)}
}
