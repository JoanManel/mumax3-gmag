package localdb

import (
 "crypto/sha256"
 "database/sql"
 "errors"
 "io"
 "net/url"
 "os"
 "path/filepath"
 "strings"
)

// InspectExisting holds the same exclusive OS lock as a worker, without
// creating the lock or opening a writable SQLite connection. This is only
// for a stopped, cooperating deployment on trusted private local storage.
// A journal or WAL is evidence to preserve, not something to repair here.
func InspectExisting(path string,inspect func(*DB)error)error{
 invalid:=errors.New("original database unavailable for read-only inspection")
 if !filepath.IsAbs(path)||inspect==nil{return invalid}
 parent,e:=filepath.EvalSymlinks(filepath.Dir(path));if e!=nil{return invalid}
 resolved:=filepath.Join(parent,filepath.Base(path))
 lockPath:=resolved+".controller.lock"
 li,e:=os.Lstat(lockPath);if e!=nil||!li.Mode().IsRegular(){return invalid}
 lock,e:=os.OpenFile(lockPath,os.O_RDWR,0);if e!=nil{return invalid}
 defer lock.Close()
 held,e:=lock.Stat();if e!=nil||!os.SameFile(li,held){return invalid}
 if e=lockFile(lock);e!=nil{return errors.New("worker authority is active or lock unavailable")}
 original,e:=os.Lstat(resolved);if e!=nil||!original.Mode().IsRegular(){return invalid}
 const limit=64*1024*1024
 snapshot:=func()([32]byte,error){
  var zero [32]byte
  current,e:=os.Lstat(resolved)
  if e!=nil||!current.Mode().IsRegular()||!os.SameFile(original,current)||current.Size()<100||current.Size()>limit{return zero,invalid}
  p,e:=filepath.EvalSymlinks(filepath.Dir(path));if e!=nil||p!=parent{return zero,invalid}
  for _,suffix:=range []string{"-journal","-wal","-shm"}{
   if _,e=os.Lstat(resolved+suffix);!os.IsNotExist(e){return zero,errors.New("database sidecar present; preserve evidence")}
  }
  f,e:=os.Open(resolved);if e!=nil{return zero,invalid};defer f.Close()
  fi,e:=f.Stat();if e!=nil||!os.SameFile(original,fi){return zero,invalid}
  var header [100]byte
  if _,e=io.ReadFull(f,header[:]);e!=nil||string(header[:16])!="SQLite format 3\x00"||header[18]!=1||header[19]!=1{return zero,invalid}
  h:=sha256.New();h.Write(header[:])
  n,e:=io.Copy(h,io.LimitReader(f,limit-99));if e!=nil||n+100!=current.Size(){return zero,invalid}
  after,e:=os.Lstat(resolved)
  if e!=nil||!os.SameFile(current,after)||after.Size()!=current.Size()||!after.ModTime().Equal(current.ModTime()){return zero,invalid}
  copy(zero[:],h.Sum(nil));return zero,nil
 }
 before,e:=snapshot();if e!=nil{return e}
 uriPath:=filepath.ToSlash(resolved)
 if !strings.HasPrefix(uriPath,"/"){uriPath="/"+uriPath}
 u:=url.URL{Scheme:"file",Path:uriPath}
 q:=u.Query();q.Set("mode","ro");q.Set("immutable","1")
 q.Add("_pragma","query_only(1)");q.Add("_pragma","trusted_schema(0)");u.RawQuery=q.Encode()
 sqlDB,e:=sql.Open("sqlite",u.String());if e!=nil{return invalid}
 defer sqlDB.Close()
 sqlDB.SetMaxOpenConns(1)
 db:=&DB{SQL:sqlDB,lock:lock}
 if e=db.VerifyLock();e!=nil{return invalid}
 var ro int
 if e=sqlDB.QueryRow("PRAGMA query_only").Scan(&ro);e!=nil||ro!=1{return invalid}
 if e=inspect(db);e!=nil{return e}
 if e=sqlDB.Close();e!=nil{return invalid}
 after,e:=snapshot();if e!=nil||after!=before{return invalid}
 return db.VerifyLock()
}
