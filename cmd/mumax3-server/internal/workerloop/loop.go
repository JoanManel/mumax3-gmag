// Package workerloop schedules only protected, contained attempts.
package workerloop

import (
 "context"
 "errors"
 "sync"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/gpubinding"
 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
 "github.com/mumax/3/cmd/mumax3-server/internal/protectedworker"
)

type Loop struct {
 manager *gpucontrol.DurableManager
 bindings []gpubinding.Binding
 origins []protectedworker.Config
 interval time.Duration
 ready func(protectedworker.Config,gpubinding.Binding)error
 run func(*gpucontrol.DurableManager,gpubinding.Binding,protectedworker.Config)(protectedworker.Result,error)
}

func New(m *gpucontrol.DurableManager,bindings []gpubinding.Binding,origins []protectedworker.Config,interval time.Duration)(*Loop,error){
 if m==nil||interval<=0||len(origins)==0{return nil,errors.New("invalid worker loop configuration")}
 states:=m.Snapshot()
 if len(states)!=len(bindings){return nil,gpucontrol.ErrIdentity}
 ids:=map[gpucontrol.Identity]bool{}
 for _,s:=range states{ids[s.Identity]=true}
 for _,b:=range bindings{
  key:=gpucontrol.Identity{UUID:b.UUID,Slot:b.Slot}
  if !ids[key]{return nil,gpucontrol.ErrIdentity};delete(ids,key)
 }
 for _,cfg:=range origins{if !cfg.Contain{return nil,errors.New("scheduler requires process containment")}}
 return &Loop{m,append([]gpubinding.Binding(nil),bindings...),append([]protectedworker.Config(nil),origins...),interval,protectedworker.Ready,protectedworker.RunOnce},nil
}

func(l *Loop) eligible(uuid string)bool{
 for _,s:=range l.manager.Snapshot(){if s.Identity.UUID==uuid{return s.Eligible()}}
 return false
}

// Serve joins every accepted attempt on shutdown. The caller must close
// admission (DrainAll) before cancellation for a durable drain boundary.
func(l *Loop) Serve(ctx context.Context){
 var wg sync.WaitGroup
 for _,b:=range l.bindings{
  wg.Add(1)
  go func(b gpubinding.Binding){
   defer wg.Done()
   next:=b.Slot%len(l.origins)
   for{
    if ctx.Err()!=nil{return}
    if l.eligible(b.UUID){
     cfg:=l.origins[next]
     next=(next+1)%len(l.origins)
     // Preflight is not a claim. Recheck cancellation and let BeginClaim
     // enforce permission after the readiness request.
     if l.ready(cfg,b)==nil&&ctx.Err()==nil{
      _,_=l.run(l.manager,b,cfg)
     }
    }
    timer:=time.NewTimer(l.interval)
    select{
    case <-ctx.Done():timer.Stop();return
    case <-timer.C:
    }
   }
  }(b)
 }
 wg.Wait()
}
