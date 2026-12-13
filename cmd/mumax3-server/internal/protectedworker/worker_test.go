package protectedworker

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mumax/3/cmd/mumax3-server/internal/attemptfs"
	"github.com/mumax/3/cmd/mumax3-server/internal/gpubinding"
	"github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
	"github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

const gpu="GPU-11111111-1111-1111-1111-111111111111"
const originID="11111111111111111111111111111111"
const worker="fixture"

func fixture(t *testing.T,server *httptest.Server)(*gpucontrol.DurableManager,gpubinding.Binding,Config){
	t.Helper()
	m,e:=gpucontrol.Initialize(filepath.Join(t.TempDir(),"state.sqlite3"),[]gpucontrol.Identity{{UUID:gpu,Slot:0}})
	if e!=nil{t.Fatal(e)}
	t.Cleanup(func(){_ = m.Close()})
	if e=m.SetEnabled(gpu,true);e!=nil{t.Fatal(e)}
	exe,e:=os.Executable();if e!=nil{t.Fatal(e)}
	return m,gpubinding.Binding{UUID:gpu,Slot:0},Config{
		Origin:strings.TrimPrefix(server.URL,"http://"),OriginID:originID,Worker:worker,Credential:strings.Repeat("a",64),
		Executable:exe,WorkDir:t.TempDir(),SpoolDir:t.TempDir(),ParentEnv:[]string{},
		RequestTimeout:2*time.Second,HeartbeatInterval:20*time.Millisecond,
	}
}

func TestProtectedClaimDispositions(t *testing.T){
	for _,kind:=range []string{"empty","status","redirect","truncated","wrong-worker","wrong-operation","wrong-origin","wrong-gpu","unknown","bad-path","replayed-active","bad-json"}{
		t.Run(kind,func(t *testing.T){
			var calls atomic.Int32
			s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
				calls.Add(1)
				if r.Method!="POST"||r.URL.Path!="/gmag/v1/grant"{t.Error("unexpected route",r.URL.Path);http.Error(w,"bad",500);return}
				var in origingrant.ClaimRequest
				if e:=json.NewDecoder(r.Body).Decode(&in);e!=nil{t.Error(e);return}
				req:=origingrant.Request{OriginID:in.OriginID,OperationID:in.OperationID,Worker:worker,GPU:in.GPU}
				rec:=origingrant.Record{Request:req,State:origingrant.NoGrant,ExitStatus:-1}
				out:=origingrant.Reply{OriginID:in.OriginID,Found:true,Record:&rec}
				switch kind{
				case "status":http.Error(w,"error",503);return
				case "redirect":http.Redirect(w,r,"/other",302);return
				case "truncated":w.Header().Set("Content-Length","1000");fmt.Fprint(w,"{");return
				case "wrong-worker":rec.Request.Worker="other"
				case "wrong-operation":rec.Request.OperationID=originID
				case "wrong-origin":out.OriginID=strings.Repeat("2",32)
				case "wrong-gpu":rec.Request.GPU="other"
				case "unknown":out.Found=false;out.Record=nil
				case "bad-path":rec.State=origingrant.Active;rec.Job="../other.mx3"
				case "replayed-active":rec.State=origingrant.Active;rec.Job="user/job.mx3";rec.HeartbeatNS=1
				case "bad-json":fmt.Fprint(w,"{} {}");return
				}
				_ = json.NewEncoder(w).Encode(out)
			}))
			defer s.Close()
			m,b,cfg:=fixture(t,s)
			res,e:=RunOnce(m,b,cfg)
			state:=m.Snapshot()[0]
			if kind=="empty"{
				if e!=nil||!res.NoGrant||!state.Eligible(){t.Fatal(res,e,state)}
			}else{
				if e==nil||res.NoGrant||!state.Uncertain||state.Eligible()||state.Token!=res.Token{t.Fatal(res,e,state)}
				if _,e=RunOnce(m,b,cfg);!errors.Is(e,gpucontrol.ErrBlocked){t.Fatal(e)}
			}
			if calls.Load()!=1||res.Child.ExitCode!=-1||res.LogPath!=""||res.Published{t.Fatal(calls.Load(),res)}
		})
	}
}

func TestInitialHeartbeatFailurePreventsLaunch(t *testing.T){
	var calls atomic.Int32
	s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		calls.Add(1)
		switch r.URL.Path{
		case "/gmag/v1/grant":
			var in origingrant.ClaimRequest
			if e:=json.NewDecoder(r.Body).Decode(&in);e!=nil{t.Error(e);return}
			rec:=origingrant.Record{Request:origingrant.Request{OriginID:in.OriginID,OperationID:in.OperationID,Worker:worker,GPU:in.GPU},State:origingrant.Active,Job:"user/job.mx3",ExitStatus:-1}
			_ = json.NewEncoder(w).Encode(origingrant.Reply{OriginID:in.OriginID,Found:true,Record:&rec})
		case attemptfs.Route:
			if r.URL.Query().Get("action")!="prepare"{t.Error("unexpected file action");http.Error(w,"bad",500);return}
			w.WriteHeader(200)
		case "/gmag/v1/heartbeat":
			http.Error(w,"failed",503)
		default:t.Error("unexpected action",r.URL.Path);http.Error(w,"bad",500)
		}
	}))
	defer s.Close()
	m,b,cfg:=fixture(t,s)
	res,e:=RunOnce(m,b,cfg)
	state:=m.Snapshot()[0]
	if e==nil||res.Published||!res.Child.StartedAt.IsZero()||state.Activity!=gpucontrol.Running||!state.Uncertain||state.Token!=res.Token||calls.Load()!=3{t.Fatal(res,e,state,calls.Load())}
	if data,e:=os.ReadFile(res.LogPath);e!=nil||len(data)!=0{t.Fatal(string(data),e)}
}

func TestMain(m *testing.M){
	if os.Getenv("GMAG_WORKER_BAD_IO")=="1"{
		u,e:=url.Parse(os.Args[len(os.Args)-1])
		if e!=nil||u.Hostname()!="127.0.0.1"{os.Exit(9)}
		u.Path="/put"+u.Path
		client:=http.Client{Timeout:2*time.Second,Transport:&http.Transport{Proxy:nil}}
		resp,e:=client.Post(u.String(),"application/octet-stream",strings.NewReader("forbidden"))
		if e!=nil{os.Exit(10)}
		_ = resp.Body.Close()
		if resp.StatusCode!=403{os.Exit(11)}
		// Deliberately ignore the rejected write and report normal exit.
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestProxyErrorDespiteZeroExit(t *testing.T){
	var terminal atomic.Int32
	s:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		switch r.URL.Path{
		case "/gmag/v1/grant","/gmag/v1/heartbeat":
			var in origingrant.ClaimRequest
			if e:=json.NewDecoder(r.Body).Decode(&in);e!=nil{t.Error(e);return}
			rec:=origingrant.Record{Request:origingrant.Request{OriginID:in.OriginID,OperationID:in.OperationID,Worker:worker,GPU:in.GPU},State:origingrant.Active,Job:"user/job.mx3",ExitStatus:-1}
			if r.URL.Path=="/gmag/v1/heartbeat"{rec.HeartbeatNS=time.Now().UnixNano()}
			_ = json.NewEncoder(w).Encode(origingrant.Reply{OriginID:in.OriginID,Found:true,Record:&rec})
		case attemptfs.Route:
			if r.URL.Query().Get("action")!="prepare"{t.Error("out-of-scope request reached origin");http.Error(w,"bad",500);return}
			w.WriteHeader(200)
		default:terminal.Add(1);http.Error(w,"unexpected terminal request",500)
		}
	}))
	defer s.Close()
	m,b,cfg:=fixture(t,s)
	cfg.ParentEnv=append(os.Environ(),"GMAG_WORKER_BAD_IO=1")
	// Avoid inherited CUDA restrictions in this synthetic subprocess test.
	env:=[]string{}
	for _,entry:=range cfg.ParentEnv{
		k,_,_:=strings.Cut(entry,"=")
		if strings.EqualFold(k,"CUDA_VISIBLE_DEVICES"){continue}
		env=append(env,entry)
	}
	cfg.ParentEnv=env
	res,e:=RunOnce(m,b,cfg)
	state:=m.Snapshot()[0]
	if e==nil||res.Child.ExitCode!=0||res.Published||res.ReportPath==""||!state.Uncertain||state.Activity!=gpucontrol.Finishing||terminal.Load()!=0{
		t.Fatal(res,e,state,terminal.Load())
	}
}

func TestBulkClientKeepsControlBudget(t *testing.T){
 cfg:=Config{RequestTimeout:time.Second,BulkTimeout:10*time.Minute}
 original:=&http.Client{Timeout:cfg.RequestTimeout}
 c:=client{cfg:cfg,http:original}
 if c.bulkClient().Timeout!=cfg.BulkTimeout||original.Timeout!=cfg.RequestTimeout{t.Fatal("shared client modified")}
 c.cfg.BulkTimeout=0
 if c.bulkClient().Timeout!=cfg.RequestTimeout{t.Fatal("inheritance failed")}
}
