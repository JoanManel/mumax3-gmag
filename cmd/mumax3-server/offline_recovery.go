package main

import (
 "errors"
 "encoding/json"
 "flag"
 "os"

 "github.com/mumax/3/cmd/mumax3-server/internal/protectedworker"
)

var recoverySnapshot = flag.String("recovery-snapshot", "", "Inspect a detached private worker database snapshot read-only; no worker or server startup")

var bundleSeal=flag.String("recovery-bundle-seal","","Create a manifest in a detached private evidence directory")
var bundleVerify=flag.String("recovery-bundle-verify","","Verify a detached private evidence directory against its manifest")

func runOfflineRecovery() (bool,error) {
 selected:=false
 conflict:=false
 count:=0
 flag.Visit(func(f *flag.Flag){count++})
 if *bundleSeal!=""||*bundleVerify!=""{
  if count!=1||flag.NArg()!=0{return true,errors.New("bundle operation requires one exclusive option")}
  dir:=*bundleVerify;seal:=*bundleSeal!=""
  if seal{dir=*bundleSeal}
  report,e:=protectedworker.BundleEvidence(dir,seal);if e!=nil{return true,e}
  return true,json.NewEncoder(os.Stdout).Encode(report)
 }
 flag.Visit(func(f *flag.Flag){
  if f.Name=="recovery-snapshot"||f.Name=="recovery-bundle-seal"||f.Name=="recovery-bundle-verify"{selected=true}else{conflict=true}
 })
 if !selected{return false,nil}
 if conflict||flag.NArg()!=0||*recoverySnapshot==""{
  return true,errors.New("recovery-snapshot requires one absolute directory and no other options")
 }
 return true,protectedworker.WriteOfflineRecovery(os.Stdout,*recoverySnapshot)
}
