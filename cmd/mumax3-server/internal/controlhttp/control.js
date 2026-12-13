"use strict";
const el=id=>document.getElementById(id);
let token="",view=null,busy=false,epoch=0;
function msg(s){el("message").textContent=s;}
function render(){
 el("rows").replaceChildren();
 el("drain").disabled=busy||!view||view.Stopping||view.ManualReadOnly||!view.GPUs.length||view.GPUs.some(g=>!g.Healthy);
 if(!view)return;
 for(const g of view.GPUs){
  const tr=document.createElement("tr");
  for(const s of [g.Identity.UUID+" / "+g.Identity.Slot,g.Enabled?"Enabled":"Disabled",g.Activity+" · "+(!g.Healthy?"unavailable":g.Uncertain?"uncertain":g.Drained?"drained":g.Eligible?"eligible":"known"),[g.JobID,g.Diagnostic,g.RecoveryRequired?"Recovery required":""].filter(Boolean).join(" · ")]){
   const td=document.createElement("td");td.textContent=s;tr.append(td);
  }
  const td=document.createElement("td"),b=document.createElement("button");
  b.textContent=view.ManualReadOnly?"Managed (read-only)":g.Enabled?"Disable":"Enable";
  b.disabled=busy||view.Stopping||view.ManualReadOnly||!g.Healthy;
  b.onclick=()=>mutate("permission",{UUID:g.Identity.UUID,Enabled:!g.Enabled});td.append(b);tr.append(td);el("rows").append(tr);
 }
}
async function request(route,body){
 const h={Authorization:"Bearer "+token};
 if(body){h["Content-Type"]="application/json";}
 const r=await fetch("/control/v1/"+route,{method:body?"POST":"GET",headers:h,body:body?JSON.stringify(body):undefined,cache:"no-store"});
 if(!r.ok)throw Error(r.status===409?"State changed; refresh and repeat deliberately.":"Request rejected ("+r.status+").");
 return r.json();
}
async function refresh(){
 if(!token||busy)return;
 const generation=epoch;busy=true;render();
 try{const v=await request("status");if(generation===epoch){view=v;msg(v.ManualReadOnly?"Connected. Allocation is managed externally.":"Connected.");}}
 catch(e){if(generation===epoch){view=null;msg(e.message);}}
 finally{busy=false;render();}
}
async function mutate(route,body){
 if(busy||!view||!token||view.ManualReadOnly)return;
 const generation=epoch;busy=true;
 const command={Session:view.Session,Revision:view.Revision,...body};
 render();
 try{const v=await request(route,command);if(generation===epoch){view=v;msg("Persistent command accepted. Check actual drain state.");}}
 catch(e){if(generation===epoch){view=null;msg(e.message);}}
 finally{busy=false;render();}
}
el("connect").onclick=()=>{epoch++;token=el("token").value;el("token").value="";view=null;render();refresh();};
el("disconnect").onclick=()=>{epoch++;token="";view=null;el("token").value="";msg("Disconnected.");render();};
el("drain").onclick=()=>mutate("drain-all",{});
setInterval(refresh,2000);
render();