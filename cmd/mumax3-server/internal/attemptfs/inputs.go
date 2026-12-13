package attemptfs

import (
 "bytes"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net/http"
 "os"
 "path"
 "path/filepath"
 "sort"
 "strings"
)

const maxInputList=64*1024
const maxInputs=256
const maxInputBytes int64=4*1024*1024*1024

type inputDeclaration struct{ Files []string }
type inputEntry struct{ Path string; Bytes int64; SHA256 string }
type inputInventory struct{ Version int; Job string; Files []inputEntry }

// The proxy may forward a syntactically eligible read, but only the origin's
// frozen exact allowlist grants access. Never broaden the output manifest scope.
func transportScope(job,action,name string)(string,bool,error){
 rel,input,e:=Scope(job,action,name)
 if e==nil{return rel,input,nil}
 if action=="read"&&auxiliaryPath(job,name){return name,true,nil}
 return "",false,ErrScope
}
func auxiliaryPath(job,name string)bool{
 if _,_,e:=Scope(job,"prepare","");e!=nil||!portableName(name)||len(name)>1024{return false}
 prefix:=path.Dir(job)+"/"
 if !strings.HasPrefix(name,prefix){return false}
 rel:=strings.TrimPrefix(name,prefix)
 for _,part:=range strings.Split(rel,"/"){
  low:=strings.ToLower(part)
  if strings.HasPrefix(low,".")||strings.HasSuffix(low,".out")||strings.HasSuffix(low,".mx3")||
   strings.HasSuffix(low,".mx3.inputs.json")||strings.Contains(low,"~"){return false}
 }
 return true
}
func readSmall(root *os.Root,name string,limit int64)([]byte,error){
 info,e:=checkPath(root,name,false);if e!=nil{return nil,e}
 if !info.Mode().IsRegular()||info.Size()>limit{return nil,ErrScope}
 f,e:=root.Open(filepath.FromSlash(name));if e!=nil{return nil,e};defer f.Close()
 opened,e:=f.Stat();if e!=nil||!os.SameFile(info,opened){return nil,ErrConflict}
 b,e:=io.ReadAll(io.LimitReader(f,limit+1))
 if e!=nil||int64(len(b))!=info.Size(){return nil,ErrConflict}
 after,e:=root.Lstat(filepath.FromSlash(name))
 if e!=nil||!os.SameFile(info,after)||after.Size()!=info.Size()||!after.ModTime().Equal(info.ModTime()){return nil,ErrConflict}
 return b,nil
}
func declaredInputs(root *os.Root,job string)([]string,error){
 names:=[]string{job}
 b,e:=readSmall(root,job+".inputs.json",maxInputList)
 if os.IsNotExist(e){return names,nil}
 if e!=nil{return nil,e}
 // Strict single-key schema; avoid accepting duplicate or alternate keys.
 d:=json.NewDecoder(bytes.NewReader(b))
 t,e:=d.Token();if e!=nil||t!=json.Delim('{'){return nil,ErrScope}
 t,e=d.Token();if e!=nil||t!="Files"{return nil,ErrScope}
 var files []string
 if e=d.Decode(&files);e!=nil||files==nil||len(files)>maxInputs{return nil,ErrScope}
 t,e=d.Token();if e!=nil||t!=json.Delim('}')||d.Decode(new(any))!=io.EOF{return nil,ErrScope}
 seen:=map[string]bool{strings.ToLower(job):true}
 for _,rel:=range files{
  name:=path.Dir(job)+"/"+rel
  if !portableName(rel)||!auxiliaryPath(job,name)||seen[strings.ToLower(name)]{return nil,ErrScope}
  seen[strings.ToLower(name)]=true;names=append(names,name)
 }
 sort.Strings(names)
 return names,nil
}
func frozenName(index int)string{return fmt.Sprintf("%04d.bin",index)}
func syncInputFile(root *os.Root,name string,b []byte)error{
 f,e:=root.OpenFile(name,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600);if e!=nil{return e}
 n,e:=f.Write(b);if n!=len(b){e=errors.Join(e,io.ErrShortWrite)}
 return errors.Join(e,f.Sync(),f.Close())
}

// Freeze exact bytes before launching the simulator. Private input files
// live outside the output staging tree and cannot be reached by output RPCs.
// The source must be operator-quiescent during acquisition; metadata checks
// detect ordinary concurrent changes, not malicious same-account writers.
func(s Store) freezeInputs(stage *os.Root,job,op string)error{
 source,e:=os.OpenRoot(s.InputRoot);if e!=nil{return e};defer source.Close()
 names,e:=declaredInputs(source,job);if e!=nil{return e}
 if e=stage.Mkdir(op+".inputs",0700);e!=nil{return e}
 target,e:=stage.OpenRoot(op+".inputs");if e!=nil{return e};defer target.Close()
 inv:=inputInventory{Version:1,Job:job,Files:[]inputEntry{}}
 var total int64
 for i,name:=range names{
  info,e:=checkPath(source,name,false);if e!=nil{return e}
  if !info.Mode().IsRegular()||info.Size()<0||info.Size()>maxInputBytes-total{return ErrScope}
  in,e:=source.Open(filepath.FromSlash(name));if e!=nil{return e}
  opened,e:=in.Stat();if e!=nil||!os.SameFile(info,opened)||opened.Size()!=info.Size(){in.Close();return ErrConflict}
  out,e:=target.OpenFile(frozenName(i),os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600)
  if e!=nil{in.Close();return e}
  h:=sha256.New()
  n,e:=io.Copy(io.MultiWriter(out,h),io.LimitReader(in,info.Size()+1))
  after,statErr:=in.Stat()
  named,nameErr:=source.Lstat(filepath.FromSlash(name))
  e=errors.Join(e,statErr,nameErr,in.Close(),out.Sync(),out.Close())
  if e!=nil||n!=info.Size()||!os.SameFile(info,after)||!os.SameFile(info,named)||after.Size()!=info.Size()||named.Size()!=info.Size()||
   !after.ModTime().Equal(info.ModTime())||!named.ModTime().Equal(info.ModTime()){return ErrConflict}
  total+=n
  inv.Files=append(inv.Files,inputEntry{name,n,hex.EncodeToString(h.Sum(nil))})
 }
 raw,e:=json.Marshal(inv);if e!=nil{return e}
 if e=syncInputFile(target,"inventory.json",append(raw,'\n'));e!=nil{return e}
 if e=syncDirectory(filepath.Join(stage.Name(),op+".inputs"));e!=nil{return e}
 return syncDirectory(stage.Name())
}
func(s Store) readFrozen(w http.ResponseWriter,job,op,name string)error{
 stage,e:=os.OpenRoot(s.StageRoot);if e!=nil{return e};defer stage.Close()
 info,e:=checkPath(stage,op+".inputs",false);if e!=nil{return e}
 if !info.IsDir(){return ErrScope}
 frozen,e:=stage.OpenRoot(op+".inputs");if e!=nil{return e};defer frozen.Close()
 inv,e:=loadInputInventory(frozen,job);if e!=nil{return e}
 index:=-1
 for n,item:=range inv.Files{if item.Path==name{index=n;break}}
 if index<0{return ErrScope}
 item:=inv.Files[index]
 // Verify the exact private file before exposing any bytes. No live source
 // fallback, no filesystem listing and no access to the inventory itself.
 filename:=frozenName(index)
 fi,e:=checkPath(frozen,filename,false);if e!=nil{return e}
 if !fi.Mode().IsRegular()||fi.Size()!=item.Bytes{return ErrConflict}
 f,e:=frozen.Open(filename);if e!=nil{return e};defer f.Close()
 opened,e:=f.Stat();if e!=nil||!os.SameFile(fi,opened){return ErrConflict}
 h:=sha256.New()
 n,e:=io.Copy(h,io.LimitReader(f,item.Bytes+1))
 if e!=nil||n!=item.Bytes||hex.EncodeToString(h.Sum(nil))!=item.SHA256{return ErrConflict}
 if _,e=f.Seek(0,io.SeekStart);e!=nil{return e}
 w.Header().Set("Content-Length",fmt.Sprint(item.Bytes))
 w.Header().Set("Content-Type","application/octet-stream")
 n,e=io.Copy(w,io.LimitReader(f,item.Bytes+1))
 if e!=nil||n!=item.Bytes{panic(http.ErrAbortHandler)}
 return nil
}

func loadInputInventory(frozen *os.Root,job string)(inv inputInventory,err error){
 b,e:=readSmall(frozen,"inventory.json",512*1024);if e!=nil{return inv,e}
 d:=json.NewDecoder(bytes.NewReader(b));d.DisallowUnknownFields()
 if e=d.Decode(&inv);e!=nil||d.Decode(new(any))!=io.EOF||inv.Version!=1||inv.Job!=job||len(inv.Files)==0||len(inv.Files)>maxInputs+1{return inv,ErrConflict}
 canonical,e:=json.Marshal(inv)
 if e!=nil||!bytes.Equal(append(canonical,'\n'),b){return inv,ErrConflict}
 mainFound:=false
 var total int64
 prev:=""
 seen:=map[string]bool{}
 for _,item:=range inv.Files{
  digest,e:=hex.DecodeString(item.SHA256)
  key:=strings.ToLower(item.Path)
  if item.Path<=prev||seen[key]||(item.Path!=job&&!auxiliaryPath(job,item.Path))||item.Bytes<0||item.Bytes>maxInputBytes-total||
   e!=nil||len(digest)!=32||hex.EncodeToString(digest)!=item.SHA256{return inv,ErrConflict}
  prev=item.Path;seen[key]=true;total+=item.Bytes
  if item.Path==job{mainFound=true}
 }
 if !mainFound{return inv,ErrConflict}

 return inv,nil
}
