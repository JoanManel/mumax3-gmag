package simprocess

import (
 "errors"
 "io"
 "strconv"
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
 // Observe the actual open kernel directory, not a path that could have
 // been removed/recreated since the launcher was attached.
 fd,e:=unix.Openat(int(a.fd.Fd()),"cgroup.events",unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW,0)
 if e!=nil{return false,e}
 f:=os.NewFile(uintptr(fd),"cgroup.events")
 b,e:=io.ReadAll(io.LimitReader(f,4097));e=errors.Join(e,f.Close())
 if e!=nil||len(b)>4096{return false,errors.Join(e,errors.New("invalid cgroup.events read"))}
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
// Kill only the exact live cgroup held by the launcher. No path reopen,
// PID enumeration, fallback to host-wide signalling or permission change.
func(a *linuxAuthority)terminate()error{
 fd,e:=unix.Openat(int(a.fd.Fd()),"cgroup.kill",unix.O_WRONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW,0)
 if e!=nil{return e}
 f:=os.NewFile(uintptr(fd),"cgroup.kill")
 n,e:=f.Write([]byte("1"))
 if n!=1{e=errors.Join(e,io.ErrShortWrite)}
 return errors.Join(e,f.Close())
}
func(a *linuxAuthority)close()error{
 empty,e:=a.empty()
 // Never remove a replacement path in place of the held authority.
 held,he:=a.fd.Stat()
 named,ne:=os.Lstat(a.path)
 if he!=nil||ne!=nil||!os.SameFile(held,named){e=errors.Join(e,he,ne,errors.New("cgroup identity changed"));empty=false}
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

func(a *linuxAuthority)identity()(ContainmentIdentity,error){
 var s unix.Stat_t
 if e:=unix.Fstat(int(a.fd.Fd()),&s);e!=nil{return ContainmentIdentity{},e}
 b,e:=os.ReadFile("/proc/sys/kernel/random/boot_id")
 if e!=nil{return ContainmentIdentity{},e}
 boot:=strings.TrimSpace(string(b))
 if len(boot)!=36||s.Ino==0{return ContainmentIdentity{},errors.New("invalid native containment identity")}
 return ContainmentIdentity{Kind:"linux-cgroup-v2",BootID:boot,Device:strconv.FormatUint(uint64(s.Dev),10),Inode:strconv.FormatUint(s.Ino,10)},nil
}
