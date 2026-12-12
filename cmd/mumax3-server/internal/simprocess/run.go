// Package simprocess runs one direct simulator child. It does not own
// admission or prove process-tree quiescence.
package simprocess

import (
 "errors"
 "os"
 "os/exec"
 "time"
)

type Result struct {
 StartedAt time.Time
 Duration time.Duration
 ExitCode int
}

func Run(executable,workdir,gui,cache,input string,env []string,output *os.File)(Result,error){
 r:=Result{ExitCode:-1}
 cmd:=exec.Command(executable,"-gpu=0","-http="+gui,"-cache="+cache,"-f=0",input)
 cmd.Dir=workdir
 cmd.Env=env
 cmd.Stdout=output
 cmd.Stderr=output
 start:=time.Now()
 if e:=cmd.Start();e!=nil{return r,e}
 r.StartedAt=start.UTC()
 e:=cmd.Wait()
 r.Duration=time.Since(start)
 if cmd.ProcessState==nil||!cmd.ProcessState.Exited()||cmd.ProcessState.ExitCode()<0{
  return r,errors.Join(errors.New("no normal child exit"),e)
 }
 r.ExitCode=cmd.ProcessState.ExitCode()
 if e!=nil{
  var exitErr *exec.ExitError
  if !errors.As(e,&exitErr){return r,e}
 }
 return r,nil
}
