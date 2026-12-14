package simprocess

import (
 "bytes"
 "encoding/hex"
 "encoding/json"
 "errors"
 "io"
 "net/url"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "time"
)

// LauncherArg selects an explicitly local helper mode, not a network API.
// The helper receives its specification only after kernel containment.
const LauncherArg = "--gmag-contained-launch"

// LoopbackGUI requests an OS-selected native loopback listener.
const LoopbackGUI = "127.0.0.1:0"

type launchSpec struct {
 Executable, WorkDir, GUI, Cache, Input string
}
type launchReply struct {
 Result Result
 OK bool
}
type authority interface {
 configure(*exec.Cmd) error
 attach(int) error
 empty()(bool,error)
 terminate()error
 close()error
 identity()(ContainmentIdentity,error)
}

// ContainmentIdentity describes the live authority, never a reopenable
// handle. Windows unnamed objects cannot be recovered by this identifier.
type ContainmentIdentity struct {
 Kind, BootID, Device, Inode string
 ObjectNonce string `json:",omitempty"`
}

func validOperation(id string)bool{
 b,e:=hex.DecodeString(id)
 return e==nil&&len(b)==16&&hex.EncodeToString(b)==id
}
func (s launchSpec) valid()bool{
 u,e:=url.Parse(s.Input)
 return filepath.IsAbs(s.Executable)&&filepath.IsAbs(s.WorkDir)&&(s.GUI==""||s.GUI==LoopbackGUI)&&
 e==nil&&u.Scheme=="http"&&u.Hostname()=="127.0.0.1"&&u.Port()!=""&&u.User==nil&&u.RawQuery==""&&u.Fragment==""&&strings.HasSuffix(u.Path,".mx3")
}

// LauncherMain is the trusted local bootstrap. A closed or incomplete gate
// cannot launch a simulator. Its stdout is reserved for the structured reply.
func LauncherMain()int{
 var spec launchSpec
 d:=json.NewDecoder(io.LimitReader(os.Stdin,65537))
 d.DisallowUnknownFields()
 if e:=d.Decode(&spec);e!=nil{return 2}
 if e:=d.Decode(new(any));e!=io.EOF||!spec.valid(){return 2}
 r,e:=Run(spec.Executable,spec.WorkDir,spec.GUI,spec.Cache,spec.Input,os.Environ(),os.Stderr)
 if err:=json.NewEncoder(os.Stdout).Encode(launchReply{Result:r,OK:e==nil});err!=nil{return 2}
 if e!=nil{return 2}
 return 0
}

// RunContained never kills the launcher or descendants. It returns success
// only after the trusted launcher reports a normal child exit and the
// kernel authority verifies that its entire contained tree is empty.
// The caller retains the token on every failure, including restart.
func RunContained(cgroupRoot,op,executable,workdir,gui,cache,input string,env []string,output *os.File)(Result,error){
 return runContained(cgroupRoot,op,executable,workdir,gui,cache,input,env,output,nil)
}

func runContained(cgroupRoot,op,executable,workdir,gui,cache,input string,env []string,output *os.File,afterWait func())(Result,error){
 return runContainedWithGate(cgroupRoot,op,executable,workdir,gui,cache,input,env,output,afterWait,nil)
}

// RunContainedWithEvidence records the exact native authority before the
// trusted launcher gate opens. A failing recorder closes the gate and waits
// for the helper; it cannot start the simulator. Success still requires the
// existing normal child result, empty tree and successful authority close.
func RunContainedWithEvidence(cgroupRoot,op,executable,workdir,gui,cache,input string,env []string,output *os.File,beforeGate func(ContainmentIdentity)error)(Result,error){
 if beforeGate==nil{return Result{ExitCode:-1},errors.New("containment recorder required")}
 return RunContainedWithEvidenceAndExit(cgroupRoot,op,executable,workdir,gui,cache,input,env,output,beforeGate,nil)
}

// RunContainedWithEvidenceAndExit additionally notifies the caller when
// the launcher exits, before waiting for any remaining descendants. The
// callback is for revoking the optional UI, never for release evidence.
func RunContainedWithEvidenceAndExit(cgroupRoot,op,executable,workdir,gui,cache,input string,env []string,output *os.File,beforeGate func(ContainmentIdentity)error,afterWait func())(Result,error){
 if beforeGate==nil{return Result{ExitCode:-1},errors.New("containment recorder required")}
 return runContainedWithGate(cgroupRoot,op,executable,workdir,gui,cache,input,env,output,afterWait,beforeGate)
}

func runContainedWithGate(cgroupRoot,op,executable,workdir,gui,cache,input string,env []string,output *os.File,afterWait func(),beforeGate func(ContainmentIdentity)error)(Result,error){
 return runContainedWithAbort(cgroupRoot,op,executable,workdir,gui,cache,input,env,output,afterWait,beforeGate,nil,nil)
}

// RunContainedWithOperatorAbort is the sole ordinary manual termination
// path. The default contained launch and all drain paths remain non-killing.
func RunContainedWithOperatorAbort(cgroupRoot,op,executable,workdir,gui,cache,input string,env []string,output *os.File,beforeGate func(ContainmentIdentity)error,afterWait func(),abort *AbortControl,recordAbort func()error)(Result,error){
 if beforeGate==nil||abort==nil||recordAbort==nil{return Result{ExitCode:-1},errors.New("abort requires containment and durable intent recorder")}
 return runContainedWithAbort(cgroupRoot,op,executable,workdir,gui,cache,input,env,output,afterWait,beforeGate,abort,recordAbort)
}

func runContainedWithAbort(cgroupRoot,op,executable,workdir,gui,cache,input string,env []string,output *os.File,afterWait func(),beforeGate func(ContainmentIdentity)error,abort *AbortControl,recordAbort func()error)(result Result,err error){
 result.ExitCode=-1
 spec:=launchSpec{executable,workdir,gui,cache,input}
 if !validOperation(op)||!spec.valid(){return result,errors.New("invalid contained launch")}
 self,e:=os.Executable();if e!=nil{return result,e}
 a,e:=newAuthority(cgroupRoot,op);if e!=nil{return result,e}
 verifiedEmpty:=false
 defer func(){
  abort.disarm()
  closeErr:=a.close()
  if verifiedEmpty&&closeErr==nil{abort.closedEmpty()}
  err=errors.Join(err,closeErr)
  if abort.Observe().Requested{err=errors.Join(err,ErrOperatorAbort)}
 }()
 cmd:=exec.Command(self,LauncherArg)
 cmd.Env=env
 cmd.Dir=workdir
 var reply bytes.Buffer
 cmd.Stdout=&reply
 cmd.Stderr=output
 gate,e:=cmd.StdinPipe();if e!=nil{return result,e}
 defer gate.Close()
 if e=a.configure(cmd);e!=nil{return result,e}
 if e=cmd.Start();e!=nil{return result,e}
 // No simulator executes before attach returns successfully.
 if e=a.attach(cmd.Process.Pid);e!=nil{
  _ = gate.Close()
  return result,errors.Join(e,cmd.Wait())
 }
 if beforeGate!=nil{
  identity,e:=a.identity()
  if e==nil{e=beforeGate(identity)}
  if e!=nil{_ = gate.Close();return result,errors.Join(e,cmd.Wait())}
 }
 sendErr:=json.NewEncoder(gate).Encode(spec)
 closeErr:=gate.Close()
 if sendErr==nil&&closeErr==nil{abort.arm(a,recordAbort)}
 waitErr:=cmd.Wait()
 abort.disarm()
 if afterWait!=nil{afterWait()}
 // Keep caller-owned heartbeat and file proxy live until descendants exit.
 // No elapsed-time limit is permission to declare the resource free.
 for{
  empty,e:=a.empty()
  if e!=nil{return result,errors.Join(sendErr,closeErr,waitErr,e)}
  if empty{verifiedEmpty=true;break}
  time.Sleep(100*time.Millisecond)
 }
 var rep launchReply
 d:=json.NewDecoder(bytes.NewReader(reply.Bytes()))
 d.DisallowUnknownFields()
 if e=d.Decode(&rep);e!=nil{return result,errors.Join(sendErr,closeErr,waitErr,e)}
 if e=d.Decode(new(any));e!=io.EOF{return result,errors.New("invalid launcher reply")}
 result=rep.Result
 if e=errors.Join(sendErr,closeErr,waitErr);e!=nil{return result,e}
 if !rep.OK||result.StartedAt.IsZero()||result.Duration<=0||result.ExitCode<0{return result,errors.New("contained simulator did not report normal exit")}
 return result,nil
}
