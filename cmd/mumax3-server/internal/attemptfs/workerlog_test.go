package attemptfs

import (
 "crypto/sha256"
 "fmt"
 "os"
 "path/filepath"
 "strings"
 "testing"

 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

func TestWorkerLogExclusiveAndVerified(t *testing.T){
 s:=Store{StageRoot:t.TempDir()}
 if e:=os.Mkdir(filepath.Join(s.StageRoot,op),0700);e!=nil{t.Fatal(e)}
 data:="actual test log"
 dirty,e:=s.WriteWorkerLog(op,strings.NewReader(data),int64(len(data)))
 if !dirty||e!=nil{t.Fatal(dirty,e)}
 ev:=origingrant.TerminalEvidence{LogSHA256:fmt.Sprintf("%x",sha256.Sum256([]byte(data))),LogBytes:int64(len(data))}
 if e=s.VerifyWorkerLog(op,ev);e!=nil{t.Fatal(e)}
 if _,e=s.WriteWorkerLog(op,strings.NewReader("replacement"),11);e==nil{t.Fatal("replacement accepted")}
 ev.LogBytes++
 if e=s.VerifyWorkerLog(op,ev);e==nil{t.Fatal("incorrect length accepted")}
 ev.LogBytes--
 ev.LogSHA256=strings.Repeat("a",64)
 if e=s.VerifyWorkerLog(op,ev);e==nil{t.Fatal("incorrect digest accepted")}
 if b,e:=os.ReadFile(filepath.Join(s.StageRoot,op+".stdout"));e!=nil||string(b)!=data{t.Fatal(string(b),e)}
}

func TestWorkerLogTruncationRetainsEvidence(t *testing.T){
 s:=Store{StageRoot:t.TempDir()}
 if e:=os.Mkdir(filepath.Join(s.StageRoot,op),0700);e!=nil{t.Fatal(e)}
 dirty,e:=s.WriteWorkerLog(op,strings.NewReader("short"),100)
 if !dirty||e==nil{t.Fatal(dirty,e)}
 if b,e:=os.ReadFile(filepath.Join(s.StageRoot,op+".stdout"));e!=nil||string(b)!="short"{t.Fatal(string(b),e)}
 if _,e=s.WriteWorkerLog(op,strings.NewReader("new"),3);e==nil{t.Fatal("partial log overwritten")}
}
