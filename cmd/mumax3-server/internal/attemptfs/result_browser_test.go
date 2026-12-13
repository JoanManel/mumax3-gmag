package attemptfs

import (
 "context"
 "io"
 "os"
 "path/filepath"
 "testing"
)

func TestResultBrowserExactLegacyScope(t *testing.T){
 s:=Store{InputRoot:t.TempDir(),StageRoot:t.TempDir()}
 out:=filepath.Join(s.InputRoot,"user","job.out")
 if e:=os.MkdirAll(filepath.Join(out,"nested"),0700);e!=nil{t.Fatal(e)}
 for name,value:=range map[string]string{"a.txt":"first","b.txt":"second","nested/data.ovf":"synthetic",".hidden":"private"}{
  if e:=os.WriteFile(filepath.Join(out,filepath.FromSlash(name)),[]byte(value),0600);e!=nil{t.Fatal(e)}
 }
 if e:=os.WriteFile(filepath.Join(s.InputRoot,"user","secret.txt"),[]byte("private"),0600);e!=nil{t.Fatal(e)}
 ctx:=context.Background()
 b,e:=s.OpenResults(ctx,"user/job.mx3",nil);if e!=nil{t.Fatal(e)}
 defer b.Close()
 if b.Recorded{t.Fatal("legacy treated as recorded")}
 entries,next,e:=b.List(ctx,"","",2)
 if e!=nil||len(entries)!=2||entries[0].Name!="a.txt"||next!="b.txt"{t.Fatal(entries,next,e)}
 entries,next,e=b.List(ctx,"",next,2)
 if e!=nil||len(entries)!=1||!entries[0].Directory||entries[0].Name!="nested"||next!=""{t.Fatal(entries,next,e)}
 f,n,e:=b.OpenFile(ctx,"nested/data.ovf");if e!=nil{t.Fatal(e)}
 data,e:=io.ReadAll(f);f.Close()
 if e!=nil||n!=9||string(data)!="synthetic"{t.Fatal(n,string(data),e)}
 for _,name:=range []string{"../secret.txt","nested/../a.txt","A.txt",".hidden","/a.txt","nested","a.txt:stream","nested\\data.ovf"}{
  if f,_,e=b.OpenFile(ctx,name);e==nil{f.Close();t.Fatal("unsafe or nonexistent result opened",name)}
 }
 for _,job:=range []string{"user/JOB.mx3","user/.hidden.mx3","user/job.out/nested.mx3","../job.mx3"}{
  if other,e:=s.OpenResults(ctx,job,nil);e==nil{other.Close();t.Fatal("unsafe job opened",job)}
 }
 if e=os.Symlink(filepath.Join(s.InputRoot,"user","secret.txt"),filepath.Join(out,"link.txt"));e==nil{
  if f,_,e=b.OpenFile(ctx,"link.txt");e==nil{f.Close();t.Fatal("symlink opened")}
 }
 f,e=os.Create(filepath.Join(out,"huge.ovf"));if e!=nil{t.Fatal(e)}
 if e=f.Truncate(ResultDownloadLimit+1);e!=nil{f.Close();t.Fatal(e)}
 f.Close()
 if f,_,e=b.OpenFile(ctx,"huge.ovf");e==nil{f.Close();t.Fatal("oversized file accepted")}
}
