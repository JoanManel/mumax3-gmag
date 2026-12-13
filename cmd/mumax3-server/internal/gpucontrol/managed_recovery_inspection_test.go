package gpucontrol

import (
 "bytes"
 "encoding/json"
 "os"
 "strings"
 "testing"
)

func TestManagedRecoveryInspectionPreservesOriginalState(t *testing.T){
 w,o,ids:=runtimeFixture(t)
 o.Access[0].Grant=true
 o.NativeEnabledUUIDs=[]string{wireA}
 p,e:=prepareManagedWorker(w,o,ids,testCoordToken);require(t,e)
 require(t,p.Initialize())
 verify:=func()error{return nil}
 clean,e:=p.InspectRecovery(verify);require(t,e)
 if clean.Result!="clean_checkpoint_observed_no_recovery_performed"||clean.CheckpointRelation!="clean_checkpoint_matches"||clean.ExternalContinuity!="not_verified"{t.Fatal(clean)}
 r,e:=p.Open(verify);require(t,e)
 if _,e=p.InspectRecovery(verify);e==nil{t.Fatal("inspection acquired a second lock")}
 m:=r.Manager()
 grant:=wireOp(t,m,"grant","33333333-4444-5555-6666-777777777777","0")
 coordCall(t,r.Handler(),"POST",coordinationPrefix+"permission",testCoordToken,wireRaw(t,grant),200)
 tok,e:=m.BeginClaim(wireA,"private synthetic peer");require(t,e)
 deny:=wireOp(t,m,"deny","44444444-5555-6666-7777-888888888888","1")
 coordCall(t,r.Handler(),"POST",coordinationPrefix+"permission",testCoordToken,wireRaw(t,deny),200)
 // Simulate loss of the controller without clean epoch closure.
 require(t,m.store.close())
 dbBefore,e:=os.ReadFile(w.Database);require(t,e)
 markerBefore,e:=os.ReadFile(o.Marker);require(t,e)
 lockBefore,e:=os.ReadFile(w.Database+".controller.lock");require(t,e)
 got,e:=p.InspectRecovery(verify);require(t,e)
 if got.Result!="blocked_pending_joint_reconciliation"||got.WitnessState!="running"||got.CheckpointRelation!="historical_running_checkpoint"||
  !got.ControllerDirty||got.ControlRevision!="2"||got.CheckpointControlRevision!="0"||
  len(got.Profiles)!=1||got.Profiles[0].LastAction!="deny"||got.Profiles[0].LastOperationID!=deny["operation_id"]||
  got.Devices[0].OperationID!=tok.OperationID||got.Devices[0].ExternalAllowed||got.PhysicalEvidence!="not_checked"{t.Fatal(got)}
 encoded,e:=json.Marshal(got);require(t,e)
 for _,secret:=range []string{w.AdminToken,w.Origins[0].Credential,testCoordToken,"private synthetic peer"}{
  if strings.Contains(string(encoded),secret){t.Fatal("private evidence exposed")}
 }
 unchanged:=func(){
  for path,before:=range map[string][]byte{w.Database:dbBefore,o.Marker:markerBefore,w.Database+".controller.lock":lockBefore}{
   after,e:=os.ReadFile(path);require(t,e)
   if !bytes.Equal(before,after){t.Fatal("inspection modified original")}
  }
 }
 unchanged()
 require(t,os.WriteFile(w.Database+"-journal",[]byte("preserve synthetic journal"),0600))
 if _,e=p.InspectRecovery(verify);e==nil{t.Fatal("journal accepted")}
 b,e:=os.ReadFile(w.Database+"-journal");require(t,e)
 if string(b)!="preserve synthetic journal"{t.Fatal("journal modified")}
 require(t,os.Remove(w.Database+"-journal"))
 w.PollInterval*=2
 other,e:=prepareManagedWorker(w,o,ids,testCoordToken);require(t,e)
 if _,e=other.InspectRecovery(verify);e==nil{t.Fatal("changed enrollment accepted")}
 unchanged()
 require(t,os.WriteFile(o.Marker,[]byte("{}"),0600))
 if _,e=p.InspectRecovery(verify);e==nil{t.Fatal("invalid witness accepted")}
 require(t,os.WriteFile(o.Marker,markerBefore,0600))
 unchanged()
 if _,e=p.Open(verify);e==nil{t.Fatal("inspection authorized dirty startup")}
}
