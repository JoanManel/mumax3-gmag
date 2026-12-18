package main

// Serves human-readable status information over http.

import (
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	templ   = template.Must(template.New("status").Parse(templText))
	upSince = time.Now()
)

func HandleStatus(w http.ResponseWriter, r *http.Request) {
	RLock()
	defer RUnlock()

	if r.URL.Path != "/" {
		http.Error(w, "Does not compute", http.StatusNotFound)
		return
	}

	err := templ.Execute(w, &status{})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

type status struct{} // dummy type to define template methods on

func (*status) IPRange() string                { return *flag_scan }
func (*status) Ports() string                  { return *flag_ports }
func (*status) ThisAddr() string               { return thisAddr }
func (*status) Uptime() time.Duration          { return Since(time.Now(), upSince) }
func (*status) MumaxVersion() string           { return MumaxVersion }
func (*status) GPUMode() string { return *flagGPUMode }
func (*status) ManualGPUControl() bool { return *flagGPUMode == "standalone" }
func (*status) GPUControls() []gpuControlView { return gpuControlSnapshot() }
func (*status) GPUs() []string                 { return GPUs }
func (*status) Processes() map[string]*Process { return Processes }
func (*status) Users() map[string]*User        { return Users }
func (*status) NextUser() string               { return nextUser() }
func (*status) Peers() map[string]*Peer        { return peers }
func (*status) FS(a string) string             { return browserFileURL(a) }

// Only browser links are normalized; job IDs and RPC paths remain unchanged.
func browserFileURL(id string) string {
	u := url.URL{Scheme: "http", Host: JobHost(id), Path: "/fs/" + strings.ReplaceAll(LocalPath(id), "\\", "/")}
	return u.String()
}

func (j *Job) FileURL() string { return browserFileURL(j.ID) }
func (j *Job) OutputFileURL() string { return browserFileURL(j.Output) }

const templText = `

{{define "Job"}}
<tr class={{.Status}} data-state="{{.Status}}" data-name="{{.LocalPath}}" data-duration="{{.Duration.Nanoseconds}}">
		<td class={{.Status}}> [<a class={{.Status}} href="{{.FileURL}}">{{.LocalPath}}</a>] </td>
		<td class={{.Status}}> [{{with .Output}}<a href="{{$.OutputFileURL}}">.out</a>{{end}}] </td>
		<td class={{.Status}}> [{{if .CanRedo}}<a title="Delete output and requeue" onclick='doEvent("rm", "{{.ID}}")'>Redo</a>{{end}}]</td>
		<td class={{.Status}}> [{{with .Host}}<a href="http://{{.}}">{{.}}</a>{{end}}] </td>
		<td class={{.Status}}> [{{if eq .Status "CANCELLED"}}Cancelled{{else}}{{with .ExitStatus}}{{if eq . "0"}} OK {{else}}<a class={{$.Status}} href="{{$.OutputFileURL}}stdout.txt">FAIL</a>{{end}}{{end}}{{end}}] </td>
		<td class={{.Status}}> [{{with .Output}}{{$.Duration}}{{end}}{{with .RequeCount}} {{.}}x re-queued{{end}}{{with .Error}} {{.}}{{end}}] </td>
</tr>
{{end}}

<html>

<head>
	<meta name="viewport" content="width=device-width, initial-scale=1">
<style>
:root{color-scheme:light dark;--bg:#f4f6f9;--panel:#fff;--ink:#243247;--muted:#607086;--line:#dce3eb;--alt:#f6f8fb;--link:#245da8;--green:#18754c;--blue:#245da8;--amber:#996000}
@media(prefers-color-scheme:dark){:root{--bg:#151a22;--panel:#202733;--ink:#e0e7f0;--muted:#aab8ca;--line:#364252;--alt:#252e3b;--link:#91bcff;--green:#71d7a4;--blue:#91bcff;--amber:#f2c16b}}
*{box-sizing:border-box} body{font-family:system-ui,sans-serif;font-size:13px;background:var(--bg);color:var(--ink);margin:20px auto;padding:0 20px;max-width:1500px} h1{font-size:23px;margin:0 0 5px} h2{font-size:17px;margin:20px 0 12px;border-bottom:1px solid var(--line);padding-bottom:8px} h3{font-size:14px;margin:16px 0 8px} p{margin:8px 0} a{color:var(--link);text-decoration:none} a:hover{text-decoration:underline;cursor:pointer} table{border-collapse:collapse;width:100%;margin:8px 0;font-size:inherit} th,td{text-align:left;padding:7px 10px;border-bottom:1px solid var(--line);overflow-wrap:anywhere} th{background:var(--alt);color:var(--muted);font-weight:600} tr:nth-child(even){background:var(--alt)} button{font:inherit;color:var(--ink);background:var(--panel);border:1px solid var(--line);border-radius:5px;padding:4px 10px;cursor:pointer} button:hover{border-color:var(--link)} button:disabled{opacity:.5;cursor:wait} section{background:var(--panel);border:1px solid var(--line);border-radius:9px;padding:14px 18px;margin:12px 0;overflow-x:auto} section h2{margin-top:0} .CANCELLED{color:var(--amber);font-weight:600}.UNKNOWN{color:var(--amber);font-weight:600}.FAILED{color:#d34b4b;font-weight:bold}.RUNNING{font-weight:600;color:var(--blue)}.QUEUED{color:var(--ink)}.FINISHED{color:var(--muted)}.collapsible,summary{cursor:pointer}.collapsible:hover{color:var(--link)} .enabled{color:var(--green)} .disabled,.idle{color:var(--muted)} .busy{color:var(--blue)} .draining{color:var(--amber)} .state{font-weight:600;white-space:nowrap} .uuid{font-family:monospace;font-size:inherit} details{margin:12px 0;color:var(--muted)} .technical{white-space:pre-wrap;overflow-wrap:anywhere;font-family:monospace} .subtitle{color:var(--muted)}
.server-header{display:flex;justify-content:space-between;align-items:center;gap:16px}.peer-grid{display:grid;grid-template-columns:1fr 1fr;gap:20px}.peer-label{color:var(--muted);font-weight:600;margin-bottom:6px}.peer-node{display:block;margin:4px 0}.local-label{color:var(--muted);margin-left:8px}.uptime{text-align:right;white-space:nowrap}@media(max-width:600px){.peer-grid{grid-template-columns:1fr}.server-header{flex-wrap:wrap}.uptime{text-align:left}}
body{margin:10px auto;padding:0 12px} h1{font-size:21px;margin:0} section{padding:9px 12px;margin:8px 0} h2{margin:0 0 7px;padding-bottom:5px;font-size:16px} h3{margin:8px 0 4px} p{margin:4px 0} table{margin:4px 0} th,td{padding:3px 7px} button{padding:2px 7px} details{margin:6px 0} .peer-node{display:inline-block;margin:2px 12px 2px 0} .peer-label{margin-bottom:3px} .toolbar{display:flex;flex-wrap:wrap;gap:6px;align-items:center;margin:5px 0} .toolbar input,.toolbar select{font:inherit;background:var(--panel);color:var(--ink);border:1px solid var(--line);border-radius:4px;padding:2px 5px} .toolbar input{width:160px} .job-user{color:var(--ink);border-top:1px solid var(--line);padding-top:5px} .job-user summary{font-weight:600} .job-count{font-weight:400;color:var(--muted)} .refresh-note{font-size:inherit;color:var(--muted)} [hidden]{display:none!important}
.compute-meta,.job-actions{display:grid;grid-template-columns:1fr 1fr;gap:6px 16px;align-items:center}.compute-meta .gpu-mode{text-align:right}.scan-controls{display:flex;align-items:center;gap:6px 16px;flex-wrap:wrap}.scan-controls button{margin-left:auto}.job-actions{margin:4px 0}.job-actions>div{display:flex;align-items:center;gap:6px;flex-wrap:wrap}@media(max-width:800px){.compute-meta,.job-actions{grid-template-columns:1fr}.compute-meta .gpu-mode{text-align:left}.scan-controls button{margin-left:0}}
</style>
</head>

<script>
let refreshing=false, actionPending=false, revision=0;
function applyJobView(group){
  const filter=group.querySelector(".job-filter").value;
  const sort=group.querySelector(".job-sort").value;
  const query=group.querySelector(".job-search").value.toLowerCase();
  const body=group.querySelector("tbody");
  const rows=Array.from(body.rows);
  const rank={QUEUED:0,RUNNING:1,FINISHED:2,FAILED:3,CANCELLED:4,UNKNOWN:5};
  rows.sort((a,b)=>{
    const byName=a.dataset.name.localeCompare(b.dataset.name,undefined,{numeric:true});
    if(sort==="state") return (rank[a.dataset.state]??4)-(rank[b.dataset.state]??4)||byName;
    if(sort==="duration") return Number(b.dataset.duration)-Number(a.dataset.duration)||byName;
    return byName;
  });
  let count=0;
  for(const row of rows){
    row.hidden=(filter!=="all"&&row.dataset.state!==filter)||!row.dataset.name.toLowerCase().includes(query);
    if(!row.hidden) count++;
    body.appendChild(row);
  }
  group.querySelector(".job-count").textContent=count+"/"+rows.length;
}
function jobViews(){
  return new Map(Array.from(document.querySelectorAll(".job-user"),g=>[g.dataset.user,{
    open:g.open,filter:g.querySelector(".job-filter").value,
    sort:g.querySelector(".job-sort").value,search:g.querySelector(".job-search").value
  }]));
}
function restoreViews(views){
  for(const g of document.querySelectorAll(".job-user")){
    const v=views.get(g.dataset.user);
    if(v){g.open=v.open;g.querySelector(".job-filter").value=v.filter;g.querySelector(".job-sort").value=v.sort;g.querySelector(".job-search").value=v.search;}
    applyJobView(g);
  }
}
async function refreshPage(){
  if(refreshing||actionPending||document.hidden)return;
  refreshing=true;
  const version=revision;
  try{
    const response=await fetch("/",{cache:"no-store"});
    if(!response.ok)throw new Error("HTTP "+response.status);
    const next=new DOMParser().parseFromString(await response.text(),"text/html");
    if(actionPending||version!==revision)return;
    const views=jobViews();
    const technical=document.querySelector("#gpu-technical");
    const isOpen=technical&&technical.open;
    const focused=document.activeElement;
    const group=focused&&focused.closest(".job-user");
    const focus=group&&focused.matches("input,select")?{user:group.dataset.user,cls:focused.className,start:focused.selectionStart,end:focused.selectionEnd}:null;
    const scrollX=window.scrollX,scrollY=window.scrollY;
    for(const id of ["server-header","peer-panel","compute-panel","queue-panel"]){
      const old=document.getElementById(id),fresh=next.getElementById(id);
      if(!old||!fresh)throw new Error("Incomplete status page");
    }
    for(const id of ["server-header","peer-panel","compute-panel","queue-panel"]){
      const old=document.getElementById(id),fresh=next.getElementById(id);
      if(old.innerHTML!==fresh.innerHTML)old.replaceChildren(...fresh.childNodes);
    }
    restoreViews(views);
    const current=document.querySelector("#gpu-technical");
    if(current)current.open=!!isOpen;
    if(focus){
      const g=Array.from(document.querySelectorAll(".job-user")).find(x=>x.dataset.user===focus.user);
      const el=g&&g.getElementsByClassName(focus.cls)[0];
      if(el){el.focus({preventScroll:true});if(el.type==="search"&&focus.start!==null)el.setSelectionRange(focus.start,focus.end);}
    }
    window.scrollTo(scrollX,scrollY);
    document.getElementById("refresh-note").textContent="Live · 2s";
  }catch(e){document.getElementById("refresh-note").textContent="Refresh failed";}
  finally{refreshing=false;}
}
async function performAction(url,options){
  if(actionPending)return;
  actionPending=true;revision++;
  try{const r=await fetch(url,options);if(!r.ok)throw new Error(await r.text());}
  catch(e){alert(e.message);}
  finally{actionPending=false;revision++;await refreshPage();}
}
function doEvent(method,arg){
  if(method==="rm" && !window.confirm("Delete existing output and requeue this simulation?"))return;
  return performAction("/do/"+method+"/"+encodeURIComponent(arg));
}
{{if .ManualGPUControl}}
function setGPU(button){
  return performAction("/gpu-control/manual",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({uuid:button.dataset.uuid,enabled:button.dataset.enabled==="true"})});
}
{{end}}
document.addEventListener("input",e=>{const g=e.target.closest(".job-user");if(g&&e.target.matches(".job-search,.job-filter,.job-sort"))applyJobView(g);});
document.addEventListener("change",e=>{const g=e.target.closest(".job-user");if(g&&e.target.matches(".job-filter,.job-sort"))applyJobView(g);});
document.addEventListener("DOMContentLoaded",()=>{
  restoreViews(new Map());
  setInterval(refreshPage,2000);
});
</script>

<body>

<header id="server-header" class="server-header">
<div><h1>MuMax-server GMAG</h1><div class="subtitle">{{.ThisAddr}}</div></div>
<div class="uptime"><div class="subtitle">Uptime</div><b>{{.Uptime}}</b><div id="refresh-note" class="refresh-note">Live · 2s</div></div>
</header>
<section id="peer-panel"><h2>Peer nodes</h2>
<div class="peer-grid">
<div><div class="peer-label">Scan configuration</div>
<div class="scan-controls">
<span><b>Scan:</b> {{.IPRange}}</span>
<span><b>Ports:</b> {{.Ports}}</span>
<button onclick='doEvent("Rescan", "")'>Rescan</button>
</div>
</div>
<div><div class="peer-label">Discovered nodes ({{len .Peers}})</div>
{{range $k,$v := .Peers}}
<div class="peer-node"><a href="http://{{$k}}">{{$k}}</a>{{if eq $k $.ThisAddr}}<span class="local-label">Local</span>{{end}}</div>
{{end}}
</div></div>
</section><section id="compute-panel"><h2>Compute service</h2>
	<div class="compute-meta">
	  <div><b>mumax:</b> {{with .MumaxVersion}}{{.}}{{else}}not available{{end}}</div>
	  <div class="gpu-mode"><b>GPU mode:</b> {{.GPUMode}}</div>
	</div>
	{{with .GPUControls}}
		<table><tr><th>GPU</th><th>UUID</th><th>Permission</th><th>Activity</th>{{if $.ManualGPUControl}}<th>Control (local browser)</th>{{end}}</tr>
		{{range .}}<tr><td>{{.Slot}}</td><td class="uuid">{{.UUID}}</td><td class="state {{if .Enabled}}enabled{{else}}disabled{{end}}">{{if .Enabled}}Enabled{{else}}Disabled{{end}}</td><td class="state {{if .Busy}}{{if .Enabled}}busy{{else}}draining{{end}}{{else}}idle{{end}}">{{if .Busy}}{{if .Enabled}}Busy{{else}}Draining{{end}}{{else}}Idle{{end}}</td>{{if $.ManualGPUControl}}<td><button type="button" data-uuid="{{.UUID}}" data-enabled="{{if .Enabled}}false{{else}}true{{end}}" onclick="setGPU(this)">{{if .Enabled}}Disable{{else}}Enable{{end}}</button></td>{{end}}</tr>{{end}}
		</table>
		
	{{end}}
	{{with .GPUs}}
        <details id="gpu-technical"><summary>GPU technical information</summary>
		{{range $i, $v := .}}
			<p class="technical"><b>GPU{{$i}}</b>: {{$v}}</p>
		{{end}}</details>
	{{else}}
		No GPUs available<br/>
	{{end}}
	<h3>Running jobs</h3><p>
		<table>
			{{range $k,$v := .Processes}}
				<tr>
					<td> [<a href="{{$.FS $k}}">{{$k}}</a>] </td>
					<td> [{{$v.Duration}}]</td> 
					<td> [<a href="http://{{$v.GUI}}">GUI</a>]</td> 
					<td> <button onclick='doEvent("Kill", "{{$k}}")'>kill</button> </td>
				</tr>
			{{end}}
		</table>
	</p>


</section><section id="queue-panel"><h2>Queue service</h2><p>

	<h3>Users</h3><p>
	<table>
	{{range $k,$v := .Users}} <tr>
		<td>{{$k}}</td><td>{{printf "%.0f" $v.FairShare}} GPU-seconds</td><td>{{with .HasJob}} has {{else}} no {{end}} queued jobs</td>
	</tr>{{end}}
	</table>
	<b>Next job for:</b> {{.NextUser}}
	</p>

	<h3>Jobs</h3>
	<div class="job-actions">
	  <div><button onclick='doEvent("LoadJobs", "")'>Reload all</button><span>(consider reloading just your own files).</span></div>
	  <div><button onclick='doEvent("WakeupWatchdog", "")'>Wake-up Watchdog</button><span>(refresh job activity).</span></div>
	</div>
	{{range $k,$v := .Users}}
		<details class="job-user" data-user="{{$k}}">
		<summary>{{$k}} · <span class="job-count">{{len $v.Jobs}}/{{len $v.Jobs}}</span></summary>
		<div class="toolbar">
		  <button onclick='doEvent("LoadUserJobs", "{{$k}}")'>Reload</button>
		  <input class="job-search" type="search" placeholder="Search simulations" aria-label="Search simulations">
		  <select class="job-filter" aria-label="Filter by status"><option value="all">All states</option><option value="QUEUED">Queued</option><option value="RUNNING">Running</option><option value="FINISHED">Completed</option><option value="FAILED">Failed</option><option value="CANCELLED">Cancelled</option><option value="UNKNOWN">Unknown</option></select>
		  <select class="job-sort" aria-label="Sort simulations"><option value="name">Name</option><option value="state">Status</option><option value="duration">Duration ↓</option></select>
		</div>
		<table><thead><tr><th>Simulation</th><th>Output</th><th>Action</th><th>Host</th><th>Result</th><th>Duration / notes</th></tr></thead><tbody>{{range $v.Jobs}}{{template "Job" .}}{{end}}</tbody></table>
		</details>
	{{end}}
</section></body>
</html>
`

