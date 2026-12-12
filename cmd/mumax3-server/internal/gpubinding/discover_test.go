package gpubinding

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// The test binary doubles as the fixture executable, on both OSs.
func TestMain(m *testing.M) {
	if os.Getenv("GMAG_BINDING_FIXTURE")=="1" {
		args:=strings.Join(os.Args[1:]," ")
		switch args {
		case "--query-gpu=uuid --format=csv,noheader,nounits":
			switch os.Getenv("GMAG_FIXTURE_MODE") {
			case "timeout":time.Sleep(10*time.Second)
			case "oversize":fmt.Print(strings.Repeat("x",outputLimit+1));os.Exit(0)
			case "error":os.Exit(7)
			}
			fmt.Println(b)
			fmt.Println(a)
			os.Exit(0)
		case "-test -gpu=0":
			mask:=os.Getenv("CUDA_VISIBLE_DEVICES")
			if mask!=a&&mask!=b {os.Exit(8)}
			if os.Getenv("GMAG_FIXTURE_MODE")=="fail-second"&&mask==b {os.Exit(9)}
			fmt.Println("fixture probe",mask)
			os.Exit(0)
		default:os.Exit(10)
		}
	}
	os.Exit(m.Run())
}

func fixtureEnv(mode string) []string {
	env:=[]string{}
	for _,entry:=range os.Environ(){
		k,_,_:=strings.Cut(entry,"=")
		if strings.EqualFold(k,"CUDA_VISIBLE_DEVICES")||strings.HasPrefix(k,"GMAG_FIXTURE_")||k=="GMAG_BINDING_FIXTURE"{continue}
		env=append(env,entry)
	}
	return append(env,"GMAG_BINDING_FIXTURE=1","GMAG_FIXTURE_MODE="+mode)
}

func TestDiscoverSubprocess(t *testing.T) {
	exe,err:=os.Executable()
	if err!=nil{t.Fatal(err)}
	got,err:=Discover(context.Background(),exe,exe,[]string{a,b},fixtureEnv("ok"),5*time.Second)
	if err!=nil||len(got)!=2||got[0]!=(Binding{a,0})||got[1]!=(Binding{b,1}){t.Fatal(got,err)}
	for _,mode:=range []string{"fail-second","oversize","error"}{
		got,err=Discover(context.Background(),exe,exe,[]string{a,b},fixtureEnv(mode),5*time.Second)
		if err==nil||got!=nil{t.Fatal(mode,got,err)}
	}
	got,err=Discover(context.Background(),exe,exe,[]string{a,b},append(fixtureEnv("ok"),"CUDA_VISIBLE_DEVICES="+a),5*time.Second)
	if err==nil||got!=nil{t.Fatal(got,err)}
}
func TestProbeTimeoutAndEmptyConfig(t *testing.T) {
	exe,err:=os.Executable()
	if err!=nil{t.Fatal(err)}
	got,err:=Discover(context.Background(),exe,exe,[]string{a},fixtureEnv("timeout"),100*time.Millisecond)
	if err==nil||got!=nil{t.Fatal(got,err)}
	got,err=Discover(context.Background(),"unused","unused",nil,nil,time.Second)
	if err!=nil||len(got)!=0{t.Fatal(got,err)}
}
