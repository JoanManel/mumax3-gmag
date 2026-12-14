package main

import (
 "context"
 "net/http"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/attemptfs"
 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

type rerunRequest struct{Job,RequestID string}
type jobActionReply struct{Protocol,Action,NewJob string}

// Dashboard-only ordinary actions are separately opt-in. Worker RPC,
// allocation, recovery and legacy destructive actions remain unavailable.
func(p *protectedOrigin) serveJobAction(w http.ResponseWriter,r *http.Request){
 if !p.dashboardJobActions{http.Error(w,"job actions disabled",403);return}
 if !p.jobAction.TryLock(){http.Error(w,"another job action is in progress",503);return}
 defer p.jobAction.Unlock()
 switch r.URL.Path{
 case "/gmag/v1/dashboard-reload":
  var in struct{}
  if e:=decodeOne(http.MaxBytesReader(w,r.Body,1024),&in);e!=nil{http.Error(w,"invalid reload request",400);return}
  WLock();defer WUnlock()
  if e:=p.reload();e!=nil{http.Error(w,"queue reload unavailable",503);return}
  sendOrigin(w,jobActionReply{Protocol:"gmag-mumax-job-action/1",Action:"reload"})
 case "/gmag/v1/dashboard-rerun":
  var in rerunRequest
  if e:=decodeOne(http.MaxBytesReader(w,r.Body,4096),&in);e!=nil{http.Error(w,"invalid rerun request",400);return}
  dest,e:=attemptfs.RerunDestination(in.Job,in.RequestID)
  if e!=nil{http.Error(w,"invalid rerun identity",400);return}
  ctx,cancel:=context.WithTimeout(r.Context(),15*time.Second);defer cancel()
  WLock();defer WUnlock()
  if ctx.Err()!=nil{http.Error(w,"rerun observation expired",503);return}
  rec,found,e:=p.ledger.LookupHistoryJob(in.Job)
  if e!=nil||!found||rec.State!=origingrant.Completed{http.Error(w,"rerun requires a completed recorded attempt",409);return}
  if _,found,e=p.ledger.LookupHistoryJob(dest);e!=nil||found{http.Error(w,"rerun destination reserved",409);return}
  newJob,e:=p.files.CloneFrozenInputs(ctx,rec,in.RequestID)
  if e!=nil||newJob!=dest{http.Error(w,"rerun not confirmed; refresh history before another request",409);return}
  // New grants rescan automatically. No grant or allocation is made here.
  sendOrigin(w,jobActionReply{Protocol:"gmag-mumax-job-action/1",Action:"rerun",NewJob:newJob})
 default:http.NotFound(w,r)
 }
}
