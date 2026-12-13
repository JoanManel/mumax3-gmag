package simprocess

import (
 "crypto/rand"
 "encoding/hex"
 "errors"
 "runtime"
 "unsafe"

 "golang.org/x/sys/windows"
)

var kernelJob = windows.NewLazySystemDLL("kernel32.dll")
var createNamedJob = kernelJob.NewProc("CreateJobObjectW")
var openNamedJob = kernelJob.NewProc("OpenJobObjectW")
var jobAdvapi = windows.NewLazySystemDLL("advapi32.dll")
var jobGetACE = jobAdvapi.NewProc("GetAce")
var jobGetACLInfo = jobAdvapi.NewProc("GetAclInformation")

func jobName(op,nonce string)string{return "Global\\GMAG-MuMax-"+op+"-"+nonce}

func jobUser()(string,error){
 t,e:=windows.OpenCurrentProcessToken();if e!=nil{return "",e};defer t.Close()
 u,e:=t.GetTokenUser();if e!=nil{return "",e}
 return u.User.Sid.String(),nil
}

// Only the service account, SYSTEM and local Administrators are trusted.
// Require a protected, explicit DACL with no other principals, including on
// reopened objects. Privileged and same-account replacement is outside the
// trust boundary; a matching name is not a cryptographic object identity.
func privateJobACL(h windows.Handle,user string)error{
 sd,e:=windows.GetSecurityInfo(h,windows.SE_KERNEL_OBJECT,windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
 if e!=nil{return e}
 trusted:=func(s string)bool{return s==user||s=="S-1-5-18"||s=="S-1-5-32-544"}
 owner,_,e:=sd.Owner();if e!=nil||owner==nil||!trusted(owner.String()){return errors.New("untrusted job owner")}
 control,_,e:=sd.Control();if e!=nil||control&0x1004!=0x1004{return errors.New("unprotected job ACL")}
 acl,_,e:=sd.DACL();if e!=nil||acl==nil{return errors.New("missing job ACL")}
 var size struct{Count,Used,Free uint32}
 ok,_,_:=jobGetACLInfo.Call(uintptr(unsafe.Pointer(acl)),uintptr(unsafe.Pointer(&size)),unsafe.Sizeof(size),2)
 if ok==0||size.Count==0||size.Count>3{return errors.New("invalid job ACL")}
 found:=false
 for n:=uint32(0);n<size.Count;n++{
  var ace unsafe.Pointer
  ok,_,_:=jobGetACE.Call(uintptr(unsafe.Pointer(acl)),uintptr(n),uintptr(unsafe.Pointer(&ace)))
  if ok==0||ace==nil{return errors.New("invalid job ACE")}
  header:=(*struct{Kind,Flags uint8;Size uint16})(ace)
  if header.Kind!=0||header.Flags!=0||header.Size<16{return errors.New("unexpected job ACE")}
  count:=*(*uint8)(unsafe.Add(ace,9))
  if 8+4*int(count)>int(header.Size)-8{return errors.New("invalid job SID")}
  sid:=(*windows.SID)(unsafe.Add(ace,8))
  if !sid.IsValid()||!trusted(sid.String()){return errors.New("untrusted job ACE")}
  if sid.String()==user{found=true}
 }
 runtime.KeepAlive(sd)
 if !found{return errors.New("job service identity absent")}
 return nil
}

func noJobLimits(job windows.Handle)error{
 var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
 e:=windows.QueryInformationJobObject(job,windows.JobObjectExtendedLimitInformation,uintptr(unsafe.Pointer(&limits)),uint32(unsafe.Sizeof(limits)),nil)
 if e!=nil||limits.BasicLimitInformation.LimitFlags!=0{return errors.Join(errors.New("unexpected job limits"),e)}
 return nil
}

// Create exclusively: a successful CreateJobObjectW may actually return an
// existing handle. Inspect last-error even on success, never adopt it.
func newNamedJob(op,nonce string)(windows.Handle,error){
 if !validOperation(op)||!validOperation(nonce){return 0,errors.New("invalid job identity")}
 user,e:=jobUser();if e!=nil{return 0,e}
 sddl:="D:P(A;;GA;;;SY)(A;;GA;;;BA)"
 if user!="S-1-5-18"&&user!="S-1-5-32-544"{sddl+="(A;;GA;;;"+user+")"}
 sd,e:=windows.SecurityDescriptorFromString(sddl);if e!=nil{return 0,e}
 sa:=windows.SecurityAttributes{Length:uint32(unsafe.Sizeof(windows.SecurityAttributes{})),SecurityDescriptor:sd}
 name,e:=windows.UTF16PtrFromString(jobName(op,nonce));if e!=nil{return 0,e}
 raw,_,last:=createNamedJob.Call(uintptr(unsafe.Pointer(&sa)),uintptr(unsafe.Pointer(name)))
 runtime.KeepAlive(sd);runtime.KeepAlive(name)
 h:=windows.Handle(raw)
 if h==0{return 0,last}
 if last==windows.ERROR_ALREADY_EXISTS{windows.CloseHandle(h);return 0,errors.New("job identity already exists")}
 if e=privateJobACL(h,user);e==nil{e=noJobLimits(h)}
 if e!=nil{windows.CloseHandle(h);return 0,e}
 return h,nil
}

func freshNamedJob(op string)(windows.Handle,string,error){
 var nonce [16]byte
 if _,e:=rand.Read(nonce[:]);e!=nil{return 0,"",e}
 n:=hex.EncodeToString(nonce[:])
 h,e:=newNamedJob(op,n)
 return h,n,e
}

func queryNamedJob(op,nonce string)(windows.Handle,error){
 if !validOperation(op)||!validOperation(nonce){return 0,errors.New("invalid job identity")}
 name,e:=windows.UTF16PtrFromString(jobName(op,nonce));if e!=nil{return 0,e}
 // JOB_OBJECT_QUERY | READ_CONTROL only; noninheritable; never Create.
 raw,_,last:=openNamedJob.Call(0x00020004,0,uintptr(unsafe.Pointer(name)))
 runtime.KeepAlive(name)
 h:=windows.Handle(raw);if h==0{return 0,last}
 user,e:=jobUser()
 if e==nil{e=privateJobACL(h,user)}
 if e==nil{e=noJobLimits(h)}
 if e!=nil{windows.CloseHandle(h);return 0,e}
 return h,nil
}
