package attemptfs

import (
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "io"
 "os"
 "strings"

 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

// This origin-owned file is included in the existing output manifest, not
// in the excluded mutable server metadata. The engine cannot create or edit it.
const provenanceName=".gmag-inputs.json"

type inputProvenance struct{
 Version int
 Request origingrant.Request
 Inputs inputInventory
}

// BindInputs is called once under the active attempt lock before Seal. The
// private frozen inventory and all bytes must still agree. No output receipt
// may be created for an attempt missing its input snapshot.
func(s Store) BindInputs(r origingrant.Record)error{
 if r.State!=origingrant.Active||!validID(r.Request.OperationID){return origingrant.ErrState}
 if _,_,e:=Scope(r.Job,"prepare","");e!=nil{return e}
 stage,e:=os.OpenRoot(s.StageRoot);if e!=nil{return e};defer stage.Close()
 op:=r.Request.OperationID
 for _,name:=range []string{op,op+".inputs"}{
  fi,e:=checkPath(stage,name,false);if e!=nil{return e}
  if !fi.IsDir(){return ErrScope}
 }
 frozen,e:=stage.OpenRoot(op+".inputs");if e!=nil{return e};defer frozen.Close()
 inv,e:=loadInputInventory(frozen,r.Job);if e!=nil{return e}
 for n,item:=range inv.Files{
  name:=frozenName(n)
  info,e:=checkPath(frozen,name,false);if e!=nil{return e}
  if !info.Mode().IsRegular()||info.Size()!=item.Bytes{return ErrConflict}
  f,e:=frozen.Open(name);if e!=nil{return e}
  opened,e:=f.Stat()
  if e!=nil||!os.SameFile(info,opened){f.Close();return ErrConflict}
  h:=sha256.New()
  count,e:=io.Copy(h,io.LimitReader(f,item.Bytes+1))
  after,statErr:=f.Stat()
  named,nameErr:=frozen.Lstat(name)
  e=errors.Join(e,statErr,nameErr,f.Close())
  if e!=nil||count!=item.Bytes||hex.EncodeToString(h.Sum(nil))!=item.SHA256||
   !os.SameFile(info,after)||!os.SameFile(info,named)||after.Size()!=item.Bytes||named.Size()!=item.Bytes||
   !after.ModTime().Equal(info.ModTime())||!named.ModTime().Equal(info.ModTime()){return ErrConflict}
 }
 target,e:=stage.OpenRoot(op);if e!=nil{return e};defer target.Close()
 raw,e:=json.Marshal(inputProvenance{Version:1,Request:r.Request,Inputs:inv});if e!=nil{return e}
 // Never overwrite an existing provenance record, even on a failed seal.
 if e=syncInputFile(target,provenanceName,append(raw,'\n'));e!=nil{return e}
 return syncDirectory(target.Name())
}

// Only internal manifest and copy code accepts this exact reserved root
// filename. Other spellings and descendants remain prohibited.
func publicationPath(job,name string)error{
 if name==provenanceName{return nil}
 _,_,e:=Scope(job,"read",strings.TrimSuffix(job,".mx3")+".out/"+name)
 return e
}
