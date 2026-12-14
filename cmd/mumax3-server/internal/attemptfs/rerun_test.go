package attemptfs

import (
 "context"
 "crypto/sha256"
 "fmt"
 "net/http/httptest"
 "os"
 "path/filepath"
 "strings"
 "testing"

 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)
func TestRerunFrozenInputsPreservesOriginal(t *testing.T){
 s:=Store{InputRoot:t.TempDir(),StageRoot:t.TempDir()}
 put:=func(name,value string){
  t.Helper()
  p:=filepath.Join(s.InputRoot,filepath.FromSlash(name))
  if e:=os.MkdirAll(filepath.Dir(p),0700);e!=nil{t.Fatal(e)}
  if e:=os.WriteFile(p,[]byte(value),0600);e!=nil{t.Fatal(e)}
 }
 put(job,"original script")
 put(job+".inputs.json",`{"Files":["geometry/mask.png","initial.ovf"]}`)
 put("user/nested/geometry/mask.png","original mask")
 put("user/nested/initial.ovf","original state")
 put("user/nested/undeclared.txt","never copy")
 db:=filepath.Join(t.TempDir(),"origin.db")
 l,e:=origingrant.Initialize(db,s.InputRoot);if e!=nil{t.Fatal(e)}
 defer l.Close()
 req:=origingrant.Request{OriginID:l.ID(),OperationID:op,Worker:"fixture",GPU:"GPU-11111111-1111-1111-1111-111111111111"}
 r,e:=l.Decide(req,job);if e!=nil{t.Fatal(e)}
 request:=httptest.NewRequest("POST","http://127.0.0.1/",nil)
 if _,e=s.Do(httptest.NewRecorder(),request,job,op,"prepare","","");e!=nil{t.Fatal(e)}
 if e=s.BindInputs(r);e!=nil{t.Fatal(e)}
 m,e:=s.Manifest(job,op);if e!=nil{t.Fatal(e)}
 log:="synthetic log"
 if _,e=s.WriteWorkerLog(op,strings.NewReader(log),int64(len(log)));e!=nil{t.Fatal(e)}
 ev:=origingrant.TerminalEvidence{StartNS:1,DurationNS:1,ExitCode:0,LogSHA256:fmt.Sprintf("%x",sha256.Sum256([]byte(log))),LogBytes:int64(len(log))}
 r,e=l.Seal(req,job,0,m,ev);if e!=nil{t.Fatal(e)}
 if _,e=s.CloneFrozenInputs(context.Background(),r,strings.Repeat("a",32));e==nil{t.Fatal("sealed accepted")}
 r,e=s.Publish(l,r);if e!=nil{t.Fatal(e)}
 put(job,"edited source")
 put("user/nested/geometry/mask.png","edited mask")
 id:=strings.Repeat("b",32)
 newJob,e:=s.CloneFrozenInputs(context.Background(),r,id);if e!=nil{t.Fatal(e)}
 want:="user/nested/gmag-rerun-"+id+"/job.mx3"
 if newJob!=want{t.Fatal(newJob,want)}
 base:=filepath.Dir(filepath.Join(s.InputRoot,filepath.FromSlash(newJob)))
 for file,want:=range map[string]string{"job.mx3":"original script","geometry/mask.png":"original mask","initial.ovf":"original state"}{
  b,e:=os.ReadFile(filepath.Join(base,filepath.FromSlash(file)));if e!=nil||string(b)!=want{t.Fatal(file,string(b),e)}
 }
 newRoot,e:=os.OpenRoot(s.InputRoot);if e!=nil{t.Fatal(e)}
 names,e:=declaredInputs(newRoot,newJob);newRoot.Close()
 if e!=nil||len(names)!=3{t.Fatal(names,e)}
 if _,e=os.Stat(filepath.Join(base,"undeclared.txt"));!os.IsNotExist(e){t.Fatal("undeclared file copied",e)}
 if _,e=os.Stat(filepath.Join(base,".gmag-rerun.json"));e!=nil{t.Fatal(e)}
 if _,e=s.CloneFrozenInputs(context.Background(),r,id);e==nil{t.Fatal("rerun overwritten")}
 original,e:=os.ReadFile(filepath.Join(s.InputRoot,filepath.FromSlash(job)));if e!=nil||string(original)!="edited source"{t.Fatal(string(original),e)}
 if e=s.ObserveCompleted(context.Background(),r);e!=nil{t.Fatal("old result changed",e)}
 current,found,e:=l.Lookup(req);if e!=nil||!found||current!=r{t.Fatal(current,e)}
 if _,found,e=l.LookupHistoryJob(newJob);e!=nil||found{t.Fatal("rerun acquired a grant",e)}
 // Corrupt a frozen file after publication. No visible job can result.
 if e=os.WriteFile(filepath.Join(s.StageRoot,op+".inputs","0000.bin"),[]byte("corrupt bytes"),0600);e!=nil{t.Fatal(e)}
 badID:=strings.Repeat("c",32)
 if _,e=s.CloneFrozenInputs(context.Background(),r,badID);e==nil{t.Fatal("corrupt snapshot accepted")}
 if _,e=os.Stat(filepath.Join(s.InputRoot,"user","nested","gmag-rerun-"+badID));!os.IsNotExist(e){t.Fatal("partial rerun visible",e)}
}
