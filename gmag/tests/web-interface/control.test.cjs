// DOM contract test, not a real browser or CSS/layout acceptance test.
const assert=require("node:assert/strict");
const fs=require("node:fs");
const vm=require("node:vm");
const path=require("node:path");
class Element {
 constructor(tag){this.tagName=tag;this.children=[];this.textContent="";this.hidden=false;this.value="";}
 append(...items){this.children.push(...items);}
 replaceChildren(...items){this.children=[...items];}
}
const ids=["message","rows","head","running","actions","mode","summary","connect","disconnect","token"];
const elements=Object.fromEntries(ids.map(id=>[id,new Element("div")]));
const requests=[];
const context=vm.createContext({
 document:{getElementById:id=>elements[id],createElement:tag=>new Element(tag)},
 setInterval:()=>0,
 fetch:async(...args)=>{requests.push(args);throw Error("test unavailable");}
});
const source=fs.readFileSync(path.join(__dirname,"../../../cmd/mumax3-server/internal/controlhttp/control.js"),"utf8");
vm.runInContext(source,context);
const buttons=()=>[...elements.actions.children,...elements.rows.children.flatMap(r=>r.children.flatMap(c=>c.children))].filter(e=>e.tagName==="button");
const run=code=>vm.runInContext(code,context);
assert.equal(buttons().length,0);
const gpu={Identity:{UUID:"GPU-fixture",Slot:0},Enabled:true,Healthy:true,Activity:"running",Uncertain:false,Eligible:false,LocalDrained:false,JobID:"<script>not executable</script>",Token:{OperationID:"fixture"}};
function show(mode,manual,g){
 context.sample={Mode:mode,ManualReadOnly:manual,Stopping:false,GPUs:[g],Session:"s",Revision:"1"};
 run("view=sample;render()");
}
show("standalone",false,gpu);
assert.deepEqual(buttons().map(b=>b.textContent),["Disable all GPUs","Disable"]);
assert.match(elements.running.children[0].children[2].textContent,/<script>/);
show("managed",true,{...gpu,ExternalAllowed:false});
assert.equal(buttons().length,0);
assert.ok(elements.actions.hidden);
assert.equal(elements.rows.children[0].children[2].textContent,"Denied (recorded)");
assert.ok(!elements.head.children[0].children.some(c=>c.textContent==="Control"));
run('token="synthetic";mutate("permission",{UUID:"GPU-fixture",Enabled:true});mutate("drain-all",{})');
assert.equal(requests.length,0);
show("managed",false,gpu);
assert.equal(buttons().length,0);
show("standalone",false,gpu);
elements.disconnect.onclick();
assert.equal(buttons().length,0);
console.log("Mode-aware DOM contract passed; no physical/browser acceptance inferred.");
