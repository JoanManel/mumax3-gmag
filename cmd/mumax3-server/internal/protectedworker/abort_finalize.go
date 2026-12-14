package protectedworker

import (
 "errors"
 "path/filepath"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
 "github.com/mumax/3/cmd/mumax3-server/internal/simprocess"
)

type abortTerminalReport struct{
 Version int
 Intent containmentIntent
 Observation simprocess.AbortObservation
 Terminal origingrant.TerminalEvidence
}

// Called only in the same live RunOnce after the held authority verified
// empty and closed, the file proxy joined, and heartbeat/log checks passed.
// No detached evidence or arbitrary client request can call Complete.
func finalizeOperatorAbort(m *gpucontrol.DurableManager,c client,cfg Config,result Result,intent containmentIntent,req origingrant.Request,job string,obs simprocess.AbortObservation)(Result,error){
 if !cfg.Contain||!cfg.OperatorKill||!obs.Requested||!obs.Issued||!obs.TreeEmpty||intent.Token!=result.Token||intent.Job!=job||req.OperationID!=result.Token.OperationID{
  return result,errors.New("operator abort identity not verified")
 }
 h,n,e:=hashFile(result.LogPath);if e!=nil{return result,e}
 evidence:=origingrant.TerminalEvidence{StartNS:obs.StartNS,DurationNS:obs.DurationNS,ExitCode:-1,Disposition:origingrant.OperatorAbort,LogSHA256:h,LogBytes:n}
 if !evidence.Valid(1){return result,errors.New("invalid operator abort evidence")}
 path:=filepath.Join(cfg.SpoolDir,req.OperationID+".abort-terminal.json")
 if e=writeContainment(cfg.SpoolDir,req.OperationID+".abort-terminal.json",abortTerminalReport{Version:1,Intent:intent,Observation:obs,Terminal:evidence});e!=nil{return result,e}
 result.ReportPath=path
 if e=m.Finish(result.Token);e!=nil{return result,e}
 if e=c.uploadLog(req,result.LogPath,evidence.LogBytes);e!=nil{return result,e}
 exit:=1
 seal,e:=c.call("seal-abort",req,&exit,evidence);if e!=nil{return result,e}
 if !sealed(seal,job,exit)||seal.Terminal!=evidence{return result,errors.New("operator abort seal mismatch")}
 done,e:=c.call("publish",req,nil);if e!=nil{return result,e}
 expected:=seal;expected.State=origingrant.Completed
 if done!=expected{return result,errors.New("operator abort publication mismatch")}
 result.Receipt=done
 if e=writeContainment(cfg.SpoolDir,req.OperationID+".receipt.json",done);e!=nil{return result,e}
 result.ReceiptPath=filepath.Join(cfg.SpoolDir,req.OperationID+".receipt.json")
 result.Published=true
 if e=m.Complete(result.Token);e!=nil{return result,e}
 result.Released=true
 return result,nil
}
