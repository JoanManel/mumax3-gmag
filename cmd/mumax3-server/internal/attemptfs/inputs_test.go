package attemptfs

import (
 "errors"
 "net/http/httptest"
 "os"
 "path/filepath"
 "strings"
 "testing"
)

func TestFrozenAuxiliaryInputs(t *testing.T){
 s:=Store{InputRoot:t.TempDir(),StageRoot:t.TempDir()}
 put:=func(name,value string){
  t.Helper()
  p:=filepath.Join(s.InputRoot,filepath.FromSlash(name))
  if e:=os.MkdirAll(filepath.Dir(p),0700);e!=nil{t.Fatal(e)}
  if e:=os.WriteFile(p,[]byte(value),0600);e!=nil{t.Fatal(e)}
 }
 put(job,"main script")
 put(job+".inputs.json",`{"Files":["initial.ovf","geometry/mask.png"]}`)
 put("user/nested/initial.ovf","initial magnetization")
 put("user/nested/geometry/mask.png","synthetic mask")
 put("user/nested/private.txt","undeclared")
 put("user/other/initial.ovf","other job directory")
 do:=func(action,name string)(string,bool,error){
  t.Helper()
  w:=httptest.NewRecorder()
  r:=httptest.NewRequest("POST","http://127.0.0.1/",nil)
  dirty,e:=s.Do(w,r,job,op,action,name,"")
  return w.Body.String(),dirty,e
 }
 if _,_,e:=do("read",job);e==nil{t.Fatal("unprepared input read")}
 if _,dirty,e:=do("prepare","");e!=nil||dirty{t.Fatal(dirty,e)}
 put(job,"edited script")
 put("user/nested/initial.ovf","edited magnetization")
 for name,want:=range map[string]string{job:"main script","user/nested/initial.ovf":"initial magnetization","user/nested/geometry/mask.png":"synthetic mask"}{
  if b,dirty,e:=do("read",name);e!=nil||dirty||b!=want{t.Fatal(name,b,dirty,e)}
 }
 for _,name:=range []string{"user/nested/private.txt","user/other/initial.ovf","user/nested/INITIAL.ovf",job+".inputs.json","user/nested/job.out/../initial.ovf","user/nested/other.mx3","user/nested/../initial.ovf"}{
  if _,_,e:=do("read",name);!errors.Is(e,ErrScope){t.Fatal(name,e)}
 }
 for _,action:=range []string{"put","append","rm","mkdir","ls","touch"}{
  if _,_,e:=do(action,"user/nested/initial.ovf");!errors.Is(e,ErrScope){t.Fatal(action,e)}
 }
 if _,_,e:=do("prepare","");!errors.Is(e,ErrConflict){t.Fatal(e)}
 m,e:=s.Manifest(job,op);if e!=nil||m.Files!=0||m.Bytes!=0{t.Fatal(m,e)}
 // Sorted paths: geometry, initial, job.
 if e=os.WriteFile(filepath.Join(s.StageRoot,op+".inputs","0001.bin"),[]byte(strings.Repeat("x",len("initial magnetization"))),0600);e!=nil{t.Fatal(e)}
 if _,_,e=do("read","user/nested/initial.ovf");!errors.Is(e,ErrConflict){t.Fatal("corrupt snapshot accepted",e)}
}

func TestInvalidInputDeclarationRetainsAttempt(t *testing.T){
 for _,declaration:=range []string{
  `{"Files":["../outside.ovf"]}`, `{"Files":["other.out/m.ovf"]}`, `{"Files":["other.mx3"]}`,
  `{"Files":["a.ovf","A.ovf"]}`, `{"Files":[],"Files":[]}`, `{"files":[]}`, `{"Files":null}`, `{"Files":["missing.ovf"]}`,
 }{
  t.Run(declaration,func(t *testing.T){
   s:=Store{InputRoot:t.TempDir(),StageRoot:t.TempDir()}
   p:=filepath.Join(s.InputRoot,filepath.FromSlash(job))
   if e:=os.MkdirAll(filepath.Dir(p),0700);e!=nil{t.Fatal(e)}
   if e:=os.WriteFile(p,[]byte("main"),0600);e!=nil{t.Fatal(e)}
   if e:=os.WriteFile(p+".inputs.json",[]byte(declaration),0600);e!=nil{t.Fatal(e)}
   r:=httptest.NewRequest("POST","http://127.0.0.1/",nil)
   dirty,e:=s.Do(httptest.NewRecorder(),r,job,op,"prepare","","")
   if e==nil||!dirty{t.Fatal("invalid declaration accepted",dirty,e)}
   if _,e=os.Stat(filepath.Join(s.StageRoot,op));e!=nil{t.Fatal("attempt not retained",e)}
   if _,e=s.Do(httptest.NewRecorder(),r,job,op,"prepare","","");!errors.Is(e,ErrConflict){t.Fatal("preparation retried",e)}
  })
 }
}
