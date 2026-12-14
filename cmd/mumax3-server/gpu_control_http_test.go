package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGPUControlHTTP(t *testing.T){
	old:=gpuUUIDs
	oldMode:=*flagGPUMode
	*flagGPUMode="standalone"
	defer func(){*flagGPUMode=oldMode}()
	defer func(){gpuUUIDs=old;gpuPermissions.init(0,false)}()
	gpuUUIDs=[]string{"GPU-test-a","GPU-test-b"}
	gpuPermissions.init(2,false)
	call:=func(method,host,remote,origin,body string)int{
		r:=httptest.NewRequest(method,"http://"+host+"/gpu-control/permission",strings.NewReader(body))
		r.RemoteAddr=remote
		r.Header.Set("Content-Type","application/json")
		if origin!=""{r.Header.Set("Origin",origin)}
		w:=httptest.NewRecorder()
		gpuManualHTTP(w,r)
		return w.Code
	}
	body:=`{"uuid":"GPU-test-a","enabled":true}`
	if code:=call("POST","localhost:35360","192.168.1.2:1234","",body);code!=403{t.Fatal(code)}
	if code:=call("POST","evil.example","127.0.0.1:1234","",body);code!=403{t.Fatal(code)}
	if code:=call("POST","localhost:35360","127.0.0.1:1234","http://evil.example",body);code!=403{t.Fatal(code)}
	if code:=call("GET","localhost:35360","127.0.0.1:1234","",body);code!=405{t.Fatal(code)}
	if code:=call("POST","localhost:35360","127.0.0.1:1234","",`{"uuid":"GPU-test-a"}`);code!=400{t.Fatal(code)}
	if code:=call("POST","localhost:35360","127.0.0.1:1234","http://localhost:35360",body);code!=200{t.Fatal(code)}
	if !gpuPermissions.begin(0) || gpuPermissions.begin(1){t.Fatal("independent permissions")}
	if code:=call("POST","localhost:35360","127.0.0.1:1234","",`{"uuid":"GPU-test-a","enabled":false}`);code!=200{t.Fatal(code)}
	s:=gpuControlSnapshot()[0]
	if s.Enabled || !s.Busy{t.Fatal(s)}
	gpuPermissions.finish(0)
	if gpuPermissions.begin(0){t.Fatal("veto not retained")}
}

func TestManagedGPUAuthority(t *testing.T) {
	oldMode,oldKey,oldUUIDs:=*flagGPUMode,managedGPUKey,gpuUUIDs
	defer func(){*flagGPUMode=oldMode;managedGPUKey=oldKey;gpuUUIDs=oldUUIDs;gpuPermissions.init(0,false)}()
	*flagGPUMode="managed"
	managedGPUKey=strings.Repeat("x",32)
	gpuUUIDs=[]string{"GPU-test-a"}
	gpuPermissions.init(1,false)
	call:=func(manual bool, token,origin string)int{
		r:=httptest.NewRequest("POST","http://localhost:35360/gpu-control/permission",strings.NewReader(`{"uuid":"GPU-test-a","enabled":true}`))
		r.RemoteAddr="127.0.0.1:1234"
		r.Header.Set("Content-Type","application/json")
		if token!=""{r.Header.Set("Authorization","Bearer "+token)}
		if origin!=""{r.Header.Set("Origin",origin)}
		w:=httptest.NewRecorder()
		if manual{gpuManualHTTP(w,r)}else{gpuPermissionHTTP(w,r)}
		return w.Code
	}
	if call(true,managedGPUKey,"")!=403 || call(false,"","")!=403 ||
		call(false,managedGPUKey,"http://localhost:35360")!=403 {t.Fatal("managed authority bypass")}
	if gpuPermissions.snapshot()[0].Enabled {t.Fatal("unauthorized mutation")}
	if call(false,managedGPUKey,"")!=200 || !gpuPermissions.snapshot()[0].Enabled{t.Fatal("agent denied")}
	*flagGPUMode="standalone"
	if call(false,managedGPUKey,"")!=403{t.Fatal("external control in standalone")}
}
func TestGPUControlsRenderedByMode(t *testing.T){
	oldMode,oldUUIDs:=*flagGPUMode,gpuUUIDs
	defer func(){*flagGPUMode=oldMode;gpuUUIDs=oldUUIDs;gpuPermissions.init(0,false)}()
	gpuUUIDs=[]string{"GPU-test-a"}
	gpuPermissions.init(1,false)
	for _,mode:=range []string{"standalone","managed"}{
		*flagGPUMode=mode
		w:=httptest.NewRecorder()
		HandleStatus(w,httptest.NewRequest("GET","http://localhost:35360/",nil))
		if w.Code!=200{t.Fatalf("%s: %d",mode,w.Code)}
		body:=w.Body.String()
		if !strings.Contains(body,"GPU-test-a") || strings.Contains(body,"/gpu-control/manual")!=(mode=="standalone"){t.Fatalf("incorrect controls in %s",mode)}
	}
}
