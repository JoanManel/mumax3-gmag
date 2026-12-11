package checkedexec

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mumax/3/cmd/mumax3-server/internal/gpubinding"
	"github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
)

const gpu = "GPU-11111111-1111-1111-1111-111111111111"

func TestMain(m *testing.M) {
	if os.Getenv("GMAG_EXEC_FIXTURE")=="1" {
		if os.Getenv("CUDA_VISIBLE_DEVICES")!=gpu||len(os.Args)!=6||os.Args[1]!="-gpu=0" {os.Exit(9)}
		fmt.Println("synthetic execution log")
		if dir:=os.Getenv("GMAG_EXEC_BARRIER");dir!="" {
			if err:=os.WriteFile(filepath.Join(dir,"started"),nil,0600);err!=nil{os.Exit(10)}
			deadline:=time.Now().Add(20*time.Second)
			for{
				if _,err:=os.Stat(filepath.Join(dir,"release"));err==nil{break}
				if time.Now().After(deadline){os.Exit(11)}
				time.Sleep(10*time.Millisecond)
			}
		}
		code,_:=strconv.Atoi(os.Getenv("GMAG_EXEC_EXIT"))
		os.Exit(code)
	}
	os.Exit(m.Run())
}

type origin struct {
	mu sync.Mutex
	calls []string
	files map[string]string
	made bool
	fail string
	heartbeats int
	beat chan struct{}
}

func (o *origin) ServeHTTP(w http.ResponseWriter,r *http.Request){
	o.mu.Lock()
	defer o.mu.Unlock()
	p:=r.URL.Path
	o.calls=append(o.calls,p)
	b,_:=io.ReadAll(r.Body)
	if p=="/put/user/job.out/alive" {
		o.heartbeats++
		if o.heartbeats==2&&o.beat!=nil{close(o.beat)}
		if o.fail=="heartbeat"&&o.heartbeats>=2{http.Error(w,"injected heartbeat failure",500);return}
	}
	if p==o.fail{http.Error(w,"injected failure",500);return}
	switch{
	case p=="/mkdir/user/job.out":
		if o.made{http.Error(w,"already exists",500);return};o.made=true
	case p=="/do/WhatsTheTime/":fmt.Fprint(w,time.Now().Format(time.UnixDate))
	case strings.HasPrefix(p,"/put/user/job.out/"):o.files[p]=string(b)
	case p=="/touch/user/job.out/stdout.txt":o.files[p]=""
	case p=="/append/user/job.out/stdout.txt":
		old:=o.files["/touch/user/job.out/stdout.txt"]
		if r.URL.Query().Get("size")!=strconv.Itoa(len(old)){http.Error(w,"bad offset",500);return}
		o.files["/touch/user/job.out/stdout.txt"]=old+string(b)
	case strings.HasPrefix(p,"/do/AddFairShare/user/"):
	case strings.HasPrefix(p,"/do/UpdateJob/"):fmt.Fprint(w,"updated "+strings.TrimPrefix(p,"/do/UpdateJob/"))
	default:http.Error(w,"unexpected path",500)
	}
}

func setup(t *testing.T,o *origin)(*gpucontrol.DurableManager,gpucontrol.Token,gpubinding.Binding,Config){
	t.Helper()
	o.files=map[string]string{}
	s:=httptest.NewServer(o)
	t.Cleanup(s.Close)
	m,e:=gpucontrol.Initialize(filepath.Join(t.TempDir(),"state.sqlite3"),[]gpucontrol.Identity{{UUID:gpu,Slot:0}})
	if e!=nil{t.Fatal(e)}
	t.Cleanup(func(){_ = m.Close()})
	if e=m.SetEnabled(gpu,true);e!=nil{t.Fatal(e)}
	peer:=strings.TrimPrefix(s.URL,"http://")
	token,e:=m.BeginClaim(gpu,peer)
	if e!=nil{t.Fatal(e)}
	if e=m.ResolveClaim(token,gpucontrol.Granted,peer+"/user/job.mx3");e!=nil{t.Fatal(e)}
	exe,e:=os.Executable();if e!=nil{t.Fatal(e)}
	env:=[]string{}
	for _,entry:=range os.Environ(){
		k,_,_:=strings.Cut(entry,"=")
		if strings.EqualFold(k,"CUDA_VISIBLE_DEVICES")||strings.HasPrefix(k,"GMAG_EXEC_"){continue}
		env=append(env,entry)
	}
	env=append(env,"GMAG_EXEC_FIXTURE=1")
	return m,token,gpubinding.Binding{UUID:gpu,Slot:0},Config{Executable:exe,WorkDir:t.TempDir(),SpoolDir:t.TempDir(),Node:"127.0.0.1:12345",GUI:"127.0.0.1:35367",ParentEnv:env,RequestTimeout:2*time.Second,HeartbeatInterval:20*time.Millisecond}
}

func TestPublicationAndNonzeroExit(t *testing.T){
	for _,code:=range []int{0,7}{
		t.Run(strconv.Itoa(code),func(t *testing.T){
			o:=&origin{}
			m,token,b,cfg:=setup(t,o)
			cfg.ParentEnv=append(cfg.ParentEnv,"GMAG_EXEC_EXIT="+strconv.Itoa(code))
			r,e:=Execute(m,token,b,cfg)
			if e!=nil||!r.Published||r.ExitCode!=code{t.Fatal(r,e)}
			s:=m.Snapshot()[0]
			if s.Activity!=gpucontrol.Finishing||s.Uncertain||s.Eligible()||s.Drained(){t.Fatal(s)}
			o.mu.Lock()
			defer o.mu.Unlock()
			status:="0";if code!=0{status="1"}
			if o.files["/put/user/job.out/exitstatus"]!=status||!strings.Contains(o.files["/touch/user/job.out/stdout.txt"],"synthetic execution log"){t.Fatal(o.files)}
			if o.calls[len(o.calls)-1]!="/do/UpdateJob/"+s.JobID{t.Fatal(o.calls)}
			for _,p:=range o.calls{if code!=0&&strings.Contains(p,"AddFairShare"){t.Fatal("fair-share for failed process")}}
		})
	}
}

func TestPublicationFailuresRetainOperation(t *testing.T){
	for _,failure:=range []string{"existing","launch","/put/user/job.out/start","/append/user/job.out/stdout.txt","/put/user/job.out/duration","/put/user/job.out/exitstatus","/do/UpdateJob/"}{
		t.Run(failure,func(t *testing.T){
			o:=&origin{fail:failure,made:failure=="existing"}
			m,token,b,cfg:=setup(t,o)
			if failure=="launch"{cfg.Executable=filepath.Join(cfg.WorkDir,"absent.exe")}
			if failure=="/do/UpdateJob/"{o.fail+=m.Snapshot()[0].JobID}
			r,e:=Execute(m,token,b,cfg)
			if e==nil||r.Published{t.Fatal(r,e)}
			s:=m.Snapshot()[0]
			if !s.Uncertain||s.Eligible()||s.Drained()||s.Token!=token{t.Fatal(s)}
			o.mu.Lock();defer o.mu.Unlock()
			if failure!="/do/UpdateJob/"&&o.files["/put/user/job.out/exitstatus"]!=""{t.Fatal("premature status",o.files)}
			if failure=="existing"&&len(o.calls)!=1{t.Fatal(o.calls)}
		})
	}
}

func TestDisableAndJoinedHeartbeat(t *testing.T){
	for _,fail:=range []bool{false,true}{
		t.Run(strconv.FormatBool(fail),func(t *testing.T){
			o:=&origin{beat:make(chan struct{})}
			if fail{o.fail="heartbeat"}
			m,token,b,cfg:=setup(t,o)
			dir:=t.TempDir()
			cfg.ParentEnv=append(cfg.ParentEnv,"GMAG_EXEC_BARRIER="+dir)
			type outcome struct{r Result;e error}
			done:=make(chan outcome,1)
			go func(){r,e:=Execute(m,token,b,cfg);done<-outcome{r,e}}()
			deadline:=time.Now().Add(10*time.Second)
			for{if _,e:=os.Stat(filepath.Join(dir,"started"));e==nil{break};if time.Now().After(deadline){t.Fatal("fixture not started")};time.Sleep(10*time.Millisecond)}
			select{case <-o.beat:case <-time.After(5*time.Second):t.Fatal("no heartbeat")}
			if e:=m.SetEnabled(gpu,false);e!=nil{t.Fatal(e)}
			if m.Snapshot()[0].Drained(){t.Fatal("premature drain")}
			if _,e:=Execute(m,token,b,cfg);e==nil{t.Fatal("duplicate launch accepted")}
			select{case x:=<-done:t.Fatal("premature completion",x);default:}
			if e:=os.WriteFile(filepath.Join(dir,"release"),nil,0600);e!=nil{t.Fatal(e)}
			var x outcome
			select{case x=<-done:case <-time.After(10*time.Second):t.Fatal("fixture did not finish")}
			if fail!=(x.e!=nil)||x.r.Published==fail{t.Fatal(x)}
			s:=m.Snapshot()[0]
			if s.Enabled||s.Drained()||s.Eligible()||s.Uncertain!=fail||s.Activity!=gpucontrol.Finishing{t.Fatal(s)}
			o.mu.Lock()
			n:=len(o.calls)
			if fail&&o.files["/put/user/job.out/exitstatus"]!=""{o.mu.Unlock();t.Fatal("status despite heartbeat failure")}
			o.mu.Unlock()
			time.Sleep(70*time.Millisecond)
			o.mu.Lock();defer o.mu.Unlock()
			if len(o.calls)!=n{t.Fatal("heartbeat continued after return")}
		})
	}
}
