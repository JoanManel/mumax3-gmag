package main

import (
	"encoding/json"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
)

type gpuControlView struct {
	Slot int `json:"slot"`
	UUID string `json:"uuid"`
	Enabled bool `json:"enabled"`
	Busy bool `json:"busy"`
}

func gpuControlSnapshot() []gpuControlView {
	out := make([]gpuControlView,0,len(gpuUUIDs))
	for i,s := range gpuPermissions.snapshot() {
		if i >= len(gpuUUIDs) { break }
		out = append(out,gpuControlView{i,gpuUUIDs[i],s.Enabled,s.Busy})
	}
	return out
}

func gpuStatusHTTP(w http.ResponseWriter,r *http.Request) {
	if r.Method != http.MethodGet { w.Header().Set("Allow","GET"); http.Error(w,"GET required",405); return }
	writeGPUStatus(w)
}

func writeGPUStatus(w http.ResponseWriter) {
	w.Header().Set("Content-Type","application/json")
	w.Header().Set("Cache-Control","no-store")
	json.NewEncoder(w).Encode(gpuControlSnapshot())
}

// The existing distributed HTTP service remains unchanged. Only the new
// mutation route is restricted to loopback and same-origin browser requests.
func localGPURequest(r *http.Request) bool {
	host,_,err:=net.SplitHostPort(r.RemoteAddr)
	if err!=nil || net.ParseIP(host)==nil || !net.ParseIP(host).IsLoopback(){return false}
	h:=r.Host
	if name,_,e:=net.SplitHostPort(h);e==nil{h=name}
	h=strings.Trim(h,"[]")
	ip:=net.ParseIP(h)
	if !strings.EqualFold(h,"localhost") && (ip==nil || !ip.IsLoopback()){return false}
	if origin:=r.Header.Get("Origin");origin!=""{
		u,e:=url.Parse(origin)
		if e!=nil || u.Scheme!="http" || !strings.EqualFold(u.Host,r.Host){return false}
	}
	return true
}
func gpuPermissionHTTP(w http.ResponseWriter,r *http.Request) {
	if r.Method!=http.MethodPost{w.Header().Set("Allow","POST");http.Error(w,"POST required",405);return}
	if !localGPURequest(r){http.Error(w,"GPU control requires a local browser or local agent",403);return}
	media,_,err:=mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err!=nil || media!="application/json"{http.Error(w,"JSON required",415);return}
	var req struct { UUID string `json:"uuid"`; Enabled *bool `json:"enabled"` }
	d:=json.NewDecoder(http.MaxBytesReader(w,r.Body,4096))
	d.DisallowUnknownFields()
	if d.Decode(&req)!=nil || req.Enabled==nil || req.UUID=="" || d.Decode(new(any))!=io.EOF{http.Error(w,"invalid permission request",400);return}
	for i,uuid:=range gpuUUIDs{
		if strings.EqualFold(uuid,req.UUID){
			if !gpuPermissions.set(i,*req.Enabled){http.Error(w,"GPU unavailable",409);return}
			writeGPUStatus(w);return
		}
	}
	http.Error(w,"unknown configured GPU",404)
}
