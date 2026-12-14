package attemptfs

import (
 "bytes"
 "context"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "io"
 "io/fs"
 "os"
 "path"
 "path/filepath"
 "strings"

 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

// RerunDestination creates a new job identity, never releases a historical
// reservation. The original filename and auxiliary relative paths survive.
func RerunDestination(job,id string)(string,error){
 if !validID(id)||len(job)>1024{return "",ErrScope}
 if _,_,e:=Scope(job,"prepare","");e!=nil{return "",e}
 for _,part:=range strings.Split(job,"/"){
  if strings.HasPrefix(part,".")||strings.HasSuffix(strings.ToLower(part),".out"){return "",ErrScope}
 }
 dest:=path.Join(path.Dir(job),"gmag-rerun-"+id,path.Base(job))
 if len(dest)>1024{return "",ErrScope}
 if _,_,e:=Scope(dest,"prepare","");e!=nil{return "",e}
 return dest,nil
}

type rerunProvenance struct{
 Version int
 Source origingrant.Request
 SourceJob, NewJob, RequestID string
 SourceManifest origingrant.Manifest
 Inputs inputInventory
}

// CloneFrozenInputs copies the retained exact input bytes of a completed
// attempt, not the current editable script or its current auxiliary files.
// Caller holds the origin queue lock, checks the destination reservation
// and serializes ordinary operator actions. The operator owns the job root;
// independent same-account writers must not modify the source/dest during
// this operation. No source receipt, result or reservation is mutated.
func(s Store) CloneFrozenInputs(ctx context.Context,r origingrant.Record,id string)(string,error){
 dest,e:=RerunDestination(r.Job,id);if e!=nil{return "",e}
 if r.State!=origingrant.Completed||!validID(r.Request.OperationID){return "",origingrant.ErrState}
 if e=ctx.Err();e!=nil{return "",e}
 // Validate the completed publication metadata. This is not a full
 // verification of historical scientific output bytes.
 result,e:=s.OpenResults(ctx,r.Job,&r);if e!=nil{return "",e}
 defer result.Close()
 stage,e:=os.OpenRoot(s.StageRoot);if e!=nil{return "",e};defer stage.Close()
 for _,name:=range []string{r.Request.OperationID,r.Request.OperationID+".inputs"}{
  fi,e:=checkPath(stage,name,false);if e!=nil{return "",e}
  if !fi.IsDir(){return "",ErrScope}
 }
 frozen,e:=stage.OpenRoot(r.Request.OperationID+".inputs");if e!=nil{return "",e};defer frozen.Close()
 inv,e:=loadInputInventory(frozen,r.Job);if e!=nil{return "",e}
 expected,e:=json.Marshal(inputProvenance{Version:1,Request:r.Request,Inputs:inv});if e!=nil{return "",e}
 expected=append(expected,'\n')
 if len(expected)>1024*1024{return "",ErrScope}
 original,e:=readSmall(result.root,provenanceName,int64(len(expected)))
 if e!=nil||!bytes.Equal(original,expected){return "",ErrConflict}
 staged,e:=readSmall(stage,r.Request.OperationID+"/"+provenanceName,int64(len(expected)))
 if e!=nil||!bytes.Equal(staged,expected){return "",ErrConflict}
 root,e:=os.OpenRoot(s.InputRoot);if e!=nil{return "",e};defer root.Close()
 parent:=path.Dir(r.Job)
 fi,e:=exactResultPath(ctx,root,parent);if e!=nil{return "",e}
 if !fi.IsDir(){return "",ErrScope}
 parentRoot,e:=root.OpenRoot(filepath.FromSlash(parent));if e!=nil{return "",e};defer parentRoot.Close()
 opened,e:=parentRoot.Stat(".");if e!=nil||!os.SameFile(fi,opened){return "",ErrConflict}
 visible:="gmag-rerun-"+id
 hidden:=".gmag-rerun-"+id
 // Keep incomplete directories hidden from scheduler and history. No
 // overwrite, automatic retry or recursive deletion of interrupted copies.
 if exists,e:=existsAt(parentRoot,visible);e!=nil||exists{return "",errors.Join(ErrConflict,e)}
 if e=parentRoot.Mkdir(hidden,0700);e!=nil{return "",e}
 target,e:=parentRoot.OpenRoot(hidden);if e!=nil{return "",e}
 defer target.Close()
 files:=[]string{}
 budget:=&observationBudget{ctx:ctx,bytes:maxInputBytes}
 for n,item:=range inv.Files{
  if e=ctx.Err();e!=nil{return "",e}
  relative:=strings.TrimPrefix(item.Path,parent+"/")
  if relative==item.Path||!portableName(relative){return "",ErrScope}
  if item.Path!=r.Job{files=append(files,relative)}
  if dir:=path.Dir(relative);dir!="."{
   if e=target.MkdirAll(filepath.FromSlash(dir),0700);e!=nil{return "",e}
  }
  name:=frozenName(n)
  info,e:=checkPath(frozen,name,false);if e!=nil{return "",e}
  if !info.Mode().IsRegular()||info.Size()!=item.Bytes{return "",ErrConflict}
  in,e:=frozen.Open(name);if e!=nil{return "",e}
  opened,e:=in.Stat();if e!=nil||!os.SameFile(info,opened){in.Close();return "",ErrConflict}
  out,e:=target.OpenFile(filepath.FromSlash(relative),os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600)
  if e!=nil{in.Close();return "",e}
  h:=sha256.New()
  count,copyErr:=io.Copy(io.MultiWriter(out,h),budget.reader(io.LimitReader(in,item.Bytes+1)))
  after,statErr:=in.Stat()
  named,nameErr:=frozen.Lstat(name)
  e=errors.Join(copyErr,statErr,nameErr,in.Close(),out.Sync(),out.Close())
  if e!=nil||count!=item.Bytes||hex.EncodeToString(h.Sum(nil))!=item.SHA256||
   !os.SameFile(info,after)||!os.SameFile(info,named)||after.Size()!=info.Size()||named.Size()!=info.Size()||
   !after.ModTime().Equal(info.ModTime())||!named.ModTime().Equal(info.ModTime()){return "",errors.Join(ErrConflict,e)}
 }
 if len(files)>0{
  declaration,e:=json.Marshal(inputDeclaration{Files:files});if e!=nil{return "",e}
  if e=syncInputFile(target,path.Base(r.Job)+".inputs.json",declaration);e!=nil{return "",e}
 }
 audit,e:=json.Marshal(rerunProvenance{Version:1,Source:r.Request,SourceJob:r.Job,NewJob:dest,RequestID:id,SourceManifest:r.Manifest,Inputs:inv})
 if e!=nil{return "",e}
 if e=syncInputFile(target,".gmag-rerun.json",append(audit,'\n'));e!=nil{return "",e}
 var dirs []string
 e=fs.WalkDir(target.FS(),".",func(name string,d fs.DirEntry,err error)error{
  if err!=nil{return err};if e:=ctx.Err();e!=nil{return e}
  if d.IsDir(){dirs=append(dirs,name)}
  return nil
 })
 if e!=nil{return "",e}
 for i:=len(dirs)-1;i>=0;i--{
  if e=ctx.Err();e!=nil{return "",e}
  if e=syncDirectory(filepath.Join(target.Name(),filepath.FromSlash(dirs[i])));e!=nil{return "",e}
 }
 if e=target.Close();e!=nil{return "",e}
 if e=ctx.Err();e!=nil{return "",e}
 if e=installNoReplace(filepath.Join(parentRoot.Name(),hidden),filepath.Join(parentRoot.Name(),visible));e!=nil{return "",e}
 // After rename an error is ambiguous; the caller must refresh, not retry.
 if e=syncDirectory(parentRoot.Name());e!=nil{return "",e}
 return dest,nil
}
