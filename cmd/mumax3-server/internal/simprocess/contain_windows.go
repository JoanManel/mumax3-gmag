package simprocess

import (
 "errors"
 "os/exec"
 "unsafe"

 "golang.org/x/sys/windows"
)

type windowsAuthority struct{job windows.Handle; nonce string}

func newAuthority(root,op string)(authority,error){
 if root!=""||!validOperation(op){return nil,errors.New("invalid Windows containment configuration")}
 job,nonce,e:=freshNamedJob(op)
 if e!=nil{return nil,e}
 return &windowsAuthority{job:job,nonce:nonce},nil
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
var terminateJob=kernelJob.NewProc("TerminateJobObject")
func(a *windowsAuthority)terminate()error{
 ok,_,e:=terminateJob.Call(uintptr(a.job),1)
 if ok==0{return e}
 return nil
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

// Persist a private random object-name component, never a numeric handle.
func(a *windowsAuthority)identity()(ContainmentIdentity,error){
 if a.job==0{return ContainmentIdentity{},errors.New("missing Job Object")}
 return ContainmentIdentity{Kind:"windows-named-job-v1",ObjectNonce:a.nonce},nil
}
