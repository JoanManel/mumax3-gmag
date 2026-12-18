package main

import (
 "context"
 "encoding/csv"
 "encoding/json"
 "net/http"
 "os/exec"
 "strconv"
 "strings"
 "time"
)

type gpuHardware struct {
 UUID string `json:"uuid"`
 Model string `json:"model"`
 MemoryMiB int `json:"memory_mib"`
}
var hardwareInfo []gpuHardware

// Best effort, startup only. Match physical UUIDs, never guess from ordinal.
func loadGPUInfo() {
 hardwareInfo=nil
 if len(gpuUUIDs)==0 {return}
 ctx,cancel:=context.WithTimeout(context.Background(),3*time.Second)
 defer cancel()
 out,err:=exec.CommandContext(ctx,"nvidia-smi","--query-gpu=uuid,name,memory.total","--format=csv,noheader,nounits").Output()
 if err!=nil{return}
 hardwareInfo=parseGPUInfo(string(out),gpuUUIDs)
}
func parseGPUInfo(data string,ids []string) []gpuHardware {
 rows,err:=csv.NewReader(strings.NewReader(data)).ReadAll()
 if err!=nil{return nil}
 wanted:=map[string]bool{}
 for _,id:=range ids {wanted[strings.ToLower(id)]=true}
 var result []gpuHardware
 for _,row:=range rows {
  if len(row)!=3 {continue}
  id:=strings.TrimSpace(row[0]); model:=strings.TrimSpace(row[1])
  mem,err:=strconv.Atoi(strings.TrimSpace(row[2]))
  if !wanted[strings.ToLower(id)] || err!=nil || mem<=0 || model=="" {continue}
  result=append(result,gpuHardware{id,model,mem})
 }
 return result
}
func nodeInfoHTTP(w http.ResponseWriter,r *http.Request) {
 if r.Method!=http.MethodGet {w.Header().Set("Allow","GET");http.Error(w,"GET required",405);return}
 authority:="manual"
 if *flagGPUMode=="managed" {authority=*flagGPUAuthority}
 w.Header().Set("Content-Type","application/json")
 w.Header().Set("Cache-Control","no-store")
 json.NewEncoder(w).Encode(struct {
  Mode string `json:"mode"`
  Authority string `json:"authority"`
  GPUs []gpuHardware `json:"gpus"`
 }{*flagGPUMode,authority,hardwareInfo})
}
