package attemptfs

import (
 "context"
 "errors"
 "io"
 "os"
 "path/filepath"
 "strings"

 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

// This budget applies only to explicit diagnostic re-verification. It does
// not limit ordinary scientific publication or alter the manifest format.
const observationMaxBytes int64 = 256 * 1024 * 1024
const observationMaxEntries = 8192
const largeObservationMaxBytes int64 = 64 * 1024 * 1024 * 1024
const largeObservationMaxEntries = 262144
var ErrObservationBudget = errors.New("publication observation budget exceeded")

type observationBudget struct {
 ctx context.Context
 bytes int64
 entries int
 maxEntries int // zero preserves the ordinary diagnostic limit
}
func(b *observationBudget) entry()error{
 if b==nil{return nil}
 if e:=b.ctx.Err();e!=nil{return e}
 b.entries++
 limit:=b.maxEntries;if limit==0{limit=observationMaxEntries}
 if b.entries>limit{return ErrObservationBudget}
 return nil
}
type observationReader struct{f io.Reader;b *observationBudget}
func(r observationReader) Read(p []byte)(int,error){
 if e:=r.b.ctx.Err();e!=nil{return 0,e}
 // Permit one extra byte to detect growth past the limit.
 if int64(len(p))>r.b.bytes+1{p=p[:int(r.b.bytes+1)]}
 n,e:=r.f.Read(p)
 r.b.bytes-=int64(n)
 if r.b.bytes<0{return n,ErrObservationBudget}
 return n,e
}
func(b *observationBudget) reader(f io.Reader)io.Reader{
 if b==nil{return f}
 return observationReader{f,b}
}

// ObserveCompleted verifies only the existing final directory and receipt.
// It must be called under the operation lock with an authenticated completed
// record. It never uses Publish, stages data, syncs, installs or writes SQL.
func(s Store) ObserveCompleted(ctx context.Context,r origingrant.Record)error{
 return s.ObserveCompletedWithLimits(ctx,r,observationMaxBytes,observationMaxEntries)
}

// Explicit large maintenance path. Limits count aggregate bytes read,
// including both source and destination on pending publication recovery.
func(s Store) ObserveCompletedLarge(ctx context.Context,r origingrant.Record)error{
 return s.ObserveCompletedWithLimits(ctx,r,largeObservationMaxBytes,largeObservationMaxEntries)
}
func(s Store) ObserveCompletedWithLimits(ctx context.Context,r origingrant.Record,maxBytes int64,maxEntries int)error{
 if r.State!=origingrant.Completed||!validID(r.Request.OperationID)||!r.Terminal.Valid(r.ExitStatus)||
  r.Manifest.SHA256==""||r.Manifest.Bytes<0||r.Manifest.Files<0{return origingrant.ErrState}
 if _,_,e:=Scope(r.Job,"prepare","");e!=nil{return e}
 if r.Manifest.Files>int64(maxEntries)||r.Manifest.Bytes>maxBytes||
  r.Terminal.LogBytes>maxBytes-r.Manifest.Bytes{return ErrObservationBudget}
 if e:=ctx.Err();e!=nil{return e}
 root,e:=os.OpenRoot(s.InputRoot);if e!=nil{return e};defer root.Close()
 parent,base:=filepath.Split(filepath.FromSlash(r.Job))
 parent=strings.TrimSuffix(parent,string(os.PathSeparator))
 info,e:=checkPath(root,filepath.ToSlash(parent),false)
 if e!=nil||!info.IsDir(){return errors.Join(ErrScope,e)}
 dest,e:=root.OpenRoot(parent);if e!=nil{return e};defer dest.Close()
 final:=strings.TrimSuffix(base,".mx3")+".out"
 temp:=".gmag-install-"+r.Request.OperationID+".out"
 hasTemp,e:=existsAt(dest,temp);if e!=nil{return e}
 if hasTemp{return ErrConflict}
 b:=&observationBudget{ctx:ctx,bytes:maxBytes,maxEntries:maxEntries}
 if e=verifyPublicationBudget(dest,final,r,b);e!=nil{return e}
 return ctx.Err()
}
