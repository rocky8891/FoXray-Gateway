// FoXray Gateway v0.9.260 — production bundle, synthetic API, no live server.
const fs=require("node:fs"),path=require("node:path"),assert=require("node:assert/strict");
const {chromium}=require("playwright");
const dist=path.resolve("frontend/dist");
assert(fs.existsSync(path.join(dist,"index.html")),"Build the production frontend first");
fs.mkdirSync("output/playwright",{recursive:true});
const state={version:'0.9.260',backend:'Go',frontend:'React',read_only:true,config:{enabled:false,mode:'manual',selected:'',interval:60,timeout:3,failures:3,hold:60,improvement:10,confirmations:2,route_profile:'gfw',capture_host:false,capture_lan:false,score_metrics:[],score_weights:{},bypass_ips:[],endpoints:[],rule_sets:[],custom_rules:[],default_dns:[],private_dns:[]},nodes:[],native:{nodes:[],subscriptions:[]},scores:[],state:{active:'',applied:false,last_switch:0,history:{}},components:{xray:true,warp:false,wireguard:false,komari:false},manager_settings:{status_refresh_seconds:3600,live_refresh_seconds:3600,presentation:{module_width_percent:100}},icmp_policy:{},proxy:{enabled:false}};
const mime={'.html':'text/html','.js':'text/javascript','.css':'text/css','.svg':'image/svg+xml','.wasm':'application/wasm'};
const out='output/playwright/p0260-';
let now=Math.floor(Date.now()/1000);
Object.assign(state,{version:'0.9.260',read_only:false,components:{xray:true,warp:true,wireguard:true,komari:false},monitoring_items:{_topology:{dns:{refresh_seconds:5},proxy:{refresh_seconds:5}}}});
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
const wait=ms=>new Promise(r=>setTimeout(r,ms));
const shot=(page,n)=>page.screenshot({path:out+n+'.png',animations:'disabled'});
(async()=>{const browser=await chromium.launch({headless:true});
const open=async(mod,tab,width=1440,height=900,override=null,more={})=>{
const c=await browser.newContext({locale:'zh-CN',timezoneId:'Asia/Shanghai',viewport:{width,height},deviceScaleFactor:1});
const page=await c.newPage();page.setDefaultTimeout(2300);
let errors=[],calls=[];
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
return {c,page,errors,calls,tab:n=>page.getByRole('tab',{name:n,exact:true}),button:n=>page.getByRole('button',{name:n,exact:true}),nav:n=>page.locator('nav[aria-label="功能模块"]').getByRole('button',{name:n,exact:true})};
};

for(const width of [1440,390]){
 let plans=[1,2].map(i=>({id:'pending-'+i,summary:'网络变更 '+i,expires:now+3600+180,status:'awaiting_confirmation'}));
 const {page,c,nav,tab,errors,calls}=await open('proxy','advanced',width,900,u=>{
  if(u.pathname==='/api/network/plans')return {plans,server_time:Math.floor(Date.now()/1000)+3600};
 });
 const banner=page.locator('.network-pending-banner');
 for(let i=1;i<=2;i++){
   await page.locator('dialog').getByText('网络变更 '+i,{exact:true}).waitFor();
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
 for(const name of ['DNS分流','代理分流','DNS诊断','转发路径诊断','自动切换','分流配置','高级设置']){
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
 console.log('PASS plans',width,'7 proxy tabs, log, home, expiry, removal');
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
 const nodes=lane.locator('[data-dns-node^="source:"]'),rows=lane.locator('.proxy-records-table tbody tr');
 assert.equal(await nodes.count(),7);
 assert((await lane.locator('.dns-live-stage select').first().innerText()).includes('其他 5 项'));
 await lane.locator('.dns-live-stage select').first().selectOption({index:1});await wait(170);
 assert.equal(await nodes.count(),7);assert.equal(await lane.locator('[data-dns-node][aria-pressed=true]').count(),1);
 await lane.locator('[data-dns-node][aria-pressed=true]').click();await wait(160);
 await shot(page,kind+'-7');
 await search.fill('slow');await wait(110);
 assert((await count.innerText()).includes('查询中'));assert.equal(await nodes.count(),0);assert.equal(await rows.count(),0);
 await search.fill('new');await wait(760);
 assert.equal(await rows.count(),1);assert((await rows.first().innerText()).includes('new.example.org'));
 await search.fill('fail');await lane.locator('.proxy-records-layout [role=alert]').first().waitFor();
 assert((await count.innerText()).includes('失败'));assert.equal(await rows.count(),0);assert.equal(await nodes.count(),0);
 assert(await button('暂停显示').isDisabled());
 await shot(page,kind+'-error');
 fail=false;await button('重试').click();await wait(140);assert.equal(await rows.count(),1);assert((await rows.first().innerText()).includes('fail.example.org'));
 await button('暂停显示').click();assert.equal(await rows.count(),1);await button('恢复显示').click();
 await search.fill('empty');await wait(180);assert.equal(await count.innerText(),'0 条符合条件');
 await search.fill('');await wait(190);assert.equal(await rows.count(),12);
 assert.deepEqual(errors,[]);console.log('PASS',kind,'7+5, selected path, slow, out of order, 503, retry, pause/resume, empty');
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
 assert.equal(await lane.locator('.proxy-records-table tbody tr').count(),0);
 assert(await lane.locator('.proxy-records-layout [role=alert]').first().evaluate(el=>el.getBoundingClientRect().bottom<=document.querySelector('.search-popover:not([hidden])').getBoundingClientRect().top));
 await shot(page,'mobile-'+kind+'-error');
 fail=false;await button('重试').click();
 await lane.locator('.proxy-records-table tbody tr').first().waitFor();
 assert.equal(await lane.locator('.proxy-records-table tbody tr').count(),1);
 assert.deepEqual(errors,[]);console.log('PASS',kind,'390 mobile retry');await c.close();
}
await browser.close()})().catch(e=>{console.error(e);process.exit(1)});
