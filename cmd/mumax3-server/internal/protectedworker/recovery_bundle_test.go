package protectedworker

import (
 "bytes"
 "os"
 "path/filepath"
 "strings"
 "testing"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
)

func TestDetachedBundleInventory(t *testing.T){
 source:=filepath.Join(t.TempDir(),"state.db")
 m,e:=gpucontrol.Initialize(source,[]gpucontrol.Identity{{UUID:"GPU-a",Slot:0}});if e!=nil{t.Fatal(e)}
 if e=m.Close();e!=nil{t.Fatal(e)}
 dir:=t.TempDir()
 db,e:=os.ReadFile(source);if e!=nil{t.Fatal(e)}
 if e=os.WriteFile(filepath.Join(dir,"worker.sqlite3"),db,0600);e!=nil{t.Fatal(e)}
 spool:=filepath.Join(dir,"spool")
 if e=os.Mkdir(spool,0700);e!=nil{t.Fatal(e)}
 log:=filepath.Join(spool,strings.Repeat("a",32)+".log")
 if e=os.WriteFile(log,[]byte("original"),0600);e!=nil{t.Fatal(e)}
 if _,e=BundleEvidence(dir,false);e==nil{t.Fatal("missing manifest accepted")}
 result,e:=BundleEvidence(dir,true)
 if e!=nil||result.Files!=2||result.Result!="manifest_created"||result.Authority!="not_verified"{t.Fatal(result,e)}
 manifest:=filepath.Join(dir,bundleName)
 saved,e:=os.ReadFile(manifest);if e!=nil{t.Fatal(e)}
 if _,e=BundleEvidence(dir,true);e==nil{t.Fatal("manifest replaced")}
 if result,e=BundleEvidence(dir,false);e!=nil||result.Result!="matches_manifest"{t.Fatal(result,e)}
 if e=os.WriteFile(log,[]byte("modified"),0600);e!=nil{t.Fatal(e)}
 if _,e=BundleEvidence(dir,false);e==nil{t.Fatal("tampered log accepted")}
 if e=os.WriteFile(log,[]byte("original"),0600);e!=nil{t.Fatal(e)}
 extra:=filepath.Join(spool,strings.Repeat("b",32)+".report.json")
 if e=os.WriteFile(extra,[]byte("{}"),0600);e!=nil{t.Fatal(e)}
 if _,e=BundleEvidence(dir,false);e==nil{t.Fatal("unexpected evidence accepted")}
 if e=os.Remove(extra);e!=nil{t.Fatal(e)}
 secret:=filepath.Join(dir,"credentials.json")
 if e=os.WriteFile(secret,[]byte("private"),0600);e!=nil{t.Fatal(e)}
 if _,e=BundleEvidence(dir,false);e==nil{t.Fatal("unexpected private file accepted")}
 if e=os.Remove(secret);e!=nil{t.Fatal(e)}
 if e=os.Remove(log);e!=nil{t.Fatal(e)}
 if _,e=BundleEvidence(dir,false);e==nil{t.Fatal("missing evidence accepted")}
 if e=os.WriteFile(log,[]byte("original"),0600);e!=nil{t.Fatal(e)}
 if _,e=BundleEvidence(dir,false);e!=nil{t.Fatal(e)}
 for path,want:=range map[string][]byte{source:db,filepath.Join(dir,"worker.sqlite3"):db,manifest:saved}{
  got,e:=os.ReadFile(path);if e!=nil||!bytes.Equal(got,want){t.Fatal("evidence changed",e)}
 }
}
