package main

import (
 "context"
 "encoding/hex"
 "errors"
 "flag"
 "fmt"
 "io"
 "net"
 "net/http"
 "os"
 "os/signal"
 "path/filepath"
 "strings"
 "syscall"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/controlhttp"
 "github.com/mumax/3/cmd/mumax3-server/internal/gpubinding"
 "github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
 "github.com/mumax/3/cmd/mumax3-server/internal/protectedworker"
 "github.com/mumax/3/cmd/mumax3-server/internal/peertransport"
 "github.com/mumax/3/cmd/mumax3-server/internal/simprocess"
 "github.com/mumax/3/cmd/mumax3-server/internal/workerloop"
)

var workerConfigPath=flag.String("worker-config","","Private absolute JSON configuration for controlled worker mode")
var managedRecoveryInspect=flag.Bool("managed-recovery-inspect",false,"Inspect the stopped original managed worker state without starting authority")
var workerPreflight=flag.Bool("worker-preflight",false,"Verify native containment with a closed launcher gate; no engine, GPU probe or DB changes")
var workerInitialize=flag.Bool("worker-init",false,"Explicit maintenance initialization of worker DB; probes configured GPUs then exits")

type configuredOrigin struct {
 Address, OriginID, Worker, Credential, CAFile string
}
type workerSettings struct {
 // Mode is explicit for new installations. Empty is a legacy standalone configuration.
 Mode string
 Database, NvidiaSMI, Executable, WorkDir, SpoolDir, Cache, CgroupRoot string
 Listen, AdminToken string
 TrustedLocalBrowser bool
 SimulationGUI bool
 SimulationKill bool
 SimulationGUIRemote *protectedworker.RemoteGUIConfig
 remoteGUIFingerprint []string
 UUIDs []string
 Origins []configuredOrigin
 Coordination *gpucontrol.CoordinationOptions
 Environment []string
 ProbeTimeout, RequestTimeout, HeartbeatInterval, PollInterval string
 BulkTimeout string
}

func loadWorkerSettings(name string)(workerSettings,error){
 var c workerSettings
 if !filepath.IsAbs(name){return c,errors.New("absolute worker configuration required")}
 info,e:=os.Lstat(name)
 if e!=nil{return c,e}
 if !info.Mode().IsRegular()||info.Size()>65536{return c,errors.New("invalid worker configuration file")}
 f,e:=os.Open(name);if e!=nil{return c,e};defer f.Close()
 if e=decodeOne(io.LimitReader(f,65537),&c);e!=nil{return c,errors.New("invalid worker configuration JSON")}
 return c,nil
}

// effectiveWorkerMode does not consult connectivity or discover a controller.
// Only existing unmanaged configurations may omit Mode. Managed state cannot
// be opened by the standalone database constructor.
func effectiveWorkerMode(c workerSettings, initialize bool)(string,error){
 switch c.Mode{
 case "":
  if initialize||c.Coordination!=nil{return "",errors.New("explicit worker Mode required")}
  return "standalone",nil
 case "standalone":
  if c.Coordination!=nil{return "",errors.New("standalone mode rejects coordination configuration")}
  return c.Mode,nil
 case "managed":
  if c.Coordination==nil{return "",errors.New("managed mode requires coordination enrollment")}
  return c.Mode,nil
 default:return "",errors.New("invalid worker Mode: expected standalone or managed")
 }
}

func runControlledWorker()error{
 settings,e:=loadWorkerSettings(*workerConfigPath);if e!=nil{return e}
 mode,e:=effectiveWorkerMode(settings,*workerInitialize);if e!=nil{return e}
 if *managedRecoveryInspect&&mode!="managed"{return errors.New("managed recovery inspection requires managed mode")}
 for _,name:=range []string{settings.Database,settings.NvidiaSMI,settings.Executable,settings.WorkDir,settings.SpoolDir}{
  if !filepath.IsAbs(name){return errors.New("absolute worker paths required")}
 }
 if settings.Cache!=""&&!filepath.IsAbs(settings.Cache){return errors.New("absolute cache path required")}
 if len(settings.Origins)==0{return errors.New("at least one protected origin required")}
 host,port,e:=net.SplitHostPort(settings.Listen)
 if e!=nil||net.ParseIP(host)==nil||!net.ParseIP(host).IsLoopback()||port==""||port=="0"{return errors.New("explicit loopback control address required")}
 token,e:=hex.DecodeString(settings.AdminToken)
 if e!=nil||len(token)!=32||hex.EncodeToString(token)!=settings.AdminToken{return errors.New("invalid admin token")}
 probe,e:=time.ParseDuration(settings.ProbeTimeout);if e!=nil||probe<=0{return errors.New("positive probe timeout required")}
 request,e:=time.ParseDuration(settings.RequestTimeout);if e!=nil||request<=0{return errors.New("positive request timeout required")}
 bulk:=time.Duration(0)
 if settings.BulkTimeout!=""{
  bulk,e=time.ParseDuration(settings.BulkTimeout)
  if e!=nil||bulk<request{return errors.New("BulkTimeout must be at least RequestTimeout")}
 }
 heartbeat,e:=time.ParseDuration(settings.HeartbeatInterval);if e!=nil||heartbeat<=0{return errors.New("positive heartbeat interval required")}
 poll,e:=time.ParseDuration(settings.PollInterval);if e!=nil||poll<time.Second{return errors.New("poll interval must be at least one second")}
 if e=simprocess.CheckContainment(settings.CgroupRoot);e!=nil{return e}
 env:=os.Environ()
 if mode=="managed"{
  env,e=gpucontrol.NormalizeWorkerEnvironment(settings.Environment);if e!=nil{return e}
 }else if settings.Environment!=nil{return errors.New("explicit environment requires managed coordination configuration")}
 origins:=[]protectedworker.Config{}
 var guiViews *protectedworker.SimulationViews
 gui:=""
 if settings.SimulationGUI{guiViews=protectedworker.NewSimulationViews();gui=simprocess.LoopbackGUI}
 var remoteGUI *protectedworker.RemoteGUI
 if settings.SimulationGUIRemote!=nil{
  _,remotePort,re:=net.SplitHostPort(settings.SimulationGUIRemote.Listen)
  if re!=nil||remotePort==port{return errors.New("separate remote GUI port required")}
  if settings.Coordination!=nil{_,coordPort,_:=net.SplitHostPort(settings.Coordination.Listen);if remotePort==coordPort{return errors.New("remote GUI and coordination ports must differ")}}
  remoteGUI,e=protectedworker.PrepareRemoteGUI(*settings.SimulationGUIRemote,guiViews);if e!=nil{return e}
  settings.remoteGUIFingerprint=remoteGUI.Descriptor()
 }
 seen:=map[string]bool{}
 for _,o:=range settings.Origins{
  if seen[o.OriginID]||o.Credential==settings.AdminToken{return errors.New("duplicate origin or shared admin credential")}
  seen[o.OriginID]=true
  var ca []byte
  if o.CAFile!=""{ca,e=peertransport.ReadCA(o.CAFile);if e!=nil{return e}}
  c:=protectedworker.Config{CAPEM:ca,Origin:o.Address,OriginID:o.OriginID,Worker:o.Worker,Credential:o.Credential,
   Executable:settings.Executable,WorkDir:settings.WorkDir,SpoolDir:settings.SpoolDir,Cache:settings.Cache,
   ParentEnv:env,Contain:true,GUI:gui,GUIViews:guiViews,OperatorKill:settings.SimulationKill,CgroupRoot:settings.CgroupRoot,RequestTimeout:request,BulkTimeout:bulk,HeartbeatInterval:heartbeat}
  if e=protectedworker.CheckConfig(c);e!=nil{return e}
  origins=append(origins,c)
 }
 if *workerPreflight{
  if e=simprocess.ProbeContainment(settings.CgroupRoot,settings.WorkDir,env);e!=nil{return e}
  fmt.Println("Native containment preflight passed; no simulator or GPU probe executed")
  return nil
 }
 if !*workerInitialize&&!*managedRecoveryInspect&&remoteGUI!=nil{
  if e=remoteGUI.Start();e!=nil{return e};defer remoteGUI.Close()
 }
 if mode=="managed"{return runManagedWorker(settings,env,origins,probe,request,heartbeat,poll)}
 // Explicit initialization is the only mode that probes CUDA. Ordinary
 // startup checks inventory without starting the simulator.
 var bindings []gpubinding.Binding
 if *workerInitialize{
  if _,e=os.Lstat(settings.Database);e==nil||!os.IsNotExist(e){return errors.New("initialization requires absent database")}
  bindings,e=gpubinding.Discover(context.Background(),settings.NvidiaSMI,settings.Executable,settings.UUIDs,env,probe)
 }else{
  bindings,e=gpubinding.Inventory(context.Background(),settings.NvidiaSMI,settings.UUIDs,env,probe)
 }
 if e!=nil{return e}
 inventory:=[]gpucontrol.Identity{}
 for _,b:=range bindings{inventory=append(inventory,gpucontrol.Identity{UUID:b.UUID,Slot:b.Slot})}
 if *workerInitialize{
  m,e:=gpucontrol.Initialize(settings.Database,inventory);if e!=nil{return e}
  if e=m.Close();e!=nil{return e}
  fmt.Println("Worker initialized; all GPU admissions disabled")
  return nil
 }
 m,e:=gpucontrol.Open(settings.Database,inventory);if e!=nil{return e}
 defer m.Close()
 loop,e:=workerloop.New(m,bindings,origins,poll);if e!=nil{return e}
 control,e:=controlhttp.NewWithRecovery(m,settings.Listen,settings.AdminToken,settings.SpoolDir,origins);if e!=nil{return e}
 if settings.TrustedLocalBrowser{if e=control.TrustLocalBrowser();e!=nil{return e}}
 listener,e:=net.Listen("tcp",settings.Listen);if e!=nil{return e}
 defer listener.Close()
 server:=&http.Server{Handler:control,ReadHeaderTimeout:5*time.Second,ReadTimeout:10*time.Second,WriteTimeout:30*time.Second,IdleTimeout:30*time.Second}
 signals,stopSignals:=signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM)
 defer stopSignals()
 ctx,cancel:=context.WithCancel(context.Background())
 defer cancel()
 joined:=make(chan struct{})
 go func(){defer close(joined);loop.Serve(ctx)}()
 serveErr:=make(chan error,1)
 go func(){serveErr<-server.Serve(listener)}()
 fmt.Println("Controlled worker listening",settings.Listen)
 var failure error
 select{case <-signals.Done():case failure=<-serveErr:}
 // Keep the signal handler registered while waiting; no explicit child kill.
 // OS service managers can still force termination; deployment must avoid it.
 drainErr:=control.Stop()
 cancel()
 <-joined
 shutdown,stop:=context.WithTimeout(context.Background(),10*time.Second)
 defer stop()
 if errors.Is(failure,http.ErrServerClosed){failure=nil}
 return errors.Join(failure,drainErr,server.Shutdown(shutdown))
}

// Reject conflicting mode flags before the legacy root lock or peer scan.
func checkWorkerFlags()error{
 if *workerConfigPath==""{
  if *workerInitialize||*managedRecoveryInspect||*workerPreflight{return errors.New("worker maintenance requires -worker-config")}
  return nil
 }
 if *workerPreflight&&(*workerInitialize||*managedRecoveryInspect||flag.NArg()!=0){return errors.New("worker preflight is exclusive")}
 if *managedRecoveryInspect&&(*workerInitialize||flag.NArg()!=0){return errors.New("managed recovery inspection cannot initialize or accept extra arguments")}
 if *protectedDB!=""||*protectedInit||*protectedCredentials!=""{return errors.New("worker and origin modes require separate invocations")}
 var unexpected string
 flag.Visit(func(f *flag.Flag){if f.Name!="worker-config"&&f.Name!="worker-init"&&f.Name!="managed-recovery-inspect"&&f.Name!="worker-preflight"{unexpected=f.Name}})
 if unexpected!=""{return fmt.Errorf("worker mode does not accept -%s",strings.TrimSpace(unexpected))}
 return nil
}
