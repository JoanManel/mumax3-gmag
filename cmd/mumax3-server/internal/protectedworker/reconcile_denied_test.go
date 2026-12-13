package protectedworker

import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "os"
 "path/filepath"
 "reflect"
 "strconv"
 "strings"
 "sync"
 "testing"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
)

func TestReconcileDeniedRequiresFreshRecordAndAudit(t *testing.T){
 dir:=t.TempDir()
 m,e:=gpucontrol.Initialize(filepath.Join(dir,"db"),[]gpucontrol.Identity{{UUID:"GPU-a",Slot:0}})
 if e!=nil{t.Fatal(e)};defer m.Close()
 id,secret:=strings.Repeat("1",32),strings.Repeat("ab",32)
 var mu sync.Mutex
 var rec origingrant.Record
 found:=false
 calls:=0
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  mu.Lock();defer mu.Unlock()
  calls++
  if r.Method!="POST"||r.URL.Path!="/gmag/v1/query"||r.Header.Get("Authorization")!="Bearer "+secret{t.Error("wrong query")}
  var in origingrant.ClaimRequest
  if e:=json.NewDecoder(r.Body).Decode(&in);e!=nil||in.OperationID!=rec.Request.OperationID||in.GPU!=rec.Request.GPU||in.OriginID!=id{t.Error("wrong request",in,e)}
  out:=origingrant.Reply{OriginID:id,Found:found}
  if found{out.Record=&rec}
  _=json.NewEncoder(w).Encode(out)
 }))
 defer server.Close()
 cfg:=Config{Origin:strings.TrimPrefix(server.URL,"http://"),OriginID:id,Worker:"worker",Credential:secret,RequestTimeout:time.Second,Contain:true}
 i:=NewRecoveryInspector(m,dir,[]Config{cfg})
 raw,_:=json.Marshal(i.peers[0])
 if e=m.SetEnabled("GPU-a",true);e!=nil{t.Fatal(e)}
 tok,e:=m.BeginClaim("GPU-a",string(raw));if e!=nil{t.Fatal(e)}
 mu.Lock()
 rec=origingrant.Record{Request:origingrant.Request{OriginID:id,OperationID:tok.OperationID,Worker:cfg.Worker,GPU:tok.UUID},State:origingrant.NoGrant,ExitStatus:-1}
 mu.Unlock()
 if e=m.ResolveClaim(tok,gpucontrol.Ambiguous,"");e!=nil{t.Fatal(e)}
 if e=m.SetEnabled("GPU-a",false);e!=nil{t.Fatal(e)}
 before:=m.ObserveRecovery()
 run:=func(apply bool)DeniedRecoveryResult{return i.ReconcileDeniedClaim(context.Background(),tok.UUID,tok.OperationID,before.Revision,apply)}
 if got:=run(true);got.Result!="denial_not_verified"{t.Fatal(got)}
 mu.Lock();found=true;mu.Unlock()
 if got:=run(false);got.Result!="proposal_ready"||got.Committed{t.Fatal(got)}
 audit:=filepath.Join(dir,tok.OperationID+".reconcile-denied-"+strconv.FormatInt(before.Revision,10)+".json")
 if _,e=os.Stat(audit);!os.IsNotExist(e){t.Fatal("preview wrote audit",e)}
 if !reflect.DeepEqual(before,m.ObserveRecovery()){t.Fatal("preview changed state")}
 mu.Lock();found=false;mu.Unlock()
 if got:=run(true);got.Result!="denial_not_verified"{t.Fatal(got)}
 mu.Lock();found=true;mu.Unlock()
 log:=filepath.Join(dir,tok.OperationID+".log")
 if e=os.WriteFile(log,nil,0600);e!=nil{t.Fatal(e)}
 if got:=run(true);got.Result!="attempt_evidence_present_or_unavailable"{t.Fatal(got)}
 if e=os.Remove(log);e!=nil{t.Fatal(e)}
 if e=os.WriteFile(audit,[]byte("existing attempt"),0600);e!=nil{t.Fatal(e)}
 if got:=run(true);got.Result!="audit_unavailable_or_existing"{t.Fatal(got)}
 if !reflect.DeepEqual(before,m.ObserveRecovery()){t.Fatal("failed audit changed state")}
 // Remove only synthetic fixture intent, never an operational audit.
 if e=os.Remove(audit);e!=nil{t.Fatal(e)}
 if got:=run(true);got.Result!="committed"||!got.Committed{t.Fatal(got)}
 if !m.Snapshot()[0].Drained()||m.Snapshot()[0].Eligible(){t.Fatal(m.Snapshot())}
 if _,e=os.Stat(audit);e!=nil{t.Fatal(e)}
 if got:=run(true);got.Result!="stale_revision"{t.Fatal(got)}
 mu.Lock();count:=calls;mu.Unlock()
 if count!=5{t.Fatal(count)}
}
