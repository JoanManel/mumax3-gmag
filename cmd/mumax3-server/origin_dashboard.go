package main

import (
 "context"
 _ "embed"
 "errors"
 "io"
 "io/fs"
 "net/http"
 "os"
 "path"
 "sort"
 "strings"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

//go:embed origin_dashboard.html
var originDashboardPage string
//go:embed origin_dashboard.js
var originDashboardScript string

const historyLimit=100000
const historyPageLimit=200

type historyRow struct{
 User,Job,State string
 InputPresent,OutputPresent bool
 ExitStatus int
 DurationNS string
 SimulationGUI string `json:",omitempty"`
}
type historyPage struct{
 Protocol,ObservedAt,Next string
 Total int
 JobActions bool
 Counts map[string]int
 Jobs []historyRow
}
type historyRequest struct{After string;Limit int}

// Read the operator-owned job root without touching Users, its scheduler
// cursor, admission, reload or fair-share. Never descend into output trees.
func collectHistory(ctx context.Context,rootPath string,ledger *origingrant.Ledger)([]historyRow,error){
 root,e:=os.OpenRoot(rootPath);if e!=nil{return nil,e};defer root.Close()
 rows:=map[string]historyRow{}
 add:=func(job string,input,output bool)error{
  key,e:=origingrant.PathKey(job)
  if e!=nil||len(job)>1024{return origingrant.ErrIdentity}
  r,found:=rows[key]
  if found&&r.Job!=job{return origingrant.ErrIdentity}
  if !found{r=historyRow{User:strings.SplitN(job,"/",2)[0],Job:job,State:"queued_candidate",ExitStatus:-1,DurationNS:"0"}}
  r.InputPresent=r.InputPresent||input;r.OutputPresent=r.OutputPresent||output
  if r.OutputPresent{r.State="output_unverified"}
  rows[key]=r
  if len(rows)>historyLimit{return errors.New("history observation limit")}
  return nil
 }
 visited:=0
 e=fs.WalkDir(root.FS(),".",func(name string,d fs.DirEntry,err error)error{
  if err!=nil{return err}
  if e:=ctx.Err();e!=nil{return e}
  visited++;if visited>historyLimit{return errors.New("history observation limit")}
  if name=="."{return nil}
  base:=path.Base(name)
  if strings.HasPrefix(base,"."){if d.IsDir(){return fs.SkipDir};return nil}
  if d.Type()&os.ModeSymlink!=0{return errors.New("symlink in history tree")}
  if d.IsDir(){
   if strings.HasSuffix(strings.ToLower(base),".out"){
    if strings.Contains(name,"/"){if e:=add(name[:len(name)-4]+".mx3",false,true);e!=nil{return e}}
    return fs.SkipDir
   }
   return nil
  }
  if !strings.Contains(name,"/")||!strings.HasSuffix(base,".mx3"){return nil}
  info,e:=d.Info();if e!=nil{return e};if !info.Mode().IsRegular(){return origingrant.ErrIdentity}
  return add(name,true,false)
 })
 if e!=nil{return nil,e}
 records,e:=ledger.History(ctx,historyLimit);if e!=nil{return nil,e}
 for _,rec:=range records{
  if e:=ctx.Err();e!=nil{return nil,e}
  key,e:=origingrant.PathKey(rec.Job);if e!=nil{return nil,e}
  r,found:=rows[key]
  if found&&r.Job!=rec.Job{return nil,origingrant.ErrIdentity}
  if !found{r=historyRow{Job:rec.Job,User:strings.SplitN(rec.Job,"/",2)[0]}}
  r.State=string(rec.State);r.ExitStatus=rec.ExitStatus;r.DurationNS=time.Duration(rec.DurationNS).String()
  if rec.State==origingrant.Completed{
   if !r.OutputPresent{r.State="completed_output_missing"}
   // A historical completed record is not a fresh byte verification.
   if r.OutputPresent&&rec.ExitStatus==1{r.State="failed"}
   if rec.Interrupted{if r.OutputPresent{r.State="interrupted"}else{r.State="interrupted_output_missing"}}
  }
  rows[key]=r
  if len(rows)>historyLimit{return nil,errors.New("history observation limit")}
 }
 out:=make([]historyRow,0,len(rows))
 for _,r:=range rows{out=append(out,r)}
 sort.Slice(out,func(i,j int)bool{return out[i].Job<out[j].Job})
 return out,nil
}

func makeHistoryPage(rows []historyRow,in historyRequest)historyPage{
 out:=historyPage{Protocol:"gmag-mumax-origin-history/1",ObservedAt:time.Now().UTC().Format(time.RFC3339Nano),Total:len(rows),Counts:map[string]int{},Jobs:[]historyRow{}}
 for _,r:=range rows{out.Counts[r.State]++}
 start:=sort.Search(len(rows),func(i int)bool{return rows[i].Job>in.After})
 end:=min(start+in.Limit,len(rows))
 out.Jobs=append(out.Jobs,rows[start:end]...)
 if end<len(rows){out.Next=rows[end-1].Job}
 return out
}

func(p *protectedOrigin) serveDashboard(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Cache-Control","no-store")
 w.Header().Set("X-Content-Type-Options","nosniff")
 w.Header().Set("Referrer-Policy","no-referrer")
 w.Header().Set("Content-Security-Policy","default-src 'none'; script-src 'self'; connect-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
 scheme:="http";if r.TLS!=nil{scheme="https"}
 if r.Host!=thisAddr||(r.Header.Get("Origin")!=""&&r.Header.Get("Origin")!=scheme+"://"+thisAddr)||r.URL.RawQuery!=""{http.Error(w,"invalid dashboard target",403);return}
 if r.URL.Path=="/dashboard"||r.URL.Path=="/dashboard.js"{
  if r.Method!="GET"{http.Error(w,"GET required",405);return}
  if r.URL.Path=="/dashboard"{w.Header().Set("Content-Type","text/html; charset=utf-8");_,_=io.WriteString(w,p.dashboardAccess.Page(originDashboardPage,r))}else{w.Header().Set("Content-Type","text/javascript; charset=utf-8");_,_=io.WriteString(w,originDashboardScript)}
  return
 }
 if r.Method!="POST"{http.Error(w,"POST required",405);return}
 // Trusted browser access covers ordinary dashboard routes only. Job
 // actions require their own explicit opt-in; no worker/recovery authority.
 if !p.dashboardAccess.Allows(r,scheme+"://"+thisAddr){
  _,admin,ok:=p.authenticate(r)
  if !ok{http.Error(w,"unauthorized",401);return}
  if !admin{http.Error(w,"administrator required",403);return}
 }
 if r.URL.Path=="/gmag/v1/dashboard-reload"||r.URL.Path=="/gmag/v1/dashboard-rerun"{p.serveJobAction(w,r);return}
 if r.URL.Path=="/gmag/v1/dashboard-results"||r.URL.Path=="/gmag/v1/dashboard-download"{p.serveResults(w,r);return}
 var in historyRequest
 if e:=decodeOne(http.MaxBytesReader(w,r.Body,4096),&in);e!=nil||in.Limit<1||in.Limit>historyPageLimit||len(in.After)>1024{http.Error(w,"invalid history request",400);return}
 if in.After!=""{if _,e:=origingrant.PathKey(in.After);e!=nil{http.Error(w,"invalid history cursor",400);return}}
 if !p.historyObservation.TryLock(){http.Error(w,"history observation busy",503);return}
 defer p.historyObservation.Unlock()
 ctx,cancel:=context.WithTimeout(r.Context(),5*time.Second);defer cancel()
 rows,e:=collectHistory(ctx,p.files.InputRoot,p.ledger)
 if e!=nil{http.Error(w,"history unavailable or observation limit exceeded",503);return}
 page:=makeHistoryPage(rows,in)
 page.JobActions=p.dashboardJobActions
 if e=p.addSimulationGUILinks(&page);e!=nil{http.Error(w,"GUI link observation unavailable",503);return}
 sendOrigin(w,page)
}
