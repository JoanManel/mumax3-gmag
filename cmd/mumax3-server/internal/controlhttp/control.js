"use strict";
const el=id=>document.getElementById(id);
let token="",view=null,busy=false,epoch=0;
const browser=document.querySelector?.('meta[name="gmag-browser-access"]')?.content||"";
const connected=()=>!!(browser||token);
function msg(s){el("message").textContent=s;}
function appendCell(row,tag,value){
 const cell=document.createElement(tag);cell.textContent=value;row.append(cell);return cell;
}
function render(){
 el("rows").replaceChildren();el("head").replaceChildren();el("running").replaceChildren();
 const actions=el("actions");actions.replaceChildren();actions.hidden=true;
 // Allocation controls are constructed only after a coherent standalone
 // status. Managed, disconnected, unknown-mode and stale views have none.
 const standalone=!!view&&view.Mode==="standalone"&&view.ManualReadOnly===false;
 const managed=!!view&&view.Mode==="managed"&&view.ManualReadOnly===true;
 el("mode").textContent=standalone?"Standalone · local allocation":managed?"Managed · external allocation (read-only)":"Runtime mode unknown";
 if(!standalone&&!managed){el("summary").textContent="Waiting for status.";return;}
 const devices=view.GPUs;
 const available=devices.filter(g=>g.Eligible).length;
 el("summary").textContent=devices.length+" GPU(s) · "+available+" eligible for a new claim"+(view.Stopping?" · stopping":"");
 if(standalone){
  const button=document.createElement("button");button.textContent="Disable all GPUs";
  button.disabled=busy||view.Stopping||!devices.length||devices.some(g=>!g.Healthy);
  button.onclick=()=>mutate("drain-all",{});actions.append(button);actions.hidden=false;
 }
 const heading=document.createElement("tr");
 for(const name of ["GPU / slot","Native permission",...(managed?["External permission"]:[]),"Activity / certainty","Local drain",...(standalone?["Control"]:[])])appendCell(heading,"th",name);
 el("head").append(heading);
 for(const g of devices){
  const tr=document.createElement("tr"),identity=g.Identity.UUID+" / "+g.Identity.Slot;
  appendCell(tr,"td",identity);
  appendCell(tr,"td",g.Enabled?"Enabled":"Disabled");
  if(managed)appendCell(tr,"td",g.ExternalAllowed===true?"Granted (recorded)":g.ExternalAllowed===false?"Denied (recorded)":"Unknown");
  appendCell(tr,"td",[g.Activity,!g.Healthy?"unavailable":g.Uncertain?"uncertain":"known",g.RecoveryRequired?"Recovery required":"",g.Diagnostic].filter(Boolean).join(" · "));
  appendCell(tr,"td",!g.Healthy?"Unverified":g.LocalDrained?"Drained":g.Eligible?"Eligible":"Not drained");
  if(standalone){
   const td=appendCell(tr,"td",""),b=document.createElement("button");
   b.textContent=g.Enabled?"Disable":"Enable";b.disabled=busy||view.Stopping||!g.Healthy;
   b.onclick=()=>mutate("permission",{UUID:g.Identity.UUID,Enabled:!g.Enabled});td.append(b);
  }
  el("rows").append(tr);
  if(g.Activity!=="idle"||g.Uncertain||g.JobID){
   const running=document.createElement("tr");appendCell(running,"td",identity);
   appendCell(running,"td",g.Activity+(g.Uncertain?" · uncertain":""));
   appendCell(running,"td",[g.JobID,g.Token&&g.Token.OperationID].filter(Boolean).join(" · ")||"No job identity recorded");
   const gui=appendCell(running,"td","—");
   if(g.Activity==="running"&&!g.Uncertain&&g.Healthy&&typeof g.SimulationGUI==="string"){
    const match=/^http:\/\/127\.0\.0\.1:[1-9][0-9]{0,4}\/gmag-open\/([0-9a-f]{32})$/.exec(g.SimulationGUI);
    if(match&&g.Token&&match[1]===g.Token.OperationID){
     gui.textContent="";const a=document.createElement("a");
     a.textContent="Open simulation GUI";a.href=g.SimulationGUI;a.target="_blank";a.rel="noopener noreferrer";gui.append(a);
    }
   }
   if(g.Activity==="running"&&!g.Uncertain&&g.Healthy&&typeof g.SimulationKill==="string"){
    const match=/^http:\/\/127\.0\.0\.1:[1-9][0-9]{0,4}\/gmag-kill\/([0-9a-f]{32})$/.exec(g.SimulationKill);
    if(match&&g.Token&&match[1]===g.Token.OperationID){
     const a=document.createElement("a");a.textContent="Kill…";a.href=g.SimulationKill;a.target="_blank";a.rel="noopener noreferrer";gui.append(document.createElement("br"),a);
    }
   }
   el("running").append(running);
  }
 }
 if(!el("running").children.length){const tr=document.createElement("tr");appendCell(tr,"td","No owned operations recorded");el("running").append(tr);}
}
async function request(route,body){
 const h=browser?{"X-GMAG-Browser":browser}:{Authorization:"Bearer "+token};
 if(body){h["Content-Type"]="application/json";}
 const r=await fetch("/control/v1/"+route,{method:body?"POST":"GET",headers:h,body:body?JSON.stringify(body):undefined,cache:"no-store",signal:AbortSignal.timeout(15000)});
 if(!r.ok)throw Error(r.status===409?"State changed; refresh and repeat deliberately.":"Request rejected ("+r.status+").");
 return r.json();
}
async function refresh(){
 if(!connected()||busy)return;
 const generation=epoch;busy=true;render();
 try{const v=await request("status");if(generation===epoch){view=v;msg("Connected.");}}
 catch(e){if(generation===epoch){view=null;msg(e.message);}}
 finally{busy=false;render();if(generation!==epoch&&connected())refresh();}
}
async function mutate(route,body){
 if(busy||!view||!connected()||view.Mode!=="standalone"||view.ManualReadOnly!==false)return;
 const generation=epoch;busy=true;
 const command={Session:view.Session,Revision:view.Revision,...body};
 render();
 try{const v=await request(route,command);if(generation===epoch){view=v;msg("Persistent command accepted. Check actual drain state.");}}
 catch(e){if(generation===epoch){view=null;msg(e.message);}}
 finally{busy=false;render();if(generation!==epoch&&connected())refresh();}
}
el("connect").onclick=()=>{epoch++;token=el("token").value;el("token").value="";view=null;render();refresh();};
el("disconnect").onclick=()=>{epoch++;token="";view=null;el("token").value="";msg("Disconnected.");render();};
if(browser){el("login").remove();}
setInterval(refresh,2000);
render();
if(browser)refresh();
