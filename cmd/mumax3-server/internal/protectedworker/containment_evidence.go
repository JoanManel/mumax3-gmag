package protectedworker

import (
 "errors"
 "encoding/json"
 "os"
 "strconv"
 "runtime"
 "strings"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
 "github.com/mumax/3/cmd/mumax3-server/internal/simprocess"
)

// These are historical observations from the trusted worker, not a signed
// attestation or a live kernel query. The private spool and store lineage
// remain part of the trust boundary.
type containmentIntent struct {
 Version int
 StoreID, CheckpointID string
 Revision int64
 Token gpucontrol.Token
 Slot int
 Peer peerDescriptor
 Job string
 Native simprocess.ContainmentIdentity
}
type containmentTerminal struct {
 Version int
 Intent containmentIntent
 Terminal origingrant.TerminalEvidence
}

func validNative(n simprocess.ContainmentIdentity)bool{
 switch n.Kind{
 case "linux-cgroup-v2":
  boot:=strings.ReplaceAll(n.BootID,"-","")
  dev,de:=strconv.ParseUint(n.Device,10,64)
  ino,ie:=strconv.ParseUint(n.Inode,10,64)
  return n.ObjectNonce==""&&len(n.BootID)==36&&validHex(boot,16)&&de==nil&&ie==nil&&ino>0&&strconv.FormatUint(dev,10)==n.Device&&strconv.FormatUint(ino,10)==n.Inode
 case "windows-job-object-lifetime":
  return n.BootID==""&&n.Device==""&&n.Inode==""&&n.ObjectNonce==""
 case "windows-named-job-v1":
  return n.BootID==""&&n.Device==""&&n.Inode==""&&validHex(n.ObjectNonce,16)
 }
 return false
}
func newContainmentIntent(s gpucontrol.RecoverySnapshot,t gpucontrol.Token,p peerDescriptor,job string,n simprocess.ContainmentIdentity)(containmentIntent,error){
 if s.Closed||s.FaultObserved||s.RecoveryRequired||s.ConfigurationMismatch||!validNative(n)||!validHex(s.StoreID,16)||
 (s.Managed&&!validHex(s.RunningCheckpointID,16))||(!s.Managed&&s.RunningCheckpointID!=""){return containmentIntent{},errors.New("invalid containment lineage")}
 raw,e:=json.Marshal(p);if e!=nil{return containmentIntent{},e}
 for _,d:=range s.Devices{
  if d.Token==t&&d.Activity==gpucontrol.Running&&!d.Uncertain&&d.JobID==job&&d.Peer==string(raw)&&job!=""{
   return containmentIntent{1,s.StoreID,s.RunningCheckpointID,s.Revision,t,d.Identity.Slot,p,job,n},nil
  }
 }
 return containmentIntent{},errors.New("containment token changed before launch")
}

// Exclusive files are never replaced. Flush content, then on Linux flush
// the directory entry. Windows has no portable directory fsync guarantee;
// loss/partial writes remain unknown and never constitute recovery proof.
func writeContainment(dir,name string,v any)error{
 inspector:=RecoveryInspector{spool:dir}
 root:=inspector.openSpool()
 if root==nil{return errors.New("private containment spool unavailable")}
 defer root.Close()
 f,e:=root.OpenFile(name,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600)
 if e!=nil{return e}
 if e=errors.Join(json.NewEncoder(f).Encode(v),f.Sync(),f.Close());e!=nil{return e}
 if runtime.GOOS=="linux"{
  d,e:=root.Open(".");if e!=nil{return e}
  return errors.Join(d.Sync(),d.Close())
 }
 return nil
}

func observeContainment(root *os.Root,s gpucontrol.RecoverySnapshot,d gpucontrol.Status,p peerDescriptor,ev origingrant.TerminalEvidence,logMatches bool)(string,string,string){
 start,ss:=readCanonicalEvidence[containmentIntent](root,d.Token.OperationID+".containment-start.json")
 end,es:=readCanonicalEvidence[containmentTerminal](root,d.Token.OperationID+".containment-empty.json")
 if ss!="parsed"{return ss,es,"unknown"}
 if !matchesContainmentIntent(start,s,d,p){return "identity_mismatch",es,"unknown"}
 ss="launch_intent_recorded"
 if es!="parsed"{return ss,es,"unknown"}
 if end.Version!=1||end.Intent!=start||end.Terminal!=ev||!logMatches{return ss,"inconsistent","unknown"}
 return ss,"terminal_record_consistent","historical_empty_tree_recorded"
}

func matchesContainmentIntent(start containmentIntent,s gpucontrol.RecoverySnapshot,d gpucontrol.Status,p peerDescriptor)bool{
 return !(start.Version!=1||start.StoreID!=s.StoreID||!validHex(start.StoreID,16)||start.Token!=d.Token||start.Slot!=d.Identity.Slot||
 start.Peer!=p||start.Job!=d.JobID||start.Revision<=0||start.Revision>s.Revision||!validNative(start.Native)||
 (s.Managed&&(!validHex(start.CheckpointID,16)||start.CheckpointID!=s.RunningCheckpointID))||
 (!s.Managed&&start.CheckpointID!=""))
}

 // Separate evidence for explicit operator termination. Never accepted by
 // the ordinary completion/empty-tree receipt or recovery replay paths.
type operatorAbortIntent struct{
 Version int
 Intent containmentIntent
 RequestedAt time.Time
}
type operatorAbortObservation struct{
 Version int
 Intent containmentIntent
 Observation simprocess.AbortObservation
 ObservedAt time.Time
}
