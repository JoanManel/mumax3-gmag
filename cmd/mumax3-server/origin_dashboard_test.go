package main

import (
 "context"
 "fmt"
 "os"
 "path/filepath"
 "testing"

 "github.com/mumax/3/cmd/mumax3-server/internal/origingrant"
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
