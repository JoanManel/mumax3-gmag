package main

import (
 "context"
 "encoding/json"
 "flag"
 "fmt"
 "html/template"
 "io"
 "log"
 "net"
 "net/http"
 "os"
 "sort"
 "strconv"
 "strings"
 "sync"
 "time"
 _ "embed"
)

//go:embed dashboard.html
var dashboard string

type gpu struct {
 Slot *int `json:"slot"`
 UUID string `json:"uuid"`
 Enabled *bool `json:"enabled"`
 Busy *bool `json:"busy"`
 Model string `json:"model,omitempty"`
 MemoryMiB int `json:"memory_mib,omitempty"`
}

type queue struct {
 Queued *int `json:"queued"`
 Running *int `json:"running"`
 Completed *int `json:"completed"`
 Failed *int `json:"failed"`
 Unknown *int `json:"unknown"`
}

type node struct {
 Address string `json:"address"`
 Name string `json:"name,omitempty"`
 GPUs *[]gpu `json:"gpus"`
 Queue *queue `json:"queue"`
 LastSeen time.Time `json:"last_seen"`
 GPUError string `json:"gpu_error,omitempty"`
 QueueError string `json:"queue_error,omitempty"`
 Mode string `json:"mode,omitempty"`
 Authority string `json:"authority,omitempty"`
 RemoteVerified bool `json:"remote_verified"`
 RemoteError string `json:"remote_error,omitempty"`
 observed time.Time
}

func (n node) State() string {
 if n.GPUs == nil && n.Queue == nil { return "Unavailable" }
 if n.GPUs == nil || n.Queue == nil { return "Partial" }
 return "Online"
}

func (g gpu) Permission() string {
 if *g.Enabled { return "Enabled" }; return "Disabled"
}
func (g gpu) Activity() string {
 if *g.Busy && !*g.Enabled { return "Draining" }
 if *g.Busy { return "Busy" }
 return "Idle"
}

// Same IPv4 range notation as mumax3-server. Require explicit scan scope.
func numberRange(s string, min, max int) (int, int, error) {
 p := strings.Split(s, "-")
 if len(p) > 2 { return 0,0,fmt.Errorf("invalid range %q",s) }
 a,e := strconv.Atoi(p[0]); if e != nil { return 0,0,e }
 b := a
 if len(p)==2 { b,e=strconv.Atoi(p[1]); if e!=nil { return 0,0,e } }
 if a<min || b>max || b<a { return 0,0,fmt.Errorf("invalid range %q",s) }
 return a,b,nil
}
func targets(scan, ports string) ([]string,error) {
 lo,hi,e:=numberRange(ports,1,65535)
 if e!=nil { return nil,e }
 if hi-lo+1>32 { return nil,fmt.Errorf("at most 32 ports") }
 seen:=map[string]bool{}
 var out []string
 for _,part:=range strings.Split(scan,",") {
  p:=strings.Split(strings.TrimSpace(part),".")
  if len(p)!=4 { return nil,fmt.Errorf("expected IPv4 ranges: %q",part) }
  var a,b [4]int
  for i,s:=range p { a[i],b[i],e=numberRange(s,0,255); if e!=nil {return nil,e} }
  for i:=a[0];i<=b[0];i++ { for j:=a[1];j<=b[1];j++ { for k:=a[2];k<=b[2];k++ { for l:=a[3];l<=b[3];l++ {
   ip:=fmt.Sprintf("%d.%d.%d.%d",i,j,k,l)
   for port:=lo;port<=hi;port++ {
    addr:=net.JoinHostPort(ip,strconv.Itoa(port))
    if !seen[addr] {
     if len(out)>=2048 { return nil,fmt.Errorf("at most 2048 scan targets") }
     seen[addr]=true; out=append(out,addr)
    }
   }
  } } } }
 }
 return out,nil
}

func client(timeout time.Duration) *http.Client {
 return &http.Client{Timeout:timeout, Transport:&http.Transport{MaxIdleConns:64, IdleConnTimeout:30*time.Second},
 CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
}

func readJSON(ctx context.Context,c *http.Client,addr,path string,dst any) error {
 return requestJSON(ctx,c,http.MethodGet,"http://"+addr+path,nil,dst)
}
func requestJSON(ctx context.Context,c *http.Client,method,target string,body io.Reader,dst any) error {
 req,e:=http.NewRequestWithContext(ctx,method,target,body)
 if e!=nil{return e}
 req.Header.Set("Accept","application/json")
 if body!=nil {req.Header.Set("Content-Type","application/json")}
 r,e:=c.Do(req); if e!=nil{return e}; defer r.Body.Close()
 if r.StatusCode!=200{return fmt.Errorf("HTTP %d",r.StatusCode)}
 const limit=64<<10
 data,e:=io.ReadAll(io.LimitReader(r.Body,limit+1))
 if e!=nil{return e}
 if len(data)>limit{return fmt.Errorf("response too large")}
 return json.Unmarshal(data,dst)
}
// Resolve display names through the operating system, including local hosts
// entries where supported. Names are metadata, never connection targets.
func resolveName(ctx context.Context,addr string,lookup func(context.Context,string)([]string,error)) string {
 host,_,err:=net.SplitHostPort(addr)
 if err!=nil {return ""}
 ctx,cancel:=context.WithTimeout(ctx,500*time.Millisecond)
 defer cancel()
 names,err:=lookup(ctx,host)
 if err!=nil {return ""}
 for _,name:=range names {
  name=strings.TrimSuffix(strings.TrimSpace(name),".")
  if name!="" && net.ParseIP(name)==nil {return name}
 }
 return ""
}

func validateGPUs(gs []gpu) error {
 if gs==nil {return fmt.Errorf("expected GPU array")}
 slots:=map[int]bool{}; ids:=map[string]bool{}
 for _,g:=range gs {
 if g.Slot==nil || *g.Slot<0 || g.UUID=="" || g.Enabled==nil || g.Busy==nil || slots[*g.Slot] || ids[strings.ToLower(g.UUID)] {return fmt.Errorf("invalid GPU status")}
 slots[*g.Slot]=true;ids[strings.ToLower(g.UUID)]=true
 }
 return nil
}
func probe(ctx context.Context,c *http.Client,addr string) node {return probeWithControl(ctx,c,addr,nil)}
func probeWithControl(ctx context.Context,c *http.Client,addr string,remote *remoteClient) node {
 n:=node{Address:addr,observed:time.Now()}
 var gs []gpu
 e:=readJSON(ctx,c,addr,"/gpu-control/status",&gs)
 if e==nil {e=validateGPUs(gs)}
 if e==nil { n.GPUs=&gs } else { n.GPUError=e.Error() }
 // A successful TCP connection is not enough to identify a MuMax node.
 // Still try queue telemetry independently when GPU telemetry fails.
 var q queue
 e=readJSON(ctx,c,addr,"/queue/status",&q)
 if e==nil {
  for _,v:=range []*int{q.Queued,q.Running,q.Completed,q.Failed,q.Unknown} { if v==nil || *v<0 { e=fmt.Errorf("invalid queue status");break } }
 }
 if e==nil { n.Queue=&q } else { n.QueueError=e.Error() }
 if n.State()!="Unavailable" {
  n.LastSeen=time.Now().UTC()
  n.Name=resolveName(ctx,addr,net.DefaultResolver.LookupAddr)
  var info nodeInfo
  if readJSON(ctx,c,addr,"/node/info",&info)==nil {n.attachInfo(info)}
  if remote!=nil && n.Mode=="managed" && n.Authority=="remote" {remote.verify(ctx,&n)}
 }
 return n
}

type inventory struct {
 mu sync.RWMutex
 controlMu sync.Mutex
 nodes map[string]node
 updated time.Time
 remote *remoteClient
 public *http.Client
 host string
 csrf string
}
type view struct {
 Nodes []node `json:"nodes"`
 Updated time.Time `json:"updated"`
 Online int `json:"online"`
 GPUCount int `json:"gpu_count"`
 Enabled int `json:"enabled"`
 Busy int `json:"busy"`
 Queued int `json:"queued"`
 QueueCoverage int `json:"queue_coverage"`
 GPUCoverage int `json:"gpu_coverage"`
 Scan string `json:"-"`
 Ports string `json:"-"`
 ControlEnabled bool `json:"-"`
 CSRF string `json:"-"`
}
func (i *inventory) snapshot() view {
 i.mu.RLock();defer i.mu.RUnlock()
 v:=view{Updated:i.updated,Nodes:make([]node,0,len(i.nodes))}
 for _,n:=range i.nodes {
  v.Nodes=append(v.Nodes,n)
  if n.State()=="Online" {v.Online++}
  if n.GPUs!=nil {
   v.GPUCoverage++
   for _,g:=range *n.GPUs { v.GPUCount++;if *g.Enabled {v.Enabled++};if *g.Busy {v.Busy++} }
  }
  if n.Queue!=nil {v.QueueCoverage++;v.Queued+=*n.Queue.Queued}
 }
 sort.Slice(v.Nodes,func(a,b int)bool{return v.Nodes[a].Address<v.Nodes[b].Address})
 return v
}
func (i *inventory) apply(n node) {
 i.mu.Lock();defer i.mu.Unlock()
 if old,ok:=i.nodes[n.Address];ok && old.observed.After(n.observed){return}
 if n.State()=="Unavailable" {
  old,known:=i.nodes[n.Address];if !known{return}
  n.LastSeen=old.LastSeen
  n.Name=old.Name
 }
 i.nodes[n.Address]=n
}
func (i *inventory) poll(ctx context.Context,c *http.Client,addrs []string) {
 work:=make(chan string)
 var wg sync.WaitGroup
 for j:=0;j<32;j++ { wg.Add(1);go func(){ defer wg.Done();for addr:=range work {i.apply(probeWithControl(ctx,c,addr,i.remote))} }() }
 for _,addr:=range addrs { select {case work<-addr:case <-ctx.Done():close(work);wg.Wait();return} }
 close(work);wg.Wait()
 i.mu.Lock();i.updated=time.Now().UTC();i.mu.Unlock()
}
func (i *inventory) run(ctx context.Context,c *http.Client,addrs []string,refresh,discovery time.Duration) {
 nextScan:=time.Time{}
 for {
  var selected []string
  if time.Now().After(nextScan) {selected=addrs;nextScan=time.Now().Add(discovery)} else {
   for _,n:=range i.snapshot().Nodes {selected=append(selected,n.Address)}
  }
  i.poll(ctx,c,selected)
  select {case <-ctx.Done():return;case <-time.After(refresh):}
 }
}
func handler(i *inventory,scan,ports string) http.Handler {
 t:=template.Must(template.New("dashboard").Parse(dashboard))
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("Cache-Control","no-store")
  w.Header().Set("X-Content-Type-Options","nosniff")
  // Same-origin form navigation must retain Origin; no-referrer\n  // causes browser POSTs to send Origin: null, which we reject.\n  w.Header().Set("Referrer-Policy","same-origin")
  w.Header().Set("Content-Security-Policy","default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
  if i.remote!=nil {
   if !localDashboardRequest(r,i.host) {http.Error(w,"local dashboard required",403);return}
   if r.URL.Path=="/control" {i.control(w,r);return}
  }
  if r.Method!=http.MethodGet {w.Header().Set("Allow","GET");http.Error(w,"GET required",405);return}
  v:=i.snapshot();v.Scan=scan;v.Ports=ports;v.ControlEnabled=i.remote!=nil;v.CSRF=i.csrf
  switch r.URL.Path {
  case "/": w.Header().Set("Content-Type","text/html; charset=utf-8");if e:=t.Execute(w,v);e!=nil{log.Print(e)}
  case "/api/status":w.Header().Set("Content-Type","application/json");json.NewEncoder(w).Encode(v)
  default:http.NotFound(w,r)
  }
 })
}
func main() {
 if len(os.Args)>1 && os.Args[1]=="pki" {if err:=runPKI(os.Args[2:],os.Stdout);err!=nil {log.Fatal(err)};return}
 config:=flag.String("config","","optional JSON configuration file")
 scan:=flag.String("scan","","IPv4 address range(s), required")
 ports:=flag.String("ports","35360","port or inclusive range")
 listen:=flag.String("l","127.0.0.1:35362","dashboard listen address (trusted network only)")
 refresh:=flag.Duration("refresh",5*time.Second,"known node polling interval")
 discovery:=flag.Duration("discovery",60*time.Second,"full scan interval")
 timeout:=flag.Duration("timeout",2*time.Second,"per-request timeout")
 controlPort:=flag.Int("control-port",35363,"remote HTTPS control port")
 controlCA:=flag.String("control-ca","","remote server CA PEM (enables control with cert and key)")
 controlCert:=flag.String("control-cert","","administrator client certificate PEM")
 controlKey:=flag.String("control-key","","administrator client private key PEM")
 flag.Parse()
 if flag.NArg()!=0 {log.Fatal("unexpected positional argument")}
 if *config!="" {if err:=applyConfig(flag.CommandLine,*config);err!=nil {log.Fatal(err)}}
 addresses,e:=targets(*scan,*ports);if e!=nil {log.Fatal(e)}
 if *refresh<time.Second || *discovery<*refresh || *timeout<=0 || *timeout>30*time.Second {log.Fatal("invalid polling intervals or timeout")}
 remote,e:=newRemoteClient(*controlCA,*controlCert,*controlKey,*controlPort,*timeout)
 if e!=nil {log.Fatal(e)}
 if remote!=nil {host,_,err:=net.SplitHostPort(*listen);if err!=nil || net.ParseIP(host)==nil || !net.ParseIP(host).IsLoopback(){log.Fatal("control dashboard must listen on a literal loopback IP")}}
 listener,e:=net.Listen("tcp",*listen);if e!=nil{log.Fatal(e)}
 i:=&inventory{nodes:map[string]node{},remote:remote,public:client(*timeout),host:listener.Addr().String()}
 if remote!=nil {i.csrf,e=newCSRF();if e!=nil {log.Fatal(e)}}
 go i.run(context.Background(),i.public,addresses,*refresh,*discovery)
 srv:=&http.Server{Handler:handler(i,*scan,*ports),ReadHeaderTimeout:5*time.Second,WriteTimeout:10*time.Second,IdleTimeout:30*time.Second}
 log.Printf("MuMax Admin at %s; %d scan targets; authenticated control=%t",listener.Addr(),len(addresses),remote!=nil)
 log.Fatal(srv.Serve(listener))
}
