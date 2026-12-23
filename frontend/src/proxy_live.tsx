import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Pause, Play, RefreshCw, Search } from "lucide-react";
import { type Dict, type State, list, record } from "./api";
import { Button, ErrorLine, Modal, PageHeader, Panel, Table, type Column, useResource, useStickyState } from "./ui";
import { type Draft } from "./drafts";
import { ToolbarDrafts } from "./toolbar_drafts";
import { CopyButton, Pagination } from "./resource_controls";
import { DNSTopology, DNSObservationDetail, formatDNSAnswers, type DNSRow, type DNSView } from "./dns_observations";
import "./dns_observations.css";
import { liveTopology } from "./live_topology";
import { AdaptiveSearch } from "./adaptive_search";
import { ResetFilters } from "./list_controls";
import { observationColumns, observationQuery, type ObservationFilters, type ObservationSort } from "./observation_controls";
type RuleSnapshot={name:string;explanation?:string;position:number;action:string;outbound_tag:string;conditions:{field:string;label:string;values:string[];total:number}[];unshown_conditions:boolean};
type ProxyRow = {id:string;flow_class?:string;time:number;source:string;destination:string;domain:string;protocol:string;entry:string;rule:string;rule_id:string;policy_version:string;rule_snapshot?:RuleSnapshot;outbound:string;outbound_tag:string;exit:string;exit_expected:boolean;result:string;basis:string};
type LaneRow = {id:string;time:number;source:string;domain:string;entry:string;rule:string;result:string} & Partial<DNSRow & ProxyRow>;
type ObservationView = Omit<DNSView,"items"> & {items:LaneRow[];collection?:Dict};
const stamp=(t:number)=>t?new Date(t*1000).toLocaleString():"未更新";
const targetLabel=(r:LaneRow)=>{
 if(!r.domain)return r.destination||"未采集";
 const port=String(r.destination||"").match(/:(\d+)$/)?.[1];
 return r.domain+(port?":"+port:"");
};
const proxyStages=[["source","来源"],["entry","接管入口"],["rule","分流决策"],["upstream","实际出站"],["exit","传输出口"]];
const dnsStages=[["source","来源"],["entry","解析入口"],["rule","DNS 决策"],["upstream","应答上游"],["exit","传输出口"]];
const resultName=(r:string)=>({REFUSED:"上游拒绝",NO_RESPONSE:"无应答",INVALID:"无效应答",selected:"已选择出站",observed:"已观测流量",blocked:"已阻断",NOERROR:"应答成功",NXDOMAIN:"域名不存在",BLOCKED:"已阻断",TIMEOUT:"超时",SERVFAIL:"解析失败"}[r]||r);
function proxyPath(r:ProxyRow){return ["source:"+r.source,"entry:"+r.entry,"rule:"+r.policy_version+"|"+(r.rule_id||r.rule),"upstream:"+r.outbound,"exit:"+r.exit]}
function ProxyDetail({row,onClose,ruleOnly=false}:{row:ProxyRow;onClose:()=>void;ruleOnly?:boolean}) {
 const [showRule,setShowRule]=useState(ruleOnly);
 const r=useResource<ProxyRow>("/api/proxy/observations/"+encodeURIComponent(row.id),0);
 const data=r.error?null:r.data;
 const snapshot=data?.rule_snapshot;
 const missingRule=data?.rule==="不适用"?"不适用":"未采集";
 const ruleFields=data?[["规则名称",data.rule],["核心规则标识",data.rule_id||missingRule],["配置版本",data.policy_version||missingRule],...(snapshot?[["规则含义",snapshot.explanation||"满足以下各字段条件时选择本条出口。"],["匹配顺序","第 "+snapshot.position+" 条（事件时核心顺序）"],["规则动作",snapshot.action],["规则指定出口",snapshot.outbound_tag],...[...snapshot.conditions,...[["domain","目标域名"],["ip","目标 IP"],["port","目标端口"],["network","传输协议"],["protocol","应用协议"]].filter(([field])=>!snapshot.conditions.some(c=>c.field===field)).map(([field,label])=>({field,label,values:["any（不限）"],total:1}))].map(c=>[c.label,c.values.join("\n")+(c.total>c.values.length?"\n… 共 "+c.total+" 项，仅展示前 "+c.values.length+" 项":"")]),["快照说明","按核心事件携带的规则 ID 与配置版本取得的规则快照；名称为条件与动作摘要。不同字段共同约束，不表示所列每一项均命中。"+(snapshot.unshown_conditions?"含未展示的其他条件，公开快照不是完整规则。":"")]]:[["快照状态","未取得此事件对应版本的规则快照，仅保留已采集标识；不使用当前规则重算历史命中。"]])]:[];
 const fields=showRule?ruleFields:data?[["事件时间",stamp(data.time)],["来源",data.source],["目标",data.destination],["域名",data.domain||"未采集"],["协议",data.protocol],["流量类型",data.flow_class||"待确认"],["接管入口",data.entry],["命中规则",data.rule],["核心规则标识",data.rule_id||missingRule],["配置版本",data.policy_version||missingRule],["实际选择出站",[data.outbound,data.outbound_tag].filter(Boolean).join(" · ")],["传输出口",data.exit+(data.exit_expected&&data.exit!=="未确认"?" · 推演／配置依据":"")],["结果",resultName(data.result)],["依据与限制",data.basis]]:[];
 const title=showRule?"命中规则详情":"连接观测详情";
 const text=fields.length?title+"\n"+fields.map(([k,v])=>k+"："+v).join("\n"):"";
 return <Modal title={title} onClose={onClose} wide copyText={text} inlineCopy><ErrorLine error={r.error}/>{data&&<dl className="dns-live-detail">{fields.map(([k,v])=><div key={k}><dt>{k}</dt><dd style={{whiteSpace:"pre-wrap",overflowWrap:"anywhere"}}>{k==="命中规则"&&data.rule_id?<button type="button" className="link-button" onClick={()=>setShowRule(true)}>{v}</button>:v}</dd></div>)}</dl>}<div className="modal-actions">{showRule&&!ruleOnly&&<Button onClick={()=>setShowRule(false)}>返回连接详情</Button>}<CopyButton text={text}/></div></Modal>;
}
export function ProxyLive({ state, active, onLocateDraft }: { state: State; active: string; onLocateDraft?: (item: Draft) => void }) {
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
   return <LiveLane key={kind + "-" + lane.retention_minutes + "-" + lane.capacity + "-" + String(epochs[kind])} kind={kind} state={state} active={visible} onLocateDraft={onLocateDraft}/>;
 })}</>;
}
function LiveLane({kind,state,active,onLocateDraft}:{kind:"dns"|"proxy";state:State;active:boolean;onLocateDraft?:(item:Draft)=>void}) {
 const lane = liveTopology(state)[kind];
 const interval=lane.refresh_seconds*1000,isDNS=kind==="dns",name=isDNS?"DNS":"代理",widthKey=kind+"-live-records";
 const [paused,setPaused]=useState(false),[search,setSearch]=useState(""),[filter,setFilter]=useState("");
 const [page,setPage]=useState(1),[size,setSize]=useState(20),[filters,setFilters]=useState<ObservationFilters>({}),[sort,setSort]=useState<ObservationSort>({key:"time",direction:-1});
 const [selectedId,setSelectedId]=useState<string|null>(null),[detail,setDetail]=useState<LaneRow|null>(null);
 const [ruleOnly,setRuleOnly]=useState(false);
 const [settled,setSettled]=useState("");
 const typing=search!==settled;
 useEffect(()=>{
   if(!typing||paused)return;
   const timer=setTimeout(()=>{setSettled(search);setPage(1)},275);
   return ()=>clearTimeout(timer);
 },[search,typing,paused]);
 const query=observationQuery(settled,filter,page,size,filters,sort);
 const path=(isDNS?"/api/network/dns/observations?":"/api/proxy/observations?")+query;
 const r=useResource<ObservationView>(path,interval,active&&!paused&&!typing);
 const error=!typing&&r.errorPath===path?r.error:"";
 const result=!typing&&r.dataPath===path&&!error?r.data:null;
 const upstreams=useResource<Dict>("/api/network/dns/upstreams",interval,active&&isDNS&&!paused,true);
 const warpMode=useResource<Dict>("/api/warp/host-mode",interval,active&&!paused&&state.components.warp,true);
 const warp=warpMode.data ?? undefined;
 const [frozen,setFrozen]=useState<{state:State;warp?:Dict;data:ObservationView|null;upstreams:Dict|null;error:string;upstreamError:string;warpError:string}>();
 const current=paused&&frozen?frozen:{state,warp,data:result,upstreams:upstreams.data,error,upstreamError:upstreams.error,warpError:warpMode.error};
 const data=current.data,visibleState=current.state,visibleWarp=current.warp;
 const selected=data?.items?.find(row=>row.id===selectedId)??null;
 const togglePause=()=>{if(!paused&&data)setFrozen(structuredClone(current));setPaused(v=>!v)};
 // Hold the space above the search field while waiting, without showing the previous graph.
 const records=useRef<HTMLDivElement>(null);
 const graph=useRef<HTMLDivElement>(null),graphHeight=useRef(0);
 const actionsRef=useRef<HTMLDivElement>(null);
 const actionsStuck=useStickyState(actionsRef,active);
 useLayoutEffect(()=>{
   const element=graph.current;
   if(!active||!element||!data)return;
   const measure=()=>{if(element.offsetHeight)graphHeight.current=element.offsetHeight};
   measure();
   const observer=new ResizeObserver(measure);
   observer.observe(element);
   return ()=>observer.disconnect();
 },[active,data]);
 const policy=record(current.upstreams?.system_policy),collection=data?.collection;
 const ruleSet=list(visibleState.config.rule_sets).find(r=>r.id===visibleState.config.active_rule_set);
 const node=visibleState.nodes.find(n=>n.active);
 const capture=visibleState.state.recovery_issue?"接管恢复失败":visibleState.components.warp && (current.warpError || !visibleWarp)?"WARP 状态未确认":visibleWarp?.active?"WARP":visibleState.proxy.enabled?"Xray":"关闭接管";
 const range=visibleState.components.warp && (current.warpError || !visibleWarp)?"":visibleWarp?.active?(visibleWarp.lan_active?"本机 + LAN":"本机"):[visibleState.config.capture_host?"本机":"",visibleState.config.capture_lan?"LAN":""].filter(Boolean).join(" + ");
 const total=data?.total||0,currentPage=data?.page||1;
 const change=()=>{setPage(1);setSelectedId(null)};
 const changeFilter=(id:string)=>{if(paused)return;setFilter(id);change()};
 const changeFilters=(f:ObservationFilters|((old:ObservationFilters)=>ObservationFilters))=>{if(paused)return;setFilters(f);change()};
 const reset=()=>{setSettled("");setSearch("");setFilter("");setFilters({});setSort({key:"time",direction:-1});change()};
 const collectionName=isDNS?(current.error?"读取失败":!data?"读取中":current.upstreamError?"状态读取失败":!current.upstreams?"状态未确认":policy.ready?"采集运行中":"解析器未就绪"):
 ({disabled:"采集已关闭",waiting:"等待首次采集",unavailable:"采集不可用",ready:"采集运行中"}[String(collection?.state)]||"状态未确认");
 const captureCard=["接管模式与范围",capture+(capture!=="关闭接管"&&range?" · "+range:""),visibleState.state.recovery_issue?"error":capture==="关闭接管"||capture==="WARP 状态未确认"?"muted":"success"];
 const ruleCard=["活动规则集",String(ruleSet?.name||visibleState.config.active_rule_set||visibleState.config.route_profile||"未确认"),ruleSet?"success":"muted"];
 const collectionTone=current.error||(isDNS&&current.upstreamError)||collection?.state==="unavailable"?"error":isDNS?(data&&current.upstreams?(policy.ready?"success":"warning"):"muted") :collection?.state==="ready"?"success":collection?.state==="waiting"?"warning":"muted";
 const cards=isDNS?[
 ["DNS 运行状态",current.upstreamError?"读取失败":!current.upstreams?"读取中":policy.ready?"本地策略就绪":"策略未就绪",current.upstreamError?"error":!current.upstreams?"muted":policy.ready?"success":"warning"],
 captureCard,ruleCard,["查询采集状态",collectionName,collectionTone],
 ]:[
 captureCard,
 ["当前默认出口",visibleState.components.warp && (current.warpError || !visibleWarp)?"WARP 状态未确认":visibleWarp?.active?"WARP":visibleState.proxy.enabled?node?.name||String(visibleState.config.selected||"未确认"):"系统路由",capture==="WARP 状态未确认"||visibleState.proxy.enabled&&!node&&!visibleState.config.selected?"muted":"success"],
 ruleCard,["连接采集状态",current.error?"读取失败":collectionName,collectionTone],
 ];
 const forwarderStatus=(value:unknown,yes:string,no:string)=>current.upstreamError?["读取失败","error"]:!current.upstreams?["读取中","muted"]:value===true?[yes,"success"]:value===false?[no,"warning"]:["未确认","muted"];
 const forwarder=[["dnsmasq",...forwarderStatus(current.upstreams?.dnsmasq_active,"运行中","未运行")],["开机自启",...forwarderStatus(current.upstreams?.dnsmasq_enabled,"已开启","未开启")]];
 const resultOptions=(isDNS?["NOERROR","NXDOMAIN","BLOCKED","TIMEOUT","SERVFAIL","REFUSED","NO_RESPONSE","INVALID"]:["selected","observed","blocked"]).map(v=>[v,resultName(v)]);
 const columns:Column<LaneRow>[]=[
 {key:"sequence",label:"序号",fixedWidth:42,render:(_r,i)=>(currentPage-1)*size+i+1},
 {key:"time",label:"时间",render:r=>stamp(r.time)},
 {key:"source",label:"来源",render:r=>r.source},
 {key:isDNS?"domain":"destination",label:isDNS?"域名":"目标 / 域名",render:r=><button type="button" className="link-button" aria-pressed={selected?.id===r.id} onClick={()=>setSelectedId(selected?.id===r.id?null:r.id)}>{isDNS?r.domain:targetLabel(r)}</button>},
 ...(isDNS?[
 {key:"type",label:"类型",render:(r:LaneRow)=>r.type},
 {key:"answers",label:"解析 IP",render:(r:LaneRow)=>{const a=formatDNSAnswers(r.answers,r.answer_ips);return <span title={a.full||undefined}>{a.display}</span>}},
 ]:[{key:"protocol",label:"协议",render:(r:LaneRow)=>r.protocol},{key:"flow_class",label:"流量类型",render:(r:LaneRow)=>r.flow_class||"待确认"}]),
 {key:"entry",label:"入口",render:r=>r.entry},
 {key:"rule",label:"命中规则",render:r=>r.rule_id&&r.rule_id!=="unknown"?<button type="button" className="link-button" title="查看事件时的命中规则" onClick={()=>{setRuleOnly(true);setDetail(r)}}>{r.rule}</button>:r.rule},
 ...(isDNS?[
 {key:"upstream",label:"应答上游",render:(r:LaneRow)=>r.upstream||"未获有效应答"},
 {key:"final_action",label:"转发动作",render:(r:LaneRow)=>({direct:"直连",proxy:"代理",warp:"WARP",block:"阻断",private:"域名指定／系统路由"}[r.final_action||""]||r.final_action||"未确认")},
 {key:"duration_ms",label:"耗时",render:(r:LaneRow)=>(r.duration_ms??0).toFixed(1)+" ms"},
 {key:"failover",label:"备用切换",render:(r:LaneRow)=>r.failover?"是":"否"},
 {key:"fallback",label:"跨组回退",render:(r:LaneRow)=>r.fallback?"是":"否"},
 ]:[{key:"outbound",label:"实际出站",render:(r:LaneRow)=>r.outbound}]),
 {key:isDNS?"expected_exit":"exit",label:"传输出口",render:r=>(isDNS?r.expected_exit:r.exit)||"未确认"},
 {key:"result",label:"结果",render:r=>resultName(r.result)},
 {key:"actions",label:"操作",fixedWidth:96,inlineAction:true,render:r=><Button size="compact" onClick={()=>{setRuleOnly(false);setSelectedId(r.id);setDetail(r)}}>详情</Button>},
 ];
 const controlled=observationColumns(columns,filters,sort,changeFilters,s=>{if(paused)return;setSort(s);change()}, {
 flow_class:["客户端转发","访问本机","隧道入站","隧道出站","隧道自身","隧道转发","系统检测","本机接管","Xray 接管","待确认"].map(v=>[v,v]),
 result:resultOptions,protocol:["tcp","udp","icmp","icmpv6"].map(v=>[v,v.toUpperCase()]),type:["A","AAAA","CNAME","MX","TXT","HTTPS","PTR","NS","SOA","SRV","SVCB"].map(v=>[v,v]),
 final_action:[["direct","直连"],["proxy","代理"],["warp","WARP"],["block","阻断"],["private","域名指定／系统路由"]],failover:[["true","是"],["false","否"]],fallback:[["true","是"],["false","否"]],
 });
 const activeFilters=!!search||!!filter||Object.values(filters).some(f=>f.text||f.min||f.max)||sort.key!=="time"||sort.direction!==-1;
 const emptyText=current.error?"观测读取失败，请在记录区重试":collection?.state==="disabled"?"采集已关闭":collection?.state==="unavailable"?"采集不可用":activeFilters?"没有符合条件的记录":isDNS?"当前保留窗口暂无 DNS 查询":"当前保留窗口暂无连接观测";
 return <div className="proxy-live-page" hidden={!active} aria-label={name+"分流"}>
 <div ref={actionsRef} className={"lane-actions"+(actionsStuck?" is-stuck":"")} role="group" aria-label={name+"分流操作"}>
   <Button disabled={!paused&&!data} onClick={togglePause}>{paused?<Play/>:<Pause/>}{paused?"恢复显示":"暂停显示"}</Button>
   <Button onClick={()=>records.current?.closest(".proxy-records-panel")?.scrollIntoView({block:"start"})}>查看记录</Button>
   {paused&&<span className="small" role="status">显示已暂停，后台仍在采集</span>}
   <ToolbarDrafts onLocateFallback={onLocateDraft} />
 </div>
 <Panel className="proxy-live-status"><PageHeader title={name+"实时状态"} actions={isDNS?<div className="proxy-dns-forwarder-inline" aria-label="DNS 本地转发状态">{forwarder.map(([label,value,tone])=><div key={label}><span>{label}：</span><strong className="proxy-summary-value" data-tone={tone}>{value}</strong></div>)}</div>:undefined} description={isDNS?"仅统计进入 FoXray 解析器的查询；客户端及外部解析器缓存、DoH/DoT 不在此范围。服务与策略就绪不代表已验证外部解析成功。":"当前默认出口来自已应用状态；每条连接实际出站以事件证据为准。"}/><div className="xray-runtime-summary">{cards.map(([label,value,tone])=><div key={label}><span>{label}</span><strong className="proxy-summary-value" data-tone={tone} title={value}>{value}</strong></div>)}</div><ErrorLine error={visibleState.state.recovery_issue?"接管恢复失败："+visibleState.state.recovery_issue+"；已保存的接管配置保留。":""}/></Panel>
 <Panel className="proxy-topology-panel"><PageHeader title={name+"实时分流拓扑"} titleExtra={<div className="path-summary path-legend small" aria-label="拓扑连线图例"><span><i className="observed-line"/>已观测</span><span><i className="expected-line"/>推演</span></div>} actions={<p className="small muted proxy-live-freshness" role="status">{paused?"已暂停显示，后台采集继续":"每 "+lane.refresh_seconds+" 秒自动刷新"} · {current.error?"查询失败":!data?"查询中…":(data.updated?"更新于 "+stamp(data.updated):"未更新")+" · 当前保留 "+(data.retained??"—")+" 条"+(isDNS?" DNS 查询":"连接观测")} · 最近 {lane.retention_minutes} 分钟，最多 {lane.capacity} 条，重启清空</p>} description={isDNS?"实线为已观测路径，虚线为推演路径。缺少依据的环节显示未确认。":"实线为已观测路径，虚线为推演或缺少证据的环节。WireGuard 按原始报文区分入站和出站。阻断和访问本机的连接都没有传输出口，统一显示「无」。回包不代表最终出口。可在连接记录按流量类型筛选，查看详情中的依据与限制。"}/><ErrorLine error={current.error}/>
 {(selected||filter)&&<div className="path-summary small">
   {selected&&<><span>{[selected.source,selected.entry,selected.rule,isDNS?selected.upstream:selected.outbound,isDNS?selected.expected_exit:selected.exit].map(x=>x||"未确认").join(" → ")}</span>
    <button type="button" className="link-button" onClick={()=>setSelectedId(null)}>清除高亮</button></>}
   {filter&&<span>路径筛选 · {data?.nodes?.find(n=>n.id===filter)?.label||"已选节点"} <button className="link-button" type="button" disabled={paused} onClick={()=>changeFilter("")}>清除路径</button></span>}
 </div>}
 <div className="proxy-topology-content" ref={graph} style={{minHeight:!data&&!current.error?graphHeight.current:undefined}}>{data&&data.total>0?<DNSTopology paused={paused} data={data} filter={filter} selected={isDNS?selected as DNSRow:null} selectedPath={!isDNS&&selected?proxyPath(selected as ProxyRow):undefined} onFilter={changeFilter} stageLabels={isDNS?dnsStages:proxyStages} label={name+"实时分流拓扑"}/>:<p className="muted">{!data&&!current.error?"正在读取…":emptyText}</p>}</div>
 </Panel>
 <Panel className="proxy-records-panel"><PageHeader title={isDNS?"DNS 查询记录":"连接记录"} description={collection?.note?String(collection.note):data?.coverage}/>
 <div className="proxy-records-layout" ref={records}>
 <ErrorLine error={current.error?"查询失败，未显示旧记录。"+current.error:""}/>
 <div className="management-toolbar"><div className="proxy-live-toolbar-inputs" inert={paused}>
 <Button onClick={()=>{void r.refreshLatest();if(isDNS)void upstreams.refreshLatest();if(state.components.warp)void warpMode.refreshLatest()}}><RefreshCw/>{current.error?"重试":"刷新"}</Button>
 <AdaptiveSearch tableWidthKey={widthKey}><Search size={18}/><input aria-label={name+"记录搜索"} aria-describedby={kind+"-record-count"} placeholder={isDNS?"搜索客户端、域名或应答 IP":"搜索客户端、域名或目标 IP"} value={search} onKeyDown={e=>{if(e.key==="Enter"&&!e.nativeEvent.isComposing){setSettled(search);change()}}} onChange={e=>{setSearch(e.target.value);setSelectedId(null)}}/><span id={kind+"-record-count"} className="proxy-search-count" title={filter?"已筛选路径":"当前搜索与筛选结果"}>{current.error?"查询失败":!data?"查询中…":total+" 条符合条件"}{filter?" · 路径":""}</span></AdaptiveSearch>
 <ResetFilters active={activeFilters} summary="搜索、排序、列筛选和路径选择" onClick={reset}/></div>
 </div>
 {current.error?null:!data&&<p className="muted proxy-empty" role="status">查询中…</p>}
 <div className="proxy-records-table" data-paused={paused} hidden={!data}>
   <Table rows={data?.items ?? []} keepHeaders paginate={false} rowKey={r=>r.id} columnSizingKey={widthKey}
     paginationResetKey={observationQuery(settled,filter,1,size,filters,sort).toString()}
     columns={paused?controlled.map(col=>({...col,heading:undefined})):controlled}/>
 </div>
 {data&&<>
 {!total&&<p className="muted proxy-empty" role="status">{emptyText}</p>}
 <div className="proxy-records-pagination" inert={paused}><Pagination value={{automatic:false,autoPageSize:undefined,items:data?.items||[],page:currentPage,pageSize:size,pageCount:Math.max(1,Math.ceil(total/size)),start:total?(currentPage-1)*size:0,end:Math.min(currentPage*size,total),count:total,setPage:p=>{setPage(p);setSelectedId(null)},setPageSize:v=>{setSize(v||20);change()}}}/></div>
 </>}
 </div></Panel>
 {active&&detail&&(isDNS?<DNSObservationDetail key={detail.id+String(ruleOnly)} row={detail as DNSRow} ruleOnly={ruleOnly} onClose={()=>setDetail(null)}/>:<ProxyDetail key={detail.id+String(ruleOnly)} row={detail as ProxyRow} ruleOnly={ruleOnly} onClose={()=>setDetail(null)}/>)}
 </div>;
}
