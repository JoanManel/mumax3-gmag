package attemptfs

import (
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const job="user/nested/job.mx3"
const op="11111111111111111111111111111111"

func TestScope(t *testing.T){
	for _,tc:=range []struct{action,name string;ok bool}{
		{"read",job,true},{"put",job,false},{"read","user/nested/other.mx3",false},
		{"mkdir","user/nested/job.out",true},{"ls","user/nested/job.out",true},
		{"rm","user/nested/job.out",false},{"put","user/nested/job.out/table.txt",true},
		{"put","user/nested/job.out/../job.mx3",false},{"put","user/nested/job.out/exitstatus",false},
		{"put","user/nested/job.out/STDOUT.TXT",false},{"put","user/nested/job.out/aux.txt",false},
		{"put","user/nested/job.out/a:stream",false},{"put","user/nested/job.out/dir/a.txt",true},
		{"put","user/nested/job.out/dir//a.txt",false},{"put","user/nested/job.out/file.",false},
	}{
		_,_,e:=Scope(job,tc.action,tc.name)
		if (e==nil)!=tc.ok{t.Fatal(tc,e)}
	}
}

type brokenBody struct{sent bool}
func(b *brokenBody) Read(p []byte)(int,error){
	if b.sent{return 0,io.ErrUnexpectedEOF}
	b.sent=true
	return copy(p,"partial"),nil
}

func TestStoreAndPartialWrite(t *testing.T){
	root,stage:=t.TempDir(),t.TempDir()
	if e:=os.MkdirAll(filepath.Join(root,"user","nested"),0700);e!=nil{t.Fatal(e)}
	if e:=os.WriteFile(filepath.Join(root,filepath.FromSlash(job)),[]byte("input"),0600);e!=nil{t.Fatal(e)}
	s:=Store{InputRoot:root,StageRoot:stage}
	do:=func(action,name,size string,body io.Reader)(*httptest.ResponseRecorder,bool,error){
		r:=httptest.NewRequest("POST","http://127.0.0.1/",body)
		w:=httptest.NewRecorder()
		d,e:=s.Do(w,r,job,op,action,name,size)
		return w,d,e
	}
	if _,d,e:=do("prepare","","",nil);d||e!=nil{t.Fatal(d,e)}
	if _,_,e:=do("prepare","","",nil);!errors.Is(e,ErrConflict){t.Fatal(e)}
	if w,_,e:=do("read",job,"",nil);e!=nil||w.Body.String()!="input"{t.Fatal(w.Body.String(),e)}
	name:="user/nested/job.out/table.txt"
	if _,d,e:=do("put",name,"",strings.NewReader("one"));d||e!=nil{t.Fatal(d,e)}
	if _,d,e:=do("append",name,"0",strings.NewReader("bad"));d||!errors.Is(e,ErrConflict){t.Fatal(d,e)}
	if _,d,e:=do("append",name,"3",strings.NewReader("two"));d||e!=nil{t.Fatal(d,e)}
	if w,_,e:=do("read",name,"",nil);e!=nil||w.Body.String()!="onetwo"{t.Fatal(w.Body.String(),e)}
	if _,d,e:=do("append",name,"6",&brokenBody{});!d||!errors.Is(e,io.ErrUnexpectedEOF){t.Fatal(d,e)}
	b,e:=os.ReadFile(filepath.Join(stage,op,"table.txt"))
	if e!=nil||string(b)!="onetwopartial"{t.Fatal(string(b),e)}
	if _,e=os.Stat(filepath.Join(root,"user","nested","job.out"));!os.IsNotExist(e){t.Fatal(e)}
}

func TestSymlinkRejected(t *testing.T){
	root,stage:=t.TempDir(),t.TempDir()
	s:=Store{InputRoot:root,StageRoot:stage}
	if e:=os.Mkdir(filepath.Join(stage,op),0700);e!=nil{t.Fatal(e)}
	outside:=filepath.Join(root,"sentinel")
	if e:=os.WriteFile(outside,[]byte("keep"),0600);e!=nil{t.Fatal(e)}
	if e:=os.Symlink(outside,filepath.Join(stage,op,"link.txt"));e!=nil{t.Skip("symlink creation unavailable: "+e.Error())}
	r:=httptest.NewRequest("POST","http://127.0.0.1/",strings.NewReader("replace"))
	_,e:=s.Do(httptest.NewRecorder(),r,job,op,"put","user/nested/job.out/link.txt","")
	if !errors.Is(e,ErrScope){t.Fatal(e)}
	b,e:=os.ReadFile(outside)
	if e!=nil||string(b)!="keep"{t.Fatal(string(b),e)}
}
