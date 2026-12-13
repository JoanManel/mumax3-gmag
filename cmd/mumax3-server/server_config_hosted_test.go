package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// An actual server binary launched outside its queue root. Run once with
// flags and once with the external JSON file, using separate disposable roots.
func TestHostedExternalJobsRoot(t *testing.T) {
	server, mock := hostedBinaries(t)
	for _, config := range []bool{false,true} {
		name := "flags"
		if config {name = "json"}
		t.Run(name,func(t *testing.T){
			root := filepath.Join(t.TempDir(),"jobs with spaces")
			if err := os.Mkdir(root,0700); err != nil {t.Fatal(err)}
			startup := t.TempDir()
			writeJob(t,root,"actual.mx3")
			writeJob(t,startup,"decoy.mx3")
			addr := "127.0.0.1:"+freePort(t)
			_,port,_ := strings.Cut(addr,":")
			args := []string{"-jobs-root",root,"-exec",mock,"-listen-only","-l",addr,"-scan","127.0.0.1","-ports",port}
			if config {
				path := filepath.Join(t.TempDir(),"server.json")
				raw,err := json.Marshal(map[string]any{"Role":"legacy","JobsRoot":root,"Executable":mock,"ListenOnly":true,"Listen":addr,"Scan":"127.0.0.1","Ports":port})
				if err != nil {t.Fatal(err)}
				if err=os.WriteFile(path,raw,0600);err!=nil {t.Fatal(err)}
				args = []string{"-server-config",path}
			}
			logfile := filepath.Join(t.TempDir(),"server.log")
			f,err := os.Create(logfile)
			if err!=nil {t.Fatal(err)}
			cmd := exec.Command(server,args...)
			cmd.Dir=startup
			cmd.Env=hostedEnv("","")
			cmd.Stdout=f;cmd.Stderr=f
			if err=cmd.Start();err!=nil {_=f.Close();t.Fatal(err)}
			_=f.Close()
			t.Cleanup(func(){_=cmd.Process.Kill();_=cmd.Wait();if t.Failed(){b,_:=os.ReadFile(logfile);t.Log(string(b))}})
			eventually(t,"explicit root origin startup",15*time.Second,func()bool{
				_,e:=request("GET",addr,"/do/WhatsTheTime/")
				return e==nil
			})
			if _,err:=request("GET",addr,"/read/user/nested/actual.mx3");err!=nil {t.Fatal(err)}
			if _,err:=request("GET",addr,"/read/user/nested/decoy.mx3");err==nil {t.Fatal("startup directory exposed as queue")}
			job,err:=request("POST",addr,"/do/GiveJob/127.0.0.1:12345")
			if err!=nil||job!=addr+"/user/nested/actual.mx3"{t.Fatal(job,err)}
			if _,err=os.Stat(filepath.Join(root,rootLock));err!=nil{t.Fatal(err)}
			if _,err=os.Stat(filepath.Join(startup,rootLock));!os.IsNotExist(err){t.Fatal("lock in startup directory",err)}
			t.Log("separate startup directory, relative HTTP job ID and selected root lock verified")
		})
	}
}
