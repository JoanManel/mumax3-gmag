package attemptfs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestManifestDeterministicAndContentSensitive(t *testing.T){
	s:=Store{StageRoot:t.TempDir()}
	dir:=filepath.Join(s.StageRoot,op)
	if e:=os.Mkdir(dir,0700);e!=nil{t.Fatal(e)}
	put:=func(name,value string){t.Helper();if e:=os.WriteFile(filepath.Join(dir,name),[]byte(value),0600);e!=nil{t.Fatal(e)}}
	put("b.txt","two")
	put("a.txt","one")
	a,e:=s.Manifest(job,op);if e!=nil||a.Files!=2||a.Bytes!=6||len(a.SHA256)!=64{t.Fatal(a,e)}
	b,e:=s.Manifest(job,op);if e!=nil||a!=b{t.Fatal(a,b,e)}
	put("a.txt","ONE")
	c,e:=s.Manifest(job,op);if e!=nil||a.SHA256==c.SHA256||a.Bytes!=c.Bytes{t.Fatal(a,c,e)}
	if e=os.Mkdir(filepath.Join(dir,"empty"),0700);e!=nil{t.Fatal(e)}
	d,e:=s.Manifest(job,op);if e!=nil||d.SHA256==c.SHA256{t.Fatal(d,e)}
	put("exitstatus","0")
	if _,e=s.Manifest(job,op);e==nil{t.Fatal("reserved file accepted")}
}
