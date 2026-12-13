package attemptfs

import (
 "context"
 "crypto/sha256"
 "errors"
 "fmt"
 "os"
 "path/filepath"
 "strings"
 "testing"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

// Real files, no synthetic manifest size override. A sparse zero-filled
// fixture avoids a huge in-memory buffer; publication copies actual bytes.
func TestLargePublicationObservation(t *testing.T){
 s:=Store{InputRoot:t.TempDir(),StageRoot:t.TempDir()}
 parent:=filepath.Join(s.InputRoot,"user","nested")
 if e:=os.MkdirAll(parent,0700);e!=nil{t.Fatal(e)}
 if e:=os.WriteFile(filepath.Join(parent,"job.mx3"),[]byte("synthetic"),0600);e!=nil{t.Fatal(e)}
 l,e:=origingrant.Initialize(filepath.Join(t.TempDir(),"origin.db"),s.InputRoot);if e!=nil{t.Fatal(e)}
 defer l.Close()
 req:=origingrant.Request{OriginID:l.ID(),OperationID:op,Worker:"fixture",GPU:"GPU-11111111-1111-1111-1111-111111111111"}
 if _,e=l.Decide(req,job);e!=nil{t.Fatal(e)}
 dir:=filepath.Join(s.StageRoot,op)
 if e=os.Mkdir(dir,0700);e!=nil{t.Fatal(e)}
 f,e:=os.Create(filepath.Join(dir,"large.ovf"));if e!=nil{t.Fatal(e)}
 size:=observationMaxBytes+1024*1024
 if e=f.Truncate(size);e!=nil{f.Close();t.Fatal(e)}
 if e=f.Close();e!=nil{t.Fatal(e)}
 m,e:=s.Manifest(job,op);if e!=nil||m.Bytes!=size{t.Fatal(m,e)}
 log:="synthetic log"
 if _,e=s.WriteWorkerLog(op,strings.NewReader(log),int64(len(log)));e!=nil{t.Fatal(e)}
 ev:=origingrant.TerminalEvidence{StartNS:1,DurationNS:1,ExitCode:0,LogSHA256:fmt.Sprintf("%x",sha256.Sum256([]byte(log))),LogBytes:int64(len(log))}
 r,e:=l.Seal(req,job,0,m,ev);if e!=nil{t.Fatal(e)}
 ctx,cancel:=context.WithTimeout(context.Background(),60*time.Second);defer cancel()
 if e=s.ObservePendingPublication(ctx,r);!errors.Is(e,ErrObservationBudget){t.Fatal("ordinary cap not preserved",e)}
 if e=s.ObservePendingPublicationLarge(ctx,r);e!=nil{t.Fatal(e)}
 completed,e:=s.Publish(l,r);if e!=nil||completed.State!=origingrant.Completed{t.Fatal(completed,e)}
 if e=s.ObserveCompleted(ctx,completed);!errors.Is(e,ErrObservationBudget){t.Fatal("ordinary cap not preserved",e)}
 if e=s.ObserveCompletedLarge(ctx,completed);e!=nil{t.Fatal(e)}
 cancelled,stop:=context.WithCancel(context.Background());stop()
 if e=s.ObserveCompletedLarge(cancelled,completed);!errors.Is(e,context.Canceled){t.Fatal("cancelled verification accepted",e)}
 f,e=os.OpenFile(filepath.Join(parent,"job.out","large.ovf"),os.O_WRONLY,0);if e!=nil{t.Fatal(e)}
 if _,e=f.WriteAt([]byte{1},size-1);e!=nil{f.Close();t.Fatal(e)}
 if e=f.Close();e!=nil{t.Fatal(e)}
 if e=s.ObserveCompletedLarge(ctx,completed);!errors.Is(e,ErrConflict){t.Fatal("large tamper accepted",e)}
}

func TestLargeBudgetCountsAllReadsAndEntries(t *testing.T){
 b:=&observationBudget{ctx:context.Background(),bytes:8,maxEntries:2}
 if e:=b.entry();e!=nil{t.Fatal(e)}
 if e:=b.entry();e!=nil{t.Fatal(e)}
 if e:=b.entry();!errors.Is(e,ErrObservationBudget){t.Fatal(e)}
 if _,e:=b.reader(strings.NewReader("123456")).Read(make([]byte,6));e!=nil{t.Fatal(e)}
 if _,e:=b.reader(strings.NewReader("123")).Read(make([]byte,3));!errors.Is(e,ErrObservationBudget){t.Fatal(e)}
}
