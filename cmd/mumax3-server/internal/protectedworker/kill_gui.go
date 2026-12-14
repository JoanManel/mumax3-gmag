package protectedworker

import (
 "html/template"
 "io"
 "net/http"
)

// The original GUI is unchanged. An independent confirmation page targets
// one exact registered operation, not a GPU, job name, or browser PID.
var killPage=template.Must(template.New("kill").Parse(`<!doctype html><html lang="en"><meta charset="utf-8"><title>Stop simulation</title>
<h1>Stop this simulation?</h1><p>Job: {{.Job}}</p><p>GPU: {{.GPU}}</p><p>Operation: {{.Operation}}</p>
<p>This forcibly terminates the contained process tree. Results may be incomplete.
The operation stays reserved until the contained tree is empty and partial output publication is verified. Any uncertainty blocks reuse; this is not GPU drain.</p>
<form method="post"><button name="confirm" value="kill">Confirm Kill</button></form>
<p><a href="/gmag-open/{{.Operation}}">Cancel — return to simulation</a></p></html>`))

func(s *simulationView) serveKill(w http.ResponseWriter,r *http.Request,origin string){
 w.Header().Set("Cache-Control","no-store")
 w.Header().Set("Content-Security-Policy","default-src 'none'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
 w.Header().Set("X-Frame-Options","DENY")
 w.Header().Set("X-Content-Type-Options","nosniff")
 w.Header().Set("Referrer-Policy","same-origin")
 if s.ctx.Err()!=nil||!s.abort.Ready(){http.NotFound(w,r);return}
 if r.URL.RawPath!=""||r.URL.RawQuery!=""||(r.Header.Get("Origin")!=""&&r.Header.Get("Origin")!=origin){
  http.Error(w,"invalid termination target",403);return
 }
 switch r.Method{
 case "GET":
  w.Header().Set("Content-Type","text/html; charset=utf-8")
  _=killPage.Execute(w,struct{Job,GPU,Operation string}{s.job,s.token.UUID,s.token.OperationID})
 case "POST":
  site:=r.Header.Get("Sec-Fetch-Site")
  if r.Header.Get("Origin")!=origin||(site!=""&&site!="same-origin")||r.Header.Get("Content-Type")!="application/x-www-form-urlencoded"{
   http.Error(w,"same-origin confirmation required",403);return
  }
  r.Body=http.MaxBytesReader(w,r.Body,128)
  if e:=r.ParseForm();e!=nil||len(r.PostForm)!=1||len(r.PostForm["confirm"])!=1||r.PostForm.Get("confirm")!="kill"{
   http.Error(w,"explicit confirmation required",400);return
  }
  if s.ctx.Err()!=nil{http.NotFound(w,r);return}
  if e:=s.abort.Request();e!=nil{
   http.Error(w,"Termination not confirmed. Inspect worker status; do not retry automatically.",409);return
  }
  w.Header().Set("Content-Type","text/plain; charset=utf-8")
  w.WriteHeader(http.StatusAccepted)
  _,_=io.WriteString(w,"Termination requested. Check worker state. No release or publication is confirmed.")
 default:http.Error(w,"GET or POST required",405)
 }
}
