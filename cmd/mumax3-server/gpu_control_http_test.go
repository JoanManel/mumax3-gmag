package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGPUControlHTTP(t *testing.T){
	old:=gpuUUIDs
	defer func(){gpuUUIDs=old;gpuPermissions.init(0,false)}()
	gpuUUIDs=[]string{"GPU-test-a","GPU-test-b"}
	gpuPermissions.init(2,false)
	call:=func(method,host,remote,origin,body string)int{
		r:=httptest.NewRequest(method,"http://"+host+"/gpu-control/permission",strings.NewReader(body))
		r.RemoteAddr=remote
		r.Header.Set("Content-Type","application/json")
		if origin!=""{r.Header.Set("Origin",origin)}
		w:=httptest.NewRecorder()
		gpuPermissionHTTP(w,r)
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
