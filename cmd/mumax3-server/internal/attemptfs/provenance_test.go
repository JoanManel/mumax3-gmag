package attemptfs

import (
 "encoding/json"
 "net/http/httptest"
 "os"
 "path/filepath"
 "testing"

 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

func TestInputProvenanceBoundToManifest(t *testing.T){
 s:=Store{InputRoot:t.TempDir(),StageRoot:t.TempDir()}
 p:=filepath.Join(s.InputRoot,filepath.FromSlash(job))
 if e:=os.MkdirAll(filepath.Dir(p),0700);e!=nil{t.Fatal(e)}
 if e:=os.WriteFile(p,[]byte("original script"),0600);e!=nil{t.Fatal(e)}
 r:=origingrant.Record{State:origingrant.Active,Job:job,Request:origingrant.Request{OperationID:op,OriginID:op,Worker:"fixture",GPU:"GPU-fixture"}}
 if e:=s.BindInputs(r);e==nil{t.Fatal("missing snapshot accepted")}
 req:=httptest.NewRequest("POST","http://127.0.0.1/",nil)
 if _,e:=s.Do(httptest.NewRecorder(),req,job,op,"prepare","","");e!=nil{t.Fatal(e)}
 frozen:=filepath.Join(s.StageRoot,op+".inputs","0000.bin")
 if e:=os.WriteFile(frozen,[]byte("changed script!"),0600);e!=nil{t.Fatal(e)}
 if e:=s.BindInputs(r);e==nil{t.Fatal("corrupt input accepted")}
 if e:=os.WriteFile(frozen,[]byte("original script"),0600);e!=nil{t.Fatal(e)}
 if e:=os.WriteFile(p,[]byte("edited original"),0600);e!=nil{t.Fatal(e)}
 before,e:=s.Manifest(job,op);if e!=nil{t.Fatal(e)}
 if e=s.BindInputs(r);e!=nil{t.Fatal(e)}
 after,e:=s.Manifest(job,op);if e!=nil||after.Files!=before.Files+1||after.SHA256==before.SHA256{t.Fatal(after,e)}
 record:=filepath.Join(s.StageRoot,op,provenanceName)
 b,e:=os.ReadFile(record);if e!=nil{t.Fatal(e)}
 var v inputProvenance
 if e=json.Unmarshal(b,&v);e!=nil||v.Request!=r.Request||v.Inputs.Job!=job||len(v.Inputs.Files)!=1{t.Fatal(v,e)}
 if e=s.BindInputs(r);e==nil{t.Fatal("provenance overwritten")}
 for _,action:=range []string{"read","put","append","rm","mkdir","touch","ls"}{
  if _,_,e=Scope(job,action,"user/nested/job.out/"+provenanceName);e==nil{t.Fatal("engine accessed provenance",action)}
 }
 // Old sealed publications remain valid; new provenance is bound by the
 // same manifest hash. A modified provenance cannot match the old digest.
 if e=os.WriteFile(record,[]byte("{}"),0600);e!=nil{t.Fatal(e)}
 changed,e:=s.Manifest(job,op);if e!=nil||changed==after{t.Fatal(changed,e)}
}
