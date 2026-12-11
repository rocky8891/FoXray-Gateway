import { useContext, useState } from "react";
import { Pause, Play, RefreshCw } from "lucide-react";
import { type Dict, type State, list, record } from "./api";
import { Button, ErrorLine, Field, LiveRefreshContext, Modal, PageHeader, Panel, SettingInfo, Table, useResource } from "./ui";
import { Pagination } from "./resource_controls";
import { DNSTopology, DNSObservationDetail, type DNSRow, type DNSView } from "./dns_observations";
import "./dns_observations.css";
type ProxyRow = {id:string;time:number;source:string;destination:string;domain:string;protocol:string;entry:string;rule:string;policy_version:string;outbound:string;outbound_tag:string;exit:string;exit_expected:boolean;result:string;basis:string};
type ProxyView = Omit<DNSView,"items"> & {items:ProxyRow[];collection:Dict};
const stamp=(t:number)=>t?new Date(t*1000).toLocaleString():"未更新";
const proxyStages=[["source","来源"],["entry","接管入口"],["rule","分流决策"],["upstream","实际出站"],["exit","传输出口"]];
const dnsStages=[["source","来源"],["entry","解析入口"],["rule","DNS 决策"],["upstream","应答上游"],["exit","传输出口"]];
const resultName=(r:string)=>({selected:"已选择出站",observed:"已观测流量",blocked:"已阻断",NOERROR:"应答成功",NXDOMAIN:"域名不存在",BLOCKED:"已阻断",TIMEOUT:"超时",SERVFAIL:"解析失败"}[r]||r);
function proxyPath(r:ProxyRow){return ["source:"+r.source,"entry:"+r.entry,"rule:"+r.policy_version+"|"+r.rule,"upstream:"+r.outbound,"exit:"+r.exit]}
function ProxyDetail({row,onClose}:{row:ProxyRow;onClose:()=>void}) {
 const r=useResource<ProxyRow>("/api/proxy/observations/"+encodeURIComponent(row.id),0);
 return <Modal title="连接观测详情" onClose={onClose} wide><ErrorLine error={r.error}/>{r.data&&<dl className="dns-live-detail">{[["事件时间",stamp(r.data.time)],["来源",r.data.source],["目标",r.data.destination],["域名",r.data.domain||"未采集"],["协议",r.data.protocol],["接管入口",r.data.entry],["命中规则",r.data.rule],["配置版本",r.data.policy_version||"未采集"],["实际选择出站",r.data.outbound+" · "+r.data.outbound_tag],["传输出口",r.data.exit+(r.data.exit_expected?" · 推演／配置依据":"")],["结果",resultName(r.data.result)],["依据与限制",r.data.basis]].map(([k,v])=><div key={k}><dt>{k}</dt><dd>{v}</dd></div>)}</dl>}<div className="actions"><Button onClick={onClose}>完成</Button></div></Modal>;
}
export function ProxyLive({state,warp}:{state:State;warp?:Dict}) {
 const interval=useContext(LiveRefreshContext);
 const [paused,setPaused]=useState(false),[search,setSearch]=useState(""),[tab,setTab]=useState("proxy");
 const [proxyFilter,setProxyFilter]=useState(""),[dnsFilter,setDNSFilter]=useState(""),[proxyResult,setProxyResult]=useState(""),[dnsResult,setDNSResult]=useState("");
 const [proxyPage,setProxyPage]=useState(1),[dnsPage,setDNSPage]=useState(1),[size,setSize]=useState(20);
 const [selectedProxy,setSelectedProxy]=useState<ProxyRow|null>(null),[selectedDNS,setSelectedDNS]=useState<DNSRow|null>(null),[proxyDetail,setProxyDetail]=useState<ProxyRow|null>(null),[dnsDetail,setDNSDetail]=useState<DNSRow|null>(null);
 const query=(result:string,node:string,page:number)=>new URLSearchParams({q:search,result,node,page:String(page),page_size:String(size)});
 const proxy=useResource<ProxyView>("/api/proxy/observations?"+query(proxyResult,proxyFilter,proxyPage),interval,!paused,true);
 const dns=useResource<DNSView>("/api/network/dns/observations?"+query(dnsResult,dnsFilter,dnsPage),interval,!paused,true);
 const upstreams=useResource<Dict>("/api/network/dns/upstreams",interval,!paused,true);
 const [frozen,setFrozen]=useState<{state:State;warp?:Dict}>();
 const visibleState=paused&&frozen?frozen.state:state,visibleWarp=paused&&frozen?frozen.warp:warp;
 const togglePause=()=>{if(!paused)setFrozen(structuredClone({state,warp}));setPaused(v=>!v)};
 const policy=record(upstreams.data?.system_policy);
 const active=list(visibleState.config.rule_sets).find(r=>r.id===visibleState.config.active_rule_set);
 const current=visibleState.nodes.find(n=>n.active);
 const capture=visibleWarp?.active?"WARP":visibleState.proxy.enabled?"Xray":"关闭接管";
 const range=visibleWarp?.active?(visibleWarp.lan_active?"本机 + LAN":"本机"):[visibleState.config.capture_host?"本机":"",visibleState.config.capture_lan?"LAN":""].filter(Boolean).join(" + ");
 const changeProxy=(id:string)=>{if(paused)return;setProxyFilter(id);setProxyPage(1);setTab("proxy");setSelectedProxy(null)};
 const changeDNS=(id:string)=>{if(paused)return;setDNSFilter(id);setDNSPage(1);setTab("dns");setSelectedDNS(null)};
 const data=tab==="proxy"?proxy.data:dns.data,total=data?.total||0,page=data?.page||1;
 const pageSetter=tab==="proxy"?setProxyPage:setDNSPage;
 return <>
 <Panel className="proxy-live-status"><PageHeader title="运行状态" description="当前默认出口来自已应用状态；每条记录的实际出站以事件证据为准。"/><div className="xray-runtime-summary" aria-label="实时分流运行状态">
 <div><span>接管模式与范围</span><strong>{capture}{capture!=="关闭接管"?" · "+range:""}</strong></div><div><span>当前默认出口</span><strong>{visibleWarp?.active?"WARP":visibleState.proxy.enabled?current?.name||String(visibleState.config.selected):"系统路由"}</strong></div><div><span>活动规则集</span><strong>{String(active?.name||visibleState.config.active_rule_set||visibleState.config.route_profile)}</strong></div><div><span>DNS 运行状态</span><strong>{upstreams.error?"读取失败":!upstreams.data?"读取中":policy.ready?"本地策略就绪":"策略未就绪"}</strong></div></div></Panel>
 <Panel><PageHeader title="实时分流拓扑" description="实线为已有观测，虚线为推演或证据未完整。未知环节明确未确认；选择出站不等于访问成功。两条轨道独立统计。"/><div className="dns-live-section">
 <div className="dns-live-controls"><Field label="客户端 / 域名 / 目标 IP"><input aria-label="实时分流搜索" disabled={paused} value={search} placeholder="搜索两条轨道" onChange={e=>{setSearch(e.target.value);setProxyPage(1);setDNSPage(1)}}/></Field><div className="actions"><Button disabled={paused} onClick={()=>{void proxy.refresh();void dns.refresh();void upstreams.refresh()}}><RefreshCw size={16}/>刷新</Button><Button onClick={togglePause}>{paused?<Play size={16}/>:<Pause size={16}/ >}{paused?"恢复显示":"暂停显示"}</Button></div></div>
 <h3 className="proxy-live-lane-heading">代理<SettingInfo label="代理观测口径" text="复用核心出站事件与隧道连接采集器。最近 10 分钟最多 2000 条；核心事件未提供精确规则时显示未采集。传输接口与代理节点分别展示。"/></h3><ErrorLine error={proxy.error}/>{proxy.data&&<><p className="small muted">{proxy.data.collection.state==="disabled"?"采集已关闭":proxy.data.collection.state==="waiting"?"等待首次采集":proxy.data.collection.state==="unavailable"?"采集不可用":"采集器已更新"}{proxy.data.collection.note?" · "+String(proxy.data.collection.note):""} · {stamp(Number(proxy.data.collection.updated))} · 当前保留 {proxy.data.retained} 条连接观测{proxy.data.collection.core_ready?"":" · 核心事件通道未就绪"}</p><DNSTopology data={proxy.data} filter={proxyFilter} selected={null} selectedPath={selectedProxy?proxyPath(selectedProxy):undefined} onFilter={changeProxy} stageLabels={proxyStages} label="实时代理分流拓扑"/></>}
 <h3 className="proxy-live-lane-heading">DNS<SettingInfo label="DNS观测口径" text="最近 10 分钟最多 2000 条内存查询，不含客户端及 dnsmasq 缓存、外部 DoH/DoT。不会仅根据相同域名或 IP 与连接强行关联。"/></h3><ErrorLine error={dns.error}/>{dns.data&&<><p className="small muted">更新于 {stamp(dns.data.updated)} · 当前保留 {dns.data.retained} 条 DNS 查询</p><DNSTopology data={dns.data} filter={dnsFilter} selected={selectedDNS} onFilter={changeDNS} stageLabels={dnsStages}/></>}
 <div role="status" className="small muted">{paused?"已暂停显示，后台采集继续":"自动刷新"} · 记录仅保留最近 10 分钟，重启清空</div>
 <div className="module-tabs" role="tablist" aria-label="观测记录">{[["proxy","连接记录"],["dns","DNS查询"]].map(([id,label])=><button type="button" role="tab" aria-selected={tab===id} key={id} className={tab===id?"active":""} onClick={()=>setTab(id)}>{label}</button>)}</div>
 <div className="dns-live-controls"><Field label={tab==="proxy"?"连接观测结果":"DNS 查询结果"}><select aria-label="观测结果筛选" disabled={paused} value={tab==="proxy"?proxyResult:dnsResult} onChange={e=>{(tab==="proxy"?setProxyResult:setDNSResult)(e.target.value);pageSetter(1)}}><option value="">全部结果</option>{(tab==="proxy"?["selected","observed","blocked"]:["NOERROR","NXDOMAIN","BLOCKED","TIMEOUT","SERVFAIL","REFUSED","INVALID"]).map(r=><option key={r} value={r}>{resultName(r)}</option>)}</select></Field>{(tab==="proxy"?proxyFilter:dnsFilter)&&<Button disabled={paused} onClick={()=>tab==="proxy"?changeProxy(""):changeDNS("")}>清除路径筛选</Button>}<span className="small muted">{total} 条符合条件</span></div>
 {tab==="proxy"&&proxy.data&&<Table rows={proxy.data.items} paginate={false} rowKey={r=>r.id} columnSizingKey="proxy-live-records" columns={[{key:"sequence",label:"序号",fixedWidth:42,render:(_r,i)=>(page-1)*size+i+1},{key:"time",label:"时间",render:r=>stamp(r.time)},{key:"source",label:"来源",render:r=>r.source},{key:"destination",label:"目标 / 域名",render:r=><button type="button" className="link-button" onClick={()=>setSelectedProxy(r)}>{r.domain||r.destination}</button>},{key:"entry",label:"入口",render:r=>r.entry},{key:"rule",label:"命中规则",render:r=>r.rule},{key:"outbound",label:"实际出站",render:r=>r.outbound},{key:"exit",label:"传输出口",render:r=>r.exit},{key:"result",label:"结果",render:r=>resultName(r.result)},{key:"actions",label:"操作",fixedWidth:96,inlineAction:true,render:r=><Button size="compact" onClick={()=>{setSelectedProxy(r);setProxyDetail(r)}}>详情</Button>}]}/>}
 {tab==="dns"&&dns.data&&<Table rows={dns.data.items} paginate={false} rowKey={r=>r.id} columnSizingKey="dns-live-queries" columns={[{key:"sequence",label:"序号",fixedWidth:42,render:(_r,i)=>(page-1)*size+i+1},{key:"time",label:"时间",render:r=>stamp(r.time)},{key:"source",label:"来源",render:r=>r.source},{key:"domain",label:"域名 / 类型",render:r=><button type="button" className="link-button" onClick={()=>setSelectedDNS(r)}>{r.domain} · {r.type}</button>},{key:"rule",label:"命中规则",render:r=>r.rule},{key:"upstream",label:"应答上游",render:r=>r.upstream||"未获有效应答"},{key:"result",label:"结果",render:r=>resultName(r.result)+(r.fallback?" · 跨组回退":r.failover?" · 备用切换":"")},{key:"actions",label:"操作",fixedWidth:96,inlineAction:true,render:r=><Button size="compact" onClick={()=>{setSelectedDNS(r);setDNSDetail(r)}}>详情</Button>}]}/>}
 {data&&<div inert={paused}><Pagination value={{automatic:false,autoPageSize:undefined,items:data.items,page,pageSize:size,pageCount:Math.max(1,Math.ceil(total/size)),start:total?(page-1)*size:0,end:Math.min(page*size,total),count:total,setPage:pageSetter,setPageSize:v=>{setSize(v||20);setProxyPage(1);setDNSPage(1)}}}/></div>}
 </div></Panel>
 {proxyDetail&&<ProxyDetail row={proxyDetail} onClose={()=>setProxyDetail(null)}/>}
 {dnsDetail&&<DNSObservationDetail row={dnsDetail} onClose={()=>setDNSDetail(null)}/>}
 </>;
}
