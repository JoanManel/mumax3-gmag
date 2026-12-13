package gpucontrol

import (
 "bytes"
 "os"
 "path/filepath"
 "strings"
 "testing"
)

func snapshotFile(t *testing.T,src,dst string)[]byte{
 t.Helper()
 b,e:=os.ReadFile(src);require(t,e)
 require(t,os.WriteFile(dst,b,0600))
 return b
}

func TestOfflineRecoveryStandalone(t *testing.T){
 path,_,m:=durableFixture(t)
 require(t,m.SetEnabled("GPU-a",true))
 tok,e:=m.BeginClaim("GPU-a","private peer "+strings.Repeat("a",64));require(t,e)
 require(t,m.ResolveClaim(tok,Ambiguous,""))
 require(t,m.Close())
 dir:=t.TempDir()
 dest:=filepath.Join(dir,"worker.sqlite3")
 before:=snapshotFile(t,path,dest)
 var report bytes.Buffer
 require(t,WriteOfflineRecovery(&report,dir))
 r,e:=InspectOfflineRecovery(dir);require(t,e)
 if r.SchemaVersion!=1||r.TotalDevices!=2||r.Devices[0].OperationID!=tok.OperationID||!r.Devices[0].Uncertain||
  r.PhysicalIdentity!="not_checked"||r.OriginEvidence!="not_checked"||r.Source!="detached_snapshot_unverified"{t.Fatal(r)}
 if strings.Contains(report.String(),"private peer")||strings.Contains(report.String(),strings.Repeat("a",64)){t.Fatal("private text leaked")}
 after,e:=os.ReadFile(dest);require(t,e)
 if !bytes.Equal(before,after){t.Fatal("database changed")}
 files,e:=os.ReadDir(dir);require(t,e)
 if len(files)!=1{t.Fatal("inspector created sidecars")}
 // A detached main DB from WAL mode may omit committed WAL pages.
 // The immutable inspector must reject that header even without sidecars.
 walHeader:=append([]byte(nil),before...)
 walHeader[18],walHeader[19]=2,2
 require(t,os.WriteFile(dest,walHeader,0600))
 if _,e=InspectOfflineRecovery(dir);e==nil{t.Fatal("WAL-mode snapshot accepted")}
 require(t,os.WriteFile(dest,before,0600))
 for _,suffix:=range []string{"-journal","-wal","-shm",".controller.lock"}{
  require(t,os.WriteFile(dest+suffix,[]byte("preserve"),0600))
  if _,e=InspectOfflineRecovery(dir);e==nil{t.Fatal("sidecar accepted",suffix)}
  require(t,os.Remove(dest+suffix))
 }
}

func TestOfflineRecoveryManagedCheckpoint(t *testing.T){
 w,o,ids:=runtimeFixture(t)
 p,e:=prepareManagedWorker(w,o,ids,testCoordToken);require(t,e)
 require(t,p.Initialize())
 dir:=t.TempDir()
 dbPath,marker:=filepath.Join(dir,"worker.sqlite3"),filepath.Join(dir,"continuity.json")
 dbBefore:=snapshotFile(t,w.Database,dbPath)
 witnessBefore:=snapshotFile(t,o.Marker,marker)
 r,e:=InspectOfflineRecovery(dir);require(t,e)
 if r.SchemaVersion!=5||r.Witness!="clean_record_matches_snapshot"||r.CheckpointDigest!="matches_snapshot"||
  r.PhysicalIdentity!="not_checked"||r.ControllerDirty||!r.Devices[0].Managed{t.Fatal(r)}
 dbAfter,e:=os.ReadFile(dbPath);require(t,e)
 witnessAfter,e:=os.ReadFile(marker);require(t,e)
 if !bytes.Equal(dbBefore,dbAfter)||!bytes.Equal(witnessBefore,witnessAfter){t.Fatal("snapshot changed")}
 require(t,os.Remove(marker))
 r,e=InspectOfflineRecovery(dir);require(t,e)
 if r.Witness!="missing"{t.Fatal(r)}
 require(t,os.WriteFile(marker,[]byte("{}"),0600))
 r,e=InspectOfflineRecovery(dir);require(t,e)
 if r.Witness!="invalid"{t.Fatal(r)}
 rt,e:=p.Open(func()error{return nil});require(t,e)
 // Synthetic fixture is quiescent; the runtime marks a dirty epoch.
 // Snapshotting a live operational worker is explicitly unsupported.
 snapshotFile(t,w.Database,dbPath)
 snapshotFile(t,o.Marker,marker)
 r,e=InspectOfflineRecovery(dir);require(t,e)
 if !r.ControllerDirty||r.Witness!="running_checkpoint_recorded"||r.CheckpointDigest!="differs_from_snapshot"{t.Fatal(r)}
 s:=r.EvidenceSnapshot()
 if !s.Managed||!s.RecoveryRequired||!validID(s.StoreID)||!validID(s.RunningCheckpointID){t.Fatal("invalid detached lineage")}
 require(t,rt.Close())
}

func TestOfflineRecoveryRejectsInvalidInputs(t *testing.T){
 if _,e:=InspectOfflineRecovery("relative");e==nil{t.Fatal("relative accepted")}
 dir:=t.TempDir()
 if _,e:=InspectOfflineRecovery(dir);e==nil{t.Fatal("missing database accepted")}
 require(t,os.WriteFile(filepath.Join(dir,"worker.sqlite3"),bytes.Repeat([]byte("x"),256),0600))
 if _,e:=InspectOfflineRecovery(dir);e==nil{t.Fatal("corrupt database accepted")}
}
