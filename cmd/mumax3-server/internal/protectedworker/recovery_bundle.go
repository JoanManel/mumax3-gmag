package protectedworker

import (
 "bytes"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "errors"
 "io"
 "os"
 "path/filepath"
 "reflect"
 "regexp"
 "sort"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
)

const bundleName="evidence-manifest.json"
const maxBundleBytes int64=8*1024*1024*1024
const maxBundleFiles=4096
const maxBundleManifest=2*1024*1024

var evidenceName=regexp.MustCompile(`^(?:[0-9a-f]{32}\.(?:log|report\.json|receipt\.json|containment-(?:start|empty)\.json|(?:reconcile-(?:denied|completed)|publication-replay)-[0-9]+\.json)|epoch-[0-9a-f]{32}-[0-9]+\.reconcile-disable-all\.json)$`)

type BundleEntry struct{Path string; Bytes int64; SHA256 string}
type BundleManifest struct{
 Protocol, Purpose string
 Files []BundleEntry
}
type BundleResult struct{Protocol, Result string; Files int; Bytes int64; Authority string}

// Only detached operator-controlled directories are supported. This is a
// corruption/inventory check, not a signature, a backup copier or a restore.
func bundleInventory(root *os.Root)([]string,error){
 bad:=errors.New("unexpected or nonregular evidence entry")
 list:=func(r *os.Root)([]os.DirEntry,error){
  d,e:=r.Open(".");if e!=nil{return nil,e};defer d.Close()
  entries,e:=d.ReadDir(maxBundleFiles+1)
  if e!=nil&&!errors.Is(e,io.EOF){return nil,e}
  if len(entries)>maxBundleFiles{return nil,bad};return entries,nil
 }
 entries,e:=list(root);if e!=nil{return nil,e}
 names:=[]string{};db:=false
 for _,entry:=range entries{
  name:=entry.Name()
  info,e:=root.Lstat(name);if e!=nil{return nil,bad}
  switch name{
  case "worker.sqlite3","continuity.json",bundleName:
   if !info.Mode().IsRegular(){return nil,bad}
   if name=="worker.sqlite3"{db=true}
   if name!=bundleName{names=append(names,name)}
  case "spool":
   if !info.IsDir()||info.Mode()&os.ModeSymlink!=0{return nil,bad}
   spool,e:=root.OpenRoot(name);if e!=nil{return nil,e}
   opened,e:=spool.Stat(".")
   if e!=nil||!os.SameFile(info,opened){spool.Close();return nil,bad}
   files,e:=list(spool);if e!=nil{spool.Close();return nil,e}
   for _,f:=range files{
    fi,e:=spool.Lstat(f.Name())
    if e!=nil||!fi.Mode().IsRegular()||!evidenceName.MatchString(f.Name()){spool.Close();return nil,bad}
    names=append(names,"spool/"+f.Name())
   }
   spool.Close()
  default:return nil,bad
  }
 }
 if !db||len(names)>maxBundleFiles{return nil,bad}
 sort.Strings(names);return names,nil
}
func collectBundle(root *os.Root)(BundleManifest,int64,error){
 m:=BundleManifest{Protocol:"gmag-mumax-evidence-bundle/1",Purpose:"detached_evidence_only",Files:[]BundleEntry{}}
 names,e:=bundleInventory(root);if e!=nil{return m,0,e}
 var total int64
 for _,name:=range names{
  path:=filepath.FromSlash(name)
  f,info,status:=openEvidence(root,path,maxBundleBytes-total)
  if status!="opened"{return m,0,errors.New("evidence unavailable or exceeds bundle budget")}
  h:=sha256.New()
  n,e:=io.Copy(h,io.LimitReader(f,maxBundleBytes-total+1))
  stable:=stableEvidence(root,path,f,info)
  e=errors.Join(e,f.Close())
  if e!=nil||!stable||n!=info.Size()||n>maxBundleBytes-total{return m,0,errors.New("evidence changed or exceeds bundle budget")}
  total+=n
  m.Files=append(m.Files,BundleEntry{name,n,hex.EncodeToString(h.Sum(nil))})
 }
 again,e:=bundleInventory(root)
 if e!=nil||!reflect.DeepEqual(names,again){return m,0,errors.New("evidence inventory changed")}
 return m,total,nil
}
func BundleEvidence(dir string,seal bool)(BundleResult,error){
 var out BundleResult
 // Same validated detached-snapshot prerequisites; no authority or sidecars.
 if _,e:=gpucontrol.InspectOfflineRecovery(dir);e!=nil{return out,e}
 inspector:=RecoveryInspector{spool:dir}
 root:=inspector.openSpool()
 if root==nil{return out,errors.New("invalid detached evidence directory")}
 defer root.Close()
 manifest,total,e:=collectBundle(root);if e!=nil{return out,e}
 if seal{
  if e=writeContainment(dir,bundleName,manifest);e!=nil{return out,e}
 }else{
  f,info,status:=openEvidence(root,bundleName,maxBundleManifest)
  if status!="opened"{return out,errors.New("manifest unavailable")}
  defer f.Close()
  raw,e:=io.ReadAll(io.LimitReader(f,maxBundleManifest+1))
  var canonical bytes.Buffer
  encErr:=json.NewEncoder(&canonical).Encode(manifest)
  if e!=nil||encErr!=nil||!stableEvidence(root,bundleName,f,info)||!bytes.Equal(raw,canonical.Bytes()){return out,errors.New("bundle inventory or digest mismatch")}
 }
 result:="manifest_created"
 if !seal{result="matches_manifest"}
 return BundleResult{"gmag-mumax-evidence-bundle/1",result,len(manifest.Files),total,"not_verified"},nil
}
