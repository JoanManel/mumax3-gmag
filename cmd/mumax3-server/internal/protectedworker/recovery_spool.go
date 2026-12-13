package protectedworker

import (
 "bytes"
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "io"
 "os"
 "reflect"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

const maxEvidenceJSON = 64 * 1024
const maxEvidenceLog = 64 * 1024 * 1024

// SpoolObservation describes local consistency only. A matching receipt is
// not an authenticated current origin response or a proof of publication.
type SpoolObservation struct {
 Protocol, UUID, OperationID, Result string
 Report, Log, Receipt, CrossCheck, ContainmentStart, ContainmentEmpty string
 StateChanged bool
 ProcessEvidence, OriginEvidence, PublicationEvidence string
}

// openEvidence accepts only regular operation-derived files under the private
// spool root. The root must remain operator-controlled. Metadata checks detect
// common concurrent changes but do not establish an immutable snapshot.
func openEvidence(root *os.Root,name string,limit int64)(*os.File,os.FileInfo,string){
 info,e:=root.Lstat(name)
 if os.IsNotExist(e){return nil,nil,"missing"}
 if e!=nil{return nil,nil,"unavailable"}
 if !info.Mode().IsRegular(){return nil,nil,"invalid_type"}
 if info.Size()<0||info.Size()>limit{return nil,nil,"oversized"}
 f,e:=root.Open(name)
 if e!=nil{return nil,nil,"unavailable"}
 opened,e:=f.Stat()
 if e!=nil||!sameEvidence(info,opened){f.Close();return nil,nil,"changed"}
 return f,opened,"opened"
}

func sameEvidence(a,b os.FileInfo)bool{
 return a!=nil&&b!=nil&&a.Mode().IsRegular()&&b.Mode().IsRegular()&&
 os.SameFile(a,b)&&a.Size()==b.Size()&&a.ModTime().Equal(b.ModTime())
}

func stableEvidence(root *os.Root,name string,f *os.File,initial os.FileInfo)bool{
 current,e:=f.Stat()
 if e!=nil||!sameEvidence(initial,current){return false}
 named,e:=root.Lstat(name)
 return e==nil&&sameEvidence(initial,named)
}

func readCanonicalEvidence[T any](root *os.Root,name string)(T,string){
 var value T
 f,initial,status:=openEvidence(root,name,maxEvidenceJSON)
 if status!="opened"{return value,status}
 defer f.Close()
 raw,e:=io.ReadAll(io.LimitReader(f,maxEvidenceJSON+1))
 if e!=nil{return value,"unavailable"}
 if len(raw)>maxEvidenceJSON{return value,"oversized"}
 if !stableEvidence(root,name,f,initial)||int64(len(raw))!=initial.Size(){return value,"changed"}
 // Both producer files use json.Encoder.Encode. Exact re-encoding rejects
 // duplicates, unknown fields, alternate casing, trailing data and nulls.
 d:=json.NewDecoder(bytes.NewReader(raw));d.DisallowUnknownFields()
 if e=d.Decode(&value);e!=nil||d.Decode(new(any))!=io.EOF{return value,"invalid_json"}
 var canonical bytes.Buffer
 if e=json.NewEncoder(&canonical).Encode(value);e!=nil||!bytes.Equal(raw,canonical.Bytes()){return value,"invalid_json"}
 return value,"parsed"
}

func checkEvidenceLog(ctx context.Context,root *os.Root,name string,expected origingrant.TerminalEvidence)string{
 return checkEvidenceLogLimit(ctx,root,name,expected,maxEvidenceLog)
}
func checkEvidenceLogLimit(ctx context.Context,root *os.Root,name string,expected origingrant.TerminalEvidence,limit int64)string{
 f,initial,status:=openEvidence(root,name,limit)
 if status!="opened"{return status}
 defer f.Close()
 if initial.Size()!=expected.LogBytes{return "mismatch"}
 h:=sha256.New()
 var total int64
 buf:=make([]byte,64*1024)
 for{
  if ctx.Err()!=nil{return "cancelled"}
  n,e:=f.Read(buf)
  if n>0{
   total+=int64(n)
   if total>limit{return "oversized"}
   _,_=h.Write(buf[:n])
  }
  if e==io.EOF{break}
  if e!=nil{return "unavailable"}
 }
 if !stableEvidence(root,name,f,initial){return "changed"}
 if total!=expected.LogBytes||hex.EncodeToString(h.Sum(nil))!=expected.LogSHA256{return "mismatch"}
 return "matches_report"
}

func (i *RecoveryInspector) ObserveSpool(ctx context.Context,uuid,operation string)(out SpoolObservation){
 out=SpoolObservation{Protocol:"gmag-mumax-recovery-spool/1",UUID:uuid,OperationID:operation,
 Result:"not_eligible",Report:"not_checked",Log:"not_checked",Receipt:"not_checked",CrossCheck:"not_checked",
 ContainmentStart:"not_checked",ContainmentEmpty:"not_checked",
 ProcessEvidence:"not_checked",OriginEvidence:"not_checked",PublicationEvidence:"not_checked"}
 if len(uuid)==0||len(uuid)>256||!validHex(operation,16){return}
 select{case i.querySlot<-struct{}{}:defer func(){<-i.querySlot}();default:out.Result="busy";return}
 before:=i.manager.ObserveRecovery()
 var device gpucontrol.Status
 for _,s:=range before.Devices{if s.Identity.UUID==uuid{device=s;break}}
 if device.Token.OperationID!=operation||device.Token.UUID!=uuid||device.Token.Sequence==0||
  !device.Uncertain||before.Closed||before.ConfigurationMismatch{return}
 defer func(){
  out.StateChanged=!reflect.DeepEqual(before,i.manager.ObserveRecovery())
  if out.StateChanged{out.Result="state_changed";out.CrossCheck="not_checked";out.ProcessEvidence="not_checked"}
 }()
 match,_:=i.peerMatch(device.Peer)
 if match!="configured"{out.Result="peer_not_verified";return}
 if device.JobID==""{out.Result="no_local_job_identity";return}
 root:=i.openSpool()
 if root==nil{out.Result="spool_unavailable";return}
 defer root.Close()
 ctx,cancel:=context.WithTimeout(ctx,5*time.Second);defer cancel()
 var peer peerDescriptor
 if json.Unmarshal([]byte(device.Peer),&peer)!=nil{out.Result="peer_not_verified";return}
 return inspectSpoolArtifacts(ctx,root,before,device,peer,out)
}

func inspectSpoolArtifacts(ctx context.Context,root *os.Root,before gpucontrol.RecoverySnapshot,device gpucontrol.Status,peer peerDescriptor,out SpoolObservation) SpoolObservation{
 req:=origingrant.Request{OriginID:peer.OriginID,OperationID:device.Token.OperationID,Worker:peer.Worker,GPU:device.Identity.UUID}
 r,rs:=readCanonicalEvidence[report](root,device.Token.OperationID+".report.json")
 receipt,cs:=readCanonicalEvidence[origingrant.Record](root,device.Token.OperationID+".receipt.json")
 out.Report,out.Receipt=rs,cs
 if cs=="parsed"{
  out.Receipt="invalid_record"
  if receipt.Request==req&&receipt.Job==device.JobID&&receipt.State==origingrant.Completed&&validObservedRecord(receipt,device){
   out.Receipt="historical_record_consistent"
  }
 }
 if rs!="parsed"{out.Result="incomplete_or_inconsistent";return out}
 out.Report="invalid_record"
 out.Result="incomplete_or_inconsistent"
 if r.Version!=1||r.Peer!=peer||r.Request!=req||r.Job!=device.JobID{return out}
 if _,e:=origingrant.PathKey(r.Job);e!=nil{return out}
 ev:=origingrant.TerminalEvidence{StartNS:r.Child.StartedAt.UnixNano(),DurationNS:int64(r.Child.Duration),
 ExitCode:r.Child.ExitCode,LogSHA256:r.LogSHA256,LogBytes:r.LogBytes}
 exit:=0
 if ev.ExitCode!=0{exit=1}
 // A report may be written after an incomplete child attempt. Only the
 // measured terminal fields are validated, never inferred tree quiescence.
 if r.Child.StartedAt.IsZero()||!ev.Valid(exit){out.Result="incomplete_or_inconsistent";return out}
 out.Report="terminal_fields_consistent"
 out.Log=checkEvidenceLog(ctx,root,device.Token.OperationID+".log",ev)
 out.ContainmentStart,out.ContainmentEmpty,out.ProcessEvidence=observeContainment(root,before,device,peer,ev,out.Log=="matches_report")
 if out.Receipt=="historical_record_consistent"{
  out.CrossCheck="mismatch"
  if receipt.Terminal==ev&&receipt.ExitStatus==exit{out.CrossCheck="matches_report"}
 }
 out.Result="incomplete_or_inconsistent"
 if out.Log=="matches_report"&&out.CrossCheck=="matches_report"{out.Result="local_artifacts_consistent"}
 return out
}
