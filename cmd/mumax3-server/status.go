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

func (*status) IPRange() string                { return *flag_scan + ": " + *flag_ports }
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
<tr class={{.Status}}>
		<td class={{.Status}}> [<a class={{.Status}} href="{{.FileURL}}">{{.LocalPath}}</a>] </td>
		<td class={{.Status}}> [{{with .Output}}<a href="{{$.OutputFileURL}}">.out</a>{{end}}] </td>
		<td class={{.Status}}> [{{with .Output}}<a onclick='doEvent("rm", "{{$.ID}}")'>rm</a>{{end}}]</td>
		<td class={{.Status}}> [{{with .Host}}<a href="http://{{.}}">{{.}}</a>{{end}}] </td>
		<td class={{.Status}}> [{{with .ExitStatus}}{{if eq . "0"}} OK {{else}}<a class={{$.Status}} href="{{$.OutputFileURL}}stdout.txt">FAIL</a>{{end}}{{end}}] </td>
		<td class={{.Status}}> [{{with .Output}}{{$.Duration}}{{end}}{{with .RequeCount}} {{.}}x re-queued{{end}}{{with .Error}} {{.}}{{end}}] </td>
</tr>
{{end}}

<html>

<head>
	<meta name="viewport" content="width=device-width, initial-scale=1">
<style>
:root{color-scheme:light dark;--bg:#f4f6f9;--panel:#fff;--ink:#243247;--muted:#607086;--line:#dce3eb;--alt:#f6f8fb;--link:#245da8;--green:#18754c;--blue:#245da8;--amber:#996000}
@media(prefers-color-scheme:dark){:root{--bg:#151a22;--panel:#202733;--ink:#e0e7f0;--muted:#aab8ca;--line:#364252;--alt:#252e3b;--link:#91bcff;--green:#71d7a4;--blue:#91bcff;--amber:#f2c16b}}
*{box-sizing:border-box} body{font-family:system-ui,sans-serif;font-size:13px;background:var(--bg);color:var(--ink);margin:20px auto;padding:0 20px;max-width:1500px} h1{font-size:23px;margin:0 0 5px} h2{font-size:17px;margin:20px 0 12px;border-bottom:1px solid var(--line);padding-bottom:8px} h3{font-size:14px;margin:16px 0 8px} p{margin:8px 0} a{color:var(--link);text-decoration:none} a:hover{text-decoration:underline;cursor:pointer} table{border-collapse:collapse;width:100%;margin:8px 0;font-size:inherit} th,td{text-align:left;padding:7px 10px;border-bottom:1px solid var(--line);overflow-wrap:anywhere} th{background:var(--alt);color:var(--muted);font-weight:600} tr:nth-child(even){background:var(--alt)} button{font:inherit;color:var(--ink);background:var(--panel);border:1px solid var(--line);border-radius:5px;padding:4px 10px;cursor:pointer} button:hover{border-color:var(--link)} button:disabled{opacity:.5;cursor:wait} section{background:var(--panel);border:1px solid var(--line);border-radius:9px;padding:14px 18px;margin:12px 0;overflow-x:auto} section h2{margin-top:0} .FAILED{color:#d34b4b;font-weight:bold}.RUNNING{font-weight:600;color:var(--blue)}.QUEUED{color:var(--ink)}.FINISHED{color:var(--muted)}.collapsible,summary{cursor:pointer}.collapsible:hover{color:var(--link)} .enabled{color:var(--green)} .disabled,.idle{color:var(--muted)} .busy{color:var(--blue)} .draining{color:var(--amber)} .state{font-weight:600;white-space:nowrap} .uuid{font-family:monospace;font-size:inherit} details{margin:12px 0;color:var(--muted)} .technical{white-space:pre-wrap;overflow-wrap:anywhere;font-family:monospace} .subtitle{color:var(--muted)}
.server-header{display:flex;justify-content:space-between;align-items:center;gap:16px}.peer-grid{display:grid;grid-template-columns:1fr 1fr;gap:20px}.peer-label{color:var(--muted);font-weight:600;margin-bottom:6px}.peer-node{display:block;margin:4px 0}.local-label{color:var(--muted);margin-left:8px}.uptime{text-align:right;white-space:nowrap}@media(max-width:600px){.peer-grid{grid-template-columns:1fr}.server-header{flex-wrap:wrap}.uptime{text-align:left}}
</style>
</head>

<script>
function doEvent(method, arg){
	try{
		var req = new XMLHttpRequest();
		var URL = "http://" + window.location.hostname + ":" + window.location.port + "/do/" + method + "/" + arg;
		req.open("GET", URL, false);
		req.send(null);
	}catch(e){
		alert(e);
	}
	location.reload();
}

function refreshPage () {
	document.location.reload(true);
    }
setTimeout(refreshPage, 60000);
</script>

<body>

<header class="server-header">
<div><h1>MuMax-server GMAG</h1><div class="subtitle">{{.ThisAddr}}</div></div>
<div class="uptime"><div class="subtitle">Uptime</div><b>{{.Uptime}}</b></div>
</header>
<section><h2>Peer nodes</h2>
<div class="peer-grid">
<div><div class="peer-label">Scan configuration</div>
<b>Scan:</b> {{.IPRange}}<br/>
<b>Ports:</b> {{.Ports}}<br/>
<button onclick='doEvent("Rescan", "")'>Rescan</button>
</div>
<div><div class="peer-label">Discovered nodes ({{len .Peers}})</div>
{{range $k,$v := .Peers}}
<div class="peer-node"><a href="http://{{$k}}">{{$k}}</a>{{if eq $k $.ThisAddr}}<span class="local-label">Local</span>{{end}}</div>
{{end}}
</div></div>
</section><section><h2>Compute service</h2><p>

	<b>mumax:</b>
	{{with .MumaxVersion}}
		{{.}}
	{{else}}
		not available<br/>
	{{end}}
	<br/>
	
	{{with .GPUControls}}
		<b>GPU mode:</b> {{$.GPUMode}}<br/>
		<table><tr><th>GPU</th><th>UUID</th><th>Permission</th><th>Activity</th>{{if $.ManualGPUControl}}<th>Control (local browser)</th>{{end}}</tr>
		{{range .}}<tr><td>{{.Slot}}</td><td class="uuid">{{.UUID}}</td><td class="state {{if .Enabled}}enabled{{else}}disabled{{end}}">{{if .Enabled}}Enabled{{else}}Disabled{{end}}</td><td class="state {{if .Busy}}{{if .Enabled}}busy{{else}}draining{{end}}{{else}}idle{{end}}">{{if .Busy}}{{if .Enabled}}Busy{{else}}Draining{{end}}{{else}}Idle{{end}}</td>{{if $.ManualGPUControl}}<td><button type="button" data-uuid="{{.UUID}}" data-enabled="{{if .Enabled}}false{{else}}true{{end}}" onclick="setGPU(this)">{{if .Enabled}}Disable{{else}}Enable{{end}}</button></td>{{end}}</tr>{{end}}
		</table>
		{{if $.ManualGPUControl}}
		<script>
		async function setGPU(button) {
		  button.disabled = true;
		  try {
		    const r = await fetch("/gpu-control/manual", {method:"POST", headers:{"Content-Type":"application/json"}, body:JSON.stringify({uuid:button.dataset.uuid,enabled:button.dataset.enabled==="true"})});
		    if (!r.ok) throw new Error(await r.text());
		    location.reload();
		  } catch(e) { alert(e.message); button.disabled=false; }
		}
		</script>
		{{end}}
	{{end}}
	{{with .GPUs}}
        <details><summary>GPU technical information</summary>
		{{range $i, $v := .}}
			<p class="technical"><b>GPU{{$i}}</b>: {{$v}}</p>
		{{end}}</details>
	{{else}}
		No GPUs available<br/>
	{{end}}
	</p>
	
	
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


</section><section><h2>Queue service</h2><p>

	<h3>Users</h3><p>
	<table>
	{{range $k,$v := .Users}} <tr>
		<td>{{$k}}</td><td>{{$v.FairShare}} GPU-seconds</td><td>{{with .HasJob}} has {{else}} no {{end}} queued jobs</td>
	</tr>{{end}}
	</table>
	<b>Next job for:</b> {{.NextUser}}
	</p>

	<h3>Jobs</h3>
		<button onclick='doEvent("LoadJobs", "")'>Reload all</button> (consider reloading just your own files). <br/>
		<button onclick='doEvent("WakeupWatchdog", "")'>Wake-up Watchdog</button> (re-queue dead simulations right now).
	{{range $k,$v := .Users}}
		<a id="{{$k}}"></a>
		<h3 title="Click to show/hide" class="collapsible" onclick='this.classList.toggle("active");var cont=this.nextElementSibling;if (cont.style.display==="none") {cont.style.display="block"; window.location.hash = "{{$k}}";} else cont.style.display = "none";'>
		&dtrif; {{$k}}</h3><p>

		<b>Jobs</b>
		<button onclick='doEvent("LoadUserJobs", "{{$k}}")'>Reload</button> (only needed when you changed your files on disk)

		<table> {{range $v.Jobs}} {{template "Job" .}} {{end}} </table>
		</p>
	{{end}}
	</p>
	<script>
		//let's collapse all job lists.
		var collapsibleElements = document.getElementsByClassName("collapsible");
		var hash = self.location.hash;
		for (var i = 0; i < collapsibleElements.length; i++) {
			if(hash=="" || !collapsibleElements[i].textContent.includes(hash.split("#")[1]) ) { //If there's an anchor link. Let's open that user !
				collapsibleElements[i].classList.toggle("active");
				var cont = collapsibleElements[i].nextElementSibling;
				cont.style.display=(cont.style.display==="none"?"block":"none");
			}
		}
	</script>
</section></body>
</html>
`
