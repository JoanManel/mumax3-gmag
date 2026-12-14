package main

import (
 "context"
 "io"
 "mime"
 "net/http"
 "path"
 "strconv"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/attemptfs"
 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

type resultRequest struct{Job,Directory,After,File string;Limit int}
type resultPage struct{
 Protocol,Job,Directory,Next,Evidence string
 Entries []attemptfs.ResultEntry
 DownloadLimit int64
}

// Caller has already applied the exact target and administrator checks.
func(p *protectedOrigin) serveResults(w http.ResponseWriter,r *http.Request){
 var in resultRequest
 if e:=decodeOne(http.MaxBytesReader(w,r.Body,8192),&in);e!=nil||len(in.Job)>1024||len(in.Directory)>1024||len(in.After)>1024||len(in.File)>1024{http.Error(w,"invalid result request",400);return}
 download:=r.URL.Path=="/gmag/v1/dashboard-download"
 if download&&(in.File==""||in.Directory!=""||in.After!=""||in.Limit!=0)||!download&&(in.File!=""||in.Limit<1||in.Limit>200){http.Error(w,"invalid result request",400);return}
 if !p.resultObservation.TryLock(){http.Error(w,"result browser busy",503);return}
 defer p.resultObservation.Unlock()
 ctx,cancel:=context.WithTimeout(r.Context(),5*time.Second);defer cancel()
 rec,found,e:=p.ledger.LookupHistoryJob(in.Job)
 if e!=nil{http.Error(w,"result identity unavailable",409);return}
 var record *origingrant.Record
 if found{
  if rec.State!=origingrant.Completed{http.Error(w,"publication incomplete",409);return}
  record=&rec
 }
 browser,e:=p.files.OpenResults(ctx,in.Job,record)
 if e!=nil{http.Error(w,"result unavailable",409);return}
 defer browser.Close()
 if !download{
  entries,next,e:=browser.List(ctx,in.Directory,in.After,in.Limit)
  if e!=nil{http.Error(w,"result listing unavailable",409);return}
  evidence:="unverified_legacy_output"
  if browser.Recorded{evidence="recorded_completion_metadata_matches_bytes_not_reverified"}
  if record!=nil&&record.Terminal.Disposition==origingrant.OperatorAbort{evidence="interrupted_partial_output_metadata_matches_bytes_not_reverified"}
  sendOrigin(w,resultPage{"gmag-mumax-origin-results/1",in.Job,in.Directory,next,evidence,entries,attemptfs.ResultDownloadLimit})
  return
 }
 file,size,e:=browser.OpenFile(ctx,in.File)
 if e!=nil{http.Error(w,"file unavailable or download limit exceeded",409);return}
 defer file.Close()
 if ctx.Err()!=nil{http.Error(w,"result observation expired",503);return}
 // Never render user-controlled content in the authenticated origin.
 w.Header().Set("Content-Type","application/octet-stream")
 w.Header().Set("Content-Disposition",mime.FormatMediaType("attachment",map[string]string{"filename":path.Base(in.File)}))
 w.Header().Set("Content-Length",strconv.FormatInt(size,10))
 n,e:=io.CopyN(w,file,size)
 if e!=nil||n!=size{panic(http.ErrAbortHandler)}
}
