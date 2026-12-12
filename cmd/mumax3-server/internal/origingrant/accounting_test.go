package origingrant

import (
 "math"
 "strings"
 "testing"
 "time"
)

func TestDurableShares(t *testing.T){
 l,db,root:=fixture(t)
 a,b,c:=request(l,1),request(l,2),request(l,3)
 _,e:=l.Decide(a,"alice/a.mx3");check(t,e)
 _,e=l.Decide(b,"bob/b.mx3");check(t,e)
 _,e=l.Decide(c,"");check(t,e)
 manifest:=Manifest{SHA256:strings.Repeat("a",64)}
 for _,item:=range []struct{req Request;job string;exit int;code int}{{a,"alice/a.mx3",0,0},{b,"bob/b.mx3",1,7}}{
  r,e:=l.Seal(item.req,item.job,item.exit,manifest,testEvidence(item.code));check(t,e)
  r,e=l.BeginPublication(item.req,item.job,r.Manifest);check(t,e)
  r,e=l.FinishPublication(item.req,item.job,r.Manifest);check(t,e)
  _,e=l.FinishPublication(item.req,item.job,r.Manifest);check(t,e)
 }
 // Pin event timestamps to make the decay assertion deterministic.
 at:=time.Unix(1000000000,0)
 _,e=l.conn.SQL.Exec("UPDATE grants SET grant_ns=?,completed_ns=? WHERE job_path IS NOT NULL",at.UnixNano(),at.Add(time.Hour).UnixNano());check(t,e)
 now:=at.Add(2*time.Hour)
 s,e:=l.Shares(now,time.Hour);check(t,e)
 // Alice: 1/4 + 2 whole seconds /2. Bob: start penalty only.
 if len(s)!=2||math.Abs(s["alice"]-1.25)>1e-9||math.Abs(s["bob"]-0.25)>1e-9{t.Fatal(s)}
 check(t,l.Close())
 l,e=Open(db,root);check(t,e);defer l.Close()
 s2,e:=l.Shares(now,time.Hour);check(t,e)
 if s2["alice"]!=s["alice"]||s2["bob"]!=s["bob"]{t.Fatal(s2,s)}
}

func TestNoCompletionChargeUntilCommit(t *testing.T){
 l,_,_:=fixture(t)
 req:=request(l,1)
 _,e:=l.Decide(req,"alice/job.mx3");check(t,e)
 m:=Manifest{SHA256:strings.Repeat("a",64)}
 _,e=l.Seal(req,"alice/job.mx3",0,m,testEvidence(0));check(t,e)
 _,e=l.BeginPublication(req,"alice/job.mx3",m);check(t,e)
 future:=time.Unix(1,0) // before event: clamp negative age
 s,e:=l.Shares(future,time.Hour);check(t,e)
 if s["alice"]!=1{t.Fatal(s)}
 _,e=l.FinishPublication(req,"alice/job.mx3",m);check(t,e)
 s,e=l.Shares(future,time.Hour);check(t,e)
 if s["alice"]!=3{t.Fatal(s)}
}
