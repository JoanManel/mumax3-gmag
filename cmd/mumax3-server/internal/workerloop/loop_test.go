package workerloop

import (
 "context"
 "errors"
 "path/filepath"
 "testing"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpubinding"
 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
 "github.com/mumax/3/cmd/mumax3-server/internal/protectedworker"
)

func TestLoopDrainsAcceptedAttempt(t *testing.T){
 m,e:=gpucontrol.Initialize(filepath.Join(t.TempDir(),"worker.sqlite3"),[]gpucontrol.Identity{{UUID:"gpu",Slot:0}})
 if e!=nil{t.Fatal(e)};defer m.Close()
 if e=m.SetEnabled("gpu",true);e!=nil{t.Fatal(e)}
 l,e:=New(m,[]gpubinding.Binding{{UUID:"gpu",Slot:0}},[]protectedworker.Config{{Contain:true,Origin:"offline"},{Contain:true,Origin:"ready"}},time.Millisecond)
 if e!=nil{t.Fatal(e)}
 l.ready=func(c protectedworker.Config,b gpubinding.Binding)error{if c.Origin=="offline"{return errors.New("offline")};return nil}
 entered:=make(chan gpucontrol.Token,1);release:=make(chan struct{});done:=make(chan struct{})
 l.run=func(m *gpucontrol.DurableManager,b gpubinding.Binding,c protectedworker.Config)(protectedworker.Result,error){
  token,e:=m.BeginClaim(b.UUID,c.Origin);if e!=nil{return protectedworker.Result{},e}
  entered<-token
  <-release
  return protectedworker.Result{NoGrant:true},m.ResolveClaim(token,gpucontrol.NoGrant,"")
 }
 ctx,cancel:=context.WithCancel(context.Background());defer cancel()
 go func(){l.Serve(ctx);close(done)}()
 defer func(){select{case <-release:default:close(release)};cancel();<-done}()
 select{case tok:=<-entered:if tok.Sequence!=1{t.Fatal(tok)}
 case <-time.After(5*time.Second):t.Fatal("no accepted attempt")}
 if e=m.DrainAll();e!=nil{t.Fatal(e)}
 cancel()
 if m.Snapshot()[0].Drained(){t.Fatal("premature drain")}
 select{case <-done:t.Fatal("loop exited before accepted attempt");default:}
 close(release)
 select{case <-done:case <-time.After(5*time.Second):t.Fatal("loop did not join")}
 if !m.Snapshot()[0].Drained(){t.Fatal(m.Snapshot())}
}
