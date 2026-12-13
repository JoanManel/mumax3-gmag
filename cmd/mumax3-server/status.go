package main

// Serves human-readable status information over http.

import (
	"html/template"
	"net/http"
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
func (*status) GPUs() []string                 { return GPUs }
func (*status) Processes() map[string]*Process { return Processes }
func (*status) Users() map[string]*User        { return Users }
func (*status) NextUser() string               { return nextUser() }
func (*status) Peers() map[string]*Peer        { return peers }
func (*status) FS(a string) string             { return FS(a) }

const templText = `

{{define "Job"}}
<tr class={{.Status}}>
		<td class={{.Status}}> [<a class={{.Status}} href="http://{{.FS .ID}}">{{.LocalPath}}</a>] </td>
		<td class={{.Status}}> [{{with .Output}}<a href="http://{{$.FS $.Output}}">.out</a>{{end}}] </td>
		<td class={{.Status}}> [{{with .Output}}<a onclick='doEvent("rm", "{{$.ID}}")'>rm</a>{{end}}]</td>
		<td class={{.Status}}> [{{with .Host}}<a href="http://{{.}}">{{.}}</a>{{end}}] </td>
		<td class={{.Status}}> [{{with .ExitStatus}}{{if eq . "0"}} OK {{else}}<a class={{$.Status}} href="http://{{$.FS $.Output}}stdout.txt">FAIL</a>{{end}}{{end}}] </td>
		<td class={{.Status}}> [{{with .Output}}{{$.Duration}}{{end}}{{with .RequeCount}} {{.}}x re-queued{{end}}{{with .Error}} {{.}}{{end}}] </td>
</tr>
{{end}}

<!doctype html>
<html lang="en">

<head>
	<meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>MuMax-server</title>
	<style>
		body{font-family:system-ui,sans-serif; margin:1em auto; padding:0 1em; max-width:1440px; color:#222; background:#fafafa}
		.upper{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,2fr);gap:1em}
		.panel{min-width:0;background:#fff;border:1px solid #d5d9df;border-radius:6px;padding:1em;margin-bottom:1em}
		.full{grid-column:1/-1}
		.user-jobs{display:block;width:100%} .user-jobs details{display:block;width:100%;margin:.6em 0;border-top:1px solid #ddd;padding:.7em 0}
		.user-jobs summary{cursor:pointer;font-weight:600;overflow-wrap:anywhere}
		table{border-collapse:collapse;width:100%;font-size:.9em}td{padding:.35em;overflow-wrap:anywhere} .table-wrap{overflow-x:auto}
		@media(max-width:800px){.upper{grid-template-columns:1fr}}
		p{margin:.5em 0}
		h2,h3{margin:.3em 0 .7em}
		a{text-decoration: none; color:#0000AA}
		a:hover{text-decoration: underline; cursor: hand;}
		.FAILED{color:red; font-weight:bold}
		.RUNNING{font-weight: bold; color:blue}
		.QUEUED{color:black}
		.FINISHED{color: grey}
		.active, .collapsible:hover {cursor:pointer; font-weight:normal; background-color:#eee; width:50%;}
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

<h1>{{.ThisAddr}}</h1>

Uptime: {{.Uptime}} <br/>

<div class="upper"><section class="panel"><h2>Peer nodes</h2>

	<b>scan</b> {{.IPRange}}<br/>
	<b>ports</b> {{.Ports}}<br/>
	<button onclick='doEvent("Rescan", "")'>Rescan</button> <br/>
	{{range $k,$v := .Peers}} 
		<a href="http://{{$k}}">{{$k}}</a> <br/>
	{{end}}

</section><section class="panel"><h2>Compute service</h2><p>

	<b>mumax:</b>
	{{with .MumaxVersion}}
		{{.}}
	{{else}}
		not available<br/>
	{{end}}
	<br/>
	
	{{with .GPUs}}
		{{range $i, $v := .}}
			<b>GPU{{$i}}</b>: {{$v}}<br/>
		{{end}}
	{{else}}
		No GPUs available<br/>
	{{end}}
	</p>
	
	
	</section><section class="panel full"><h2>Running jobs</h2><div class="table-wrap">
		<table>
			{{range $k,$v := .Processes}}
				<tr>
					<td> [<a href="http://{{$.FS $k}}">{{$k}}</a>] </td>
					<td> [{{$v.Duration}}]</td> 
					<td> [<a href="http://{{$v.GUI}}">GUI</a>]</td> 
					<td> <button onclick='doEvent("Kill", "{{$k}}")'>kill</button> </td>
				</tr>
			{{end}}
		</table>
	</div></section></div>

<section class="panel"><h2>Queue service</h2>

	<h3>Users</h3><p>
	<table>
	{{range $k,$v := .Users}} <tr>
		<td>{{$k}}</td><td>{{$v.FairShare}} GPU-seconds</td><td>{{with .HasJob}} has {{else}} no {{end}} queued jobs</td>
	</tr>{{end}}
	</table>
	<b>Next job for:</b> {{.NextUser}}
	</p>

</section><section class="panel user-jobs"><h2>User jobs</h2>
		<button onclick='doEvent("LoadJobs", "")'>Reload all</button> (consider reloading just your own files). <br/>
		<button onclick='doEvent("WakeupWatchdog", "")'>Wake-up Watchdog</button> (re-queue dead simulations right now).
	{{range $k,$v := .Users}}
		<details id="{{$k}}">
		<summary>{{$k}}</summary>
		<p><b>Jobs</b>
		<button onclick='doEvent("LoadUserJobs", "{{$k}}")'>Reload</button> (only needed when you changed your files on disk)</p>
		<div class="table-wrap"><table> {{range $v.Jobs}} {{template "Job" .}} {{end}} </table></div>
		</details>
	{{end}}
</section>
<script>
const users=document.querySelectorAll(".user-jobs details");
const opened=new Set(JSON.parse(sessionStorage.getItem("gmag-open-users")||"[]"));
let hash="";
try{hash=decodeURIComponent(location.hash.slice(1));}catch(e){}
for(const user of users){
 user.open=opened.has(user.id)||user.id===hash;
 user.addEventListener("toggle",()=>{
  if(user.open)opened.add(user.id);else opened.delete(user.id);
  sessionStorage.setItem("gmag-open-users",JSON.stringify([...opened]));
 });
}
</script>
</body>
</html>
`
