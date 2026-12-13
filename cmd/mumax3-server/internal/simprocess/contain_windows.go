package simprocess

import (
 "errors"
 "os/exec"
 "unsafe"

 "golang.org/x/sys/windows"
)

type windowsAuthority struct{job windows.Handle}

func newAuthority(root,op string)(authority,error){
 if root!=""||!validOperation(op){return nil,errors.New("invalid Windows containment configuration")}
 job,e:=windows.CreateJobObject(nil,nil)
 if e!=nil{return nil,e}
 // A new unnamed job has no breakaway or kill-on-close limits. Verify
 // that invariant before admitting even the waiting trusted helper.
 var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
 e=windows.QueryInformationJobObject(job,windows.JobObjectExtendedLimitInformation,uintptr(unsafe.Pointer(&limits)),uint32(unsafe.Sizeof(limits)),nil)
 if e!=nil||limits.BasicLimitInformation.LimitFlags!=0{
  _ = windows.CloseHandle(job)
  return nil,errors.Join(errors.New("unexpected job limits"),e)
 }
 return &windowsAuthority{job},nil
}
func(a *windowsAuthority)configure(cmd *exec.Cmd)error{return nil}
func(a *windowsAuthority)attach(pid int)error{
 p,e:=windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION,false,uint32(pid))
 if e!=nil{return e}
 return errors.Join(windows.AssignProcessToJobObject(a.job,p),windows.CloseHandle(p))
}
func(a *windowsAuthority)empty()(bool,error){
 // JOBOBJECT_BASIC_ACCOUNTING_INFORMATION (four LARGE_INTEGER and four DWORD).
 var info struct{
  TotalUserTime,TotalKernelTime,ThisPeriodTotalUserTime,ThisPeriodTotalKernelTime int64
  TotalPageFaultCount,TotalProcesses,ActiveProcesses,TotalTerminatedProcesses uint32
 }
 e:=windows.QueryInformationJobObject(a.job,windows.JobObjectBasicAccountingInformation,uintptr(unsafe.Pointer(&info)),uint32(unsafe.Sizeof(info)),nil)
 return e==nil&&info.ActiveProcesses==0,e
}
func(a *windowsAuthority)close()error{
 empty,e:=a.empty()
 // Closing a default job handle does not kill its associated processes.
 if !empty{e=errors.Join(e,errors.New("job not verified empty"))}
 return errors.Join(e,windows.CloseHandle(a.job))
}

func CheckContainment(root string)error{
 if root!=""{return errors.New("Windows job object does not take cgroup root")}
 return nil
}

// The held unnamed Job Object is authoritative only during this invocation.
// Never serialize its numeric handle or claim it can be reopened after death.
func(a *windowsAuthority)identity()(ContainmentIdentity,error){
 if a.job==0{return ContainmentIdentity{},errors.New("missing Job Object")}
 return ContainmentIdentity{Kind:"windows-job-object-lifetime"},nil
}
