package simprocess

import (
 "errors"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "syscall"

 "golang.org/x/sys/unix"
)

type linuxAuthority struct{
 path string
 fd *os.File
}

func newAuthority(root,op string)(authority,error){
 if !filepath.IsAbs(root)||!validOperation(op){return nil,errors.New("explicit delegated cgroup v2 parent required")}
 canonical,e:=filepath.EvalSymlinks(root);if e!=nil{return nil,e}
 var stat unix.Statfs_t
 if e=unix.Statfs(canonical,&stat);e!=nil{return nil,e}
 if stat.Type!=unix.CGROUP2_SUPER_MAGIC{return nil,errors.New("not cgroup v2")}
 path:=filepath.Join(canonical,"gmag-"+op)
 if e=os.Mkdir(path,0700);e!=nil{return nil,e}
 fd,e:=os.Open(path)
 if e!=nil{return nil,e}
 a:=&linuxAuthority{path,fd}
 empty,e:=a.empty()
 if e!=nil||!empty{_ = fd.Close();return nil,errors.Join(errors.New("new cgroup not verified empty"),e)}
 return a,nil
}
func(a *linuxAuthority)configure(cmd *exec.Cmd)error{
 cmd.SysProcAttr=&syscall.SysProcAttr{UseCgroupFD:true,CgroupFD:int(a.fd.Fd())}
 return nil
}
func(a *linuxAuthority)attach(pid int)error{return nil} // placed atomically by clone3
func(a *linuxAuthority)empty()(bool,error){
 b,e:=os.ReadFile(filepath.Join(a.path,"cgroup.events"));if e!=nil{return false,e}
 found:=false
 empty:=false
 for _,line:=range strings.Split(string(b),"\n"){
  f:=strings.Fields(line)
  if len(f)==0||f[0]!="populated"{continue}
  if found||len(f)!=2||(f[1]!="0"&&f[1]!="1"){return false,errors.New("invalid cgroup.events")}
  found=true
  empty=f[1]=="0"
 }
 if !found{return false,errors.New("missing cgroup populated field")}
 return empty,nil
}
func(a *linuxAuthority)close()error{
 empty,e:=a.empty()
 closeErr:=a.fd.Close()
 if e!=nil||!empty{return errors.Join(e,closeErr,errors.New("cgroup retained: not verified empty"))}
 return errors.Join(closeErr,os.Remove(a.path))
}

func CheckContainment(root string)error{
 if !filepath.IsAbs(root){return errors.New("explicit delegated cgroup v2 parent required")}
 canonical,e:=filepath.EvalSymlinks(root);if e!=nil{return e}
 var stat unix.Statfs_t
 if e=unix.Statfs(canonical,&stat);e!=nil{return e}
 if stat.Type!=unix.CGROUP2_SUPER_MAGIC{return errors.New("not cgroup v2")}
 info,e:=os.Stat(canonical);if e!=nil{return e}
 if !info.IsDir(){return errors.New("cgroup parent is not a directory")}
 return nil
}
