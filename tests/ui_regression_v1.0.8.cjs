// FoXray Gateway v1.0.8 — production bundle, synthetic API, no live server.
const fs=require("node:fs"),path=require("node:path"),assert=require("node:assert/strict");
const {chromium}=require("playwright");
const dist=path.resolve("frontend/dist");
assert(fs.existsSync(path.join(dist,"index.html")),"Build the production frontend first");
fs.mkdirSync("output/playwright",{recursive:true});
const state={version:'1.0.8',backend:'Go',frontend:'React',read_only:true,config:{enabled:false,mode:'manual',selected:'',interval:60,timeout:3,failures:3,hold:60,improvement:10,confirmations:2,route_profile:'gfw',capture_host:false,capture_lan:false,score_metrics:[],score_weights:{},bypass_ips:[],endpoints:[],rule_sets:[],custom_rules:[],default_dns:[],private_dns:[]},nodes:[],native:{nodes:[],subscriptions:[]},scores:[],state:{active:'',applied:false,last_switch:0,history:{}},components:{xray:true,warp:false,wireguard:false,komari:false},manager_settings:{status_refresh_seconds:3600,live_refresh_seconds:3600,presentation:{module_width_percent:100}},icmp_policy:{},proxy:{enabled:false}};
const mime={'.webp':'image/webp','.html':'text/html','.js':'text/javascript','.css':'text/css','.svg':'image/svg+xml','.wasm':'application/wasm'};
const out='output/playwright/ui282-';
let now=Math.floor(Date.now()/1000);
Object.assign(state,{version:'1.0.8',read_only:false,components:{xray:true,warp:true,wireguard:true,komari:false},monitoring_items:{_topology:{dns:{refresh_seconds:5},proxy:{refresh_seconds:5}}}});
Object.assign(state.config,{score_metrics:['latency'],score_weights:{latency:100},route_profile:'gfw',rule_sets:[{id:'default',name:'默认规则集',rules:[]}],active_rule_set:'default'});
const logs=(type,start,count)=>Array.from({length:count},(_,k)=>({id:type+'-'+(start+k),time:now-60*(start+k),level:'info',action:type==='probe'?'probe.latency':'config.update',message:(type==='probe'?'节点检测':'更新管理设置')+(k===1?'失败':'成功')+' · '+(k+start+1),status:k===1?'error':'success',details:{},read:type!=='probe'}));
const stages=['source','entry','rule','upstream','exit'];
const laneData=(dns,n=12)=>{
 let rows=Array.from({length:n},(_,i)=>({id:'row-'+i,time:now-2*i,source:'192.0.2.'+(10+i),entry:'本机入口 '+(i%6+1),domain:'client-'+i+'.example.org',type:'A',protocol:'tcp',destination:'198.51.100.'+(10+i)+':443',rule:'规则 '+(i%5+1),rule_id:'r'+i%5,policy_version:'v1',upstream:'上游 '+(i%3+1),outbound:'出口 '+(i%3+1),exit:'ens18',expected_exit:'ens18',final_action:'direct',result:dns?'NOERROR':'selected',basis:'模拟数据',answer_ips:['203.0.113.'+(i+1)],duration_ms:12.3}));
 const nodes=new Map(),edges=new Map();
 for(let r of rows){
 let last='';[r.source,r.entry,r.rule,dns?r.upstream:r.outbound,r.exit].forEach((label,j)=>{
 const kind=stages[j],id=kind+':'+(j===2?'v1|'+r.rule_id+(dns?'|'+label:''):label);
 if(!nodes.has(id))nodes.set(id,{id,kind,label,count:0});nodes.get(id).count++;
 if(last)edges.set(last+'>'+id,{from:last,to:id,count:1,expected:j===4});last=id;
 })}return {nodes:[...nodes.values()],edges:[...edges.values()],items:rows,total:rows.length,retained:rows.length,page:1,page_size:20,updated:now,coverage:'模拟保留窗口',collection:{state:'ready'}}
};
const fixture=(u,req)=>{
 const p=u.pathname;
 if(p==='/api/management/session')return {authenticated:true,initial:false,username:'demo',mode:'account'};
 if(p==='/api/management/users')return {users:['demo'],current:'demo',mode:'account'};
 if(p==='/api/state')return state;
 if(p==='/api/logs/read-state')return {groups:{}};
 if(p==='/api/monitoring/topology')return {enabled:true,...Object.fromEntries(['dns','proxy'].map(k=>[k,{enabled:true,refresh_seconds:5,capacity:2000,retention_minutes:10}]))};
 if(p.includes('/observations')){let d=laneData(p.includes('/dns/'));return p.endsWith('/observations')?d:d.items[0]}
 if(p==='/api/network/dns/upstreams')return {system_policy:{ready:true},dnsmasq_active:true,dnsmasq_enabled:true};
 if(p==='/api/operations'||p==='/api/detection-logs'){let old=u.searchParams.has('before');return {items:logs(p.includes('detection')?'probe':'op',old?5:0,old?3:5),next:old?'':'older'}}
 if(p.startsWith('/api/operations/'))return logs(p.includes('probe')?'probe':'op',0,1)[0];
 if(p==='/api/warp/host-mode')return {active:false};
 if(p==='/api/bypass')return {manual:[],targets:[]};
 if(p==='/api/wireguard/monitor-policy')return {interval:30,size:56,count:3,timeout:2,enabled:true};
 if(p==='/api/connections')return {total:0,items:[],totals:{},filter_options:{},complete:true};
 if(p==='/api/system')return {current:{time:now,cpu_percent:24.6,cores:2,uptime_seconds:14880,memory_used:2147483648,mounts:[{path:'/',percent:33,total:64424509440,used:21260088115}],memory_total:4294967296,memory_available:2147483648,memory_percent:50,load1:0.36,load5:0.21,load15:0.19,interfaces:[],disks:[],uptime:14880},policy:{}};
 if(p==='/api/system/history')return {complete:true,items:Array.from({length:61},(_,i)=>({time:now-60*(60-i),load1:0.36+0.1*Math.sin(i),memory_percent:50+Math.sin(i/10),cpu_percent:30+12*Math.sin(i),disks:[],interfaces:[]})),start:now-3600,end:now,bucket_seconds:60};
 return {items:[],tasks:[],services:{},modules:[],updates:[],pending:[],plans:[],interfaces:[],routes:[],profiles:[],rules:[],nodes:[],zones:[],targets:[],manual:[],entries:[],available:true,complete:true};
};
const tabKeys={proxy:'proxy.tab',logs:'logs.tab.v301',network:'network.tab',monitoring:'monitor.module.v322',settings:'global-settings.tab',xray:'xray.tab',warp:'warp.tab',wireguard:'wireguard.tab'};
async function checkModal(page,kind) {
 const dialog=page.locator('dialog:visible').last();
 await dialog.waitFor();
 const metrics=await dialog.evaluate(el=>{
   const head=el.querySelector(':scope > .modal-heading'), body=el.querySelector(':scope > .modal-body');
   const rect=x=>x.getBoundingClientRect();
   const blocks=[...body.children].filter(x=>x.offsetHeight && getComputedStyle(x).position!=='absolute');
   const first=blocks[0], last=blocks.at(-1);
   const info=body.querySelector('.modal-note'), grid=body.querySelector('.form-grid');
   const fields=grid?[...grid.querySelectorAll(':scope > .field')]:[];
   return {left:rect(head).left-rect(el).left-1, right:rect(el).right-rect(head).right-1,
     title:getComputedStyle(head.querySelector('h2')).fontSize,
     close:rect(head.querySelector('button')).height,
     top:rect(first).top-rect(head).bottom+body.scrollTop,
     gaps:blocks.slice(1).map((x,i)=>rect(x).top-rect(blocks[i]).bottom),
     overflow:body.scrollWidth-body.clientWidth,
     info:info && [getComputedStyle(info).fontSize,getComputedStyle(info).lineHeight,
       getComputedStyle(info).color,getComputedStyle(el).getPropertyValue('--feedback-info').trim()],
     widths:fields.map(x=>rect(x).width),
     bottom:rect(body).bottom+body.scrollHeight-body.clientHeight-rect(last).bottom-body.scrollTop,
     buttons:[...body.querySelectorAll('.modal-actions > .button')].map(x=>rect(x).height)
   };
 });
 const msg=kind+" "+JSON.stringify(metrics);
 assert.equal(metrics.title,'20px',msg);
 assert.equal(metrics.close,32,msg);
 assert.equal(metrics.left,16,msg);
 assert.equal(metrics.right,16,msg);
 assert(Math.abs(metrics.top-12)<1,msg);
 assert(metrics.gaps.every(x=>Math.abs(x-12)<1),msg);
 assert(metrics.overflow<=1,msg);
 assert(Math.abs(metrics.bottom-16)<1,msg);
 assert(metrics.buttons.every(x=>x===42),msg);
 if(kind==='simulation'){
   assert.deepEqual(metrics.info.slice(0,2),['12px','18px']);
   const color=metrics.info[3].match(/\w\w/g).map(x=>parseInt(x,16));
   assert.equal(metrics.info[2],'rgb('+color.join(', ')+')',msg);
   assert.equal(metrics.widths.length,8);
   assert(Math.max(...metrics.widths)-Math.min(...metrics.widths)<1,msg);
 }
}
async function checkHeadingHelp(panel) {
 const position=await panel.locator('.page-heading h2 > .setting-info').evaluate(async help=>{
  await document.fonts.ready;
  await new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve)));
  const label=help.previousSibling;
  if(label?.nodeType!==Node.TEXT_NODE||!label.textContent.trim())throw Error('缺少说明关联的标题文字');
  const text=document.createRange();
  text.selectNodeContents(label);
  const title=text.getBoundingClientRect(),icon=help.getBoundingClientRect();
  return {label:label.textContent,top:icon.top-title.top,gap:icon.left-title.right};
 });
 assert(Math.abs(position.top)<=1&&Math.abs(position.gap-8)<=1,'说明位置偏移 '+JSON.stringify(position));
}
const wait=ms=>new Promise(r=>setTimeout(r,ms));
const shot=(page,n)=>page.screenshot({path:out+n+'.png',animations:'disabled'});
(async()=>{const browser=await chromium.launch({headless:true});
const open=async(mod,tab,width=1440,height=900,override=null,more={})=>{
const c=await browser.newContext({locale:'zh-CN',timezoneId:'Asia/Shanghai',viewport:{width,height},deviceScaleFactor:1});
const page=await c.newPage();page.setDefaultTimeout(2300);
let errors=[],calls=[],wallpapers=[];
page.on('request',req=>{const p=new URL(req.url()).pathname;if(p.endsWith('.webp'))wallpapers.push(p)});
page.on('pageerror',e=>errors.push(e.stack?.slice(0,280)));
await page.addInitScript(({mod,tab,key,width,more})=>{
 localStorage.setItem('foxray.page',mod);if(tab)localStorage.setItem('foxray.'+key,tab);
 localStorage.setItem('vpm.theme',width===390?'light':'dark');for(let [k,v] of Object.entries(more))localStorage.setItem('foxray.'+k,v);
},{mod,tab,key:tabKeys[mod],width,more});
await page.route('**/*',async route=>{
const req=route.request(),u=new URL(req.url()),p=u.pathname;if(u.host!=='foxray.test')return route.abort();
if(p.startsWith('/api/')){
 calls.push([req.method(),p+u.search]);let result=override?await override(u,req):undefined;
 if(result===undefined)result=fixture(u,req);
 return route.fulfill({contentType:'application/json',status:result?.httpStatus||200,body:JSON.stringify(result)}).catch(()=>{});
}
const f=path.join(dist,p==='/'?'index.html':p.slice(1));
if(!fs.existsSync(f)||!f.startsWith(dist))return route.abort();
return route.fulfill({contentType:mime[path.extname(f)]||'application/octet-stream',body:fs.readFileSync(f)}).catch(()=>{});
});
await page.goto('http://foxray.test/');await page.waitForTimeout(350);
return {c,page,errors,calls,wallpapers,tab:n=>page.getByRole('tab',{name:n,exact:true}),button:n=>page.getByRole('button',{name:n,exact:true}),nav:n=>page.locator('nav[aria-label="功能模块"]').getByRole('button',{name:n,exact:true})};
};
if(process.env.FOXRAY_CACHE_PANEL_ONLY){
 try{
  for(const width of [1440,390]){
   let posted,ops=[];
   const stats={enabled:true,capacity:2048,entries:1,hits:5,lookups:8,stale_hits:0};
   const {page,c,errors,button}=await open("proxy","dns-config",width,900,(u,r)=>{
    if(u.pathname==="/api/network/dns/cache"){
     if(r.method()==="POST"){ops.push(r.postDataJSON());return {removed:1}}
     return {ready:true,direct:stats,proxy:stats,page:1,total:1,items:[{domain:"test.example",type:"A",answer:"192.0.2.1",id:"abc",ttl:119,state:"有效"}]};
    }
    if(u.pathname==="/api/config"){posted=r.postDataJSON();return {ok:true}}
   });
   const panel=page.getByRole("region",{name:"DNS 缓存",exact:true});
   await panel.waitFor();
   await panel.getByText("62.5%").first().waitFor();
   assert(await panel.evaluate(e=>e.scrollWidth<=e.clientWidth+1));
   const field=n=>page.getByLabel(n,{exact:true});
   await field("直连缓存容量（条）").fill("4096");
   await field("直连最小 TTL（秒）").fill("120");
   await field("直连最大 TTL（秒）").fill("60");
   await panel.getByText(/最小 TTL 不能超过最大 TTL/).waitFor();
   assert(await button("全部保存并应用").isDisabled());
   await field("直连最大 TTL（秒）").fill("600");
   await field("代理否定缓存").check();
   await field("代理否定 TTL 上限（秒）").fill("90");
   await button("直连缓存明细").click();
   await field("搜索缓存域名").fill("test");
   await Promise.all([page.waitForRequest(r=>r.url().includes("scope=direct&q=test")),page.locator("dialog").getByRole("button",{name:"搜索",exact:true}).click()]);
   await button("第1行操作").click();
   await page.getByRole("menuitem",{name:"删除",exact:true}).click();
   assert.equal(ops.length,0);
   await button("确认执行").click();
   await page.getByText("已移除 1 条缓存").waitFor();
   await button("清空直连缓存").click();
   await button("确认执行").click();
   await page.getByText("已移除 1 条缓存").waitFor();
   assert.deepEqual(ops,[{scope:"direct",action:"delete",id:"abc"},{scope:"direct",action:"clear"}]);
   await page.keyboard.press("Escape");
   await button("全部保存并应用").click();
   await Promise.all([page.waitForRequest(r=>new URL(r.url()).pathname==="/api/config"&&r.method()==="POST"),button("确认执行").click()]);
   assert.equal(posted.dns_cache.direct.capacity,4096);
   assert.equal(posted.dns_cache.direct.max_ttl,600);
   assert.equal(posted.dns_cache.proxy.negative_ttl,90);
   assert.equal(posted.dns_cache.proxy.capacity,2048);
   assert.deepEqual(errors,[]);
   await c.close();
  }
  const ro=await open("proxy","dns-config",1440,900,u=>u.pathname==="/api/state"?{...state,read_only:true}:undefined);
  assert(await ro.page.getByLabel("直连缓存容量（条）").isDisabled());
  await ro.c.close();
  console.log("DNS cache panel OK");
 }finally{await browser.close()}
 return;
}
if(process.env.FOXRAY_DIRECT_CACHE_ONLY){
 try {
  for(const width of [1440,390]){
   const data=laneData(true,1);
   const row=data.items[0];
   Object.assign(row,{initial_action:"direct",direct_cache_hit:true,upstream:"直连 DNS 缓存",expected_exit:"本地应答",
    exit_basis:"复用有效应答",transport:"udp",rcode:0,answers:["203.0.113.1"],attempts:[]});
   for(const n of data.nodes){
    if(n.kind!=="upstream"&&n.kind!=="exit")continue;
    const old=n.id;
    n.label=n.kind==="upstream"?row.upstream:row.expected_exit;
    n.id=n.kind+":"+n.label;
    for(const edge of data.edges){
     if(edge.from===old)edge.from=n.id;
     if(edge.to===old)edge.to=n.id;
     edge.expected=false;
    }
   }
   const {page,c,errors}=await open("proxy","dns-live",width,900,u=>{
    if(u.pathname.includes("/dns/observations"))return u.pathname.endsWith("/observations")?data:row;
   });
   const hit=page.locator('[data-dns-node="upstream:直连 DNS 缓存"]');
   await hit.waitFor();
   assert.match(await hit.innerText(),/1/);
   await page.locator('.proxy-records-table tbody tr').first().locator('.more-actions-trigger').click();
   await page.getByRole('menuitem',{name:'详情'}).click();
   const dialog=page.getByRole('dialog',{name:'DNS 查询详情'});
   await dialog.getByText("命中直连 DNS 缓存，未请求上游。").waitFor();
   assert.equal(await dialog.getByText("上游尝试",{exact:true}).count(),0);
   assert.equal(await dialog.getByText("预计出口",{exact:true}).count(),0);
   assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth>innerWidth),false);
   assert.deepEqual(errors,[]);
   await c.close();
   console.log("PASS direct DNS cache topology and details",width);
  }
 }finally{await browser.close()}
 return;
}
if(process.env.FOXRAY_DNS_REWRITE_ONLY){
 try {
  for (const width of [1440,390]) {
   let posted,simulated;
   const rule={domain:"files.example.test",ipv4:"10.0.0.5",ipv6:"fd00::5",remark:"文件服务",enabled:true};
   const originalUpstreams=[{suffix:"example.test",servers:["127.0.0.1"],enabled:true,remark:"内网DNS"}];
   const config={...state.config,dns_rewrites:[rule],dns_private_upstreams:originalUpstreams};
   const {page,c,errors,button}=await open("proxy","dns-config",width,900,(u,r)=>{
     if(u.pathname==="/api/state")return {...state,config};
     if(u.pathname==="/api/network/dns/rewrite-check")return {conflicts:{"files.example.test":["/etc/hosts","dnsmasq local"]},incomplete:false};
     if(u.pathname==="/api/rulesets/simulate"){simulated=r.postDataJSON();return {dns:"DNS 改写 · 本地应答 · 10.0.0.5",rule:"默认规则",action:"直连",warnings:[]}}
     if(u.pathname==="/api/config"){posted=r.postDataJSON();Object.assign(config,posted);return {ok:true}}
   });
   const dnsTab=page.getByRole('tab',{name:'DNS配置',exact:true});
   const routeTab=page.getByRole('tab',{name:'分流配置',exact:true});
   if(width===1440){
     const [a,b]=await Promise.all([dnsTab.boundingBox(),routeTab.boundingBox()]);
     assert(a&&b&&a.x<b.x,'DNS配置 should be left of 分流配置');
   }
   assert.equal(await dnsTab.locator('[data-icon="DNSConfigIcon"]').count(),1);
   const panel=page.getByRole('region',{name:'DNS 改写',exact:true});
   await panel.waitFor();
   assert.equal(await panel.locator('[data-icon="DNSConfigIcon"]').count(),1);
   assert.equal(await page.getByLabel('域名指定上游').count(),0);
   const add=panel.getByRole('button',{name:'新增 DNS 规则'});
   const draft=button("加入草稿");
   const field=label=>page.getByLabel("改写"+label,{exact:true});
   const act=name=>panel.getByRole('button',{name:name+"操作",exact:true});
   await panel.scrollIntoViewIfNeeded();
   assert.equal(await panel.locator('.dns-rewrite-warnings, .hint').count(),0);
   const infoBtn=panel.getByRole('button',{name:'DNS 改写说明',exact:true});
   await infoBtn.click();
   await page.locator('.setting-tooltip').getByText(/原配置保持不变/).waitFor();
   await infoBtn.click();

   const menu=label=>page.getByRole("menuitem",{name:label,exact:true});
   const trigger=panel.getByRole('button',{name:'DNS 规则批量操作'});
   assert.equal(await panel.locator('tbody tr').count(),2);
   // Cancelling a destructive action or discarding the draft must not persist changes.
   await act(rule.domain).click();await menu("停用").click();
   await panel.getByText("已停用").waitFor();
   await button("放弃保存").click();
   assert.equal(await panel.getByText("已启用").count(),2);
   await add.click();
   await field("域名").fill("*.example");
   await field("IPv4 地址").fill("192.0.2.8");
   assert(await draft.isDisabled());
   await field("域名").fill("999.2.3.4");
   await page.getByText(/请输入精确域名或/).waitFor();
   await field("域名").fill("Files.Example.test.");
   await page.getByText(/此域名已有本地应答记录/).waitFor();
   assert(await draft.isDisabled());
   await field("域名").fill("*.Relay.Example.test.\nnas.relay.example.test");
   await field("IPv4 地址").fill("300.1.1.1");
   await page.getByText("IPv4 地址无效").waitFor();
   await field("IPv4 地址").fill("192.0.2.10");
   await field("IPv6 地址").fill("fe80::1%en0");
   await page.getByText("IPv6 地址无效").waitFor();
   await field("IPv6 地址").fill("");
   await page.getByLabel("规则备注",{exact:true}).fill("WildcardRelay");
   await draft.click();
   const name="*.relay.example.test";
   const group=panel.locator('.dns-rewrite-domain-list').filter({hasText:name});
   await group.waitFor();
   assert.equal(await group.textContent(),name+"… 2");
   assert((await group.getAttribute('title')).includes("nas.relay.example.test"));
   await act(name).click();await menu("编辑").click();
   await field("IPv6 地址").fill("fd00::3");await draft.click();
   await panel.getByText(/192\.0\.2\.10 \/ fd00::3/).waitFor();
   await act(name).click();await menu("停用").click();
   await panel.getByText("已停用").waitFor();
   // Add a multi-suffix private upstream rule via the unified editor.
   await add.click();
   await page.getByLabel("规则动作类型",{exact:true}).selectOption("upstream");
   await page.getByLabel("指定上游域名后缀",{exact:true}).fill("corp.internal, dev.internal");
   await page.getByLabel("指定上游 DNS 服务器",{exact:true}).fill("10.0.0.53, 10.0.0.54");
   await page.getByLabel("规则备注",{exact:true}).fill("内网解析");
   await draft.click();
   await panel.getByText("corp.internal",{exact:true}).waitFor();
   const upstream=panel.locator('.dns-rewrite-domain-list').filter({hasText:"corp.internal"});
   assert.equal(await upstream.textContent(),"corp.internal… 2");
   assert((await upstream.getAttribute('title')).includes("dev.internal"));
   const search=page.getByLabel("搜索 DNS 规则",{exact:true});
   if(!await search.isVisible())await panel.getByRole("button",{name:"展开搜索"}).click();
   await search.fill("dev.internal");
   assert.equal(await panel.locator('tbody tr').count(),1);
   assert(await upstream.isVisible());
   await search.fill("文件服务");
   assert.equal(await panel.locator('tbody tr').count(),1);
   await search.fill("");await search.press("Escape");
   await button("DNS 规则筛选").click();
   await page.getByRole("listbox",{name:"规则动作筛选"}).getByRole("option",{name:"指定上游",exact:true}).click();
   const done=page.locator('.list-filter-popup .filter-done');
   if(await done.isVisible())await done.click();
   assert.equal(await panel.locator('tbody tr').count(),2);
   await panel.getByRole("button",{name:"重置所有筛选"}).click();
   await button("DNS 规则筛选").click();
   await page.getByRole("combobox",{name:"规则状态筛选"}).click();
   await page.getByRole("listbox",{name:"规则状态筛选"}).getByRole("option",{name:"已停用",exact:true}).click();
   if(await done.isVisible())await done.click();
   assert.equal(await panel.locator('tbody tr').count(),1);
   assert(await act(name).isVisible());
   await panel.getByRole("button",{name:"重置所有筛选"}).click();
   await panel.locator('thead input[type=checkbox]').check();
   await trigger.click();await menu('删除').click();
   await page.locator("dialog").getByText(/4 条规则/).waitFor();
   await page.locator("dialog").getByRole('button',{name:"取消"}).click();
   assert.equal(await panel.locator('tbody tr').count(),4);
   await trigger.click();await menu('启用').click();
   assert.equal(await panel.getByText("已启用").count(),4);
   await act(name).click();await menu("解析测试").click();
   await button('开始模拟').click();
   await page.locator("dialog").getByText(/DNS 改写 · 本地应答/).waitFor();
   assert.equal(simulated.domain,"test.relay.example.test");assert.equal(simulated.draft.dns_rewrites.length,2);
   await page.keyboard.press('Escape');
   await act(rule.domain).click();await menu("删除").click();
   await page.locator("dialog").getByRole("button",{name:"删除",exact:true}).click();
   assert.equal(await panel.locator('tbody tr').count(),3);
   assert.equal(posted,undefined);
   await button('全部保存并应用').click();await Promise.all([page.waitForRequest(r=>new URL(r.url()).pathname==='/api/config'&&r.method()==='POST'),button('确认执行').click()]);
   assert.deepEqual(posted.dns_rewrites,[{domain:name,domains:[name,"nas.relay.example.test"],ipv4:"192.0.2.10",ipv6:"fd00::3",enabled:true,remark:"WildcardRelay"}]);
   assert.deepEqual(posted.dns_private_upstreams,[
     {suffix:"example.test",servers:["127.0.0.1"],enabled:true,remark:"内网DNS"},
     {suffix:"corp.internal",suffixes:["corp.internal","dev.internal"],servers:["10.0.0.53","10.0.0.54"],enabled:true,remark:"内网解析"},
   ]);
   await act(name).click();await menu("解析测试").click();
   await button("带入 DNS 诊断").click();
   const query=page.locator('input[aria-label=DNS诊断域名]');
   await query.waitFor();
   assert.equal(await query.inputValue(),"test.relay.example.test");
   assert.deepEqual(errors,[]);
   console.log('PASS DNS rewrites & unified upstreams',width);
   await c.close();
  }
  {
   const data=laneData(true,1);
   Object.assign(data.items[0],{rule:'DNS 改写',rule_id:'dns-rewrite:client-0.example.org',initial_action:'rewrite',
    final_action:'rewrite',upstream:'未请求上游',expected_exit:'本地应答',rcode:0,answer_ips:[],answers:[],attempts:[]});
   const {page,c,errors}=await open('proxy','dns-live',1440,900,u=>{
    if(u.pathname.includes('/dns/observations'))return u.pathname.endsWith('/observations')?data:data.items[0];
   });
   const row=page.locator('.proxy-records-table tbody tr').first();
   await row.locator('.more-actions-trigger').click();
   await page.getByRole('menuitem',{name:'详情'}).click();
   const dialog=page.getByRole('dialog',{name:'DNS 查询详情'});
   await dialog.getByText(/本地改写，未请求上游/).waitFor();
   await dialog.getByText(/NODATA/).waitFor();
   assert.equal(await dialog.getByText('上游尝试',{exact:true}).count(),0);
   assert.deepEqual(errors,[]);await c.close();
   console.log('PASS DNS rewrite local NODATA details');
  }
  for(const width of [320,360,390,430,768,1440]){
   const rows=Array.from({length:101},(_,i)=>({domain:'node'+i+'.example.test',enabled:true,ipv4:'192.0.2.10',ipv6:'',remark:''}));
   const longName='node0.'+'a'.repeat(60)+'.example.test';
   Object.assign(rows[0],{domain:longName,domains:[longName,...Array.from({length:11},(_,i)=>'alias'+i+'.example.test')]});
   const {page,c,errors,calls}=await open("proxy","dns-config",width,900,u=>{
    if(u.pathname==='/api/state')return {...state,read_only:true,config:{...state.config,dns_rewrites:rows}};
    if(u.pathname==='/api/network/dns/rewrite-check')return {httpStatus:503,error:'unavailable'};
   });
   const panel=page.getByRole('region',{name:'DNS 改写',exact:true});
   assert.equal(await panel.locator('.dns-rewrite-warnings, .hint').count(),0);
   const infoBtn=panel.getByRole('button',{name:'DNS 改写说明',exact:true});
   await infoBtn.click();
   await page.locator('.setting-tooltip').getByText(/本机配置未能完整核对/).waitFor();
   await infoBtn.click();
   assert(await panel.getByRole('button',{name:'新增 DNS 规则'}).isDisabled());
   await panel.getByLabel('每页条数').selectOption('10');
   assert.equal(await panel.locator('tbody tr').count(),10);
   const summary=panel.locator('.dns-rewrite-domain-list');
   assert.equal(await summary.textContent(),longName+'… 12');
   assert.equal((await summary.getAttribute('title')).split('\n').length,12);
   const fits=await summary.evaluate(el=>{
    const first=el.firstElementChild.getBoundingClientRect(), count=el.lastElementChild.getBoundingClientRect();
    const cell=el.closest('td').getBoundingClientRect();
    const actions=el.closest('tr').lastElementChild.getBoundingClientRect();
    return first.width>0 && first.right<=count.left+1 && count.right<=Math.min(cell.right,actions.left) &&
      el.lastElementChild.scrollWidth<=el.lastElementChild.clientWidth && el.offsetHeight<=first.height+1;
   });
   assert(fits,'DNS domain summary must keep the total on one line at '+width);
   await panel.getByRole('button',{name:'下一页'}).click();
   await panel.getByText('node10.example.test',{exact:true}).waitFor();
   const jump=panel.getByLabel('跳转页码');
   if(await jump.isVisible()){await jump.fill('6');await jump.press('Enter')}
   else await panel.getByRole('button',{name:'第 4 页',exact:true}).click();
   await panel.getByText(await jump.isVisible()?'node50.example.test':'node30.example.test',{exact:true}).waitFor();
   await panel.getByRole('button',{name:/^node\d+\.example\.test操作$/}).first().click();
   for(const name of ["编辑","停用","删除"])assert(await page.getByRole('menuitem',{name,exact:true}).isDisabled());
   await page.keyboard.press('Escape');
   const layout=await panel.evaluate(el=>{
    const rect=s=>el.querySelector(s).getBoundingClientRect();
    const pager=el.querySelector('.resource-pagination');
    return {gap:rect('.table-wrap').top-rect('.management-toolbar').bottom,
     space:rect('td[data-column=target] span').left-rect('td[data-column=kind] span').right,
     overflow:Math.max(el.scrollWidth-el.clientWidth,pager.scrollWidth-pager.clientWidth)};
   });
   assert(Math.abs(layout.gap-12)<1&&layout.space>=7&&layout.overflow<=1,width+' '+JSON.stringify(layout));
   assert(!calls.some(([method,path])=>path==='/api/config'&&method==='POST'));
   assert.deepEqual(errors,[]);await c.close();
   console.log('PASS DNS rewrite read-only, pagination and spacing',width);
  }
  {
   const {page,c,calls}=await open('proxy','dns-config',390,900,u=>{
    if(u.pathname==='/api/state')return {...state,config:{...state.config,dns_rewrites:[],dns_private_upstreams:[]}};
   });
   const panel=page.getByRole('region',{name:'DNS 改写',exact:true});
   await panel.getByRole('button',{name:'新增 DNS 规则'}).waitFor();
   assert.equal(await panel.locator('td[data-column=domain]').count(),0);
   assert(!calls.some(([,path])=>path.includes('rewrite-check')));
   await c.close();
  }
 } finally { await browser.close(); }
 return;
}
if(process.env.FOXRAY_TOPOLOGY_ONLY){
 for(const mode of ['proxy','dns','failure','disabled','login','other']){
  let release;
  const gate=new Promise(resolve=>{release=resolve});
  const paced=['proxy','dns','failure'].includes(mode);
  const bg=mode==='dns'?'grid':'gradient';
  const {page,c,calls,errors,wallpapers}=await open(mode==='other'?'logs':'proxy',mode==='other'?'probes':mode==='dns'?'dns-live':'proxy-live',1440,920,async u=>{
    if(mode==='login'&&u.pathname==='/api/management/session')return {authenticated:false,initial:false,mode:'account'};
    if(mode==='disabled'&&u.pathname==='/api/state')return {...state,monitoring_items:{_modules:{live_topology:false}}};
    if(u.pathname.endsWith('/observations')){
      await gate;
      if(mode==='failure')return {httpStatus:503,error:'模拟暂时不可用'};
    }
  },{'page-background':bg});
  const paths=()=>calls.map(x=>x[1].split('?')[0]);
  if(paced){
    await page.locator('.proxy-live-page:visible .proxy-topology-content').getByText('正在读取…').waitFor();
    assert.equal(paths().filter(p=>p.endsWith('/observations')).length,1);
    assert(paths().includes('/api/network/plans'),'pending network plans must not wait');
    assert.deepEqual(wallpapers,[],'wallpaper competed with first topology response');
    assert(!paths().some(p=>['/api/tasks','/api/updates','/api/logs/read-state'].includes(p)));
    await page.evaluate(()=>{
      new MutationObserver((_,observer)=>{
        if(!document.querySelector('.dns-live-links path')&&!document.body.textContent.includes('模拟暂时不可用'))return;
        performance.mark('graph-ready');observer.disconnect();
      }).observe(document.body,{subtree:true,childList:true});
    });
  }else assert(!paths().some(p=>p.endsWith('/observations')));
  release();
  await page.waitForFunction(bg=>document.documentElement.style.getPropertyValue('--page-background-image').includes('/assets/'+bg+'-'),bg);
  assert(wallpapers.every(p=>new RegExp('^/assets/'+bg+'-[a-zA-Z0-9_-]+\\.webp$').test(p)));
  assert(fs.statSync(path.join(dist,wallpapers[0])).size<200000);
  assert.equal(paths().filter(p=>p==='/api/management/session').length,1);
  if(paced){
    assert(await page.evaluate(()=>{
      const mark=performance.getEntriesByName('graph-ready')[0];
      const image=performance.getEntriesByType('resource').find(r=>r.name.endsWith('.webp'));
      return mark&&image&&image.startTime>=mark.startTime;
    }),'expected graph or error before full image');
    assert(['/api/tasks','/api/updates','/api/logs/read-state'].every(p=>paths().includes(p)));
  }
  if(mode==='login')assert.deepEqual(paths(),['/api/management/session']);
  if(mode==='proxy'||mode==='dns')await shot(page,'startup-'+mode);
  assert.deepEqual(errors,[]);await c.close();
 }
 console.log('PASS initial request ordering, previews, hashed backgrounds, error/disabled/login/non-topology');
 for(const width of [1440,768,390]){
  let activeScope='business',service=false;
  const sample=(scope,service=false)=>{
    const sys=scope==='system', all=scope==='all', d=laneData(false,all?2:1);
    const row=d.items[0];
    Object.assign(row,{source:'192.0.2.10:54321',entry:sys?'FoXray / 检测':'WireGuard / wg0',flow_class:sys?'域名解析':'局域网转发',decision:sys?'域名解析':'局域网直连',decision_tone:sys?'neutral':'direct',rule_id:'',rule:'不适用',rule_status:'not_applicable',translated_source:sys?'':'198.51.100.1:44321',outbound:sys?'WARP':'直连',exit:sys?'CloudflareWARP':'lan5',exit_expected:false});
    if(service)Object.assign(row,{source:'10.24.255.2:137',destination:'10.24.255.255:137',protocol:'udp',domain:'',flow_class:'系统服务',result:'observed',entry:'WireGuard / wg-home',rule:'NBNS 名称服务',decision:'NBNS 名称服务',outbound:'局域网广播',exit:'无',basis:'依据 UDP 目标地址、端口和广播或组播范围推断为 NBNS 名称服务，未检查报文内容或客户端进程。'});
    if(all)Object.assign(row,{entry:'Xray / tun',flow_class:'Xray 接管',decision:'P1 · 域名路由',decision_tone:'proxy',outbound:'WARP',exit:'CloudflareWARP',exit_expected:true,
      rule:'P1 · 域名路由',rule_id:'test-1',rule_status:'confirmed',domain_status:'core',domain_basis:'TLS SNI',domain_note:'来自事件时的握手',
      rule_snapshot:{position:4,action:'代理',outbound_tag:'out-warp',conditions:[{field:'domain',label:'目标域名',values:['client-0.example.org'],total:1}]}});
    const labels=['192.0.2.10',row.entry,row.decision,row.outbound,row.exit];
    d.nodes=labels.map((label,i)=>({id:stages[i]+':'+(i===2?'v1|':'')+label,kind:stages[i],label,count:1,tone:i===2?row.decision_tone:'',measured:i===4?1:0,configured:i===4&&all?1:0}));
    d.edges=d.nodes.slice(1).map((n,i)=>({from:d.nodes[i].id,to:n.id,expected:false,count:1}));
    if(all)d.edges.push({...d.edges[3],expected:true});
    d.quality={business:sys?0:1,system:sys||all?1:0,eligible:0,domain_core:0,domain_dns:0,domain_unidentified:0,rule_missing:0,association_unconfirmed:0,rule_confirmed:0,entry_confirmed:1,exit_eligible:1,exit_confirmed:1,capacity_evicted:0,collection_dropped:0};
    d.matched_latest=now-117;
    d.collection.modules={wireguard:{sampling_interval:10}};
    d.budget={total_points:10,estimated_response_bytes:12500,max_response_bytes:204800};
    d.revision="k4";
    return d;
  };
  const {page,c,errors,calls}=await open('proxy','proxy-live',width,1210,u=>{
   if(u.pathname.endsWith('/observations')){activeScope=u.searchParams.get('scope');service=u.searchParams.get('domain_state')==='service';return sample(activeScope,service)}
   if(u.pathname.endsWith('/observations/row-0'))return sample(activeScope,service).items[0];
  });
  const lane=page.locator('.proxy-live-page:visible'), scope=lane.locator('select[aria-label="流量范围"]');
  await lane.locator('.dns-live-node.rule-tone-direct').waitFor();
  assert.equal(activeScope,'business');
  const trigger=lane.locator('.proxy-topology-meta .info-trigger');
  const quick=lane.locator('select[aria-label="代理快捷筛选"]');
  assert.equal(await quick.locator('option[value="local"]').count(),0);
  assert.match(await trigger.innerText(),/^1 条业务记录 · 刷新于 \d\d:\d\d:\d\d$/);
  assert(await trigger.evaluate(e=>e.offsetHeight===18&&e.getBoundingClientRect().right<=innerWidth));
  await trigger.hover();
  const tip=page.getByRole('tooltip');
  await tip.getByText("规则确认",{exact:true}).waitFor();
  assert.match(await tip.innerText(),/最新匹配记录/);
  assert.match(await tip.innerText(),/WireGuard 10 秒/);
  assert.doesNotMatch(await tip.innerText(),/undefined|NaN/);
  assert(await tip.evaluate(el=>el.getBoundingClientRect().right<=innerWidth&&el.scrollWidth<=el.clientWidth+1));
  await tip.screenshot({path:out+'topology-tooltip-'+width+'.png'});
  await page.mouse.move(1,1); await tip.waitFor({state:'hidden'});
  await trigger.focus();await tip.waitFor();await page.keyboard.press("Escape");await tip.waitFor({state:'hidden'});
  const more=lane.locator('.proxy-records-table tbody .more-actions-trigger').first();
  await more.click();
  const menu=page.getByRole('menu');
  await menu.waitFor();
  assert.deepEqual(await menu.getByRole('menuitem').allTextContents(),['详情','分流模拟','DNS 诊断','复制连接信息']);
  await menu.getByRole('menuitem',{name:'分流模拟'}).click();
  await page.locator('dialog .routing-simulation-fields').waitFor();
  assert.equal(await page.locator('dialog .routing-simulation-fields input').first().inputValue(),'client-0.example.org');
  await page.keyboard.press('Escape');await page.locator('dialog').waitFor({state:'hidden'});
  assert.equal(await lane.getByText('不适用',{exact:true}).count(),0);
  await lane.locator('.proxy-records-table tbody .link-button').first().click();
  await lane.locator('.dns-live-node.path-selected').first().waitFor();
  assert.equal(await lane.locator('.dns-live-node.path-selected').count(),5);
  await lane.locator('.proxy-topology-panel').evaluate(el=>window.scrollBy(0,el.getBoundingClientRect().top-82));
  await lane.locator('.proxy-topology-panel').screenshot({path:out+'scope-'+width+'.png'});
  assert.equal(await lane.locator('.path-summary:not(.path-legend)').count(),0);
  const pathQueries=()=>calls.filter(([,url])=>url.includes('/observations?')&&new URLSearchParams(url.split('?')[1]).get('node'));
  await lane.locator('.dns-live-node.path-selected').first().click();
  await lane.locator('.dns-live-links:not(.has-path)').waitFor();
  assert.equal(await lane.locator('.dns-live-node[aria-pressed=true],.topology-node-label').count(),0);
  assert.equal(pathQueries().length,0);
  await scope.selectOption('system',{force:true});
  await lane.locator('.dns-live-node.rule-tone-neutral').getByText('域名解析').waitFor();
  assert.equal(await lane.locator('.path-selected').count(),0);
  assert.equal(await quick.locator('option[value="local"]').count(),1);
  await quick.selectOption("local",{force:true});
  await page.waitForTimeout(100);
  assert(calls.some(([,p])=>p.includes("scope=system")&&p.includes("domain_state=local")));
  await quick.selectOption('service',{force:true});
  const first=lane.locator('.proxy-records-table tbody tr').first();
  await first.getByText('NBNS 名称服务',{exact:true}).waitFor();
  assert.match(await first.innerText(),/局域网广播/);
  const dialog=page.getByRole('dialog',{name:'连接观测详情'});
  const details=async()=>{await more.click();await menu.getByRole('menuitem',{name:'详情'}).click();await dialog.locator('.dns-live-detail').first().waitFor()};
  const closeDetail=async()=>{await page.keyboard.press('Escape');await dialog.waitFor({state:'hidden'})};
  await details();
  assert.match(await dialog.innerText(),/识别依据[\s\S]*推断为 NBNS/);
  assert.doesNotMatch(await dialog.textContent(),/规则未获取|不适用|配置版本|域名识别依据|未识别/);
  await checkModal(page,'service');
  await dialog.screenshot({path:out+'service-'+width+'.png'});
  await closeDetail();
  await scope.selectOption('all',{force:true});
  await lane.locator('.dns-live-node.rule-tone-proxy').waitFor();
  assert.match(await lane.locator('[data-dns-node="exit:CloudflareWARP"]').getAttribute('title'),/实测 1 条 · 配置绑定 1 条/);
  const paths=await lane.locator('.dns-live-links path').evaluateAll(nodes=>nodes.map(n=>n.getAttribute('d')));
  assert.equal(new Set(paths).size,5);
  assert(await lane.locator('.proxy-topology-panel').evaluate(el=>el.scrollWidth<=el.clientWidth+1));
  await page.evaluate(()=>Object.defineProperty(navigator,'clipboard',{value:{writeText:async text=>{window.copied=text}}}));
  await details();
  await checkModal(page,'observation');
  const rule=dialog.locator('summary').filter({hasText:'分流依据'}), domain=dialog.locator('summary').filter({hasText:'域名识别依据'});
  assert.equal(await dialog.locator('details[open]').count(),0);
  await dialog.getByRole('button',{name:'复制详情'}).click();
  assert.match(await page.evaluate(()=>window.copied),/P1 · 域名路由[\s\S]*第 4 条[\s\S]*TLS SNI/);
  const countDetails=()=>calls.filter(([,u])=>u.endsWith('/observations/row-0')).length;
  const opened=countDetails();
  await domain.press('Enter');
  await dialog.getByText('TLS SNI',{exact:true}).waitFor();
  await dialog.screenshot({path:out+'detail-'+width+'.png'});
  await dialog.getByRole('button',{name:'P1 · 域名路由'}).click();
  await dialog.getByText('第 4 条',{exact:false}).waitFor();
  assert.equal(countDetails(),opened);
  await closeDetail();
  await first.getByRole('button',{name:'P1 · 域名路由'}).click();
  await dialog.getByText('第 4 条',{exact:false}).waitFor();
  assert(await rule.evaluate(e=>e===document.activeElement && e.getBoundingClientRect().top>=0 && e.getBoundingClientRect().bottom<=innerHeight));
  assert(await dialog.locator('.modal-body').evaluate(e=>e.scrollWidth<=e.clientWidth+1));
  assert(await dialog.locator('button.flow-decision-status').evaluate(e=>e.getBoundingClientRect().top>=e.closest('.modal-body').getBoundingClientRect().top),'规则直达应保留规则名');
  await dialog.screenshot({path:out+'rule-'+width+'.png'});
  await closeDetail();
  assert.deepEqual(errors,[]);await c.close();
  console.log('PASS merged observation detail, service, rule jump, copy, proxy scopes, label, highlight, dual evidence, layout',width);
 }
 {
  // Only the generated guard gets the suffix. Keep the editor name intact.
  const note="已启用「屏蔽代理 QUIC」，仅阻断该规则匹配的 QUIC 流量，其他流量仍按原规则处理。";
  // The selected action must remain scoped to the immutable rule ID.
  const ticks=[];
  const {page,c,calls,errors,tab}=await open("proxy","proxy-live",1440,920,u=>{
    if(u.pathname!=="/api/proxy/observations")return;
    ticks.push(Date.now());
    const d=laneData(false,2);
    d.collection.modules={wireguard:{available:true,time:now-9,sampling_interval:10}};
    d.nodes.filter(n=>n.kind==="rule").forEach((n,i)=>{
      n.label="P8 · YouTube"+(i?"（QUIC）":"");n.tone=i?"danger":"proxy";n.action=i?"阻断":"代理";n.note=i?note:"";
      Object.assign(d.items[i],{rule:"P8 · YouTube",decision:n.label,decision_tone:n.tone,rule_note:n.note,outbound:n.action,result:i?"blocked":"selected",protocol:i?"udp":"tcp",exit:i?"无":"ens18",flow_class:"业务流量"});
      d.nodes.find(x=>x.kind==="upstream"&&x.id==="upstream:出口 "+(i+1)).label=n.action;
    });
    d.nodes.find(x=>x.kind==="exit").count=1;
    d.nodes.push({kind:"exit",id:"exit:无",label:"无",count:1});
    d.edges.find(x=>x.from==="upstream:出口 2").to="exit:无";
    const id=u.searchParams.get("node");
    if(id){
      d.nodes=d.nodes.filter(n=>n.kind!=="rule"||n.id===id);
      d.total=1;d.items=d.items.filter(r=>id==="rule:v1|"+r.rule_id);
    }
    return d;
  });
  const lane=page.locator('.proxy-live-page:visible');
  await lane.locator('.rule-tone-danger').waitFor();
  assert.equal(await lane.locator(".rule-tone-proxy span").innerText(),"P8 · YouTube");
  assert.equal(await lane.locator(".rule-tone-danger span").innerText(),"P8 · YouTube（QUIC）");
  assert((await lane.locator(".rule-tone-danger").getAttribute("title")).includes(note));
  const blocked=lane.locator(".proxy-records-table button.flow-decision-status.poor");
  assert.equal(await blocked.innerText(),"P8 · YouTube（QUIC）");
  assert((await blocked.getAttribute("title")).includes(note));
  assert.match(await lane.locator(".rule-tone-proxy").getAttribute("title"),/ · 代理$/);
  await page.waitForResponse(r=>r.url().includes("/proxy/observations?"),{timeout:3200});
  assert(ticks[1]-ticks[0]>=1000 && ticks[1]-ticks[0]<3000);
  await lane.screenshot({path:out+"quic-1440.png"});
  await lane.locator(".rule-tone-danger").click();
  await lane.locator(".proxy-topology-summary").filter({hasText:"1 条"}).waitFor();
  assert.equal(await lane.locator(".rule-tone-proxy").count(),0);
  assert.equal(await lane.locator(".proxy-records-table tbody tr").count(),1);
  assert.match(await lane.locator(".proxy-records-table tbody").innerText(),/client-1/);
  const count=ticks.length;
  await page.evaluate(()=>{Object.defineProperty(document,'hidden',{value:true,configurable:true});document.dispatchEvent(new Event("visibilitychange"))});
  await wait(1600);
  assert.equal(ticks.length,count);
  await page.evaluate(()=>{delete document.hidden;document.dispatchEvent(new Event("visibilitychange"))});
  await wait(250);
  assert.equal(ticks.length,count+1);
  await lane.locator(".rule-tone-danger[aria-pressed=true]").click();
  await lane.locator(".proxy-topology-summary").filter({hasText:"2 条"}).waitFor();
  assert.equal(await lane.locator(".proxy-records-table tbody tr").count(),2);
  await tab("DNS分流").click();
  await lane.locator(".proxy-topology-summary").filter({hasText:"条查询"}).waitFor();
  await lane.locator(".proxy-topology-summary").hover();
  await page.getByRole('tooltip').getByText('最新匹配记录').waitFor();
  await page.mouse.move(1,1);
  await lane.locator('.proxy-records-table tbody .link-button').first().click();
  const dnsPath=lane.locator('.dns-live-node.path-selected');
  assert.equal(await dnsPath.count(),5);
  await dnsPath.first().press('Enter');
  assert.equal(await dnsPath.count(),0);
  assert.equal(await lane.locator('.proxy-search-count').innerText(),'12 条符合条件');
  const dnsRow=lane.locator('.proxy-records-table tbody tr').first();
  await dnsRow.locator('.more-actions-trigger').click();
  assert.deepEqual(await page.getByRole('menuitem').allTextContents(),['详情','复制连接信息']);
  await page.getByRole('menuitem',{name:'详情'}).click();
  const dnsDialog=page.getByRole('dialog',{name:'DNS 查询详情'});
  await dnsDialog.getByText('上游尝试',{exact:true}).waitFor();
  await dnsDialog.getByText('分流依据',{exact:true}).click();
  await dnsDialog.getByText('快照状态',{exact:true}).waitFor();
  await page.keyboard.press('Escape');await dnsDialog.waitFor({state:'hidden'});
  await dnsRow.locator('button.flow-decision-status').click();
  await dnsDialog.getByText('快照状态',{exact:true}).waitFor();
  await dnsDialog.getByText('DNS 应答',{exact:true}).waitFor();
  assert.deepEqual(errors,[]);
  console.log('PASS QUIC branch label, note and filter, sample-aligned second poll (ms)',ticks[1]-ticks[0], 'hidden/visible, DNS');
  await c.close();
 }
 await browser.close();return;
}
const ruleChecks=async()=>{
for(const width of [1440,390]){
 const set={id:"demo",name:"测试分流",profile:"gfwlist",feed_previous:{main:{index:1}},explicit_rules:true,default_action:"direct",source_format:"domain-list",source:"https://example.org/data",rules:[
 {name:"Google",type:"geosite",layer:"builtin",action:"proxy",targets:["google"],enabled:true,network:"tcp,udp"},
 {name:"阻断 UDP",type:"any",layer:"builtin",action:"block",targets:[],enabled:true,network:"udp",port:"443"},
 {name:"单独规则",type:"domain",action:"proxy",targets:["site.test"],enabled:true,network:"tcp,udp"},
 {name:"GFWList 直连例外",type:"domain",layer:"direct_exception",source_kind:"gfwlist_exceptions",action:"direct",targets:["direct.test"],enabled:true,network:"tcp,udp"},
 {name:"个人直连",type:"domain",layer:"direct_exception",source_kind:"gfwlist_exceptions",action:"direct",targets:["mine.test"],enabled:true,network:"tcp,udp"},
 {name:"公共域名列表",type:"domain",layer:"public_list",action:"proxy",targets:["old.test"],enabled:true,network:"tcp,udp"}]};
 const prev=state.config;
 state.config={...state.config,route_profile:"gfwlist",rule_sets:[set],active_rule_set:"demo"};
 const requests=[];
 const {page,c,button,errors}=await open('proxy','config',width,900,(u,req)=>{
  if(req.method()==="POST")requests.push([u.pathname,req.postDataJSON()]);
  if(u.pathname==="/api/rulesets/geo")return {library:{geosite:{tags:100,source:"https://example.org/dat",updated:1600000000,sha256:'demo'}},tags:['google'],sources:{}};
  if(u.pathname==="/api/rulesets/subscriptions")return {};
  if(u.pathname==="/api/rulesets/feed-preview")return {rules:set.rules.map(r=>r.layer==='public_list'?{...r,targets:['new.test']}:r),updated:1800000000}
  if(u.pathname==="/api/rulesets/geo-schedule")return {ok:true};
 });
 page.setDefaultTimeout(3500);
 await button("规则订阅管理").click();
 const modal=page.locator("dialog:visible").last();
 await modal.getByText("GeoSite",{exact:true}).waitFor();
 const snap=async n=>{await page.screenshot({path:'output/playwright/subscriptions-'+width+n+'.png',animations:"disabled"});assert(await modal.evaluate(el=>el.getBoundingClientRect().width<=innerWidth+1))};
 await snap("");
 await modal.getByRole("row").filter({hasText:"GeoSite"}).getByRole("button").last().click();
 await page.getByText("管理",{exact:true}).last().click();
 await modal.getByText("保存更新计划").waitFor();
 await snap("-geo");
 await modal.locator('input[type="number"]').first().fill("12");
 await modal.getByText("保存更新计划").click();
 await wait(220);
 assert(requests.find(r=>r[0].endsWith("geo-schedule")&&r[1].hours===12));
 await page.keyboard.press('Escape');await wait(180);
 for(const rollback of [false,true]){
  await modal.getByRole("row").filter({hasText:"代理域名列表"}).getByRole("button").last().click();
  await page.getByText(rollback?"回退上一版":"立即更新",{exact:true}).last().click();
  await modal.getByText(rollback?/已回退到上一版数据/:/的匹配数据已更新/).first().waitFor();
  assert(requests.find(r=>r[0].endsWith("feed-preview")&&r[1].slot==="main"&&r[1].rollback===rollback));
 }
 assert(!requests.some(r=>r[0].includes("/settings")));
 await page.keyboard.press('Escape');await wait(180);
 await button("测试分流").click();
 await modal.getByText("单独规则",{exact:true}).first().waitFor();
 const txt=await modal.innerText();
 for(const g of ['系统规则','订阅规则','预置规则','自定义规则'])assert(txt.includes(g),g);
 for(const name of ['直连域名列表','个人直连','代理域名列表'])assert(txt.includes(name),name);
 assert(!txt.includes('GFWList 直连例外'));
 await snap("-rules");
 assert.deepEqual(errors,[]);state.config=prev;await c.close();console.log(width,"subscription UI pass");
}
};
for(const width of [1440,390]){
 const message="端口列表不能有空项";
 const {c,page,errors,button}=await open('firewall',null,width,830,(u,req)=>{
  if(u.pathname.startsWith('/api/network/firewall'))return {complete:true,installed:true,driver:'firewalld',zone:'public',zones:['public'],firewalld:{state:'active'},entries:[]};
  if(u.pathname==='/api/network/plan'){
   const port=req.postDataJSON().item.port;
   return port==="18880,18443"?{id:"multi",summary:port,preview:[port],rollback:[],warnings:[]}:{httpStatus:400,error:message};
  }
 });
 await page.getByRole('button',{name:/新增规则/}).first().click();
 await page.getByRole('menuitem',{name:'端口规则',exact:true}).click();
 const modal=page.locator('dialog:visible').last(),input=modal.getByPlaceholder("例如 22,443,8000-8100");
 await input.fill("22,,80");
 await button("生成变更预览").click();
 await modal.getByText(message,{exact:true}).waitFor();
 assert.equal(await page.getByText(message,{exact:true}).count(),1);
 await shot(page,'firewall-error-'+width);
 await modal.getByRole("button",{name:"取消",exact:true}).click();
 assert.equal(await page.getByText(message,{exact:true}).count(),0);
 await page.getByRole('button',{name:/新增规则/}).first().click();
 await page.getByRole('menuitem',{name:'端口规则',exact:true}).click();
 await input.fill("18880,18443");
 await button("生成变更预览").click();
 await modal.getByText("防火墙变更预览",{exact:true}).waitFor();
 assert((await modal.innerText()).includes("18880,18443"));
 assert.deepEqual(errors,[]);await c.close();console.log(width,"firewall UI pass");
}
if(process.env.FOXRAY_FIREWALL_ONLY){await browser.close();return}
await ruleChecks();

for(const width of [1440,390]){
 let data;
 const {page,c,errors,button,calls}=await open('proxy','dns-config',width,900,(u,r)=>{
 if(u.pathname==='/api/rulesets/simulate'){
   data=r.postDataJSON();
   if(data.protocol==="quic")return {rule:"P8.quic",rule_label:"P8 · YouTube（QUIC）",rule_note:"已启用「屏蔽代理 QUIC」，仅阻断该规则匹配的 QUIC 流量，其他流量仍按原规则处理。",action:"阻断",dns:"P8 · YouTube · 代理",fallback:false,warnings:[]};
   return {rule:"P5",rule_label:"P5 · 直连域名列表",action:"直连",dns:"P5 · 直连域名列表 · 直连",fallback:false,warnings:["P5 与 P6 相同条件的出口冲突，重叠目标优先使用 P5。"]}
 }
 });
 const toggle=page.getByRole("checkbox",{name:"直连 DNS 失败后回退代理"});
 assert(await toggle.isChecked());
 await toggle.uncheck();
 const footer=page.locator('.xray-savebar');
 if(width===1440) assert.equal((await footer.boundingBox()).height,60);
 await button("分流模拟").click();
 const dialog=page.locator('dialog:visible').last();
 await dialog.getByPlaceholder("www.example.org").fill('example.org');
 await checkModal(page,'simulation');
 await dialog.screenshot({path:out+'modal-'+width+'.png'});
 await button("开始模拟").click();
 await dialog.getByText(/相同条件/).waitFor();
 assert.match(await dialog.innerText(),/业务分流\s+P5 · 直连域名列表 · 直连/);
 assert.equal(data.draft.dns_direct_fallback,false);
 assert.equal(data.draft.endpoints,undefined);
 assert(!calls.some(x=>x[0]==='POST'&&x[1]==='/api/config'));
 const dims=await dialog.evaluate(el=>[el.scrollWidth-el.clientWidth,el.getBoundingClientRect().right]);
 assert(dims[0]<=1&&dims[1]<=width+1);
 await dialog.screenshot({path:out+"simulation-"+width+".png"});
 const selectors=dialog.locator(".routing-simulation-fields select");
 await selectors.nth(1).selectOption("udp",{force:true});
 await selectors.nth(2).selectOption("quic",{force:true});
 await button("开始模拟").click();
 const guard=dialog.locator(".flow-decision-status.poor");
 await guard.waitFor();
 assert.equal(await guard.innerText(),"P8 · YouTube（QUIC）");
 assert.match(await guard.getAttribute("title"),/其他流量仍按原规则处理/);
 assert(!/P8\.quic|阻断（屏蔽代理/.test(await dialog.innerText()));
 await selectors.nth(1).selectOption("tcp",{force:true});
 await dialog.getByPlaceholder('www.example.org').fill('other.example.org');
 assert.equal(await dialog.getByText(/相同条件/).count(),0);
 await dialog.getByPlaceholder('www.example.org').fill('');
 assert(await button('带入 DNS 诊断').isDisabled());
 await dialog.getByPlaceholder('www.example.org').fill('example.org');
 await dialog.locator('input').nth(1).fill('198.51.100.4');
 await dialog.getByPlaceholder('可选',{exact:true}).fill('192.0.2.1');
 await dialog.locator('select').last().selectOption('tcp',{force:true});
 await button('带入 DNS 诊断').click();
 const source=page.locator('[aria-label=DNS诊断来源]').and(page.locator('select'));
 await source.waitFor({state:'attached'});
 const domain=page.locator('input[aria-label=DNS诊断域名]');
 assert.equal(await domain.inputValue(),'example.org');
 assert.equal(await page.locator('input[aria-label=DNS诊断服务器]').inputValue(),'192.0.2.1');
 assert.equal(await page.locator('select[aria-label=DNS查询协议]').inputValue(),'tcp');
 await domain.fill('other.example.org');
 await button('分流模拟').click();
 assert.equal(await dialog.getByPlaceholder('www.example.org').inputValue(),'other.example.org');
 await button('开始模拟').click();
 await dialog.getByText(/相同条件/).waitFor();
 assert.equal(data.draft.dns_direct_fallback,false);
 assert.equal(data.dns_network,'tcp');
 assert.equal(data.ip,'');
 await page.keyboard.press('Escape');
 await source.selectOption('lan',{force:true});
 assert(await button('开始诊断').isDisabled());
 await source.selectOption('client',{force:true});
 assert.equal(await button('开始诊断').count(),0);
 assert((await page.locator('.dns-client-probe code').innerText()).includes(' -I dns_probe_v1.0.8.py 192.0.2.1 other.example.org'));
 await domain.fill('test;echo injected');
 assert.equal(await button('复制命令').count(),0);
 await domain.fill('example.org');
 const [download]=await Promise.all([page.waitForEvent('download'),button('下载实测脚本').click()]);
 assert.equal(download.suggestedFilename(),'dns_probe_v1.0.8.py');
 assert.equal(fs.readFileSync(await download.path(),'utf8').replaceAll('\r',''),fs.readFileSync('frontend/src/dns_probe_v1.0.8.py','utf8').replaceAll('\r',''));
 const report=page.getByRole('textbox',{name:'客户端实测结果'});
 const sample={format:'foxray-dns-1',domain:'example.org',server:'192.0.2.1',at:now,udp:{source:'192.0.2.20',status:'ok',ips:['198.51.100.1'],ms:12},tcp:{source:'192.0.2.20',status:'closed',ips:[],ms:3}};
 await report.fill(JSON.stringify({...sample,domain:'wrong.example'}));
 await page.getByText(/与当前输入不一致/).waitFor();
 await report.fill(JSON.stringify({...sample,tcp:sample.udp,udp:null}));
 await page.getByText(/报告无效/).waitFor();
 await report.fill(JSON.stringify(sample));
 await page.getByText('连接提前关闭').waitFor();
 assert(!calls.some(x=>x[0]==='POST'&&['/api/config','/api/diagnostics'].includes(x[1])));
 const card=page.locator('.dns-diagnostic-panel');
 await card.screenshot({path:out+'client-'+width+'.png'});
 assert(await card.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
 await domain.fill('new.example');
 assert.equal(await report.inputValue(),'');
 await page.getByRole('tab',{name:'DNS配置',exact:true}).click();
 assert(!await toggle.isChecked());
 await footer.getByText('放弃保存').click();
 assert(await toggle.isChecked());
 assert.deepEqual(errors,[]);
 console.log(width,"模拟、草稿、关闭、冲突、取消恢复通过",dims);
 await c.close()
}
if(process.env.FOXRAY_SIMULATION_ONLY){await browser.close();return}
for(const width of [1440,390]){
 const username=width===390?'demo-long-account-for-menu-0123456789':'admin';
 const {page,c,errors,button}=await open('logs','probes',width,800,u=>u.pathname==='/api/management/session'?{authenticated:true,initial:false,username,mode:'account'}:undefined);
 const trigger=button('用户菜单'), menu=page.getByRole('menu',{name:'用户菜单'});
 await trigger.click();
 await menu.waitFor();
 assert.equal(await menu.locator('strong').innerText(),username);
 assert.equal(await menu.locator('a').count(),2);
 assert.equal(await menu.locator('a').nth(0).getAttribute('href'),'https://github.com/rocky8891/FoXray-Gateway/issues');
 assert.equal(await menu.locator('a').nth(1).getAttribute('href'),'https://github.com/rocky8891/FoXray-Gateway');
 assert.equal(await menu.locator('a[target=_blank][rel~=noopener]').count(),2);
 const box=await menu.boundingBox();
 assert(box.x>=7 && box.x+box.width<=width-7 && box.y+box.height<=800);
 await menu.screenshot({path:out+'menu-'+width+'.png'});
 await page.keyboard.press('End');await page.keyboard.press('ArrowUp');
 assert(await menu.locator('a').last().evaluate(e=>e===document.activeElement));
 await page.keyboard.press('Escape');
 assert(await trigger.evaluate(e=>document.activeElement===e));
 await trigger.click();await menu.getByText('修改密码').click();
 await checkModal(page,'password');
 await page.locator('.management-password-dialog').getByText('取消').click();
 await trigger.click();await menu.getByText('操作日志').click();
 await page.waitForFunction(()=>location.hash.includes('logs/events'));
 await trigger.click();await menu.getByText('全局设置').click();
 await page.waitForFunction(()=>location.hash.includes('settings/global'));
 assert.deepEqual(errors,[]); await c.close();
 console.log('menu',width,'OK');
}
for (const service of ['xray','warp','wireguard']) {
 const {page,c,errors,tab}=await open('monitoring',service);
 await tab(service==='wireguard'?'ICMP延迟':'真连接延迟').waitFor();
 await tab('流量').click();
 await page.locator('.traffic-history').getByText('流量',{exact:true}).first().waitFor();
 assert.equal(await page.locator('[title*="记录间隔设置"],[aria-label*="记录间隔设置"]').count(),0);
 const trend=page.locator('.traffic-history');
 const menu=trend.getByRole('button',{name:'流量趋势操作'});
 await menu.click();
 await page.getByRole('menuitem',{name:/图表汇总窗口/}).click();
 await page.getByRole('menuitemradio',{name:'1分钟',exact:true}).click();
 assert.match(await trend.locator('.monitor-selection').innerText(),/60 秒/);
 await menu.click();
 await page.getByRole('menuitem',{name:/流量统计方式/}).click();
 await page.getByRole('menuitemradio',{name:'采样峰值'}).click();
 assert.match(await trend.locator('.monitor-selection').innerText(),/采样峰值/);
 await menu.click();
 await page.getByRole('menuitem',{name:/图表汇总窗口/}).click();
 await page.getByRole('menuitemradio',{name:'自定义'}).click();
 const seconds=page.getByRole('spinbutton',{name:'自定义图表汇总秒数'});
 await seconds.fill('3601');
 await page.getByRole('dialog').getByRole('button',{name:'应用',exact:true}).click();
 assert(await seconds.isVisible());
 await seconds.fill('75');
 await page.getByRole('dialog').getByRole('button',{name:'应用',exact:true}).click();
 assert.match(await trend.locator('.monitor-selection').innerText(),/75 秒/);
 for (const [view,label] of [['traffic','流量'],['latency',service==='wireguard'?'ICMP延迟':'真连接延迟'],['connections','活动连接']]) {
  await tab(label).click();
  const layout=page.locator('.monitor-view-layout[data-module="'+service+'"][data-view="'+view+'"]');
  await layout.waitFor();
  assert.equal(await page.getByRole('button',{name:'布局',exact:true}).count(),0);
  const singleTunnel=service==='warp'&&view==='latency';
  const row=singleTunnel?layout.locator('.warp-latency-card'):page.locator('.monitor-search-row');
  const reset=row.getByRole('button',{name:'重置所有筛选'});
  const sort=row.getByRole('button',{name:/^(升序|降序)$/});
  const range=row.getByRole('combobox',{name:'时间范围'});
  const initial=singleTunnel?'':await sort.innerText();
  if(singleTunnel)assert.equal(await sort.count(),0);
  else {await sort.click();assert.notEqual(await sort.innerText(),initial);}
  await range.selectOption('6');
  await reset.click();
  if(!singleTunnel)assert.equal(await sort.innerText(),initial);
  assert.equal(await range.inputValue(),'24');
  for (const width of [1440,768,390,320]) {
   await page.setViewportSize({width,height:900});
   if(singleTunnel){
    assert(await reset.isVisible() && await range.isVisible());
    assert(await row.evaluate(el=>el.scrollWidth<=el.clientWidth+1),'WARP tunnel toolbar '+width);
   }else{
    const [a,b,d]=await Promise.all([reset,sort,range].map(el=>el.boundingBox()));
    assert(a.x+a.width<=b.x && b.x+b.width<=d.x && Math.max(a.y,b.y,d.y)-Math.min(a.y,b.y,d.y)<=1,service+' '+view+' toolbar '+width);
   }
   const panels=await layout.locator(':scope > .panel').evaluateAll(items=>items.map(el=>el.getBoundingClientRect()));
   assert(panels.length===2 && panels[0].bottom<=panels[1].top && panels[0].x===panels[1].x,service+' '+view+' sections '+width);
  }
  await page.setViewportSize({width:1440,height:900});
 }
 assert.deepEqual(errors,[]);await c.close(); console.log('trend and fixed monitor views',service,'OK');
}
if(process.env.FOXRAY_MENU_ONLY){await browser.close();return}
for(const width of [1440,390]){
 let plans=[1,2].map(i=>({id:'pending-'+i,summary:'网络变更 '+i,expires:now+3600+180,status:'awaiting_confirmation'}));
 const {page,c,nav,tab,errors,calls}=await open('proxy','advanced',width,900,u=>{
  if(u.pathname==='/api/network/plans')return {plans,server_time:Math.floor(Date.now()/1000)+3600};
 });
 const banner=page.locator('.network-pending-banner');
 for(let i=1;i<=2;i++){
   await page.locator('dialog').getByText('网络变更 '+i,{exact:true}).waitFor();
   await checkModal(page,'network');
   await page.keyboard.press('Escape');
 }
 await banner.waitFor();
 const countdown=async()=>parseInt(await banner.getByRole("timer").first().innerText());
 const start=await countdown();
 assert(start>0&&start<=180);
 const before=calls.filter(c=>c[1]==='/api/network/plans').length;
 async function check(){
   assert.equal(await banner.getByRole('timer').count(),2);
   assert.equal(await page.locator('dialog:visible').count(),0);
   const [gap,overflow]=await page.evaluate(()=>{
     const b=document.querySelector('.network-pending-banner'),m=document.querySelector('.page-scroll[data-scroll-page]')||document.querySelector('main');
     return [m.getBoundingClientRect().top-b.getBoundingClientRect().bottom,b.scrollWidth-b.clientWidth];
   });
   assert(gap>=-1&&overflow<=1,'pending layout '+[gap,overflow]);
 }
 for(const name of ['DNS分流','代理分流','DNS配置','分流配置','高级设置','自动切换','DNS诊断','转发路径诊断']){
   await tab(name).click(); await check();
   if(name==='DNS分流'){await wait(2130);await check();assert(await countdown()<start);assert(calls.filter(c=>c[1]==='/api/network/plans').length>before)}
 }
 await nav('日志').click();await check();
 await page.locator('nav[aria-label="功能模块"] button').first().click();await wait(120);await check();
 await nav('代理').click();await check();
 await shot(page,'pending-'+width);
 plans=[{...plans[0],expires:now}];
 await banner.getByText(/确认期限已到/).waitFor({timeout:3200});
 assert(await banner.getByRole('button',{name:'确认保留'}).isDisabled());
 assert(await banner.getByRole('button',{name:'立即回退'}).isEnabled());
 plans=[];await banner.waitFor({state:'detached',timeout:3200});
 assert.deepEqual(errors,[]);
 console.log('PASS plans',width,'8 proxy tabs, log, home, expiry, removal');
 await c.close();
}

{
 let plan=true, outage=false, posts=[];
 const {page,c,tab,button,errors}=await open('proxy','advanced',1440,900,async(u,req)=>{
   if(u.pathname==='/api/network/plans')return outage?{httpStatus:503,error:"模拟核对失败"}:{plans:plan?[{id:'one',summary:'单项变更',expires:now+900,status:'awaiting_confirmation'}]:[]};
   if(u.pathname==='/api/network/rollback'){posts.push(req.postDataJSON().id);outage=false;plan=false;return {ok:true}}
 });
 await page.keyboard.press('Escape');await tab('DNS分流').click();
 await page.locator('.network-pending-banner').waitFor();
 assert.equal(await page.getByRole('timer').count(),1);
 outage=true;await page.locator('.network-pending-banner').getByText(/模拟核对失败/).waitFor({timeout:3200});
 assert(await button('确认保留').isDisabled());
 await button('立即回退').click();
 await page.locator('.network-pending-banner').waitFor({state:'detached',timeout:3500});
 assert.deepEqual(posts,['one']);assert.deepEqual(errors,[]);
 console.log('PASS single plan, polling failure, confirm guard, rollback');await c.close();
}
{
 let delay=false,fail=true,fresh=false;
 const {c,page,tab,button,calls,errors}=await open('logs','probes',1440,900,async u=>{
   if(u.pathname.startsWith('/api/operations/')&&delay)await wait(550);
   if(!['/api/detection-logs','/api/operations'].includes(u.pathname))return;
   const k=u.pathname.includes('detection')?'probe':'op',cursor=u.searchParams.get("before");
   if(cursor&&delay)await wait(600);
   if(cursor&&fail){fail=false;return {httpStatus:503,error:'模拟加载失败'}}
   if(cursor)return {items:logs(k,50,15),next:''};
   return {items:logs(k,fresh?-1:0,50),next:k+"-49"};
 });
 const csv=async(k,n)=>{
    const [dl]=await Promise.all([page.waitForEvent("download"),button("导出").click()]);
    const lines=fs.readFileSync(await dl.path(),"utf8").trim().split(/\r?\n/).slice(1);
    assert.equal(lines.length,n,'CSV '+k+' row count');
    assert(lines.every(l=>l.includes(k==='op'?'config.update':'probe.latency')));
    assert.equal(new Set(lines).size,n);
 };
 const search=page.getByRole('textbox',{name:'搜索日志'});
 for(const k of ['probe','op','probe']){
   const path=k==='probe'?'/api/detection-logs':'/api/operations';
   assert.equal(calls.filter(x=>x[1].startsWith(path)).at(-1)[1],path);
   assert.equal(await search.inputValue(),'');
   await csv(k,50);
   if(k==='probe'){
      await button("查看日志").first().click();
      await page.locator('dialog').getByText('检测日志详情',{exact:true}).waitFor();
      await page.keyboard.press('Escape');
   }
   if(fail){await button('加载更早记录').click();await wait(140);await csv(k,50)}
   await button('加载更早记录').click();await wait(160);
   assert.equal(calls.filter(x=>x[1].startsWith(path+'?')).at(-1)[1],path+'?before='+k+'-49');
   await csv(k,65);
   fresh=true;await button('刷新').first().click();await wait(180);
   assert.equal(calls.filter(x=>x[1].startsWith(path)).at(-1)[1],path);
   await csv(k,66);await search.fill('失败');await csv(k,2);fresh=false;
   await tab(k==='probe'?'操作日志':'检测日志').click();await wait(170);
 }
 delay=true;
 await button("加载更早记录").click();await tab('检测日志').click();await wait(150);
 const posts=()=>calls.filter(x=>x[0]==='POST'&&x[1].includes('read-state')).length;
 const writes=posts();
 await button('查看日志').last().click();await tab('操作日志').click();await wait(700);
 await csv('op',50);assert.equal(posts(),writes);assert.equal(await page.locator('dialog:visible').count(),0);
 await shot(page,'logs');assert.deepEqual(errors,[]);console.log('PASS logs, both directions, error, retry, 50+15+1, filters, CSV, slow detail + history');
 await c.close();
}
for(const kind of ['dns','proxy']){
 let fail=true;
 const {c,page,button,calls,errors}=await open('proxy',kind+'-live',1440,900,async u=>{
    if(!u.pathname.endsWith('/observations'))return;
    const q=u.searchParams.get('q');
    if(q==='slow')await wait(700);
    if(q==='fail'&&fail){await wait(100);return {httpStatus:503,error:"模拟查询失败"}}
    let value=laneData(kind==='dns',!q?12:q==='empty'?0:q==='slow'?4:1);
    for(let r of value.items)r.domain=(q||'base')+'.example.org';
    return value;
 });
 const lane=page.locator('.proxy-live-page:visible'),search=lane.locator('input[aria-label$=记录搜索]'),count=lane.locator('.proxy-search-count');
 const nodes=lane.locator('[data-dns-node^="source:"]'),rows=lane.locator('.proxy-records-table tbody tr:not(.table-empty-row)');
 assert.equal(await nodes.count(),7);
 assert((await lane.locator('.dns-live-stage select').first().innerText()).includes('其他 5 项'));
 await lane.locator('.dns-live-stage select').first().selectOption({index:1});await wait(170);
 assert.equal(await nodes.count(),7);assert.equal(await lane.locator('[data-dns-node][aria-pressed=true]').count(),1);
 await lane.locator('[data-dns-node][aria-pressed=true]').click();await wait(160);
 await shot(page,kind+'-7');
 await search.fill('slow');await wait(370);
 assert((await count.innerText()).includes('查询中'));assert.equal(await nodes.count(),0);assert.equal(await rows.count(),0);
 await search.fill('new');await wait(760);
 assert.equal(await rows.count(),1);assert((await rows.first().innerText()).includes('new.example.org'));
 await search.fill('fail');await lane.locator('.proxy-records-layout [role=alert]').first().waitFor();
 assert((await count.innerText()).includes('失败'));assert.equal(await rows.count(),0);assert.equal(await nodes.count(),0);
 assert.equal(await button('暂停显示').count(),0);
 assert(await button('重试').isEnabled());
 await shot(page,kind+'-error');
 fail=false;await button('重试').click();await wait(140);assert.equal(await rows.count(),1);assert((await rows.first().innerText()).includes('fail.example.org'));
 await lane.getByRole('button',{name:'刷新',exact:true}).click();
 await rows.first().waitFor();assert.equal(await rows.count(),1);
 await search.fill('empty');await wait(470);assert.equal(await count.innerText(),'0 条符合条件');
 await search.fill('');await wait(470);assert.equal(await rows.count(),12);
 assert.deepEqual(errors,[]);console.log('PASS',kind,'7+5, selected path, slow, out of order, 503, retry, refresh, empty');
 await c.close();
}
for(const kind of ['dns','proxy']){
 let fail=true;
 const {page,c,errors,button}=await open('proxy',kind+'-live',390,850,u=>{
   if(u.pathname.endsWith('/observations')&&u.searchParams.get('q'))return fail?{httpStatus:503,error:"模拟查询失败"}:laneData(kind==='dns',1);
 });
 const lane=page.locator('.proxy-live-page:visible');
 await lane.getByRole('button',{name:'展开搜索'}).click();
 const search=page.locator('input[aria-label$=记录搜索]:visible');
 await search.fill('mobile');
 await lane.locator('.proxy-records-layout [role=alert]').first().waitFor();
 assert.equal(await lane.locator('.proxy-records-table tbody tr:not(.table-empty-row)').count(),0);
 assert(await lane.locator('.proxy-records-layout [role=alert]').first().evaluate(el=>el.getBoundingClientRect().bottom<=document.querySelector('.search-popover:not([hidden])').getBoundingClientRect().top));
 await shot(page,'mobile-'+kind+'-error');
 fail=false;await button('重试').click();
 const recovered=lane.locator('.proxy-records-table tbody tr:not(.table-empty-row)');
 await recovered.first().waitFor();
 assert.equal(await recovered.count(),1);
 assert.deepEqual(errors,[]);console.log('PASS',kind,'390 mobile retry');await c.close();
}
{
let fail=true;
const {page,c,button,calls,errors,nav}=await open('logs','settings',1440,900,(u,r)=>{
 if(u.pathname==='/api/logs/retention' && r.method()==='POST'){
   if(u.search.includes("kind=probes") && fail){fail=false;return {httpStatus:503,error:"模拟部分失败"}}
   return {ok:true};
 }
});
const save=button("全部保存并应用"), list=page.locator('.log-retention-card');
const writes=()=>calls.filter(x=>x[0]==="POST"&&x[1].includes("retention")).map(x=>x[1].split("=")[1]);
assert(await save.isDisabled());
for(let i=0;i<3;i++)await list.nth(i).locator('input[type=number]').first().fill(String(34-i));
await save.click();await wait(280);assert.deepEqual(writes(),["operations","probes"]);
console.log('partial',await page.locator('.save-panel-feedback').innerText());
await shot(page,'batch');
await button("重试未保存项").click();await wait(300);assert.deepEqual(writes(),["operations","probes","probes","switches"]);
assert(await save.isDisabled());assert.equal(calls.filter(x=>x[1]==='/api/logs/retention').length,3);
await list.nth(2).locator('input[type=number]').first().fill('36');
await save.click();await wait(220);assert.equal(writes().length,5);
assert.deepEqual(errors,[]);console.log('PASS save, partial retry, single write, shared refresh');await c.close()
}
{
 const {page,c,errors,tab,nav}=await open("proxy","config");
 const mode=page.locator('select[aria-label="接管模式"]');await mode.selectOption("xray",{force:true});
 await tab("高级设置").click();await page.goBack();await wait(250);
 assert.equal(await mode.inputValue(),"xray");
 await nav("日志").click();
 await checkModal(page,'draft');
 await page.keyboard.press('Escape');
 assert.equal(await mode.inputValue(),"xray");
 await nav("日志").click();
 await page.getByRole("button",{name:"取消",exact:true}).click();
 assert.equal(await page.locator('main').getAttribute("data-module-page"),"proxy");
 await nav("日志").click();
 await page.getByRole("button",{name:"放弃并离开",exact:true}).click();await wait(150);assert.equal(await page.locator('main').getAttribute("data-module-page"),"logs");
 await page.goBack();await wait(240);assert.equal(await page.locator('main').getAttribute("data-module-page"),"proxy");
 console.log('PASS guard + back',page.url(),errors);await c.close();
}
for(const w of [360,390,430,768]){
 const {page,c,tab,button,errors,nav}=await open('settings','wireguard',w,845,u=>u.pathname==='/api/network/wireguard'?{items:[{name:'wg-test',peers:Array.from({length:24},(_,n)=>({public_key:'fixture-'+n}))}]}:undefined);
 const check=async()=>{
  const metrics=await page.evaluate(()=>{
   const main=document.querySelector('main');
   return [main.scrollWidth-main.clientWidth,...['.module-tabs [aria-selected=true]','nav[aria-label="功能模块"] [aria-current=page]','.wg-probe-target-table [aria-label="重置所有筛选"]'].map(sel=>{
     const el=document.querySelector(sel);if(!el)return true;
     const a=el.getBoundingClientRect();return a.left>=-1&&a.right<=innerWidth+1;
   })];
  });
  assert.deepEqual(metrics,[0,true,true,true],w+' '+page.url()+' '+metrics);
 };
 await check();
 assert(await page.locator('header .header-tools').evaluate(el=>new Set([...el.children].map(c=>Math.round(c.getBoundingClientRect().top))).size===1));
 if(w===390){
   const box=page.locator('.wg-probe-target-table thead input[aria-label="全选本页记录"]');
   assert.equal(await page.locator('.selection-info').count(),0);
   await box.check();
   assert.equal(await page.locator('.selection-info').count(),0);
   await shot(page,"peer-selection");
 }
 await nav('WireGuard').click();await tab('设置').click();await wait(180);await check();
 await nav("代理").click();await tab("转发路径诊断").click();await wait(180);await check();
 assert.deepEqual(errors,[]);console.log("PASS navigation, WG, settings",w);await c.close();
}
{
const hist=(query)=>query.filter(x=>x[1].includes('/system/history')).length;
let bad=false;
const {page,c,errors,calls,button}=await open('monitoring','host',1440,920,(u,r)=>{
 if(u.pathname==='/api/system'){
   const d=fixture(u,r);d.current.interfaces=[{name:"en7",physical:true,upload_bps:3,download_bps:0}];return d;
 }
 if(u.pathname==='/api/system/history'){
   if(bad)return {httpStatus:503,error:"模拟历史服务错误"};
   if(u.searchParams.get('view')==='network')return {complete:true,bucket_seconds:30,start:now-90,end:now,items:[
     {time:now-90,id:"en7",upload_bps:0,upload_peak_bps:0,download_bps:30,download_peak_bps:70,seconds:15},
     {time:now-30,id:"en7",upload_bps:14,upload_peak_bps:28,download_bps:10,download_peak_bps:16,seconds:30}
   ],link_events:[{time:now-60,name:"en7",state:"down"}]};
   return {complete:true,start:now-90,end:now,bucket_seconds:60,items:[{time:now-60,cpu_percent:32,valid_samples:4,cpu_percent_peak:89,peak_basis:"sample",coverage_seconds:60}]}
 }
});
const memoryButton=page.locator('.host-memory-panel .monitor-actions button');
await memoryButton.click();
const metric=name=>page.getByRole('menuitemcheckbox',{name,exact:true});
await metric('used').click();
await metric('free').click();
assert(await metric('used').isChecked() && await metric('free').isChecked());
assert(!await metric('使用率').isChecked());
await metric('使用率').click();
assert(!await metric('used').isChecked() && !await metric('free').isChecked());
await metric('使用率').click();
assert(await metric('使用率').isChecked());
await page.keyboard.press('Escape');
assert(await memoryButton.evaluate(el=>document.activeElement===el));
const networkButton=page.locator('.host-network-panel .monitor-actions button');
await networkButton.click();
await page.keyboard.press('ArrowRight');
await page.getByRole('menuitemradio',{name:'en7'}).waitFor();
await page.keyboard.press('ArrowLeft');
assert(await page.getByRole('menuitem',{name:/选择网卡/}).evaluate(el=>document.activeElement===el));
await page.keyboard.press('Escape');
assert(await networkButton.evaluate(el=>document.activeElement===el));
const action=async(card,name,option)=>{
 await page.locator(card+' .monitor-actions button').click();
 await page.getByRole('menuitem',{name}).click();
 if(option)await page.getByRole('menuitemradio',{name:option,exact:true}).click();
};
const runtimeCard=page.locator('.host-runtime-panel');
const range=runtimeCard.getByRole('combobox',{name:'时间范围'});
await checkHeadingHelp(runtimeCard);
assert.deepEqual(await range.evaluate(el=>{
 const style=getComputedStyle(el);
 return [style.fontSize,style.fontWeight,style.lineHeight];
}),['13px','400','20px']);
const runtime=async(name,option)=>{
 if(name!=='时间范围')return runtimeCard.getByRole('button',{name,exact:true}).click();
 await range.click();
 await page.getByRole('option',{name:option,exact:true}).click();
};
assert.doesNotMatch(await runtimeCard.innerText(),/CPU 区间均值/);
await runtimeCard.getByRole('button',{name:'运行状态说明'}).focus();
await page.locator('.setting-tooltip').getByText(/CPU 区间均值 32.00%/).waitFor();
await page.keyboard.press('Escape');
await page.locator('.setting-tooltip').waitFor({state:'hidden'});
const download=async()=>{
 const [dl]=await Promise.all([page.waitForEvent('download'),runtime('导出 CSV')]);
 return fs.readFileSync(await dl.path(),'utf8').replaceAll('"','').split('\n');
};
let lines=await download();
console.log('export sample',lines.slice(1,4));
assert(lines.some(l=>l.includes('physical')&&l.includes(',30,0,70,0,50,')));
await action('.host-network-panel','选择网卡','en7');await wait(160);
lines=await download();assert(lines.some(l=>l.includes('en7')&&l.includes('断链')&&!l.includes(',0,')));
const chart=page.locator('.host-chart .recharts-surface').last();
await chart.scrollIntoViewIfNeeded();await wait(140);const b=await chart.boundingBox();
await page.mouse.move(b.x+95,b.y+b.height*.45);await page.mouse.down();await page.mouse.move(b.x+b.width*.76,b.y+b.height*.45,{steps:14});await wait(120);await page.mouse.up();await wait(250);
assert(calls.some(x=>x[1].includes('device=en7&start=')),'zoom query');
assert((await download()).some(l=>l.includes('en7')&&l.includes(',10,14,16,28,100,')));
await action('.host-network-panel','恢复时间范围');await wait(220);
await runtime('时间范围','近6小时');await wait(180);
const n=hist(calls);await runtime('时间范围','自定义');
const s=page.locator('input[aria-label=开始时间]').first(),e=page.locator('input[aria-label=结束时间]').first();
await s.fill('2026-12-13T22:00');await e.fill('2026-12-13T20:00');
await button("查询").first().click();await wait(130);
assert.equal(hist(calls),n);assert(await e.evaluate(x=>document.activeElement===x));
await page.getByRole('dialog').getByRole('button',{name:'取消',exact:true}).click();
assert.equal(await range.innerText(),'近6小时');
await runtime('时间范围','自定义');
await s.fill('2026-12-13T12:00');await e.fill('2026-12-13T20:00');bad=true;
await button("查询").first().click();await wait(220);
assert.deepEqual(await download(),lines);assert((await page.locator('main').innerText()).includes('尚未生效'));
bad=false;await runtime('刷新');await wait(300);
assert(!(await page.locator('main').innerText()).includes('尚未生效'));
assert.deepEqual(errors,[]);await shot(page,'host');console.log('PASS CSV, gaps, zero, custom, failed and successful refresh');await c.close();
}
{
 let posted=[];
 const {page,c,tab,button,errors}=await open('logs','probes',1440,840,(u,r)=>{
  if(u.pathname==='/api/logs/read-state'&&r.method()==='POST'){posted.push(r.postDataJSON());return {groups:{}}}
 });
 const input=page.getByRole('textbox',{name:"搜索日志"});
 const when=await page.locator('.log-display-time').first().innerText();assert(when);
 await input.fill('probe.latency');assert.equal(await page.locator("tbody tr").count(),5);
 if(when){await input.fill(when.trim());assert.equal(await page.locator("tbody tr").count(),1)}
 await input.fill("失败");await button('标记筛选结果已读（1）').click();await wait(220);
 assert.deepEqual(posted[0],{groups:{},keys:["log:probe-1"]});
 await input.clear();const rowBtn=button("查看日志").first();
 await rowBtn.focus(); await page.keyboard.press('Enter');await page.locator('dialog').waitFor();await page.keyboard.press('Escape');await wait(150);
 assert(await rowBtn.evaluate(el=>el===document.activeElement),'restore focus');
 await button("标记该分类全部已读").click();
 await checkModal(page,"read");
 await page.keyboard.press("Escape");await wait(150);
 assert(!posted.some(data=>data.groups.probes),"取消不应提交分类已读截止时间");
 await button("标记该分类全部已读").click();await button("全部标为已读").click();await wait(150);assert(posted.at(-1).groups.probes);
 await tab("检测日志").focus();await page.keyboard.press("Home");await wait(150);
 assert.equal(await tab("操作日志").getAttribute("aria-selected"),"true");
 assert.equal(await button("标记该分类全部已读").count(),0);assert.deepEqual(errors,[]);
 await tab("操作日志").focus();await page.keyboard.press("ArrowRight");await wait(120);assert.equal(await tab("检测日志").getAttribute("aria-selected"),"true");
 console.log("PASS filter read keys, cutoff, visible fields, focus and keyboard tabs",!!when);await c.close();
}
{
 const {page,c,button,errors,tab}=await open("proxy","advanced",390,844);
 await button('配置实时拓扑').click();
 await checkModal(page,"topology");
 const toggle=page.locator('dialog input[type=checkbox]').first();
 await toggle.scrollIntoViewIfNeeded();
 const rect=await toggle.boundingBox(),initial=await toggle.isChecked();
 await page.mouse.click(rect.x-4,rect.y+7);assert.notEqual(await toggle.isChecked(),initial);
 await page.mouse.click(rect.x+60,rect.y+7);assert.notEqual(await toggle.isChecked(),initial);
 await toggle.click();
 const input=page.locator('dialog input[type=number]').first();await input.fill("3601");
 assert.equal(await input.getAttribute('aria-invalid'),'true');
 assert(await page.locator('dialog').getByRole('button',{name:'保存并应用'}).isDisabled());
 await button("定位第一个错误").click();assert(await input.evaluate(el=>el===document.activeElement));
 await shot(page,'form');await input.fill('5');assert(!await page.locator('dialog').getByRole('button',{name:'保存并应用'}).isDisabled());
 await page.keyboard.press('Escape');await tab('DNS诊断').click();const sel=page.locator('select[aria-label=DNS诊断来源]');
 await sel.selectOption("lan",{force:true});assert(await button('开始诊断').isDisabled());await sel.selectOption('host',{force:true});assert(!await button('开始诊断').isDisabled());
 assert.deepEqual(errors,[]);console.log("PASS validation, jump, reenable");await c.close();
}
for(const counts of [[1,0],[0,1],[1,1],[0,0]]){
 const entries=counts.flatMap((v,i)=>v?[{id:'t'+i,log_id:'op-'+i,title:i?'测试失败':'正在执行',group:"test",source:"manual",message:'fixture',status:i?'error':'running',started:now-12,finished:i?now-5:0,details:[]}]:[]);
 const {page,c,button,errors}=await open('logs','events',1440,860,u=>u.pathname==='/api/tasks'?{tasks:entries}:undefined);
 await page.locator('.task-center-trigger').click();
 await wait(150);
 const panel=page.locator('.task-center-panel');const h=await panel.locator('[aria-selected=true]').innerText();
 assert(h.includes(counts[0]?"当前任务":"任务结果"),h);assert((await panel.innerText()).includes("失败待看 "+counts[1]));
 if(counts[1]){
  await panel.getByRole("tab",{name:/任务结果/}).click();
  await panel.locator('.task-center-row').first().click();await button("查看关联日志").click();await wait(130);
  assert((await page.locator(".task-linked-log").innerText()).includes("config.update"));
 }
 assert.deepEqual(errors,[]);console.log("PASS task center",counts);await c.close();
}
{
 const {page,c,errors,button,tab}=await open("settings","global");
 const jump=page.locator(".section-shortcuts");
 await jump.getByText("监控总开关",{exact:true}).click();await wait(310);
 await page.locator(".monitor-master-settings input").first().click();
 await jump.getByText("账号与登录",{exact:true}).click();await wait(380);
 await page.locator('.account-login-card input[type=number]').fill("8");
 assert((await jump.innerText()).includes('已改 2 处'));assert((await page.locator('.save-panel-feedback').last().innerText()).includes('独立保存'));
 await page.goBack();await wait(250);assert(page.url().endsWith('/monitor'),page.url());
 assert.equal(await page.locator('.account-login-card input[type=number]').inputValue(),"8");
 await page.locator(".save-all-footer").getByRole("button",{name:"放弃保存",exact:true}).click();await wait(150);
 assert((await jump.innerText()).includes("已改 1 处"));assert.deepEqual(errors,[]);
 console.log("PASS independent scope, anchors, discard");await c.close();
}
for (const kind of ['dns','proxy']) {
 const {page,c,button,calls,errors}=await open('proxy',kind+'-live',390,848);
 const lane=page.locator('.proxy-live-page:visible');
 assert.equal(await button('暂停显示').count(),0);
 assert.equal(await button('查看记录').count(),0);
 const query=()=>calls.filter(x=>/observations\?/.test(x[1]));
 await lane.getByRole('button',{name:'展开搜索'}).click();
 const input=page.locator('input[aria-label$=记录搜索]:visible');
 const before=query().length;
 await input.fill('a');await input.fill('abc');await input.fill('abc.example');await wait(480);
 assert.equal(query().length,before+1);assert(query().at(-1)[1].includes('abc.example'));
 await input.press('Escape');
 await lane.locator('.proxy-records-table tbody tr').first().locator('.more-actions-trigger').click();
 await page.getByRole('menuitem',{name:'详情',exact:true}).click();
 await page.locator('dialog').waitFor();await page.keyboard.press('Escape');
 await page.evaluate(()=>{Object.defineProperty(document,'hidden',{configurable:true,value:true});document.dispatchEvent(new Event('visibilitychange'))});
 const after=query().length;
 await wait(5250);assert.equal(query().length,after,JSON.stringify(query()));
 await page.evaluate(()=>{delete document.hidden;document.dispatchEvent(new Event('visibilitychange'))});
 await wait(300);assert(query().length>after);assert(query().at(-1)[1].includes("abc.example"));
 assert.deepEqual(errors,[]);console.log('PASS',kind,'debounce, details, hidden/visible refresh');await c.close();
}
{
 const {page,c,calls,errors,tab}=await open('monitoring','xray',1440,900,u=>{
  if(u.pathname==='/api/connections/business-history')return {complete:true,start:now-60,end:now,bucket_seconds:60,items:[{time:now-60,count:3,sample_count:6,limited_rounds:1,failed_rounds:0}]};
 },{'monitor.view':'connections'});
 const trend=page.locator('.connections-chart-panel');
 for(const [panel,label,content] of [[trend,'活动连接',/实际汇总 60 秒/],[page.locator('.connections-table-panel'),'连接详情',/历史连接明细已关闭/]]){
  assert.doesNotMatch(await panel.innerText(),content);
  await panel.getByRole('button',{name:label+'说明'}).focus();
  await page.locator('.setting-tooltip').getByText(content).waitFor();
  await page.keyboard.press('Escape');
 }
 const aligned=async(panel,selector)=>{
  const centers=await panel.locator('.page-heading').evaluate((el,selector)=>{
   return selector.split(',').flatMap(part=>{
    const nodes=[...el.querySelectorAll(part)];
    if(!nodes.length)throw Error('缺少标题行元素 '+part);
    return nodes.map(node=>{const b=node.getBoundingClientRect();return b.y+b.height/2});
   });
  },selector);
  await checkHeadingHelp(panel);
  assert(Math.max(...centers)-Math.min(...centers)<=1,'标题行中线偏移 '+centers);
 };
 const title='h2,h2>svg';
 await aligned(trend,title+',.chart-inline-stats>span,.chart-inline-stats strong,.monitor-selection,.monitor-actions button');
 const request=()=>new URL(calls.filter(x=>x[1].startsWith('/api/connections?')).at(-1)[1],'http://foxray.test').searchParams;
 const direction=page.locator('.monitor-search-row').getByRole('button',{name:/^(升序|降序)$/});
 await direction.click();await wait(140);
 assert.equal(request().get('sort'),'last_packet');assert.equal(request().get('direction'),'asc');
 await page.getByRole('button',{name:'按上传数据／速率排序'}).click();await wait(140);
 assert.equal(await direction.innerText(),'降序');
 await direction.click();await wait(140);
 assert.equal(request().get('sort'),'upload');assert.equal(request().get('direction'),'asc');
 await page.locator('.monitor-search-row [aria-label="重置所有筛选"]').click();await wait(140);
 assert.equal(request().get('sort'),null);
 const field=page.locator('input[aria-label="查询连接"]');
 await field.fill('www.example.org');await wait(470);assert.equal(request().get('query'),'www.example.org');
 await tab('WARP').click();await wait(350);assert.equal(await field.inputValue(),'');assert.equal(request().get('module'),'warp');assert.equal(request().get('query'),'');
 const details=page.locator('.connections-table-panel');
 await aligned(details,title+',.chart-inline-stats>span,.actions label');
 for(const width of [768,390]){
  await page.setViewportSize({width,height:900});
  await aligned(trend,title+',.monitor-selection,.monitor-actions button');
  await aligned(details,title+',.actions label,.actions input');
 }
 await page.setViewportSize({width:1440,height:900});
 await field.fill('warp.example.org');await wait(440);
 await page.locator('.monitor-search-row [aria-label="重置所有筛选"]').click();await wait(410);
 assert.equal(await field.inputValue(),'');assert.equal(request().get('query'),'');
 assert.deepEqual(errors,[]);console.log("PASS connection search, module switch and reset");await c.close();
}
{
 const {page,c,errors,button}=await open('proxy','path-diagnostic',390,844);
 const scope=page.locator('select[aria-label="路径判断范围"]'),start=button('开始探测');
 await scope.selectOption('lan',{force:true});
 await page.locator('input[aria-label="LAN 客户端来源 IP"]').fill("not-an-ip");assert(await start.isDisabled());
 await scope.selectOption('host',{force:true});assert(await start.isEnabled());
 await page.locator('input[aria-label="目标端口"]').fill('70000');assert(await start.isDisabled());
 await page.locator('select[aria-label="路径探测协议"]').selectOption("icmp",{force:true});assert(await start.isEnabled());
 assert.deepEqual(errors,[]);console.log('PASS path diagnostic scope, protocol and validation');await c.close();
}
for (const [kind,width] of [['dns',1440],['proxy',1440],['dns',390],['proxy',390],['dns',701],['proxy',768],['dns',901]]) {
 const {page,c,errors}=await open('proxy',kind+'-live',width,900,u=>{
   if(!u.pathname.endsWith('/observations'))return;
   const data=laneData(kind==='dns',12);
   for(const [index,hidden] of [[0,368],[1,8],[2,6]]){
     const stage=stages[index];
     for(let i=data.nodes.filter(n=>n.kind===stage).length;i<hidden+7;i++)
       data.nodes.push({id:stage+':extra-'+i,kind:stage,label:'选项 '+i,count:1});
   }
   return data;
 });
 const lane=page.locator('.proxy-live-page:visible'),boxes=lane.locator('.dns-live-stage > select');
 await boxes.first().waitFor();
 const metrics=await boxes.evaluateAll(items=>items.map(el=>{
   const css=getComputedStyle(el),ctx=document.createElement('canvas').getContext('2d');
   ctx.font=css.font;
   const label=el.selectedOptions[0].textContent;
   return {label,space:Math.floor(el.clientWidth-parseFloat(css.paddingLeft)-parseFloat(css.paddingRight)-ctx.measureText(label).width),
     symmetric:css.paddingLeft===css.paddingRight,align:css.textAlign,last:css.textAlignLast,
     arrow:css.backgroundImage!=='none',count:el.parentElement.querySelectorAll('.dns-live-node').length,
     aligned:Math.abs(el.getBoundingClientRect().left+el.offsetWidth/2-(el.parentElement.getBoundingClientRect().left+el.parentElement.offsetWidth/2))<1};
 }));
 console.log('topology',kind,width,metrics.map(m=>m.space));
 assert.deepEqual(metrics.map(m=>m.label),['其他 368 项','其他 8 项','其他 6 项']);
 for(const m of metrics)assert(m.symmetric&&m.arrow&&m.align==='center'&&m.last==='center'&&m.aligned&&m.space>=0&&m.count===7,JSON.stringify(m));
 if([1440,390].includes(width)){
    const bar=width===390?boxes.first():lane.locator('.dns-live-topology');
    await bar.screenshot({path:out+kind+'-center-'+width+'.png',animations:'disabled'});
 }
 await boxes.nth(2).selectOption({index:1});await wait(170);
 assert.equal(await lane.locator('[data-dns-node][aria-pressed=true]').count(),1);
 assert.deepEqual(errors,[]);await c.close();
}
for (const width of [1440,390]) {
 const {page,c,calls,errors}=await open('proxy','proxy-live',width,900,u=>{
  if(u.pathname.endsWith('/observations/row-0'))return {...laneData(false,1).items[0],flow_class:'隧道自身',entry:'WARP / 隧道自身',exit:'CloudflareWARP',outbound:'WARP',rule:'不适用',rule_id:''};
  if(!u.pathname.endsWith('/observations'))return;
  const data=laneData(false,1);
  Object.assign(data.items[0],{flow_class:u.searchParams.get('f_flow_class')||'客户端转发',entry:'WireGuard / wg0',outbound:'未确认',exit:'未确认',rule:'未采集',rule_id:''});
  if(u.searchParams.has('f_flow_class')) Object.assign(data.items[0],{entry:'WARP / 隧道自身',exit:'CloudflareWARP',outbound:'WARP',rule:'不适用'});
  return data;
 });
 const lane=page.locator('.proxy-live-page:visible');
 const row=lane.locator('.proxy-records-table tbody tr').first();
 const flowClass=row.locator('td[data-column=flow_class]');
 await flowClass.getByText('客户端转发',{exact:true}).waitFor();
 await lane.locator('select[aria-label="流量范围"]').selectOption('all',{force:true});
 await lane.getByRole('button',{name:'流量类型筛选',exact:true}).click();
 await page.locator('select[aria-label="流量类型筛选值"]').selectOption('隧道自身',{force:true});
 await flowClass.getByText('隧道自身',{exact:true}).waitFor();
 assert(calls.some(x=>new URL(x[1],'http://foxray.test').searchParams.get('f_flow_class')==='隧道自身'));
 await page.keyboard.press('Escape');
 await row.locator('.more-actions-trigger').click();
 await page.getByRole('menuitem',{name:'详情',exact:true}).click();
 await page.locator('dialog dt:text-is("流量类型") + dd',{hasText:/^隧道自身$/}).waitFor();
 await shot(page,'flow-class-'+width);
 assert.deepEqual(errors,[]);await c.close();
}
console.log("PASS tunnel flow class filter and details");
console.log('PASS DNS and proxy centered overflow labels, 7 slots, path selection');
await browser.close()})().catch(e=>{console.error(e);process.exit(1)});
