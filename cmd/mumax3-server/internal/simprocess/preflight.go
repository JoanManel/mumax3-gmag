package simprocess

import (
 "crypto/rand"
 "encoding/hex"
 "errors"
 "os"
 "os/exec"
)

// ProbeContainment starts only the trusted bootstrap with a permanently
// closed gate. It cannot run the engine, acquire a GPU or touch a job ledger.
// Exercise the same native creation, attachment and empty-tree proof used
// during an admitted simulation.
func ProbeContainment(root,workdir string,env []string)(err error){
 var random [16]byte
 if _,e:=rand.Read(random[:]);e!=nil{return e}
 self,e:=os.Executable();if e!=nil{return e}
 a,e:=newAuthority(root,hex.EncodeToString(random[:]));if e!=nil{return e}
 defer func(){err=errors.Join(err,a.close())}()
 cmd:=exec.Command(self,LauncherArg)
 cmd.Env=env;cmd.Dir=workdir
 gate,e:=cmd.StdinPipe();if e!=nil{return e};defer gate.Close()
 if e=a.configure(cmd);e!=nil{return e}
 if e=cmd.Start();e!=nil{return e}
 if e=a.attach(cmd.Process.Pid);e!=nil{_ = gate.Close();return errors.Join(e,cmd.Wait())}
 // No launch specification is ever sent.
 if e=gate.Close();e!=nil{return errors.Join(e,cmd.Wait())}
 e=cmd.Wait()
 var exit *exec.ExitError
 if !errors.As(e,&exit)||exit.ExitCode()!=2{return errors.New("closed containment gate did not reject launch")}
 empty,e:=a.empty()
 if e!=nil||!empty{return errors.Join(e,errors.New("preflight tree not verified empty"))}
 return nil
}
