"use strict";
const $ = id => document.getElementById(id);
const by = (s, root=document) => [...root.querySelectorAll(s)];
const locale = {en:"en-US",pl:"pl-PL",de:"de-DE","zh-CN":"zh-CN",es:"es-ES"};
let lang = "en";
try { const stored=localStorage.getItem("modern-acs-language"); if (stored in locale) lang=stored; } catch {}
const t = (key, vars={}) => (window.ACS_I18N?.[key]?.[lang] || key).replace(/\{(\w+)\}/g,(_,name)=>String(vars[name] ?? ""));
const sections = {
 dash:["Dashboard","Overview of registered ONTs and ACS activity."],
 devs:["Devices","Search, browse and inspect registered equipment."],
 model:["Data model","TR-181 model and generator information."],
 telemetry:["Live telemetry","Recent optical and device measurements."],
 status:["Server status","Inspect the ACS runtime status."],
 backup:["Backup & restore","Manage the legacy SQLite backup file."],
 addont:["Add ONT","Register a device and configure network settings."],
};
let view="dash", devicesData=[], telemetryData=[], lastStatus=null, detailData=null, selected=null;
let page=0, sortMode=0, loaded=false, telemetryLoaded=false, lastRefresh=null, errors=[], refreshBusy=false, ratesBusy=false, rateData=null, detailBusy=null;
const pageSize=25;
const staticTexts = [];
const walker = document.createTreeWalker(document.body,NodeFilter.SHOW_TEXT);
while(walker.nextNode()){
 const n=walker.currentNode, key=n.textContent.trim();
 if(key && !n.parentElement.closest("svg,script,style")) staticTexts.push([n,key,n.textContent.match(/^\s*/)[0],n.textContent.match(/\s*$/)[0]]);
}
const staticAttrs=[];
for(const el of by("[aria-label],[placeholder],[title]")) for(const attr of ["aria-label","placeholder","title"]) if(el.hasAttribute(attr)) staticAttrs.push([el,attr,el.getAttribute(attr)]);
function setLanguage(next){
 if(!(next in locale)) return;
 lang=next; document.documentElement.lang=lang; $("languageSelect").value=lang;
 try {localStorage.setItem("modern-acs-language",lang)} catch {}
 for(const [n,key,left,right] of staticTexts) if(n.isConnected)n.textContent=left+t(key)+right;
 for(const [el,attr,key] of staticAttrs) if(el.isConnected) el.setAttribute(attr,t(key));
 document.title=t("Modern:ACS | Network workspace");
 renderHeading(); renderStatus(); renderDevices(); renderTelemetry(); renderRates(); renderConnection(); renderDetail(); renderModelBrowser();
}
function renderHeading(){ $("pageTitle").textContent=t(sections[view][0]); $("pageDescription").textContent=t(sections[view][1]); }
function showView(id, fromHash=false){
 if(!(id in sections)) id="dash";
 view=id;
 if(!fromHash && location.hash!=="#"+id) history.replaceState(null,"","#"+id);
 for(const sec of by(".view")) sec.hidden=sec.id!==id;
 for(const b of by(".nav-button")){const active=b.dataset.view===id; b.classList.toggle("active",active); if(active)b.setAttribute("aria-current","page");else b.removeAttribute("aria-current")}
 renderHeading(); closeDrawer();
}
function closeDrawer(){ $("sidebar").classList.remove("open"); $("drawerOverlay").hidden=true; $("menuToggle").setAttribute("aria-expanded","false"); $("menuToggle").setAttribute("aria-label",t("Open navigation")); }
function openDrawer(){ $("sidebar").classList.add("open"); $("drawerOverlay").hidden=false; $("menuToggle").setAttribute("aria-expanded","true"); $("menuToggle").setAttribute("aria-label",t("Close navigation")); by(".nav-button")[0].focus(); }
for(const b of by("[data-view]")) b.addEventListener("click",()=>showView(b.dataset.view));
window.addEventListener("hashchange",()=>showView(location.hash.slice(1),true));
$("menuToggle").addEventListener("click",()=> $("sidebar").classList.contains("open")?closeDrawer():openDrawer());
$("drawerOverlay").addEventListener("click",closeDrawer);
document.addEventListener("keydown",e=>{if(e.key==="Escape"&&$("sidebar").classList.contains("open")){closeDrawer();$("menuToggle").focus()}});
$("languageSelect").addEventListener("change",e=>setLanguage(e.target.value));
const number = v => typeof v==="number"&&Number.isFinite(v)?new Intl.NumberFormat(locale[lang],{maximumFractionDigits:2}).format(v):v==null?"—":String(v);
const time = v => Number.isFinite(v)&&v>0?new Date(v*1000).toLocaleString(locale[lang],{month:"short",day:"numeric",hour:"2-digit",minute:"2-digit",second:"2-digit"}):"—";
function fmtUptime(s){if(!Number.isFinite(s))return "—";const d=Math.floor(s/86400),h=Math.floor(s%86400/3600),m=Math.floor(s%3600/60);return (d?d+"d ":"")+h+"h "+m+"m "+Math.floor(s%60)+"s"}
function set(id,val){$(id).textContent=val??"—"}
function el(tag, text, cls){const n=document.createElement(tag);if(text!=null)n.textContent=String(text);if(cls)n.className=cls;return n}
function td(tr,value){const cell=el("td",value);tr.append(cell);return cell}
function empty(body,cols,msg){const row=el("tr"),cell=el("td",t(msg),"empty");cell.colSpan=cols;row.append(cell);body.replaceChildren(row)}
function icon(name){const svg=document.createElementNS("http://www.w3.org/2000/svg","svg"),use=document.createElementNS(svg.namespaceURI,"use");use.setAttribute("href","#i-"+name);svg.setAttribute("aria-hidden","true");svg.append(use);return svg}
function deviceLink(id){const b=el("button",null,"table-link");b.type="button";b.append(icon("device"),document.createTextNode(String(id)));b.addEventListener("click",()=>{showView("devs");selectDevice(String(id))});return b}
function contactBadge(d){const recent=Number.isFinite(d.last_seen)&&Date.now()/1000-d.last_seen<300&&d.last_seen>0;const b=el("span",null,"badge"+(recent?"":" stale"));b.append(el("span",null,"dot"),document.createTextNode(t(recent?"Recent":"Stale")));b.title=t("Contact in last five minutes; not a connectivity test.");return b}
function renderStatus(){if(!lastStatus)return;const s=lastStatus;for(const [id,key] of [["devices","devices"],["navDevices","devices"],["ok","ok"],["errors","errors"],["rejected","rejected"],["dashParams","params"],["codecVersion","codec"]])set(id,number(s[key]));set("uptime",fmtUptime(s.uptime_s));set("dashModel",s.model);set("lib",s.lib);set("modelName",s.model);set("modelParams",t("{n} parameters",{n:number(s.params)}));set("raw",JSON.stringify(s,null,2))}
function renderDevices(){
 const body=$("devrows"),recent=$("recentRows"),q=$("deviceSearch").value.trim().toLocaleLowerCase();
 const filtered=devicesData.filter(d=>String(d.id??"").toLocaleLowerCase().includes(q));
 if(sortMode) filtered.sort((a,b)=>sortMode*String(a.id).localeCompare(String(b.id),locale[lang])); else filtered.sort((a,b)=>(b.last_seen??0)-(a.last_seen??0));
 const maxPage=Math.max(0,Math.ceil(filtered.length/pageSize)-1);page=Math.min(page,maxPage);
 if(!loaded){empty(body,5,"Loading devices…");empty(recent,3,"Loading devices…");return}
 set("deviceCount",t("{shown} of {total} devices",{shown:number(filtered.length),total:number(devicesData.length)}));
 body.replaceChildren();
 if(!filtered.length)empty(body,5,q?"No matching devices.":"No registered devices yet.");
 for(const d of filtered.slice(page*pageSize,page*pageSize+pageSize)){
   const row=el("tr");td(row,"").append(deviceLink(d.id));td(row,"").append(contactBadge(d));td(row,number(d.sessions));td(row,number(d.queue));td(row,time(d.last_seen));body.append(row);
 }
 const from=filtered.length?page*pageSize+1:0,to=Math.min(filtered.length,(page+1)*pageSize);
 set("pageInfo",t("{from}–{to} of {total}",{from:number(from),to:number(to),total:number(filtered.length)}));$("prevPage").disabled=page===0;$("nextPage").disabled=page>=maxPage;
 recent.replaceChildren();const latest=[...devicesData].sort((a,b)=>(b.last_seen??0)-(a.last_seen??0)).slice(0,6);
 if(!latest.length)empty(recent,3,"No registered devices yet.");
 for(const d of latest){const row=el("tr");td(row,"").append(deviceLink(d.id));td(row,time(d.last_seen));td(row,number(d.sessions));recent.append(row)}
}
$("deviceSearch").addEventListener("input",()=>{page=0;showView("devs");renderDevices()});
$("prevPage").addEventListener("click",()=>{page--;renderDevices()});$("nextPage").addEventListener("click",()=>{page++;renderDevices()});
$("sortId").addEventListener("click",()=>{sortMode=sortMode===1?-1:1;page=0;set("sortDirection",sortMode===1?"↑":"↓");renderDevices()});
function renderTelemetry(){
 if(!telemetryLoaded){empty($("telrows"),3,"Loading samples…");return}
 const body=$("telrows");body.replaceChildren();set("telCount",number(telemetryData.length));
 for(const sample of telemetryData){const row=el("tr");td(row,sample.device);td(row,sample.param);td(row,number(sample.value));body.append(row)}
 if(!telemetryData.length)empty(body,3,"No telemetry samples yet.");
 for(const [id,param] of [["avgRssi","rssi_dbm"],["avgTemp","temp_c"]]){
  const values=telemetryData.filter(s=>s.param===param&&typeof s.value==="number"&&Number.isFinite(s.value)).map(s=>s.value);
  set(id,values.length?number(values.reduce((a,b)=>a+b,0)/values.length):"—");
 }
}
function renderRates(){for(const [id,key] of [["rateSecond","last_second"],["rateMinute","last_minute"],["rateTotal","total"]])set(id,rateData?number(rateData[key]):"—")}
function renderConnection(){
 const state=errors.length?"offline":lastRefresh?"online":"pending";
 $("connection").className="connection "+state;set("connectionText",t(state==="online"?"Connected":state==="offline"?"Partial / offline":"Connecting"));
 set("lastUpdated",lastRefresh?t("Updated {time}",{time:lastRefresh.toLocaleTimeString(locale[lang])}):t("Not yet refreshed"));
 $("errorBanner").hidden=!errors.length;set("errorBanner",errors.length?t("Some data could not be refreshed: {sources}",{sources:errors.map(tk=>t(tk)).join(", ")}):"");
}
async function request(path, options={}){const res=await fetch(path,{cache:"no-store",signal:AbortSignal.timeout(8000),...options});if(!res.ok)throw new Error(await res.text()||"HTTP "+res.status);return res}
async function json(path){return (await request(path)).json()}
async function refresh(){
 if(refreshBusy)return;refreshBusy=true;$("refreshButton").disabled=true;
 try{
  const result=await Promise.allSettled([json("/api/status"),json("/api/devices"),json("/api/telemetry")]);
  errors=[];let devicesChanged=false,telemetryChanged=false;
  for(const [i,name] of [[0,"Server status"],[1,"Devices"],[2,"Live telemetry"]]){
    if(result[i].status!=="fulfilled"){errors.push(name);continue}
    const v=result[i].value;
    if(i===0&&v&&typeof v==="object")lastStatus=v;
    else if(i===1&&Array.isArray(v)){devicesChanged=!loaded||JSON.stringify(devicesData)!==JSON.stringify(v);devicesData=v;loaded=true}
    else if(i===2&&Array.isArray(v)){telemetryChanged=!telemetryLoaded||JSON.stringify(telemetryData)!==JSON.stringify(v);telemetryData=v;telemetryLoaded=true}
    else errors.push(name)
  }
  if(result.some(r=>r.status==="fulfilled"))lastRefresh=new Date();
  renderStatus();if(devicesChanged)renderDevices();if(telemetryChanged)renderTelemetry();renderConnection();
  if(selected!==null)refreshDetail(selected);
 }finally{refreshBusy=false;$("refreshButton").disabled=false}
}
async function refreshRates(){if(ratesBusy)return;ratesBusy=true;try{const v=await json("/api/field-rate");rateData=v&&typeof v.total==="number"?v:null}catch{rateData=null}finally{ratesBusy=false;renderRates()}}
$("refreshButton").addEventListener("click",()=>{refresh();refreshRates()});
let detailSeq=0;
function selectDevice(id){selected=id;detailSeq++;detailData=null;$("devdetail").hidden=false;renderDetail();refreshDetail(id);openModelBrowser(id);$("devdetail").scrollIntoView({block:"nearest",behavior:"smooth"})}
$("closeDetail").addEventListener("click",()=>{selected=null;detailSeq++;detailData=null;closeModelBrowser();$("devdetail").hidden=true});
function renderDetail(){
 if(selected===null)return;set("detailId",selected);const k=$("keyRows"),r=$("detailTelRows");k.replaceChildren();r.replaceChildren();
 if(!detailData){empty(k,2,"Loading data…");empty(r,2,"Loading data…");set("detailError","");return}
 set("detailError",detailData.failed?t("Some device details could not be refreshed."):"");
 for(const [body,rows] of [[k,detailData.keys],[r,detailData.telemetry]]){if(!rows.length)empty(body,2,"No values reported.");for(const v of rows){const row=el("tr");td(row,v.param);td(row,typeof v.value==="number"?number(v.value):v.value);body.append(row)}}
}
async function refreshDetail(id){
 const seq=detailSeq;if(detailBusy===seq)return;detailBusy=seq;
 try{
  const q=encodeURIComponent(id);
  const [k,v]=await Promise.allSettled([json("/api/key-params?device="+q),json("/api/device-telemetry?device="+q)]);
  if(selected!==id||seq!==detailSeq)return;
  const keys=k.status==="fulfilled"&&Array.isArray(k.value)?k.value:[],samples=v.status==="fulfilled"&&Array.isArray(v.value)?v.value:[];
  const latest=new Map();for(const s of samples)if(!latest.has(s.param))latest.set(s.param,s);
  detailData={keys,telemetry:[...latest.values()],failed:k.status!=="fulfilled"||v.status!=="fulfilled"};renderDetail();
 }finally{if(detailBusy===seq)detailBusy=null}
}
function message(id,text,failed=false){$(id).classList.toggle("fail",failed);set(id,text)}
$("ontForm").addEventListener("submit",async e=>{
 e.preventDefault();const btn=$("addButton");btn.disabled=true;message("addMsg",t("Saving…"));
 const body={serial:$("fSerial").value,lan_ip:$("fLanIp").value,lan_mask:$("fLanMask").value,dhcp:$("fDhcp").checked,wan_mode:$("fWanMode").value,wan_vlan:Number($("fWanVlan").value),lan_vlan:Number($("fLanVlan").value),pppoe_user:$("fPppoe").value};
 try{await request("/api/ont",{method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify(body)});message("addMsg",t("Device added."));refresh()}catch(e){message("addMsg",t("Request failed: {error}",{error:e.message}),true)}finally{btn.disabled=false}
});
$("restoreForm").addEventListener("submit",async e=>{
 e.preventDefault();const f=$("restoreFile").files[0];if(!f)return;
 if(!confirm(t("Stage this backup for restore? It will require a server restart.")))return;
 const btn=$("restoreButton");btn.disabled=true;message("restoreMsg",t("Uploading…"));
 try{await request("/api/restore",{method:"POST",body:await f.arrayBuffer()});message("restoreMsg",t("Backup staged. Restart required."))}catch(e){message("restoreMsg",t("Request failed: {error}",{error:e.message}),true)}finally{btn.disabled=false}
});
// Read-only grouped TR-181 explorer. Separate from 5-second device polling.
let modelPrefix="Device.", modelQ="", modelOffset=0, modelGroupOffset=0, modelResult=null, modelRequest=0, modelAbort=null, modelLoading=false, modelFailure=false, modelDebounce=null;
const modelLimit=50;
function openModelBrowser(id){
 clearTimeout(modelDebounce);modelPrefix="Device.";modelQ="";modelOffset=0;modelGroupOffset=0;modelResult=null;modelFailure=false;$("modelSearch").value="";
 loadModelBrowser(id);
}
function closeModelBrowser(){clearTimeout(modelDebounce);modelRequest++;modelAbort?.abort();modelResult=null;modelLoading=false;modelFailure=false}
function navigateModel(prefix){clearTimeout(modelDebounce);modelQ=$("modelSearch").value.trim();modelPrefix=prefix;modelOffset=0;modelGroupOffset=0;loadModelBrowser(selected)}
function renderModelBrowser(){
 if(selected===null)return;
 const crumbs=$("modelBreadcrumbs");crumbs.replaceChildren();
 const crumb=(label,prefix)=>{const b=el("button",label,"model-crumb");b.type="button";b.addEventListener("click",()=>navigateModel(prefix));if(prefix===modelPrefix)b.setAttribute("aria-current","page");return b};
 crumbs.append(crumb(t("All fields"),""));
 let path="";for(const part of modelPrefix.split(".").filter(Boolean)){path+=part+".";crumbs.append(el("span","›","crumb-sep"),crumb(part,path))}
 const groups=$("modelGroups"),rows=$("modelFieldRows");
 groups.replaceChildren();rows.replaceChildren();
 $("modelRefresh").disabled=modelLoading;
 set("modelMessage",modelLoading?t("Loading data…"):modelFailure?t("Model data could not be loaded."):"");
 $("modelMessage").classList.toggle("fail",modelFailure);
 if(!modelResult){
   groups.append(el("p",t(modelLoading?"Loading data…":modelFailure?"Model data could not be loaded.":"No object groups."),"empty"));
   empty(rows,2,modelLoading?"Loading data…":modelFailure?"Model data could not be loaded.":"No values reported.");
   for(const id of ["modelGroupCount","modelFieldCount","modelGroupPage","modelFieldPage"])set(id,"—");
   for(const id of ["prevGroups","nextGroups","prevFields","nextFields"])$(id).disabled=true;
   return;
 }
 const r=modelResult;
 set("modelGroupCount",t("{n} object groups",{n:number(r.group_total)}));
 set("modelFieldCount",t("{n} fields",{n:number(r.field_total)}));
 for(const g of r.groups){const b=el("button",null,"model-group");b.type="button";b.append(icon("model"));const label=el("span",null,"model-group-label");label.append(el("strong",g.name),el("small",t("{n} fields",{n:number(g.count)})));b.append(label,icon("arrow"));b.addEventListener("click",()=>navigateModel(g.prefix));groups.append(b)}
 if(!r.groups.length)groups.append(el("p",t("No object groups."),"empty"));
 for(const f of r.fields){const row=el("tr");const pathCell=td(row,f.path);pathCell.classList.add("parameter-path");let value;
   if(f.redacted)value=t("Hidden (sensitive)");
   else if(f.value==null)value=t("Unknown value");
   else if(f.value==="")value=t("Empty value");
   else value=f.value+(f.truncated?" … ["+t("Truncated")+"]":"");
   const cell=td(row,value);cell.classList.add("parameter-value");if(f.redacted||f.value==null||f.value==="")cell.classList.add("muted");rows.append(row);
 }
 if(!r.fields.length)empty(rows,2,modelQ?"No matching fields.":"No fields directly in this group.");
 const pageLabel=(offset,total)=>t("{from}–{to} of {total}",{from:number(total?offset+1:0),to:number(Math.min(total,offset+modelLimit)),total:number(total)});
 set("modelGroupPage",pageLabel(modelGroupOffset,r.group_total));set("modelFieldPage",pageLabel(modelOffset,r.field_total));
 $("prevGroups").disabled=modelLoading||modelGroupOffset===0;$("nextGroups").disabled=modelLoading||modelGroupOffset+modelLimit>=r.group_total;
 $("prevFields").disabled=modelLoading||modelOffset===0;$("nextFields").disabled=modelLoading||modelOffset+modelLimit>=r.field_total;
}
async function loadModelBrowser(id){
 if(id===null)return;const seq=++modelRequest;modelAbort?.abort();const controller=new AbortController();modelAbort=controller;
 modelLoading=true;modelFailure=false;modelResult=null;renderModelBrowser();
 const params=new URLSearchParams({device:id,prefix:modelPrefix,q:modelQ,limit:String(modelLimit),offset:String(modelOffset),group_offset:String(modelGroupOffset)});
 const timer=setTimeout(()=>controller.abort(),8000);
 try{
   const response=await request("/api/device-model?"+params,{signal:controller.signal});
   const data=await response.json();
   if(seq!==modelRequest||id!==selected)return;
   if(!Array.isArray(data.groups)||!Array.isArray(data.fields)||!Number.isFinite(data.group_total)||!Number.isFinite(data.field_total))throw new Error("invalid response");
   modelResult=data;
 }catch{if(seq===modelRequest&&id===selected)modelFailure=true}
 finally{clearTimeout(timer);if(seq===modelRequest&&id===selected){modelLoading=false;renderModelBrowser()}}
}
$("modelSearch").addEventListener("input",()=>{clearTimeout(modelDebounce);modelDebounce=setTimeout(()=>{modelQ=$("modelSearch").value.trim();modelOffset=0;modelGroupOffset=0;loadModelBrowser(selected)},250)});
$("modelRefresh").addEventListener("click",()=>loadModelBrowser(selected));
$("prevGroups").addEventListener("click",()=>{modelGroupOffset=Math.max(0,modelGroupOffset-modelLimit);loadModelBrowser(selected)});
$("nextGroups").addEventListener("click",()=>{modelGroupOffset+=modelLimit;loadModelBrowser(selected)});
$("prevFields").addEventListener("click",()=>{modelOffset=Math.max(0,modelOffset-modelLimit);loadModelBrowser(selected)});
$("nextFields").addEventListener("click",()=>{modelOffset+=modelLimit;loadModelBrowser(selected)});
showView(location.hash.slice(1)||"dash",true);setLanguage(lang);refresh();refreshRates();
setInterval(refresh,5000);setInterval(refreshRates,1000);
