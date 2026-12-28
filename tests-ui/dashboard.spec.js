const {test, expect} = require("@playwright/test");
const now = Math.floor(Date.now()/1000);
const serial="27A71C-ONT-1B3EF291BF16";
const unsafeId="<img src=x onerror=alert(1)>";
async function mock(page, options={}){
  const calls=[];
  await page.route("**/api/**",async route=>{
    const url=new URL(route.request().url()),path=url.pathname;
    calls.push({path,method:route.request().method(),body:route.request().postData()});
    const rows=[{id:serial,last_seen:now,sessions:23,queue:1},{id:unsafeId,last_seen:now-600,sessions:1,queue:0}];
    const byPath={
      "/api/status":{lib:"0.2.0",codec:1,model:"Device:2.14",params:3832,ok:24,errors:1,rejected:2,devices:2,uptime_s:1234},
      "/api/devices":rows,
      "/api/telemetry":[{device:serial,param:"rssi_dbm",value:-21.5},{device:serial,param:"temp_c",value:48}],
      "/api/field-rate":{last_second:123,last_minute:4567,total:98765},
      "/api/key-params":[{param:"Device.DeviceInfo.Manufacturer",value:"<script>alert(1)</script>"}],
      "/api/device-telemetry":[{param:"rssi_dbm",value:-21.5},{param:"rssi_dbm",value:-20}],
      "/api/ont":{added:serial,settings:7},
      "/api/restore":{restored_bytes:20,note:"restart"},
    };
    if(options.fail && path===options.fail)return route.fulfill({status:503,body:"test unavailable"});
    if(path==="/api/device-model"){
      const device=url.searchParams.get("device"),prefix=url.searchParams.get("prefix")||"",search=url.searchParams.get("q")||"";
      const limit=Number(url.searchParams.get("limit")||50),offset=Number(url.searchParams.get("offset")||0),groupOffset=Number(url.searchParams.get("group_offset")||0);
      const samples=device===serial?[
        {path:"Device.DeviceInfo.Manufacturer",value:"<script>alert(1)</script>",redacted:false,truncated:false},
        {path:"Device.DeviceInfo.Empty",value:"",redacted:false,truncated:false},
        {path:"Device.DeviceInfo.Unknown",value:null,redacted:false,truncated:false},
        {path:"Device.WiFi.AccessPoint.1.Security.KeyPassphrase",value:null,redacted:true,truncated:false},
        ...Array.from({length:52},(_,i)=>({path:"Device.WiFi.Radio."+String(i+1).padStart(2,"0")+".Channel",value:String(i+1),redacted:false,truncated:false}))
      ]:[];
      const matched=samples.filter(f=>f.path.startsWith(prefix)&&f.path.toLowerCase().includes(search.toLowerCase()));
      const groupMap=new Map();for(const f of matched){const rest=f.path.slice(prefix.length),i=rest.indexOf(".");if(i>0){const name=rest.slice(0,i);groupMap.set(name,(groupMap.get(name)||0)+1)}}
      const groups=[...groupMap].sort(([a],[b])=>a.localeCompare(b)).map(([name,count])=>({name,prefix:prefix+name+".",count}));
      const fields=matched.filter(f=>search||!f.path.slice(prefix.length).includes(".")).sort((a,b)=>a.path.localeCompare(b.path));
      return route.fulfill({json:{device,prefix,search,limit,offset,group_offset:groupOffset,group_total:groups.length,field_total:fields.length,groups:groups.slice(groupOffset,groupOffset+limit),fields:fields.slice(offset,offset+limit)}});
    }
    if(path==="/api/backup")return route.fulfill({status:200,headers:{"content-type":"application/octet-stream","content-disposition":"attachment; filename=demo.db"},body:"SQLite format 3"});
    if(!(path in byPath))return route.fulfill({status:404});
    return route.fulfill({json:byPath[path]});
  });
  return calls;
}
test("desktop dashboard, rate counters, safe device search and details",async({page})=>{
  const errors=[];page.on("pageerror",e=>errors.push(String(e)));
  await mock(page);await page.setViewportSize({width:1280,height:850});await page.goto("/");
  await expect(page.locator("#devices")).toHaveText("2");
  await expect(page.locator("#rateSecond")).toHaveText("123");
  await expect(page.locator("#rateMinute")).toHaveText("4,567");
  await expect(page.locator("#rateTotal")).toHaveText("98,765");
  await page.locator("#deviceSearch").fill("27A71C");
  await expect(page.locator("#pageTitle")).toHaveText("Devices");
  await expect(page.locator("#deviceCount")).toHaveText("1 of 2 devices");
  await page.locator("#devrows").getByRole("button",{name:serial}).press("Enter");
  await expect(page.locator("#detailId")).toHaveText(serial);
  await expect(page.locator("#keyRows")).toContainText("<script>alert(1)</script>");
  await expect(page.locator("#keyRows script")).toHaveCount(0);
  await expect(page.locator("#detailTelRows")).toContainText("-21.5");
  await page.locator("#deviceSearch").fill("");
  await expect(page.locator("#devrows")).toContainText(unsafeId);
  await expect(page.locator("#devrows img")).toHaveCount(0);
  await page.locator("#closeDetail").press("Enter");await expect(page.locator("#devdetail")).toBeHidden();
  expect(errors).toEqual([]);
});
test("five languages, locale format, persistence and preserved protocol values",async({page})=>{
  await mock(page);await page.goto("/");
  const languages=[["pl","Panel główny"],["de","Übersicht"],["zh-CN","仪表盘"],["es","Panel principal"],["en","Dashboard"]];
  for(const [lang,title] of languages){await page.locator("#languageSelect").selectOption(lang);await expect(page.locator("#pageTitle")).toHaveText(title);await expect(page.locator("html")).toHaveAttribute("lang",lang)}
  await page.locator("#languageSelect").selectOption("pl");await page.reload();await expect(page.locator("#pageTitle")).toHaveText("Panel główny");
  await expect(page.locator(".rate-panel h2")).toHaveText("Przepustowość pól modelu");
  await page.locator(".new-button").press("Enter");await expect(page.locator("#pageTitle")).toHaveText("Dodaj ONT");
  await page.locator("#fWanMode").selectOption("Static");await expect(page.locator("#fWanMode")).toHaveValue("Static");
});
test("mobile navigation and no horizontal page overflow",async({page})=>{
  await mock(page);await page.setViewportSize({width:390,height:844});await page.goto("/");
  await expect(page.locator("#devices")).toHaveText("2");
  await page.locator("#menuToggle").press("Enter");await expect(page.locator("#sidebar")).toBeVisible();
  await page.locator("#nav [data-view=telemetry]").press("Enter");
  await expect(page.locator("#sidebar")).toBeHidden();await expect(page.locator("#pageTitle")).toHaveText("Live telemetry");
  await expect(page.locator("#telrows")).toContainText("rssi_dbm");
  await page.locator("#deviceSearch").fill("27A");await expect(page.locator("#deviceTable")).toBeVisible();
  expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await page.locator("#languageSelect").selectOption("de");expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
});
test("backup and add flows, status/model pages, all writes mocked",async({page})=>{
  const calls=await mock(page);await page.goto("/");
  await page.locator("#nav [data-view=model]").press("Enter");await expect(page.locator("#modelName")).toHaveText("Device:2.14");
  await page.locator("#nav [data-view=status]").press("Enter");await expect(page.locator("#raw")).toContainText('"params": 3832');
  await page.locator(".new-button").press("Enter");await page.locator("#fSerial").fill(serial);
  await page.locator("#fWanMode").selectOption("Static");await page.locator("#addButton").press("Enter");await expect(page.locator("#addMsg")).toHaveText("Device added.");
  const post=calls.find(c=>c.path==="/api/ont");expect(JSON.parse(post.body)).toMatchObject({serial,wan_mode:"Static",dhcp:true,wan_vlan:35});
  await page.locator("#nav [data-view=backup]").press("Enter");
  const download=page.waitForEvent("download");await page.getByRole("link",{name:"Download .db"}).press("Enter");expect((await download).suggestedFilename()).toBe("demo.db");
  await page.locator("#restoreFile").setInputFiles({name:"demo.db",mimeType:"application/octet-stream",buffer:Buffer.from("SQLite format 3\0demo")});
  page.once("dialog",d=>d.accept());await page.locator("#restoreButton").press("Enter");await expect(page.locator("#restoreMsg")).toContainText("Backup staged");
  expect(calls.some(c=>c.path==="/api/restore"&&c.method==="POST")).toBeTruthy();
});
test("partial endpoint failure remains visible without breaking working endpoints",async({page})=>{
  await mock(page,{fail:"/api/telemetry"});await page.goto("/");
  await expect(page.locator("#devices")).toHaveText("2");await expect(page.locator("#errorBanner")).toContainText("Live telemetry");
  await expect(page.locator("#rateTotal")).toHaveText("98,765");
});

test("grouped ONT model browser: nested groups, pages, search, redaction and locale",async({page})=>{
  const calls=await mock(page);await page.setViewportSize({width:390,height:844});await page.goto("/");
  await page.locator("#deviceSearch").fill("27A71C");
  await page.locator("#devrows").getByRole("button",{name:serial}).press("Enter");
  await expect(page.locator("#modelGroupCount")).toHaveText("2 object groups");
  await expect(page.locator("#modelBreadcrumbs")).toContainText("Device");
  await page.locator("#modelGroups").getByRole("button",{name:/WiFi/}).press("Enter");
  await expect(page.locator("#modelBreadcrumbs")).toContainText("WiFi");
  await page.locator("#modelGroups").getByRole("button",{name:/Radio/}).press("Enter");
  await expect(page.locator("#modelGroupCount")).toHaveText("52 object groups");
  await expect(page.locator("#modelGroups .model-group")).toHaveCount(50);
  await page.locator("#nextGroups").press("Enter");
  await expect(page.locator("#modelGroups .model-group")).toHaveCount(2);
  await page.locator("#modelGroups").getByRole("button",{name:/51/}).press("Enter");
  await expect(page.locator("#modelFieldRows")).toContainText("Device.WiFi.Radio.51.Channel");
  await expect(page.locator("#modelFieldRows")).toContainText("51");
  await page.locator("#modelBreadcrumbs").getByRole("button",{name:"Device",exact:true}).press("Enter");
  await page.locator("#modelSearch").fill("channel");
  await expect(page.locator("#modelFieldCount")).toHaveText("52 fields");
  await expect(page.locator("#modelFieldRows tr")).toHaveCount(50);
  await page.locator("#nextFields").press("Enter");
  await expect(page.locator("#modelFieldRows tr")).toHaveCount(2);
  await page.locator("#modelSearch").fill("KeyPassphrase");
  await expect(page.locator("#modelFieldRows")).toContainText("Hidden (sensitive)");
  await page.locator("#modelSearch").fill("manufacturer");
  await expect(page.locator("#modelFieldRows")).toContainText("<script>alert(1)</script>");
  await expect(page.locator("#modelFieldRows script")).toHaveCount(0);
  await page.locator("#modelSearch").fill("Empty");await expect(page.locator("#modelFieldRows")).toContainText("Empty value");
  await page.locator("#modelSearch").fill("Unknown");await expect(page.locator("#modelFieldRows")).toContainText("Unknown value");
  await page.locator("#languageSelect").selectOption("pl");
  await expect(page.locator("#modelExplorer h2")).toHaveText("Przeglądarka pól modelu");
  await expect(page.locator("#modelFieldRows")).toContainText("Nieznana wartość");
  expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  expect(calls.filter(c=>c.path==="/api/device-model").every(c=>c.method==="GET")).toBeTruthy();
});
