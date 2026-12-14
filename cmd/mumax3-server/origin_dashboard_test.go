package main

import (
 "context"
 "bytes"
 "net/http/httptest"
 "strings"
 "fmt"
 "os"
 "path/filepath"
 "testing"

 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
 "github.com/mumax/3/cmd/mumax3-server/internal/attemptfs"
 "github.com/mumax/3/cmd/mumax3-server/internal/browseraccess"
)

func TestHistoryProjectionRetainsJobsAndPages(t *testing.T){
 root:=t.TempDir()
 l,e:=origingrant.Initialize(filepath.Join(t.TempDir(),"origin.db"),root);if e!=nil{t.Fatal(e)}
 defer l.Close()
 for i:=0;i<405;i++{
  name:=filepath.Join(root,"user-a",fmt.Sprintf("%04d.mx3",i))
  if e=os.MkdirAll(filepath.Dir(name),0700);e!=nil{t.Fatal(e)}
  if e=os.WriteFile(name,[]byte("synthetic"),0600);e!=nil{t.Fatal(e)}
 }
 for _,name:=range []string{"user-b/old.out","user-b/.gmag-install-private.out"}{
  if e=os.MkdirAll(filepath.Join(root,filepath.FromSlash(name)),0700);e!=nil{t.Fatal(e)}
 }
 req:=origingrant.Request{OriginID:l.ID(),OperationID:"11111111111111111111111111111111",Worker:"fixture",GPU:fixtureGPU}
 if _,e=l.Decide(req,"user-a/0000.mx3");e!=nil{t.Fatal(e)}
 if _,e=l.MarkUncertain(req,"user-a/0000.mx3","synthetic");e!=nil{t.Fatal(e)}
 if e=os.Remove(filepath.Join(root,"user-a","0000.mx3"));e!=nil{t.Fatal(e)}
 rows,e:=collectHistory(context.Background(),root,l);if e!=nil{t.Fatal(e)}
 if len(rows)!=406{t.Fatal("incorrect history",len(rows))}
 if rows[0].State!="uncertain"||rows[0].InputPresent||rows[405].State!="output_unverified"||!rows[405].OutputPresent{t.Fatal(rows[0],rows[405])}
 cursor:="";seen:=map[string]bool{}
 for {
  page:=makeHistoryPage(rows,historyRequest{After:cursor,Limit:100})
  if page.Total!=406||page.Counts["queued_candidate"]!=404||len(page.Jobs)>100{t.Fatal(page)}
  for _,row:=range page.Jobs{if seen[row.Job]{t.Fatal("duplicate row")};seen[row.Job]=true}
  if page.Next==""{break};cursor=page.Next
 }
 if len(seen)!=406{t.Fatal("history truncated",len(seen))}
 state,e:=l.History(context.Background(),10)
 if e!=nil||len(state)!=1||state[0].State!=origingrant.Uncertain{t.Fatal(state,e)}
 ctx,cancel:=context.WithCancel(context.Background());cancel()
 if _,e=collectHistory(ctx,root,l);e==nil{t.Fatal("cancelled history accepted")}
}

func TestTrustedDashboardDoesNotConferOriginAuthority(t *testing.T){
 root:=t.TempDir()
 l,e:=origingrant.Initialize(filepath.Join(t.TempDir(),"origin.db"),root);if e!=nil{t.Fatal(e)}
 defer l.Close()
 admin,worker:=strings.Repeat("a",64),strings.Repeat("b",64)
 access,e:=browseraccess.New("127.0.0.1/32");if e!=nil{t.Fatal(e)}
 previous:=thisAddr;thisAddr="127.0.0.1:12345";defer func(){thisAddr=previous}()
 origin:="http://"+thisAddr
 p:=&protectedOrigin{ledger:l,creds:originCredentials{Admin:admin,Workers:map[string]string{"fixture":worker}},files:attemptfs.Store{InputRoot:root},dashboardAccess:access}
 call:=func(method,path,cap,bearer,remote,requestOrigin string,want int)string{
  t.Helper()
  r:=httptest.NewRequest(method,origin+path,bytes.NewBufferString(`{"After":"","Limit":10}`))
  r.RemoteAddr=remote;r.Header.Set("Content-Type","application/json")
  if cap!=""{r.Header.Set(browseraccess.Header,cap)}
  if bearer!=""{r.Header.Set("Authorization","Bearer "+bearer)}
  if requestOrigin!=""{r.Header.Set("Origin",requestOrigin)}
  w:=httptest.NewRecorder();p.ServeHTTP(w,r)
  if w.Code!=want{t.Fatal(path,w.Code,want,w.Body.String())}
  if strings.Contains(w.Body.String(),admin)||strings.Contains(w.Body.String(),worker){t.Fatal("persistent secret disclosed")}
  return w.Body.String()
 }
 local,other:="127.0.0.1:4567","192.0.2.1:4567"
 html:=call("GET","/dashboard","","",local,"",200)
 marker:="name=\"gmag-browser-access\" content=\""
 _,part,ok:=strings.Cut(html,marker);if !ok{t.Fatal("missing trusted capability")}
 cap,_,ok:=strings.Cut(part,"\"");if !ok||len(cap)!=64{t.Fatal("invalid capability")}
 if strings.Contains(call("GET","/dashboard","","",other,"",200),cap){t.Fatal("disclosed to untrusted client")}
 history:="/gmag/v1/dashboard-history"
 call("POST",history,"","",local,origin,401)
 call("POST",history,cap,"",local,"",401)
 call("POST",history,cap,"",local,"http://evil.example",403)
 call("POST",history,cap,"",other,origin,401)
 call("POST",history,cap,worker,local,origin,403)
 call("POST",history,cap,"",local,origin,200)
 call("POST",history,"",admin,other,"",200)
 for _,route:=range []string{"/gmag/v1/status","/gmag/v1/grant","/gmag/v1/reload","/gmag/v1/file","/gmag/v1/publish","/gmag/v1/verify-publication"}{
  call("POST",route,cap,"",local,origin,401)
 }
}

func TestSimulationGUILinksUseOnlyMappedActiveGrant(t *testing.T){
 root:=t.TempDir()
 l,e:=origingrant.Initialize(filepath.Join(t.TempDir(),"origin.db"),root);if e!=nil{t.Fatal(e)}
 defer l.Close()
 workers:=map[string]string{"fixture":"credential"}
 for _,invalid:=range []string{"unknown=192.0.2.1:35500","fixture=localhost:35500","fixture=0.0.0.0:35500","fixture=192.0.2.1:0","fixture=192.0.2.1:35500,fixture=192.0.2.2:35500","fixture=127.0.0.1:12345"}{
  if _,e:=parseGUIWorkers(invalid,workers,"127.0.0.1:12345");e==nil{t.Fatal("accepted",invalid)}
 }
 routes,e:=parseGUIWorkers("fixture=192.0.2.1:35500",workers,"127.0.0.1:12345");if e!=nil{t.Fatal(e)}
 op:=strings.Repeat("3",32)
 req:=origingrant.Request{OriginID:l.ID(),OperationID:op,Worker:"fixture",GPU:fixtureGPU}
 if _,e=l.Decide(req,"user/job.mx3");e!=nil{t.Fatal(e)}
 p:=&protectedOrigin{ledger:l,guiWorkers:routes}
 page:=historyPage{Jobs:[]historyRow{{Job:"user/job.mx3",State:"active"},{Job:"user/other.mx3",State:"queued_candidate"}}}
 if e=p.addSimulationGUILinks(&page);e!=nil{t.Fatal(e)}
 if page.Jobs[0].SimulationGUI!="https://192.0.2.1:35500/gmag-open/"+op||page.Jobs[1].SimulationGUI!=""{t.Fatal(page)}
 if _,e=l.MarkUncertain(req,"user/job.mx3","synthetic");e!=nil{t.Fatal(e)}
 page.Jobs[0].SimulationGUI=""
 if e=p.addSimulationGUILinks(&page);e!=nil||page.Jobs[0].SimulationGUI!=""{t.Fatal("stale active grant exposed",page,e)}
}

func TestOrdinaryJobActionsScopeAndHiddenStaging(t *testing.T){
 root:=t.TempDir()
 t.Chdir(root)
 previousAddr,previousUsers:=thisAddr,Users
 thisAddr="127.0.0.1:12345"
 defer func(){thisAddr=previousAddr;Users=previousUsers}()
 l,e:=origingrant.Initialize(filepath.Join(t.TempDir(),"origin.db"),root);if e!=nil{t.Fatal(e)}
 defer l.Close()
 for _,name:=range []string{"user/queued.mx3","user/.gmag-rerun-incomplete/partial.mx3","user/nested/visible.mx3"}{
  file:=filepath.Join(root,filepath.FromSlash(name))
  if e=os.MkdirAll(filepath.Dir(file),0700);e!=nil{t.Fatal(e)}
  if e=os.WriteFile(file,[]byte("fixture"),0600);e!=nil{t.Fatal(e)}
 }
 access,e:=browseraccess.New("127.0.0.1/32");if e!=nil{t.Fatal(e)}
 p:=&protectedOrigin{ledger:l,creds:originCredentials{Admin:strings.Repeat("a",64),Workers:map[string]string{"fixture":strings.Repeat("b",64)}},files:attemptfs.Store{InputRoot:root},dashboardAccess:access}
 origin:="http://"+thisAddr
 call:=func(method,path,body,cap,bearer,peer,requestOrigin string,want int)string{
  t.Helper()
  r:=httptest.NewRequest(method,origin+path,strings.NewReader(body))
  r.RemoteAddr=peer;r.Header.Set("Content-Type","application/json")
  if cap!=""{r.Header.Set(browseraccess.Header,cap)}
  if bearer!=""{r.Header.Set("Authorization","Bearer "+bearer)}
  if requestOrigin!=""{r.Header.Set("Origin",requestOrigin)}
  w:=httptest.NewRecorder();p.ServeHTTP(w,r)
  if w.Code!=want{t.Fatal(path,w.Code,want,w.Body.String())}
  return w.Body.String()
 }
 local:="127.0.0.1:4567"
 html:=call("GET","/dashboard","","","",local,"",200)
 _,part,ok:=strings.Cut(html,"name=\"gmag-browser-access\" content=\"");if !ok{t.Fatal("missing capability")}
 cap,_,ok:=strings.Cut(part,"\"");if !ok{t.Fatal("invalid capability")}
 reload:="/gmag/v1/dashboard-reload"
 rerun:="/gmag/v1/dashboard-rerun"
 call("POST",reload,"{}",cap,"",local,origin,403)
 p.dashboardJobActions=true
 call("POST",reload,"{}","","",local,origin,401)
 call("POST",reload,"{}",cap,"","192.0.2.1:4567",origin,401)
 call("POST",reload,"{}",cap,"",local,"",401)
 call("POST",reload,"{}",cap,p.creds.Workers["fixture"],local,origin,403)
 call("POST",reload,"{}",cap,"",local,origin,200)
 if u:=Users["user"];u==nil||len(u.Jobs)!=2{t.Fatal("hidden staging admitted",Users)}
 call("POST",rerun,`{"Job":"user/queued.mx3","RequestID":"11111111111111111111111111111111"}`,cap,"",local,origin,409)
 call("POST",rerun,`{"Job":"../escape.mx3","RequestID":"11111111111111111111111111111111"}`,cap,"",local,origin,400)
 call("POST","/gmag/v1/reload","{}",cap,"",local,origin,401)
 call("POST","/gmag/v1/grant","{}",cap,"",local,origin,401)
}
