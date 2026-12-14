"use strict";
const el=id=>document.getElementById(id);
let token="",generation=0,busy=false,next="",loaded=0,jobActions=false,actionBusy=false;
const browser=document.querySelector('meta[name="gmag-browser-access"]')?.content||"";
const connected=()=>!!(browser||token);
const headers=()=>({...browser?{"X-GMAG-Browser":browser}:{Authorization:"Bearer "+token},"Content-Type":"application/json"});
const groups=new Map(),seen=new Set(),opened=new Set();
const browseEpoch=new WeakMap();
function filterLoaded(){
 const query=el("filter").value.trim().toLowerCase(),state=el("state-filter").value;
 let matches=0;
 for(const g of groups.values()){
  let count=0;
  for(const item of g.jobs){
   const visible=(!query||item.job.Job.toLowerCase().includes(query))&&(!state||item.job.State===state);
   item.row.hidden=!visible;if(item.panel)item.panel.hidden=!visible;
   if(visible){count++;matches++;}
  }
  g.details.hidden=count===0;
 }
 el("matches").textContent=matches+" of "+loaded+" loaded jobs match";
}
el("filter").oninput=filterLoaded;el("state-filter").onchange=filterLoaded;
function msg(text){el("message").textContent=text;}
function clear(){
 for(const [name,g] of groups){if(g.details.open)opened.add(name);else opened.delete(name);}
 jobActions=false;el("reload-queue").hidden=true;
 groups.clear();seen.clear();el("users").replaceChildren();next="";loaded=0;el("progress").textContent="";el("counts").textContent="Not connected.";el("more").hidden=true;filterLoaded();
}
function cell(row,tag,text){const c=document.createElement(tag);c.textContent=text;row.append(c);return c;}
function append(job){
 if(seen.has(job.Job))return;
 seen.add(job.Job);
 let g=groups.get(job.User);
 if(!g){
  const details=document.createElement("details"),summary=document.createElement("summary"),wrap=document.createElement("div"),table=document.createElement("table"),head=document.createElement("thead"),tr=document.createElement("tr"),body=document.createElement("tbody");
  summary.textContent=job.User;details.open=opened.has(job.User);wrap.className="table-wrap";
  for(const name of ["Job","Recorded state","Input","Output directory","Duration"])cell(tr,"th",name);
  head.append(tr);table.append(head,body);wrap.append(table);details.append(summary,wrap);el("users").append(details);
  g={details,body,jobs:[]};groups.set(job.User,g);
 }
 const tr=document.createElement("tr");
 for(const value of [job.Job,job.State,job.InputPresent?"Present":"Not observed",job.OutputPresent?"Present":"Not observed",job.DurationNS])cell(tr,"td",value);
 if(job.State==="active"&&typeof job.SimulationGUI==="string"){
  try{
   const url=new URL(job.SimulationGUI);
   if(url.protocol==="https:"&&!url.username&&!url.password&&!url.search&&!url.hash&&/^\/gmag-open\/[0-9a-f]{32}$/.test(url.pathname)){
    const a=document.createElement("a");
    a.textContent="Open simulation GUI (if ready)";a.href=url.href;a.target="_blank";a.rel="noopener noreferrer";
    tr.children[1].append(document.createElement("br"),a);
    if(jobActions){
     const kill=document.createElement("a");kill.textContent="Kill… (if enabled)";kill.href=url.href.replace("/gmag-open/","/gmag-kill/");kill.target="_blank";kill.rel="noopener noreferrer";tr.children[1].append(document.createElement("br"),kill);
    }
   }
  }catch{}
 }
 if(jobActions&&job.OutputPresent&&["completed","failed","interrupted"].includes(job.State)){
  const again=document.createElement("button");again.textContent="Run again (original inputs)";
  again.onclick=()=>{
   if(!jobActions||busy||actionBusy||!connected()||!again.isConnected)return;
   if(!confirm("Create a new job from the frozen original inputs of "+job.Job+"? Existing results will be preserved."))return;
   const requestID=Array.from(crypto.getRandomValues(new Uint8Array(16)),b=>b.toString(16).padStart(2,"0")).join("");
   jobAction("rerun",{Job:job.Job,RequestID:requestID},again);
  };
  tr.children[0].append(document.createElement("br"),again);
 }
 g.body.append(tr);loaded++;
 const item={job,row:tr,panel:null};g.jobs.push(item);
 if(job.OutputPresent&&["completed","failed","interrupted","output_unverified"].includes(job.State)){
  const button=document.createElement("button");button.textContent="Browse results";
  tr.children[3].append(button);
  let panel=null;
  button.onclick=()=>{
   if(panel){panel.remove();panel=null;item.panel=null;button.textContent="Browse results";return;}
   panel=document.createElement("tr");const td=cell(panel,"td","");td.colSpan=5;
   tr.after(panel);item.panel=panel;button.textContent="Close results";
   browse(job.Job,td,"","");
  };
 }
}
async function load(reset){
 if(!connected()||busy||actionBusy)return;
 if(reset)clear();
 const current=generation;busy=true;el("more").disabled=true;el("refresh").disabled=true;
 try{
  const res=await fetch("/gmag/v1/dashboard-history",{method:"POST",headers:headers(),body:JSON.stringify({After:next,Limit:100}),cache:"no-store",signal:AbortSignal.timeout(35000)});
  if(!res.ok)throw Error("History unavailable ("+res.status+").");
  const data=await res.json();
  if(current!==generation)return;
  if(data.Protocol!=="gmag-mumax-origin-history/1")throw Error("Unexpected history protocol.");
  jobActions=data.JobActions===true;el("reload-queue").hidden=!jobActions;
  for(const job of data.Jobs)append(job);
  filterLoaded();
  next=data.Next;
  el("counts").textContent=Object.entries(data.Counts).map(([state,count])=>state+": "+count).join(" · ")||"No jobs observed.";
  el("progress").textContent=loaded+" loaded; "+data.Total+" observed at "+data.ObservedAt+". Pages are live observations; refresh for changes.";
  el("more").hidden=!next;msg("Connected.");
 }catch(e){if(current===generation){clear();msg(e.message);}}
 finally{busy=false;el("more").disabled=false;el("refresh").disabled=!connected();if(current!==generation&&connected())load(true);}
}
el("connect").onclick=()=>{generation++;token=el("token").value;el("token").value="";clear();opened.clear();el("filter").value="";el("state-filter").value="";load(true);};
el("disconnect").onclick=()=>{generation++;token="";el("token").value="";clear();opened.clear();el("filter").value="";el("state-filter").value="";el("refresh").disabled=true;msg("Disconnected.");};
el("refresh").onclick=()=>load(true);
el("more").onclick=()=>load(false);
el("reload-queue").onclick=()=>jobAction("reload",{},el("reload-queue"));

async function jobAction(action,body,button){
 if(!connected()||!jobActions||busy||actionBusy)return;
 const current=generation;actionBusy=true;button.disabled=true;
 let notice="";
 try{
  const res=await resultRequest(action,body);
  if(!res.ok)throw Error("Job action not confirmed ("+res.status+"). Refresh history before repeating.");
  const data=await res.json();
  if(data.Protocol!=="gmag-mumax-job-action/1"||data.Action!==action)throw Error("Unexpected job action response. Refresh history.");
  if(action==="rerun"&&typeof data.NewJob!=="string")throw Error("Missing new job identity. Refresh history.");
  notice=action==="rerun"?"New queued job: "+data.NewJob:"Queue reloaded.";
 }catch(e){notice=e.message;}
 finally{
  actionBusy=false;button.disabled=false;
  if(current===generation){await load(true);if(current===generation)msg(notice);}
 }
}

async function resultRequest(route,body){
 return fetch("/gmag/v1/dashboard-"+route,{method:"POST",headers:headers(),body:JSON.stringify(body),cache:"no-store",signal:AbortSignal.timeout(35000)});
}
async function browse(job,container,dir,after){
 if(!connected()||!container.isConnected)return;
 const current=generation,sequence=(browseEpoch.get(container)||0)+1;
 browseEpoch.set(container,sequence);
 container.replaceChildren();
 const label=document.createElement("p");label.textContent="Loading results…";container.append(label);
 try{
  const res=await resultRequest("results",{Job:job,Directory:dir,After:after,Limit:100});
  if(!res.ok)throw Error("Results unavailable ("+res.status+").");
  const data=await res.json();
  if(current!==generation||!container.isConnected||browseEpoch.get(container)!==sequence)return;
  if(data.Protocol!=="gmag-mumax-origin-results/1"||data.Job!==job||data.Directory!==dir)throw Error("Unexpected result response.");
  label.textContent=job+" / "+(dir||".")+" · "+(data.Evidence==="unverified_legacy_output"?"Unverified historical output":data.Evidence==="interrupted_partial_output_metadata_matches_bytes_not_reverified"?"Interrupted simulation — partial output; result bytes not reverified":"Completion metadata matches; result bytes not reverified");
  if(dir||after){
   const b=document.createElement("button");b.textContent=after?"First page":"Parent directory";
   b.onclick=()=>browse(job,container,after?dir:dir.split("/").slice(0,-1).join("/"),"");container.append(b);
  }
  for(const entry of data.Entries){
   const line=document.createElement("div"),button=document.createElement("button");
   const name=dir?dir+"/"+entry.Name:entry.Name;
   button.textContent=entry.Directory?"Open "+entry.Name:"Download "+entry.Name+" ("+entry.Bytes+" bytes)";
   button.disabled=!entry.Directory&&entry.Bytes>data.DownloadLimit;
   button.onclick=()=>entry.Directory?browse(job,container,name,""):downloadResult(job,name,button,data.DownloadLimit);
   line.append(button);
   if(button.disabled){const note=document.createElement("span");note.textContent=" — use authorized local storage access for large files";line.append(note);}
   container.append(line);
  }
  if(data.Next){const b=document.createElement("button");b.textContent="Next files";b.onclick=()=>browse(job,container,dir,data.Next);container.append(b);}
 }catch(e){if(current===generation&&container.isConnected&&browseEpoch.get(container)===sequence)label.textContent=e.message;}
}
async function downloadResult(job,file,button,limit){
 const current=generation;button.disabled=true;
 try{
  const res=await resultRequest("download",{Job:job,File:file});
  if(!res.ok)throw Error("Download unavailable ("+res.status+").");
  const length=res.headers.get("Content-Length");
  const size=length===null?NaN:Number(length);
  if(!Number.isSafeInteger(size)||size<0||size>limit)throw Error("Invalid download size.");
  const blob=await res.blob();
  if(blob.size!==size)throw Error("Incomplete download.");
  if(current!==generation||!button.isConnected)return;
  const url=URL.createObjectURL(blob),a=document.createElement("a");
  a.href=url;a.download=file.split("/").pop();document.body.append(a);a.click();a.remove();
  setTimeout(()=>URL.revokeObjectURL(url),1000);
 }catch(e){if(current===generation)msg(e.message);}
 finally{button.disabled=false;}
}

if(browser){el("login").remove();load(true);}
