package attemptfs

import (
 "bytes"
 "context"
 "errors"
 "io"
 "os"
 "path/filepath"
 "sort"
 "strings"

 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

const resultEntriesLimit=100000
const ResultDownloadLimit int64=64*1024*1024

type ResultEntry struct{ Name string; Directory bool; Bytes int64 }
type ResultBrowser struct{
 root *os.Root
 Recorded bool
}

func visibleResultPath(name string,recorded bool)bool{
 if len(name)>1024||!portableName(name){return false}
 if recorded&&name==provenanceName{return true}
 for _,part:=range strings.Split(name,"/"){if strings.HasPrefix(part,"."){return false}}
 return true
}

// Require exact names even on case-insensitive filesystems. Bound directory
// enumeration, reject symlinks, and keep every open relative to os.Root.
func exactResultPath(ctx context.Context,root *os.Root,name string)(os.FileInfo,error){
 parts:=strings.Split(name,"/")
 if len(parts)>64{return nil,ErrScope}
 parent:="."
 remaining:=resultEntriesLimit
 var info os.FileInfo
 for n,part:=range parts{
  if e:=ctx.Err();e!=nil{return nil,e}
  d,e:=root.Open(filepath.FromSlash(parent));if e!=nil{return nil,e}
  found:=false
  for !found{
   batch,err:=d.ReadDir(min(256,remaining+1))
   remaining-=len(batch)
   if remaining<0{d.Close();return nil,ErrObservationBudget}
   for _,entry:=range batch{if entry.Name()==part{found=true;break}}
   if err!=nil&&!errors.Is(err,io.EOF){d.Close();return nil,err}
   if errors.Is(err,io.EOF)||len(batch)==0{break}
   if e=ctx.Err();e!=nil{d.Close();return nil,e}
  }
  d.Close()
  if !found{return nil,ErrScope}
  parent=strings.Join(parts[:n+1],"/")
  info,e=checkPath(root,parent,false)
  if e!=nil{return nil,e}
  if n<len(parts)-1&&!info.IsDir(){return nil,ErrScope}
 }
 return info,nil
}

// The existing completed receipt is checked but scientific file bytes are
// NOT reverified. Unrecorded historical output stays explicitly unverified.
func(s Store) OpenResults(ctx context.Context,job string,record *origingrant.Record)(*ResultBrowser,error){
 if _,_,e:=Scope(job,"prepare","");e!=nil||len(job)>1024{return nil,ErrScope}
 for _,part:=range strings.Split(job,"/"){if strings.HasPrefix(part,".")||strings.HasSuffix(strings.ToLower(part),".out"){return nil,ErrScope}}
 if record!=nil&&(record.State!=origingrant.Completed||record.Job!=job||!validID(record.Request.OperationID)||!record.Terminal.Valid(record.ExitStatus)||record.Manifest.SHA256==""){return nil,ErrScope}
 root,e:=os.OpenRoot(s.InputRoot);if e!=nil{return nil,e};defer root.Close()
 final:=strings.TrimSuffix(job,".mx3")+".out"
 fi,e:=exactResultPath(ctx,root,final);if e!=nil{return nil,e}
 if !fi.IsDir(){return nil,ErrScope}
 out,e:=root.OpenRoot(filepath.FromSlash(final));if e!=nil{return nil,e}
 ok:=false;defer func(){if !ok{out.Close()}}()
 opened,e:=out.Stat(".");if e!=nil||!os.SameFile(fi,opened){return nil,ErrConflict}
 if record!=nil{
  parent:=filepath.ToSlash(filepath.Dir(filepath.FromSlash(final)))
  temp:=parent+"/.gmag-install-"+record.Request.OperationID+".out"
  if _,e=root.Lstat(filepath.FromSlash(temp));!os.IsNotExist(e){return nil,ErrConflict}
  for _,meta:=range publicationMetadata(*record){
   actual,e:=readSmall(out,meta.name,int64(len(meta.data)))
   if e!=nil||!bytes.Equal(actual,meta.data){return nil,ErrConflict}
  }
 }
 ok=true
 return &ResultBrowser{root:out,Recorded:record!=nil},nil
}

func(b *ResultBrowser) Close()error{return b.root.Close()}

func(b *ResultBrowser) List(ctx context.Context,dir,after string,limit int)([]ResultEntry,string,error){
 if limit<1||limit>200||(after!=""&&(strings.Contains(after,"/")||!visibleResultPath(after,b.Recorded))){return nil,"",ErrScope}
 directory:="."
 if dir!=""{
  if !visibleResultPath(dir,false){return nil,"",ErrScope}
  fi,e:=exactResultPath(ctx,b.root,dir);if e!=nil{return nil,"",e}
  if !fi.IsDir(){return nil,"",ErrScope}
  directory=filepath.FromSlash(dir)
 }
 f,e:=b.root.Open(directory);if e!=nil{return nil,"",e};defer f.Close()
 entries:=[]ResultEntry{}
 visited:=0
 for {
  if e=ctx.Err();e!=nil{return nil,"",e}
  batch,err:=f.ReadDir(256)
  visited+=len(batch);if visited>resultEntriesLimit{return nil,"",ErrObservationBudget}
  for _,d:=range batch{
   name:=d.Name()
   rel:=name;if dir!=""{rel=dir+"/"+name}
   if name<=after||!visibleResultPath(rel,b.Recorded)||d.Type()&os.ModeSymlink!=0{continue}
   info,e:=d.Info();if e!=nil{return nil,"",e}
   if !info.IsDir()&&!info.Mode().IsRegular(){continue}
   if rel==provenanceName&&!info.Mode().IsRegular(){continue}
   entries=append(entries,ResultEntry{Name:name,Directory:info.IsDir(),Bytes:info.Size()})
  }
  if errors.Is(err,io.EOF){break}
  if err!=nil{return nil,"",err}
 }
 sort.Slice(entries,func(i,j int)bool{return entries[i].Name<entries[j].Name})
 next:=""
 if len(entries)>limit{entries=entries[:limit];next=entries[limit-1].Name}
 return entries,next,nil
}

func(b *ResultBrowser) OpenFile(ctx context.Context,name string)(*os.File,int64,error){
 if !visibleResultPath(name,b.Recorded){return nil,0,ErrScope}
 fi,e:=exactResultPath(ctx,b.root,name);if e!=nil{return nil,0,e}
 if !fi.Mode().IsRegular(){return nil,0,ErrScope}
 if fi.Size()>ResultDownloadLimit{return nil,0,ErrObservationBudget}
 f,e:=b.root.Open(filepath.FromSlash(name));if e!=nil{return nil,0,e}
 opened,e:=f.Stat()
 if e!=nil||!os.SameFile(fi,opened)||opened.Size()!=fi.Size(){f.Close();return nil,0,ErrConflict}
 return f,fi.Size(),nil
}
