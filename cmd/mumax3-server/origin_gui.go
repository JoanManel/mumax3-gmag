package main

import (
 "errors"
 "strings"

 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
 "github.com/mumax/3/cmd/mumax3-server/internal/protectedworker"
)

// The operator explicitly maps authenticated worker identities to public
// TLS GUI endpoints. Never trust a browser-supplied host, simulator output
// address or forwarding header. The origin does not proxy or dial them.
func parseGUIWorkers(raw string,workers map[string]string,originAddr string)(map[string]string,error){
 if raw==""{return nil,nil}
 routes:=map[string]string{}
 used:=map[string]bool{}
 for _,pair:=range strings.Split(raw,","){
  worker,addr,ok:=strings.Cut(pair,"=")
  if !ok||worker==""||strings.TrimSpace(worker)!=worker||workers[worker]==""||routes[worker]!=""||used[addr]||addr==originAddr||len(routes)>=64{
   return nil,errors.New("invalid or duplicate simulation GUI worker mapping")
  }
  if _,e:=protectedworker.GUIEndpoint(addr);e!=nil{return nil,e}
  used[addr]=true
  routes[worker]="https://"+addr
 }
 return routes,nil
}

// These links describe retained active grants, not an observed running
// process or reachable GUI. The target worker rechecks exact live operation.
func(p *protectedOrigin) addSimulationGUILinks(page *historyPage)error{
 if len(p.guiWorkers)==0{return nil}
 for i:=range page.Jobs{
  job:=&page.Jobs[i]
  job.SimulationGUI=""
  if job.State!=string(origingrant.Active){continue}
  rec,found,e:=p.ledger.LookupHistoryJob(job.Job)
  if e!=nil{return e}
  if !found||rec.State!=origingrant.Active{continue}
  if endpoint:=p.guiWorkers[rec.Request.Worker];endpoint!=""{
   job.SimulationGUI=endpoint+"/gmag-open/"+rec.Request.OperationID
  }
 }
 return nil
}
