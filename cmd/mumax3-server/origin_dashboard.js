"use strict";
const el=id=>document.getElementById(id);
let token="",generation=0,busy=false,next="",loaded=0;
const groups=new Map(),seen=new Set(),opened=new Set();
function msg(text){el("message").textContent=text;}
function clear(){
 for(const [name,g] of groups){if(g.details.open)opened.add(name);else opened.delete(name);}
 groups.clear();seen.clear();el("users").replaceChildren();next="";loaded=0;el("progress").textContent="";el("counts").textContent="Not connected.";el("more").hidden=true;
}
function cell(row,tag,text){const c=document.createElement(tag);c.textContent=text;row.append(c);}
function append(job){
 if(seen.has(job.Job))return;
 seen.add(job.Job);
 let g=groups.get(job.User);
 if(!g){
  const details=document.createElement("details"),summary=document.createElement("summary"),wrap=document.createElement("div"),table=document.createElement("table"),head=document.createElement("thead"),tr=document.createElement("tr"),body=document.createElement("tbody");
  summary.textContent=job.User;details.open=opened.has(job.User);wrap.className="table-wrap";
  for(const name of ["Job","Recorded state","Input","Output directory","Duration"])cell(tr,"th",name);
  head.append(tr);table.append(head,body);wrap.append(table);details.append(summary,wrap);el("users").append(details);
  g={details,body};groups.set(job.User,g);
 }
 const tr=document.createElement("tr");
 for(const value of [job.Job,job.State,job.InputPresent?"Present":"Not observed",job.OutputPresent?"Present":"Not observed",job.DurationNS])cell(tr,"td",value);
 g.body.append(tr);loaded++;
}
async function load(reset){
 if(!token||busy)return;
 if(reset)clear();
 const current=generation;busy=true;el("more").disabled=true;el("refresh").disabled=true;
 try{
  const res=await fetch("/gmag/v1/dashboard-history",{method:"POST",headers:{Authorization:"Bearer "+token,"Content-Type":"application/json"},body:JSON.stringify({After:next,Limit:100}),cache:"no-store"});
  if(!res.ok)throw Error("History unavailable ("+res.status+").");
  const data=await res.json();
  if(current!==generation)return;
  if(data.Protocol!=="gmag-mumax-origin-history/1")throw Error("Unexpected history protocol.");
  for(const job of data.Jobs)append(job);
  next=data.Next;
  el("counts").textContent=Object.entries(data.Counts).map(([state,count])=>state+": "+count).join(" · ")||"No jobs observed.";
  el("progress").textContent=loaded+" loaded; "+data.Total+" observed at "+data.ObservedAt+". Pages are live observations; refresh for changes.";
  el("more").hidden=!next;msg("Connected.");
 }catch(e){if(current===generation){clear();msg(e.message);}}
 finally{busy=false;el("more").disabled=false;el("refresh").disabled=!token;if(current!==generation&&token)load(true);}
}
el("connect").onclick=()=>{generation++;token=el("token").value;el("token").value="";clear();opened.clear();load(true);};
el("disconnect").onclick=()=>{generation++;token="";el("token").value="";clear();opened.clear();el("refresh").disabled=true;msg("Disconnected.");};
el("refresh").onclick=()=>load(true);
el("more").onclick=()=>load(false);
