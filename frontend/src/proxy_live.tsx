import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { RefreshCw, Search } from "lucide-react";
import { type Dict, type State, list, record } from "./api";
import { Button, ErrorLine, Modal, PageHeader, Panel, SettingInfo, Table, type Column, useResource } from "./ui";
import { CopyButton, Pagination } from "./resource_controls";
import { DNSTopology, DNSObservationDetail, formatDNSAnswers, type DNSRow, type DNSView } from "./dns_observations";
import "./dns_observations.css";
import { liveTopology } from "./live_topology";
import { AdaptiveSearch } from "./adaptive_search";
import { ResetFilters } from "./list_controls";
import { ActionMenu } from "./action_menu";
import { observationColumns, observationQuery, type ObservationFilters, type ObservationSort } from "./observation_controls";
import { RouteSimulation, type SimulationQuery } from "./route_simulation";
import { displayRuleName, flowDecision, FlowDecisionStatus } from "./flow_decision_status";
type RuleSnapshot={name:string;explanation?:string;position:number;action:string;outbound_tag:string;conditions:{field:string;label:string;values:string[];total:number}[];unshown_conditions:boolean};
type ProxyRow = {id:string;translated_source?:string;decision?:string;decision_tone?:string;rule_node?:string;flow_class?:string;time:number;source:string;destination:string;domain:string;domain_basis?:string;domain_note?:string;domain_status?:string;rule_status?:string;rule_note?:string;association_status?:string;association_note?:string;protocol:string;entry:string;rule:string;rule_id:string;policy_version:string;rule_snapshot?:RuleSnapshot;outbound:string;outbound_tag:string;exit:string;exit_expected:boolean;result:string;basis:string};
type LaneRow = {id:string;time:number;source:string;domain:string;entry:string;rule:string;result:string} & Partial<DNSRow & ProxyRow>;
type ObservationQuality = {total:number;business:number;system:number;entry_confirmed:number;exit_eligible:number;exit_confirmed:number;eligible:number;domain_core:number;domain_dns:number;domain_unidentified:number;domain_disabled:number;domain_ambiguous:number;domain_identified_rate:number;rule_confirmed:number;rule_missing:number;rule_not_applicable:number;rule_confirmed_rate:number;association_confirmed:number;association_unconfirmed:number;association_not_applicable:number;association_confirmed_rate:number;success:number;failure:number;diagnostics:number;failover:number;fallback:number;capacity_evicted:number;collection_dropped:number};
type ObservationView = Omit<DNSView,"items"> & {items:LaneRow[];collection?:Dict;quality?:ObservationQuality;matched_latest?:number;capacity?:number;retention_seconds?:number;refresh_seconds?:number;budget?:Dict;revision?:string};
// Align the first automatic refresh with a completed tunnel sample. Only
// server timestamps are compared; subsequent polls keep the configured cadence.
function tunnelRefreshDelay(view:ObservationView, interval:number) {
 const modules=record(view.collection?.modules);
 for(const key of ["wireguard","warp"]){
   const sample=record(modules[key]);
   const period=Number(sample.sampling_interval)*1000;
   const age=Math.round((view.updated-Number(sample.time))*1000);
   if(sample.available!==true||!Number.isFinite(age)||age<0||age>=period||period%interval!==0)continue;
   // A short margin absorbs ordinary variation in collector completion time.
   const delay=(period-age+300)%interval;
   return delay<500 && age<period-500 ? undefined : Math.max(500,delay);
 }
 return undefined;
}
const stamp=(t:number)=>t?new Date(t*1000).toLocaleString():"未更新";
const bytes=(value:unknown)=>{const n=Number(value);if(!Number.isFinite(n)||n<0)return "—";if(n<1024)return n+" B";if(n<1024*1024)return (n/1024).toFixed(1)+" KiB";return (n/1024/1024).toFixed(2)+" MiB"};
const targetLabel=(r:LaneRow)=>{
 if(!r.domain)return r.destination||"未采集";
 const port=String(r.destination||"").match(/:(\d+)$/)?.[1];
 return r.domain+(port?":"+port:"");
};
const targetTitle=(r:LaneRow)=>{
 const ip=r.destination||"未采集";
 if(r.domain)return ip+(r.domain_basis?" · "+r.domain_basis:"");
 return (r.domain_note||"未取得可靠域名")+" · "+ip;
};
const ruleLabel=(value:string)=>displayRuleName(value);
const proxyStages=[["source","来源"],["entry","接管入口"],["rule","分流决策"],["upstream","实际出站"],["exit","传输出口"]];
const dnsStages=[["source","来源"],["entry","解析入口"],["rule","DNS 决策"],["upstream","应答上游"],["exit","传输出口"]];
const resultName=(r:string)=>({REFUSED:"上游拒绝",NO_RESPONSE:"无应答",INVALID:"无效应答",selected:"已选择出站",observed:"已观测流量",blocked:"已阻断",NOERROR:"应答成功",NXDOMAIN:"域名不存在",BLOCKED:"已阻断",TIMEOUT:"超时",SERVFAIL:"解析失败"}[r]||r);
const sourceHost=(source:string)=>source.match(/^\[([^\]]+)\](?::\d+)?$/)?.[1] ?? source.replace(/^([^:]+):\d+$/,"$1");
const exitName=(value?:string)=>value?.replace(/（配置绑定）$/,"")||"未确认";
const exitEvidence=(row:Partial<ProxyRow>)=>row.exit==="无"?"无传输出口":exitName(row.exit)==="未确认"?"未取得实际出口证据":row.exit_expected?"配置绑定，尚无实际出口证据":"内核实测";
function proxyPath(r:ProxyRow){return ["source:"+sourceHost(r.source),"entry:"+r.entry,r.rule_node||"rule:"+r.policy_version+"|"+(r.rule_id||r.decision||r.rule),"upstream:"+r.outbound,"exit:"+exitName(r.exit)]}
const businessFlows=["局域网转发","客户端转发","隧道入站","隧道出站","隧道转发","本机接管","Xray 接管","待确认"];
const systemFlows=["访问本机","延迟检测","域名解析","速度检测","时间同步","后台通信","系统检测","隧道自身"];
const scopes={business:"业务流量",system:"系统流量",all:"全部流量"};
const rate=(n:number,d:number)=>d>0?(100*n/d).toFixed(1)+"%":"—";
const sampleRate=(n:number,d:number)=>d>0?rate(n,d)+"（"+n+"/"+d+"）":"—";
const observationStatus=(status?:string)=>({confirmed:"已确认",unconfirmed:"未确认",not_applicable:"无需关联",missing:"规则未获取",core:"核心识别",dns_inferred:"DNS 推断",unidentified:"未识别",ambiguous:"存在歧义",disabled:"已关闭"}[status||""]||"未确认");
function ProxyDetail({row,onClose,ruleOnly=false,value,warp,onDiagnose}:{row:ProxyRow;onClose:()=>void;ruleOnly?:boolean;value:Dict;warp:boolean;onDiagnose:(query:SimulationQuery)=>void}) {
 const [showRule,setShowRule]=useState(ruleOnly);
 const r=useResource<ProxyRow>("/api/proxy/observations/"+encodeURIComponent(row.id),0);
 const data=r.error?null:r.data;
 const snapshot=data?.rule_snapshot;
 const missingRule="规则未获取";
 const decision=data?flowDecision(data):null;
 const ruleFields: [string,string][]=[];
 if(data){
  ruleFields.push(["规则名称",decision?.label||ruleLabel(data.rule)]);
  ruleFields.push(["核心规则标识",data.rule_id||missingRule]);
  ruleFields.push(["配置版本",data.policy_version||missingRule]);
  ruleFields.push(["核心匹配顺序",snapshot?.position?"第 "+snapshot.position+" 条（事件时核心顺序）":"未取得事件时核心规则快照"]);
  if(snapshot){
   ruleFields.push(["规则含义",snapshot.explanation||"满足以下各字段条件时选择本条出口。"]);
   ruleFields.push(["规则动作",snapshot.action]);
   ruleFields.push(["规则指定出口",snapshot.outbound_tag]);
   const fieldsSeen=new Set(snapshot.conditions.map(c=>c.field));
   const conditions=[...snapshot.conditions,...[["domain","目标域名"],["ip","目标 IP"],["port","目标端口"],["network","传输协议"],["protocol","应用协议"]].filter(([field])=>!fieldsSeen.has(field)).map(([field,label])=>({field,label,values:["any（不限）"],total:1}))];
   for(const c of conditions) ruleFields.push([c.label,c.values.join("\n")+(c.total>c.values.length?"\n… 共 "+c.total+" 项，仅展示前 "+c.values.length+" 项":"")]);
   ruleFields.push(["快照说明","按核心事件携带的规则 ID 与配置版本取得的规则快照；名称为条件与动作摘要。不同字段共同约束，不表示所列每一项均命中。"+(snapshot.unshown_conditions?"含未展示的其他条件，公开快照不是完整规则。":"")]);
  } else {
   ruleFields.push(["快照状态","未取得此事件对应版本的规则快照，仅保留已采集标识；不使用当前规则重算历史命中。"]);
  }
 }
 const fields: [string,string][]=showRule?ruleFields:data?[["事件时间",stamp(data.time)],["原始来源",data.source],["目标",data.destination],["域名",data.domain||"未识别"],["域名证据",data.domain_basis||"无可靠域名"],["域名状态",observationStatus(data.domain_status)],["域名说明",data.domain_note||"未取得可靠 Host/SNI 或唯一 DNS 映射"],["协议",data.protocol],["流量类型",data.flow_class||"待确认"],["接管入口",data.entry],["分流决策",decision?.label||ruleLabel(data.rule)],["规则状态",observationStatus(data.rule_status)],["规则说明",data.rule_note||decision?.reason||""],["归属状态",observationStatus(data.association_status)],["归属说明",data.association_note||""],["核心规则标识",data.rule_id||missingRule],["配置版本",data.policy_version||missingRule],["实际选择出站",[data.outbound,data.outbound_tag].filter(Boolean).join(" · ")],["传输出口",exitName(data.exit)+(data.exit==="无"?"":" · "+exitEvidence(data))],["结果",resultName(data.result)],["依据与限制",data.basis]]:[];
 if(data&&!showRule){
  if(data.translated_source)fields.splice(2,0,[data.entry.startsWith("Xray")?"隧道中转来源":"SNAT 后来源",data.translated_source]);
  if(data.rule_status==="not_applicable"){
   for(let i=fields.length-1;i>=0;i--)if(["规则状态","核心规则标识","配置版本","归属状态","归属说明"].includes(fields[i][0]))fields.splice(i,1);
  }
 }
 const title=showRule?"命中规则详情":"连接观测详情";
 const text=fields.length?title+"\n"+fields.map(([k,v])=>k+"："+v).join("\n"):"";
 const port=String(data?.destination||"").match(/:(\d+)$/)?.[1]||"443";
 const simulation:SimulationQuery={domain:data?.domain||"",ip:String(data?.destination||"").replace(/^\[?([^\]:]+)\]?:(\d+)$/,"$1"),network:data?.protocol||"tcp",port,resolver:"",dns_network:"udp",protocol:"",warp:data?.outbound==="WARP"};
 return <Modal title={title} onClose={onClose} wide copyText={text} inlineCopy><ErrorLine error={r.error}/>{data&&<dl className="dns-live-detail">{fields.map(([k,v])=><div key={k}><dt>{k}</dt><dd style={{whiteSpace:"pre-wrap",overflowWrap:"anywhere"}}>{(k==="分流决策"||k==="规则名称")&&decision?<FlowDecisionStatus row={data} onClick={!showRule&&k==="分流决策"&&data.rule_id?()=>setShowRule(true):undefined}/>:v}</dd></div>)}</dl>}<div className="modal-actions">{showRule&&!ruleOnly&&<Button onClick={()=>setShowRule(false)}>返回连接详情</Button>}{data&&<RouteSimulation value={value} warp={warp} initial={simulation} onDiagnose={onDiagnose}/>}<Button onClick={()=>data&&onDiagnose(simulation)}>DNS诊断</Button><CopyButton text={text}/></div></Modal>;
}
export function ProxyLive({ state, active, onDiagnose }: { state: State; active: string; onDiagnose:(query:SimulationQuery)=>void }) {
 const settings = liveTopology(state), epochs = record(state.monitoring_items?._topology_epochs);
 return <>{(["dns", "proxy"] as const).map(kind => {
   const lane = settings[kind], visible = active === kind + "-live";
   const name = kind === "dns" ? "DNS" : "代理";
   if (!settings.enabled || !lane.enabled) return visible ? (
     <Panel key={kind}>
       <PageHeader title={name + "实时分流拓扑"} />
       <p className="muted" role="status">{settings.enabled ? name + "实时拓扑已关闭" : "DNS & 代理实时拓扑总开关已关闭"}，已停止采集并清空内存记录。可在代理的高级设置中重新开启。</p>
     </Panel>
   ) : null;
   return <LiveLane key={kind + "-" + lane.retention_minutes + "-" + lane.capacity + "-" + String(epochs[kind])} kind={kind} state={state} active={visible} onDiagnose={onDiagnose}/>;
 })}</>;
}
function LiveLane({kind,state,active,onDiagnose}:{kind:"dns"|"proxy";state:State;active:boolean;onDiagnose:(query:SimulationQuery)=>void}) {
 const lane = liveTopology(state)[kind];
 const interval=lane.refresh_seconds*1000,isDNS=kind==="dns",name=isDNS?"DNS":"代理",widthKey=kind+"-live-records";
 const [scope,setScope]=useState<keyof typeof scopes>("business");
 const [search,setSearch]=useState(""),[filter,setFilter]=useState(""),[domainState,setDomainState]=useState("");
 const [page,setPage]=useState(1),[size,setSize]=useState(20),[filters,setFilters]=useState<ObservationFilters>({}),[sort,setSort]=useState<ObservationSort>({key:"time",direction:-1});
 const [selectedId,setSelectedId]=useState<string|null>(null),[detail,setDetail]=useState<LaneRow|null>(null);
 const [ruleOnly,setRuleOnly]=useState(false);
 const [simulation,setSimulation]=useState<SimulationQuery>();
 const [settled,setSettled]=useState("");
 const typing=search!==settled;
 useEffect(()=>{
   if(!typing)return;
   const timer=setTimeout(()=>{setSettled(search);setPage(1)},275);
   return ()=>clearTimeout(timer);
 },[search,typing]);
 const query=observationQuery(settled,filter,page,size,filters,sort);
 if(!isDNS)query.set("scope",scope);
 if(domainState)query.set("domain_state",domainState);
 const path=(isDNS?"/api/network/dns/observations?":"/api/proxy/observations?")+query;
 const r=useResource<ObservationView>(path,interval,active&&!typing,false,isDNS?undefined:tunnelRefreshDelay);
 const error=!typing&&r.errorPath===path?r.error:"";
 const data=!typing&&r.dataPath===path&&!error?r.data:null;
 const upstreams=useResource<Dict>("/api/network/dns/upstreams",interval,active&&isDNS,true);
 const warpMode=useResource<Dict>("/api/warp/host-mode",interval,active&&state.components.warp,true);
 const warp=warpMode.data ?? undefined;
 const selected=data?.items?.find(row=>row.id===selectedId)??null;
 // Hold the space above the search field while waiting, without showing the previous graph.
 const graph=useRef<HTMLDivElement>(null),graphHeight=useRef(0);
 useLayoutEffect(()=>{
   const element=graph.current;
   if(!active||!element||!data)return;
   const measure=()=>{if(element.offsetHeight)graphHeight.current=element.offsetHeight};
   measure();
   const observer=new ResizeObserver(measure);
   observer.observe(element);
   return ()=>observer.disconnect();
 },[active,!!data]);
 const policy=record(upstreams.data?.system_policy),collection=data?.collection;
 const ruleSet=list(state.config.rule_sets).find(r=>r.id===state.config.active_rule_set);
 const node=state.nodes.find(n=>n.active);
 const capture=state.state.recovery_issue?"接管恢复失败":state.components.warp && (warpMode.error || !warp)?"WARP 状态未确认":warp?.active?"WARP":state.proxy.enabled?"Xray":"关闭接管";
 const range=state.components.warp && (warpMode.error || !warp)?"":warp?.active?(warp.lan_active?"本机 + LAN":"本机"):[state.config.capture_host?"本机":"",state.config.capture_lan?"LAN":""].filter(Boolean).join(" + ");
 const total=data?.total||0,currentPage=data?.page||1;
 const change=()=>{setPage(1);setSelectedId(null)};
 const changeFilter=(id:string)=>{setFilter(id);change()};
 const changeFilters=(f:ObservationFilters|((old:ObservationFilters)=>ObservationFilters))=>{setFilters(f);change()};
 const openDetail=(row:LaneRow,rule=false)=>{setRuleOnly(rule);setSelectedId(row.id);setDetail(row)};
 const rowIP=(row:LaneRow)=>String(row.destination||"").replace(/^\[?([^\]:]+)\]?(?::\d+)?$/,"$1");
 const rowPort=(row:LaneRow)=>String(String(row.destination||"").match(/:(\d+)$/)?.[1]||"443");
 const rowSimulation=(row:LaneRow):SimulationQuery=>({domain:row.domain||"",ip:rowIP(row),network:row.protocol||"tcp",port:rowPort(row),resolver:"",dns_network:"udp",protocol:"",warp:row.outbound==="WARP"});
 const copyObservation=(row:LaneRow)=>{void navigator.clipboard?.writeText(JSON.stringify(row,null,2))};
 const reset=()=>{setSettled("");setSearch("");setFilter("");setDomainState("");setFilters({});setSort({key:"time",direction:-1});change()};
 const collectionName=isDNS?(error?"读取失败":!data?"读取中":upstreams.error?"状态读取失败":!upstreams.data?"状态未确认":policy.ready?"采集运行中":"解析器未就绪"):
 ({disabled:"采集已关闭",waiting:"等待首次采集",unavailable:"采集不可用",ready:"采集运行中"}[String(collection?.state)]||"状态未确认");
 const captureCard=["接管模式与范围",capture+(capture!=="关闭接管"&&range?" · "+range:""),state.state.recovery_issue?"error":capture==="关闭接管"||capture==="WARP 状态未确认"?"muted":"success"];
 const ruleCard=["活动规则集",String(ruleSet?.name||state.config.active_rule_set||state.config.route_profile||"未确认"),ruleSet?"success":"muted"];
 const collectionTone=error||(isDNS&&upstreams.error)||collection?.state==="unavailable"?"error":isDNS?(data&&upstreams.data?(policy.ready?"success":"warning"):"muted") :collection?.state==="ready"?"success":collection?.state==="waiting"?"warning":"muted";
 const cards=isDNS?[
 ["DNS 运行状态",upstreams.error?"读取失败":!upstreams.data?"读取中":policy.ready?"本地策略就绪":"策略未就绪",upstreams.error?"error":!upstreams.data?"muted":policy.ready?"success":"warning"],
 captureCard,ruleCard,["查询采集状态",collectionName,collectionTone],
 ]:[
 captureCard,
 ["当前默认出口",state.components.warp && (warpMode.error || !warp)?"WARP 状态未确认":warp?.active?"WARP":state.proxy.enabled?node?.name||String(state.config.selected||"未确认"):"系统路由",capture==="WARP 状态未确认"||state.proxy.enabled&&!node&&!state.config.selected?"muted":"success"],
 ruleCard,["连接采集状态",error?"读取失败":collectionName,collectionTone],
 ];
 const forwarderStatus=(value:unknown,yes:string,no:string)=>upstreams.error?["读取失败","error"]:!upstreams.data?["读取中","muted"]:value===true?[yes,"success"]:value===false?[no,"warning"]:["未确认","muted"];
 const forwarder=[["dnsmasq",...forwarderStatus(upstreams.data?.dnsmasq_active,"运行中","未运行")],["开机自启",...forwarderStatus(upstreams.data?.dnsmasq_enabled,"已开启","未开启")]];
 const resultOptions=(isDNS?["NOERROR","NXDOMAIN","BLOCKED","TIMEOUT","SERVFAIL","REFUSED","NO_RESPONSE","INVALID"]:["selected","observed","blocked"]).map(v=>[v,resultName(v)]);
 const columns:Column<LaneRow>[]=[
 {key:"sequence",label:"序号",fixedWidth:42,render:(_r,i)=>(currentPage-1)*size+i+1},
 {key:"time",label:"时间",render:r=>stamp(r.time)},
 {key:"source",label:"来源",render:r=>r.source},
 {key:isDNS?"domain":"destination",label:isDNS?"域名":"目标 / 域名",render:r=><button type="button" className="link-button" title={isDNS?undefined:targetTitle(r)} aria-pressed={selected?.id===r.id} onClick={()=>setSelectedId(selected?.id===r.id?null:r.id)}>{isDNS?r.domain:targetLabel(r)}</button>},
 ...(isDNS?[
 {key:"type",label:"类型",render:(r:LaneRow)=>r.type},
 {key:"answers",label:"解析 IP",render:(r:LaneRow)=>{const a=formatDNSAnswers(r.answers,r.answer_ips);return <span title={a.full||undefined}>{a.display}</span>}},
 ]:[{key:"protocol",label:"协议",render:(r:LaneRow)=>r.protocol},{key:"flow_class",label:"流量类型",render:(r:LaneRow)=>r.flow_class||"待确认"}]),
 {key:"entry",label:"入口",render:r=>r.entry},
 {key:"rule",label:"分流决策",render:r=><FlowDecisionStatus row={r} onClick={r.rule_id&&r.rule_id!=="unknown"?()=>{setRuleOnly(true);setDetail(r)}:undefined}/>},
 ...(isDNS?[
 {key:"upstream",label:"应答上游",render:(r:LaneRow)=>r.upstream||"未获有效应答"},
 {key:"final_action",label:"转发动作",render:(r:LaneRow)=>({direct:"直连",proxy:"代理",warp:"WARP",block:"阻断",private:"域名指定／系统路由"}[r.final_action||""]||r.final_action||"未确认")},
 {key:"duration_ms",label:"耗时",render:(r:LaneRow)=>(r.duration_ms??0).toFixed(1)+" ms"},
 {key:"failover",label:"备用切换",render:(r:LaneRow)=>r.failover?"是":"否"},
 {key:"fallback",label:"跨组回退",render:(r:LaneRow)=>r.fallback?"是":"否"},
 ]:[{key:"outbound",label:"实际出站",render:(r:LaneRow)=>r.outbound}]),
 {key:isDNS?"expected_exit":"exit",label:"传输出口",render:r=>isDNS?r.expected_exit||"未确认":<span title={exitEvidence(r)}>{exitName(r.exit)}</span>},
 {key:"result",label:"结果",render:r=>resultName(r.result)},
 {key:"actions",label:"操作",fixedWidth:64,inlineAction:true,render:r=><ActionMenu label={name+"记录"} items={[
   {label:"详情",onClick:()=>openDetail(r)},
   {label:"命中规则",disabled:!r.rule_id||r.rule_id==="unknown",onClick:()=>openDetail(r,true)},
   {label:"域名识别依据",disabled:!r.domain&&!r.domain_basis&&!r.domain_note,onClick:()=>openDetail(r)},
   ...(!isDNS ? [
     {label:"分流模拟",divider:true,onClick:()=>setSimulation(rowSimulation(r))},
     {label:"DNS 诊断",onClick:()=>onDiagnose(rowSimulation(r))},
   ] : []),
   {label:"复制连接信息",onClick:()=>copyObservation(r)},
 ]}/>},
 ];
 const controlled=observationColumns(columns,filters,sort,changeFilters,s=>{setSort(s);change()}, {
 flow_class:(scope==="all"?[...businessFlows,...systemFlows]:scope==="system"?systemFlows:businessFlows).map(v=>[v,v]),
 result:resultOptions,protocol:["tcp","udp","icmp","icmpv6"].map(v=>[v,v.toUpperCase()]),type:["A","AAAA","CNAME","MX","TXT","HTTPS","PTR","NS","SOA","SRV","SVCB"].map(v=>[v,v]),
 final_action:[["direct","直连"],["proxy","代理"],["warp","WARP"],["block","阻断"],["private","域名指定／系统路由"]],failover:[["true","是"],["false","否"]],fallback:[["true","是"],["false","否"]],
 });
 const filtered=!!search||!!filter||!!domainState||Object.values(filters).some(f=>f.text||f.min||f.max);
 const activeFilters=filtered||sort.key!=="time"||sort.direction!==-1;
 const emptyText=error?"观测读取失败，请在记录区重试":collection?.state==="disabled"?"采集已关闭":collection?.state==="unavailable"?"采集不可用":activeFilters?"没有符合条件的记录":isDNS?"当前保留窗口暂无 DNS 查询":"当前保留窗口暂无连接观测";
 const q=data?.quality;
 const topologySummary=error?"查询失败":!data?"查询中…":[
  total+" 条"+(isDNS?"查询":scope==="business"?"业务记录":scope==="system"?"系统记录":"记录"),
  data.updated?"刷新于 "+new Date(data.updated*1000).toLocaleTimeString("zh-CN",{hour12:false}):"未刷新",
 ].join(" · ");
 const warning=q?.collection_dropped||q?.capacity_evicted;
 const modules=record(collection?.modules);
 const sampling=["wireguard","warp"].map(key=>{
   const seconds=Number(record(modules[key]).sampling_interval);
   return seconds>0?(key==="wireguard"?"WireGuard":"WARP")+" "+seconds+" 秒":"";
 }).filter(Boolean).join(" · ");
 const details=<div className="topology-details">
   <strong>{isDNS?"DNS 查询":scopes[scope]}{filtered?" · 已筛选":""}</strong>
   <dl>
    <dt>最新匹配记录</dt><dd>{data?.matched_latest?stamp(data.matched_latest):"—"}</dd>
    <dt>自动刷新</dt><dd>每 {lane.refresh_seconds} 秒</dd>
    {sampling&&<><dt>连接采集</dt><dd>{sampling}</dd></>}
    <dt>保留窗口</dt><dd>最近 {lane.retention_minutes} 分钟</dd>
    <dt>窗口占用</dt><dd>{data?.retained??"—"} / {data?.capacity??lane.capacity} 条</dd>
   </dl>
   {q&&isDNS&&<><strong>窗口统计</strong><dl>
     <dt>规则确认</dt><dd>{rate(q.rule_confirmed,q.eligible)}</dd>
     <dt>备用切换</dt><dd>{q.failover} 次</dd>
     <dt>跨组回退</dt><dd>{q.fallback} 次</dd>
   </dl></>}
   {q&&!isDNS&&scope==="all"&&<dl><dt>当前结果</dt><dd>业务 {q.business} · 系统 {q.system}</dd></dl>}
   {q&&!isDNS&&scope!=="system"&&<><strong>业务识别质量</strong><dl>
     <dt>域名识别</dt><dd>{rate(q.domain_core+q.domain_dns,q.eligible)}{q.eligible>0&&<> · 核心 {q.domain_core} / DNS {q.domain_dns}</>}</dd>
     <dt>规则确认</dt><dd>{sampleRate(q.rule_confirmed,q.eligible)}</dd>
     <dt>入口确认</dt><dd>{sampleRate(q.entry_confirmed,q.business)}</dd>
     <dt>出口实测</dt><dd>{sampleRate(q.exit_confirmed,q.exit_eligible)}</dd>
   </dl><div className="muted">域名和规则不含局域网转发。出口实测不含阻断，配置绑定不算实测。— 表示无样本。</div></>}
   {!isDNS&&scope==="system"&&<div className="muted">访问本机、检测和隧道后台流量不计入业务确认率。</div>}
   {data?.budget&&<><strong>查询详情</strong>
     <dl><dt>查询版本 / 点数</dt><dd>{data.revision||"—"} / {String(data.budget.total_points??"—")}</dd>
     <dt>响应估算</dt><dd>{bytes(data.budget.estimated_response_bytes)} / {bytes(data.budget.max_response_bytes)}</dd>
     {q&&!isDNS&&scope!=="system"&&<><dt>未识别 / 缺规则 / 归属未确认</dt><dd>{q.domain_unidentified} / {q.rule_missing} / {q.association_unconfirmed}</dd></>}
     {q&&!!warning&&<><dt>容量淘汰 / 丢弃</dt><dd>{q.capacity_evicted} / {q.collection_dropped}</dd></>}
     </dl><div className="muted">重启后清空。刷新时间不代表最新记录时间。</div>
   </>}
 </div>;
 return <div className="proxy-live-page" hidden={!active} aria-label={name+"分流"}>
 <Panel className="proxy-live-status"><PageHeader title={name+"实时状态"} actions={isDNS?<div className="proxy-dns-forwarder-inline" aria-label="DNS 本地转发状态">{forwarder.map(([label,value,tone])=><div key={label}><span>{label}：</span><strong className="proxy-summary-value" data-tone={tone}>{value}</strong></div>)}</div>:undefined} description={isDNS?"仅统计进入 FoXray 解析器的查询；客户端及外部解析器缓存、DoH/DoT 不在此范围。服务与策略就绪不代表已验证外部解析成功。":"当前默认出口来自已应用状态；每条连接实际出站以事件证据为准。"}/><div className="xray-runtime-summary">{cards.map(([label,value,tone])=><div key={label}><span>{label}</span><strong className="proxy-summary-value" data-tone={tone} title={value}>{value}</strong></div>)}</div><ErrorLine error={state.state.recovery_issue?"接管恢复失败："+state.state.recovery_issue+"；已保存的接管配置保留。":""}/></Panel>
 <Panel className="proxy-topology-panel"><PageHeader title={name+"实时分流拓扑"} titleExtra={<>{!isDNS&&<select className="proxy-flow-scope" aria-label="流量范围" value={scope} onChange={e=>{setScope(e.target.value as keyof typeof scopes);reset()}}>{Object.entries(scopes).map(([key,label])=><option key={key} value={key}>{label}</option>)}</select>}<div className="path-summary path-legend small" aria-label="拓扑连线图例"><span><i className="observed-line"/>已观测</span><span><i className="expected-line"/>推演</span></div></>} actions={<div className="proxy-topology-meta" aria-label="拓扑状态信息">
   <SettingInfo label={topologySummary+"，查看拓扑统计"} text={details}>
    <span className="proxy-topology-summary">{topologySummary}</span>
    {!!warning&&<span className="proxy-topology-alert"> · 有{q?.collection_dropped&&q.capacity_evicted?"丢弃和淘汰":q?.collection_dropped?"丢弃":"淘汰"}</span>}
   </SettingInfo>
 </div>} description={isDNS?"实线为已观测路径，虚线为推演路径。缺少依据的环节显示未确认。":"实线为已观测路径，虚线为推演或缺少证据的环节。WireGuard 按原始报文区分入站和出站。阻断和访问本机的连接都没有传输出口，统一显示「无」。回包不代表最终出口。可在连接记录按流量类型筛选，查看详情中的依据与限制。"}/><ErrorLine error={error}/>
 <div className="proxy-topology-content" ref={graph} style={{minHeight:!data&&!error?graphHeight.current:undefined}}>{data&&data.total>0?<DNSTopology data={data} filter={filter} selected={isDNS?selected as DNSRow:null} selectedExpected={!isDNS&&selected?selected.exit_expected:undefined} selectedPath={!isDNS&&selected?proxyPath(selected as ProxyRow):undefined} onFilter={changeFilter} onClearHighlight={()=>setSelectedId(null)} stageLabels={isDNS?dnsStages:proxyStages} label={name+"实时分流拓扑"}/>:<p className="muted">{!data&&!error?"正在读取…":emptyText}</p>}
   {filter&&(error||(data&&(!data.total||!data.nodes?.some(n=>n.id===filter))))&&
     <button className="link-button" type="button" onClick={()=>changeFilter("")}>清除路径筛选</button>}
 </div>
 </Panel>
 <Panel className="proxy-records-panel"><PageHeader title={isDNS?"DNS 查询记录":"连接记录"} description={collection?.note?String(collection.note):data?.coverage}/>
 <div className="proxy-records-layout">
 <ErrorLine error={error?"查询失败，未显示旧记录。"+error:""}/>
 <div className="management-toolbar"><div className="proxy-live-toolbar-inputs">
 <Button onClick={()=>{void r.refreshLatest();if(isDNS)void upstreams.refreshLatest();if(state.components.warp)void warpMode.refreshLatest()}}><RefreshCw/>{error?"重试":"刷新"}</Button>
 <AdaptiveSearch tableWidthKey={widthKey}><Search size={18}/><input aria-label={name+"记录搜索"} aria-describedby={kind+"-record-count"} placeholder={isDNS?"搜索客户端、域名或应答 IP":"搜索客户端、域名或目标 IP"} value={search} onKeyDown={e=>{if(e.key==="Enter"&&!e.nativeEvent.isComposing){setSettled(search);change()}}} onChange={e=>{setSearch(e.target.value);setSelectedId(null)}}/><span id={kind+"-record-count"} className="proxy-search-count" title={filter?"已筛选路径":"当前搜索与筛选结果"}>{error?"查询失败":!data?"查询中…":total+" 条符合条件"}{filter?" · 路径":""}</span></AdaptiveSearch>
 <select aria-label={name+"快捷筛选"} value={domainState} onChange={e=>{setDomainState(e.target.value);change()}}>
  <option value="">快捷筛选</option>{(isDNS||scope!=="system")&&<><option value="identified">已识别域名</option>{!isDNS&&<><option value="dns">DNS 推断</option><option value="unidentified">域名未识别</option><option value="association_unconfirmed">无法唯一关联</option><option value="lan">局域网转发</option></>}<option value="rule_missing">规则未获取</option><option value="default_direct">默认直连</option><option value="blocked">阻断</option></>}{!isDNS&&scope!=="business"&&<><option value="local">访问本机</option><option value="system">系统检测</option><option value="tunnel">隧道后台</option></>}
 </select>
 <ResetFilters active={activeFilters} summary="搜索、排序、列筛选和路径选择" onClick={reset}/></div>
 </div>
 {error?null:!data&&<p className="muted proxy-empty" role="status">查询中…</p>}
 <div className="proxy-records-table" hidden={!data}>
   <Table rows={data?.items ?? []} keepHeaders paginate={false} rowKey={r=>r.id} columnSizingKey={widthKey}
     paginationResetKey={scope+observationQuery(settled,filter,1,size,filters,sort).toString()}
     columns={controlled}/>
 </div>
 {data&&<>
 {!total&&<p className="muted proxy-empty" role="status">{emptyText}</p>}
 <div className="proxy-records-pagination"><Pagination value={{automatic:false,autoPageSize:undefined,items:data?.items||[],page:currentPage,pageSize:size,pageCount:Math.max(1,Math.ceil(total/size)),start:total?(currentPage-1)*size:0,end:Math.min(currentPage*size,total),count:total,setPage:p=>{setPage(p);setSelectedId(null)},setPageSize:v=>{setSize(v||20);change()}}}/></div>
 </>}
 </div></Panel>
 {active&&simulation&&<RouteSimulation value={state.config} warp={state.components.warp===true} initial={simulation} onDiagnose={onDiagnose} onDismiss={()=>setSimulation(undefined)}/>}
 {active&&detail&&(isDNS?<DNSObservationDetail key={detail.id+String(ruleOnly)} row={detail as DNSRow} ruleOnly={ruleOnly} onClose={()=>setDetail(null)}/>:<ProxyDetail key={detail.id+String(ruleOnly)} row={detail as ProxyRow} ruleOnly={ruleOnly} onClose={()=>setDetail(null)} value={state.config} warp={state.components.warp===true} onDiagnose={onDiagnose}/>)}
 </div>;
}
