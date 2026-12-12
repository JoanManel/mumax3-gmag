package gpubinding

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const outputLimit = 64 * 1024

type cappedOutput struct {
	buf bytes.Buffer
	overflow bool
}

func (w *cappedOutput) Write(p []byte) (int,error) {
	remaining:=outputLimit-w.buf.Len()
	if len(p)>remaining {
		w.overflow=true
		prefix:=p[:remaining]
		_,_=w.buf.Write(prefix)
		return len(p),nil
	}
	_,_=w.buf.Write(p)
	return len(p),nil
}

func runProbe(ctx context.Context, timeout time.Duration, executable string, env []string, args ...string) (string,error) {
	if !filepath.IsAbs(executable) || timeout<=0 {
		return "",fmt.Errorf("absolute executable and positive timeout required")
	}
	ctx,cancel:=context.WithTimeout(ctx,timeout)
	defer cancel()
	cmd:=exec.CommandContext(ctx,executable,args...)
	cmd.Env=append([]string{},env...)
	cmd.WaitDelay=time.Second
	var stdout,stderr cappedOutput
	cmd.Stdout=&stdout
	cmd.Stderr=&stderr
	err:=cmd.Run()
	if ctx.Err()!=nil { return "",ctx.Err() }
	if err!=nil { return "",fmt.Errorf("GPU probe failed: %w",err) }
	if stdout.overflow||stderr.overflow {return "",fmt.Errorf("GPU probe output exceeded limit")}
	return stdout.buf.String(),nil
}

// Inventory runs only the configured inventory executable. The caller supplies the actual
// inherited environment, explicit configured UUID order, and a per-command
// timeout. Failure returns no bindings. Probe success is not a GPU reservation.
func Inventory(ctx context.Context, nvidiaSMI string, configured,parent []string, timeout time.Duration) ([]Binding,error) {
	var mask string
	var set bool
	for _,entry:=range parent {
		key,value,ok:=strings.Cut(entry,"=")
		if !ok||!(key=="CUDA_VISIBLE_DEVICES"||(runtime.GOOS=="windows"&&strings.EqualFold(key,"CUDA_VISIBLE_DEVICES"))) {continue}
		if set {return nil,fmt.Errorf("duplicate inherited CUDA mask")}
		mask,set=value,true
	}
	if len(configured)==0 {return []Binding{},nil}
	raw,err:=runProbe(ctx,timeout,nvidiaSMI,parent,"--query-gpu=uuid","--format=csv,noheader,nounits")
	if err!=nil{return nil,err}
	observed,err:=ParseInventory(raw)
	if err!=nil{return nil,err}
	bindings,err:=Plan(configured,observed,mask,set)
	if err!=nil{return nil,err}
	return bindings,nil
}

// Discover additionally probes the configured simulator on each GPU. Use
// only in an explicitly authorized initialization/maintenance window.
func Discover(ctx context.Context,nvidiaSMI,mumax string,configured,parent []string,timeout time.Duration)([]Binding,error){
 bindings,err:=Inventory(ctx,nvidiaSMI,configured,parent,timeout)
 if err!=nil{return nil,err}
	for _,binding:=range bindings {
		env,err:=binding.ChildEnv(parent)
		if err!=nil{return nil,err}
		if _,err=runProbe(ctx,timeout,mumax,env,"-test","-gpu=0");err!=nil{
			return nil,fmt.Errorf("probe %s: %w",binding.UUID,err)
		}
	}
	return bindings,nil
}
