package main

import (
 "errors"
 "flag"
 "os"

 "github.com/mumax/3/cmd/mumax3-server/internal/protectedworker"
)

var recoverySnapshot = flag.String("recovery-snapshot", "", "Inspect a detached private worker database snapshot read-only; no worker or server startup")

func runOfflineRecovery() (bool,error) {
 selected:=false
 conflict:=false
 flag.Visit(func(f *flag.Flag){
  if f.Name=="recovery-snapshot"{selected=true}else{conflict=true}
 })
 if !selected{return false,nil}
 if conflict||flag.NArg()!=0||*recoverySnapshot==""{
  return true,errors.New("recovery-snapshot requires one absolute directory and no other options")
 }
 return true,protectedworker.WriteOfflineRecovery(os.Stdout,*recoverySnapshot)
}
