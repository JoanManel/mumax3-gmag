package attemptfs

import (
 "context"
 "errors"
 "os"
 "path/filepath"
 "strings"

 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

// ObservePendingPublication checks the frozen source and any existing install
// tree under the same attempt lock as Publish. It never creates or removes
// evidence. A partially copied directory is not an eligible install tree.
func(s Store) ObservePendingPublication(ctx context.Context,r origingrant.Record)error{
 return s.ObservePendingPublicationWithLimits(ctx,r,observationMaxBytes,observationMaxEntries)
}

// Explicit large maintenance path. Limits count aggregate bytes read,
// including both source and destination on pending publication recovery.
func(s Store) ObservePendingPublicationLarge(ctx context.Context,r origingrant.Record)error{
 return s.ObservePendingPublicationWithLimits(ctx,r,largeObservationMaxBytes,largeObservationMaxEntries)
}
func(s Store) ObservePendingPublicationWithLimits(ctx context.Context,r origingrant.Record,maxBytes int64,maxEntries int)error{
 if (r.State!=origingrant.Sealed&&r.State!=origingrant.Installing)||!validID(r.Request.OperationID)||
  !r.Terminal.Valid(r.ExitStatus)||r.Manifest.SHA256==""||r.Manifest.Bytes<0||r.Manifest.Files<0{return origingrant.ErrState}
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
 hasFinal,e:=existsAt(dest,final);if e!=nil{return e}
 hasTemp,e:=existsAt(dest,temp);if e!=nil{return e}
 if hasFinal&&hasTemp||r.State==origingrant.Sealed&&(hasFinal||hasTemp){return ErrConflict}
 b:=&observationBudget{ctx:ctx,bytes:maxBytes,maxEntries:maxEntries}
 stage,e:=os.OpenRoot(s.StageRoot);if e!=nil{return e};defer stage.Close()
 info,e=checkPath(stage,r.Request.OperationID,false)
 if e!=nil||!info.IsDir(){return errors.Join(ErrScope,e)}
 source,e:=stage.OpenRoot(r.Request.OperationID);if e!=nil{return e};defer source.Close()
 m,e:=manifestRootBudget(source,r.Job,false,b)
 if e!=nil||m!=r.Manifest{return errors.Join(ErrConflict,e)}
 f,e:=s.openWorkerLog(r.Request.OperationID);if e!=nil{return e}
 if e=errors.Join(verifyLogReader(b.reader(f),r.Terminal),f.Close());e!=nil{return e}
 if hasFinal{if e=verifyPublicationBudget(dest,final,r,b);e!=nil{return e}}
 if hasTemp{if e=verifyPublicationBudget(dest,temp,r,b);e!=nil{return e}}
 return ctx.Err()
}
