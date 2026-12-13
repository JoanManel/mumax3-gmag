package attemptfs

import (
 "crypto/sha256"
 "encoding/hex"
 "errors"
 "io"
 "os"

 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

// WorkerLog lives outside the simulator's writable namespace. The origin
// calls these operations under the same per-attempt lock as seal and publish.
func(s Store) WriteWorkerLog(op string,body io.Reader,length int64)(bool,error){
 if !validID(op)||length<0{return false,ErrScope}
 root,e:=os.OpenRoot(s.StageRoot);if e!=nil{return false,e};defer root.Close()
 info,e:=checkPath(root,op,false);if e!=nil{return false,e}
 if !info.IsDir(){return false,ErrScope}
 f,e:=root.OpenFile(op+".stdout",os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600)
 if e!=nil{return false,e}
 n,e:=io.Copy(f,body)
 if n!=length{e=errors.Join(e,io.ErrUnexpectedEOF)}
 return true,errors.Join(e,f.Sync(),f.Close())
}

func(s Store) openWorkerLog(op string)(*os.File,error){
 if !validID(op){return nil,ErrScope}
 root,e:=os.OpenRoot(s.StageRoot);if e!=nil{return nil,e};defer root.Close()
 name:=op+".stdout"
 info,e:=checkPath(root,name,false);if e!=nil{return nil,e}
 if !info.Mode().IsRegular(){return nil,ErrScope}
 return root.Open(name)
}

func verifyLog(f *os.File,ev origingrant.TerminalEvidence)error{
 return verifyLogReader(f,ev)
}
func verifyLogReader(f io.Reader,ev origingrant.TerminalEvidence)error{
 h:=sha256.New()
 n,e:=io.Copy(h,f)
 if e!=nil{return e}
 if n!=ev.LogBytes||hex.EncodeToString(h.Sum(nil))!=ev.LogSHA256{return ErrConflict}
 return nil
}

func(s Store) VerifyWorkerLog(op string,ev origingrant.TerminalEvidence)error{
 f,e:=s.openWorkerLog(op);if e!=nil{return e}
 return errors.Join(verifyLog(f,ev),f.Close())
}

func(s Store) copyWorkerLog(target *os.Root,r origingrant.Record)error{
 in,e:=s.openWorkerLog(r.Request.OperationID);if e!=nil{return e}
 out,e:=target.OpenFile("stdout.txt",os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600)
 if e!=nil{_ = in.Close();return e}
 h:=sha256.New()
 n,e:=io.Copy(io.MultiWriter(out,h),in)
 if n!=r.Terminal.LogBytes||hex.EncodeToString(h.Sum(nil))!=r.Terminal.LogSHA256{e=errors.Join(e,ErrConflict)}
 return errors.Join(e,in.Close(),out.Sync(),out.Close())
}
