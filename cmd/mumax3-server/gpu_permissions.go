package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
)

var flagGPUUUIDs = flag.String("gpu-uuids", "", "Comma-separated physical GPU UUIDs; controlled GPUs start disabled")
var gpuUUIDs []string
var gpuPermissions permissionTable

type gpuPermission struct {
	Enabled bool
	Busy bool // includes a GiveJob request and the original job lifecycle
}
type permissionTable struct {
	mu sync.Mutex
	slots []gpuPermission
}
func (p *permissionTable) init(n int, enabled bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.slots = make([]gpuPermission,n)
	for i:=range p.slots { p.slots[i].Enabled=enabled }
}
func (p *permissionTable) set(i int, enabled bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if i<0 || i>=len(p.slots) {return false}
	p.slots[i].Enabled=enabled
	return true
}
func (p *permissionTable) setAll(enabled bool) {
 p.mu.Lock(); defer p.mu.Unlock()
 for i := range p.slots { p.slots[i].Enabled = enabled }
}
func (p *permissionTable) begin(i int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if i<0 || i>=len(p.slots) || !p.slots[i].Enabled || p.slots[i].Busy {return false}
	p.slots[i].Busy=true
	return true
}
func (p *permissionTable) finish(i int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.slots[i].Busy=false
}
func (p *permissionTable) snapshot() []gpuPermission {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]gpuPermission(nil),p.slots...)
}

// One polling pass, then return the slot to the original idle channel if
// no job is available. A disabled slot cannot block another enabled slot.
func WaitForGPUJob(gpu int) string { return findJobForGPU(gpu) }

func singleGPUEnv(env []string, uuid string) []string {
	out:=make([]string,0,len(env)+1)
	for _,s:=range env {
		key,_,_:=strings.Cut(s,"=")
		if !strings.EqualFold(key,"CUDA_VISIBLE_DEVICES"){out=append(out,s)}
	}
	return append(out,"CUDA_VISIBLE_DEVICES="+uuid)
}

var fullGPUUUID = regexp.MustCompile("^GPU-[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$")

// Explicit allowlist is probed one physical UUID at a time; successful
// CUDA ordinal zero is the same device that the child will see.
func configureGPUVisibility() error {
	if *flagGPUUUIDs=="" {return nil}
	if _,exists:=os.LookupEnv("CUDA_VISIBLE_DEVICES");exists {
		return fmt.Errorf("unset inherited CUDA_VISIBLE_DEVICES when using -gpu-uuids")
	}
	ids:=strings.Split(*flagGPUUUIDs,",")
	if len(ids)>MAXGPU {return fmt.Errorf("too many GPU UUIDs")}
	seen:=map[string]bool{}
	for _,id:=range ids {
		key:=strings.ToLower(id)
		if !fullGPUUUID.MatchString(id)||seen[key]{return fmt.Errorf("invalid or duplicate GPU UUID: %q",id)}
		seen[key]=true
		cmd:=exec.Command(*flag_mumax,"-test","-gpu=0")
		cmd.Env=singleGPUEnv(cmd.Environ(),id)
		out,err:=cmd.CombinedOutput()
		if err!=nil{return fmt.Errorf("GPU %s probe failed: %w",id,err)}
		GPUs=append(GPUs,strings.TrimSpace(string(out)))
	}
	gpuUUIDs=ids
	cmd:=exec.Command(*flag_mumax,"-test","-v","-gpu=0")
	cmd.Env=singleGPUEnv(cmd.Environ(),ids[0])
	out,err:=cmd.CombinedOutput()
	if err==nil{MumaxVersion=strings.SplitN(string(out),"\n",2)[0]}
	return nil
}

