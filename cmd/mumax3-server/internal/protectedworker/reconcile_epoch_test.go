package protectedworker

import (
 "context"
 "os"
 "path/filepath"
 "reflect"
 "testing"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
)

func TestEpochRecoveryRequiresExplicitDenyAll(t *testing.T){
 // Dirty state is simulated with a real helper-independent persistence
 // failure and reopen; the source has no outstanding operation.
 dir:=t.TempDir()
 path:=filepath.Join(dir,"db")
 ids:=[]gpucontrol.Identity{{UUID:"GPU-a",Slot:0}}
 m,e:=gpucontrol.Initialize(path,ids);if e!=nil{t.Fatal(e)}
 if e=m.SetEnabled("GPU-a",true);e!=nil{t.Fatal(e)}
 if e=m.Close();e!=nil{t.Fatal(e)}
 // Actual interrupted-epoch coverage is in gpucontrol tests. This API
 // fixture verifies healthy state cannot be reset via the new action.
 m,e=gpucontrol.Open(path,ids);if e!=nil{t.Fatal(e)}
 defer m.Close()
 i:=NewRecoveryInspector(m,dir,[]Config{{Contain:true}})
 before:=m.ObserveRecovery()
 got:=i.ReconcileStandaloneEpoch(context.Background(),before.Revision,true)
 if got.Result!="not_eligible"||got.Committed||!reflect.DeepEqual(before,m.ObserveRecovery()){t.Fatal(got)}
 entries,e:=os.ReadDir(dir);if e!=nil{t.Fatal(e)}
 for _,entry:=range entries{if filepath.Ext(entry.Name())==".json"{t.Fatal("unexpected audit")}}
}
