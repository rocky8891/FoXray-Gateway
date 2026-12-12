import "./dns_observations.css";
import { useContext, useLayoutEffect, useRef, useState } from "react";
import { ChevronDown, ChevronUp, Pause, Play, RefreshCw } from "lucide-react";
import { Button, Empty, ErrorLine, Field, LiveRefreshContext, Modal, SettingInfo, Table, useResource } from "./ui";
import { CopyButton, Pagination } from "./resource_controls";

export type DNSNode = { id: string; kind: string; label: string; count: number };
export type DNSEdge = { from: string; to: string; count: number; expected: boolean };
export type DNSRow = { id: string; time: number; source: string; source_basis: string; domain: string; type: string; answers?: string[]; answer_ips?: string[]; entry: string; rule: string; rule_id: string; policy_version: string; initial_action: string; final_action: string; upstream: string; expected_exit: string; result: string; duration_ms: number; failover: boolean; fallback: boolean };
export type DNSDetail = DNSRow & { original_dns: string; transport: string; exit_basis: string; rcode: number; answers: string[]; attempts: { action: string; server: string; transport: string; duration_ms: number; result: string; error?: string }[] };
export type DNSView = { items: DNSRow[]; total: number; retained: number; nodes: DNSNode[]; edges: DNSEdge[]; page: number; page_size: number; updated: number; coverage: string };
export function formatDNSAnswers(answers?: string[], answerIPs?: string[]): { display: string; full: string } {
  const list = Array.isArray(answers) ? answers.map(String).filter(Boolean) : [];
  const ips = Array.isArray(answerIPs) && answerIPs.length
    ? answerIPs.map(String).filter(Boolean)
    : list.filter(v => /^(A|AAAA)\s+/.test(v)).map(v => v.replace(/^(A|AAAA)\s+/, "").trim()).filter(Boolean);
  const full = (list.length ? list : ips).join("\n");
  if (ips.length) return { display: ips.join(", "), full };
  if (list.length) return { display: list.join(", "), full };
  return { display: "—", full: "" };
}
const stages = [["source", "查询来源"], ["entry", "解析入口"], ["rule", "命中规则"], ["upstream", "应答上游"], ["exit", "查询出口"]];
const actionName = (action: string) => action.startsWith("proxy-node:") ? "指定节点" : ({direct:"直连",proxy:"代理",warp:"WARP",private:"域名指定／系统路由",block:"阻断"}[action] || "未确认");
const resultName = (value: string) => ({NOERROR:"应答成功",NXDOMAIN:"域名不存在",BLOCKED:"已阻断",TIMEOUT:"超时",SERVFAIL:"解析失败",REFUSED:"上游拒绝",NO_RESPONSE:"无应答",INVALID:"无效应答"}[value] || value);
const stamp = (time: number) => new Date(time * 1000).toLocaleString();
function pathIDs(row: DNSRow) {
  return ["source:"+row.source,"entry:"+row.entry,"rule:"+row.policy_version+"|"+row.rule_id+"|"+row.rule,"upstream:"+(row.initial_action==="block"?"不查询上游":row.upstream||"未获有效上游应答"),"exit:"+row.expected_exit];
}

export function DNSTopology({ data, filter, selected, onFilter, stageLabels=stages, selectedPath, label="实时 DNS 分流拓扑" }: { data: Pick<DNSView,"nodes"|"edges"|"total">; filter: string; selected: DNSRow | null; onFilter: (id: string) => void; stageLabels?:string[][]; selectedPath?:string[]; label?:string }) {
  const root = useRef<HTMLDivElement>(null);
  const [geometry, setGeometry] = useState<{ width:number; height:number; paths:{edge:DNSEdge; d:string; x:number; y:number}[] }>({width:0,height:0,paths:[]});
  const path = new Set(selectedPath ?? (selected ? pathIDs(selected) : []));
  const groups = stageLabels.map(([kind,label]) => {
    const nodes=data.nodes.filter(n=>n.kind===kind).sort((a,b)=>b.count-a.count||a.id.localeCompare(b.id));
    const priority=nodes.filter(n=>path.has(n.id)||n.id===filter);
    const shown=[...priority,...nodes.filter(n=>!priority.includes(n))].slice(0,5);
    return {kind,label,shown,other:nodes.filter(n=>!shown.includes(n))};
  });
  const anchor=(count:number)=>Math.floor((Math.max(1,count)-1)/2);
  const maxAnchor=Math.max(0,...groups.map(g=>anchor(g.shown.length)));
  const slots=maxAnchor+Math.max(1,...groups.map(g=>g.shown.length-anchor(g.shown.length)));
  useLayoutEffect(() => {
    const host=root.current;if(!host)return;
    const measure=()=>{
      const bounds=host.getBoundingClientRect(),scale=host.offsetWidth?bounds.width/host.offsetWidth:1;
      const boxes=new Map(Array.from(host.querySelectorAll<HTMLElement>("[data-dns-node]")).map(el=>[el.dataset.dnsNode!,el.getBoundingClientRect()]));
      const vertical=getComputedStyle(host).gridTemplateColumns.split(" ").length===1;
      const paths=data.edges.flatMap(edge=>{
        const a=boxes.get(edge.from),b=boxes.get(edge.to);if(!a||!b)return [];
        const x1=((vertical?a.left+a.width/2:a.right)-bounds.left)/scale,y1=((vertical?a.bottom:a.top+a.height/2)-bounds.top)/scale;
        const x2=((vertical?b.left+b.width/2:b.left)-bounds.left)/scale,y2=((vertical?b.top:b.top+b.height/2)-bounds.top)/scale;
        const x=(x1+x2)/2,y=(y1+y2)/2;
        return [{edge,d:vertical?('M'+x1+','+y1+' C'+x1+','+y+' '+x2+','+y+' '+x2+','+y2):('M'+x1+','+y1+' C'+x+','+y1+' '+x+','+y2+' '+x2+','+y2),x,y}];
      });setGeometry({width:host.offsetWidth,height:host.offsetHeight,paths});
    };measure();const observer=new ResizeObserver(measure);observer.observe(host);return ()=>observer.disconnect();
  },[data,selected,filter,selectedPath]);
  if (!data.total) return <Empty>当前窗口暂无符合条件的观测记录</Empty>;
  return <div className="dns-live-topology" style={{"--topology-slots":slots} as React.CSSProperties} ref={root} aria-label={label}>
    {geometry.width>0&&<svg className="dns-live-links" width={geometry.width} height={geometry.height} aria-hidden="true">
      {geometry.paths.map(({edge,d})=><g key={edge.from+edge.to+String(edge.expected)} className={(edge.expected?"expected ":"")+(path.has(edge.from)&&path.has(edge.to)?"selected":"")}><path d={d}/></g>)}
    </svg>}
    {groups.map(group=><div className="dns-live-stage" key={group.kind}><span className="small muted">{group.label}</span><div className="dns-live-nodes" style={{"--topology-offset":maxAnchor-anchor(group.shown.length)} as React.CSSProperties}>{group.shown.map(node=><button type="button" key={node.id} data-dns-node={node.id} className={"dns-live-node"+(path.has(node.id)?" path-selected":"")} aria-pressed={filter===node.id} title={node.label} onClick={()=>onFilter(filter===node.id?"":node.id)}><span>{node.label}</span><strong>{node.count}</strong></button>)}</div>{group.other.length>0&&<select aria-label={group.label+"更多"} value="" onChange={e=>onFilter(e.target.value)}><option value="">其他 {group.other.length} 项</option>{group.other.map(node=><option key={node.id} value={node.id}>{node.label} · {node.count}</option>)}</select>}</div>)}
  </div>;
}

export function DNSObservationDetail({ row, onClose }: { row:DNSRow; onClose:()=>void }) {
  const r=useResource<DNSDetail>("/api/network/dns/observations/"+encodeURIComponent(row.id),0);
  const d=r.error?null:r.data;
  const fields=d?[["查询",d.domain+" · "+d.type],["来源",d.source+" · "+d.source_basis],["入口目标 DNS",d.original_dns||"未确认"],["入口",d.entry+" · "+d.transport.toUpperCase()],["命中规则",d.rule],["策略版本",d.policy_version||"未确认"],["分流动作",actionName(d.initial_action)+" → "+actionName(d.final_action)],["实际应答上游",d.upstream||"未获有效应答"],["预计出口",d.expected_exit],["出口依据",d.exit_basis],["结果",resultName(d.result)+" · RCODE "+d.rcode+" · "+d.duration_ms.toFixed(1)+" ms"],["上游切换",d.fallback?"跨组回退":d.failover?"同组备用切换":"未切换"]]:[];
  const copyText=d?["DNS 查询详情",...fields.map(([k,v])=>k+"："+v),"上游尝试："+(d.attempts.length?d.attempts.map((a,i)=>`${i+1}. ${a.server} (${actionName(a.action)} · ${a.transport.toUpperCase()}, ${a.duration_ms.toFixed(1)} ms, ${a.error||resultName(a.result)})`).join("；"):"无"),"DNS 应答："+(d.answers.length?d.answers.join("；"):"无可展示的应答记录")].join("\n"):"";
  return <Modal title="DNS 查询详情" onClose={onClose} wide copyText={copyText} inlineCopy>
    <ErrorLine error={r.error}/>
    {!d&&!r.error&&<p className="muted">正在读取…</p>}
    {d&&<><dl className="dns-live-detail">
      {fields.map(([label,value])=><div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}
    </dl>
    <h3>上游尝试</h3><Table rows={d.attempts.map((r,i)=>({...r,id:String(i)}))} paginate={false} rowKey={r=>r.id} columns={[
      {key:"sequence",label:"序号",fixedWidth:42,render:(_r,i)=>i+1},{key:"server",label:"上游",render:r=>r.server},{key:"action",label:"动作 / 协议",render:r=>actionName(r.action)+" · "+r.transport.toUpperCase()},{key:"duration",label:"耗时",render:r=>r.duration_ms.toFixed(1)+" ms"},{key:"result",label:"结果",render:r=>r.error||resultName(r.result)}]}/>
    <h3>DNS 应答</h3><p className="dns-live-answers">{d.answers.length?d.answers.join("\n"):"无可展示的应答记录"}</p></>}
    <div className="modal-actions"><CopyButton text={copyText}/></div>
  </Modal>;
}

export function DNSObservations() {
  const interval=useContext(LiveRefreshContext);
  const [expanded,setExpanded]=useState(true),[paused,setPaused]=useState(false),[search,setSearch]=useState(""),[result,setResult]=useState(""),[filter,setFilter]=useState(""),[page,setPage]=useState(1),[size,setSize]=useState(20),[selected,setSelected]=useState<DNSRow|null>(null),[detail,setDetail]=useState<DNSRow|null>(null);
  const q=new URLSearchParams({q:search,result,node:filter,page:String(page),page_size:String(size)});
  const r=useResource<DNSView>("/api/network/dns/observations?"+q,interval,expanded&&!paused,true);
  const data=r.data;
  const changeFilter=(id:string)=>{if(paused)return;setFilter(id);setPage(1);setSelected(null)};
  const total=data?.total||0,current=data?.page||1,pageCount=Math.max(1,Math.ceil(total/size));
  return <section className="dns-live-section" aria-label="DNS 实时观测">
    <div className="dns-live-heading"><h3>实时分流拓扑<SettingInfo label="实时分流拓扑" text={<><p>持续保留最近 10 分钟、最多 2000 条内存记录；重启清空。数量仅代表当前保留窗口。</p><p>{data?.coverage||"仅统计进入 FoXray 解析器的业务查询，不含缓存命中、DoH/DoT 与外部绕过流量。"}</p><p>实线：已记录的分流和上游应答。虚线：预计出口，实际接口及代理节点未确认。点击节点筛选记录，点击域名高亮路径。暂停仅冻结页面。</p></>}/></h3><Button ariaExpanded={expanded} onClick={()=>setExpanded(!expanded)}>{expanded?<ChevronUp size={16}/>:<ChevronDown size={16}/ >}{expanded?"收起":"展开"}</Button></div>
    {expanded&&<>
      <div className="dns-live-controls"><Field label="域名 / 客户端"><input aria-label="DNS记录搜索" disabled={paused} value={search} onChange={e=>{setSearch(e.target.value);setPage(1)}} placeholder="搜索域名或客户端"/></Field><Field label="查询结果"><select aria-label="DNS记录结果" disabled={paused} value={result} onChange={e=>{setResult(e.target.value);setPage(1)}}><option value="">全部结果</option>{["NOERROR","NXDOMAIN","BLOCKED","TIMEOUT","SERVFAIL","REFUSED","INVALID"].map(v=><option key={v} value={v}>{resultName(v)}</option>)}</select></Field><div className="actions"><Button disabled={paused} onClick={()=>void r.refresh()}><RefreshCw size={16}/>刷新</Button><Button onClick={()=>setPaused(!paused)}>{paused?<Play size={16}/>:<Pause size={16}/ >}{paused?"恢复显示":"暂停显示"}</Button>{filter&&<Button disabled={paused} onClick={()=>changeFilter("")}>清除路径筛选</Button>}</div></div>
      <ErrorLine error={r.error}/>
      {data?<><DNSTopology data={data} filter={filter} selected={selected} onFilter={changeFilter}/><div className="small muted dns-live-freshness" role="status" aria-live="polite">{paused?"已暂停显示":"自动刷新"} · 更新于 {stamp(data.updated)} · 当前保留 {data.retained} 条 · {data.total} 条符合条件</div>
      <Table rows={data.items} paginate={false} rowKey={r=>r.id} columnSizingKey="dns-live-queries" columns={[
        {key:"sequence",label:"序号",fixedWidth:42,className:"dns-live-sequence",render:(_r,i)=>(current-1)*size+i+1},
        {key:"time",label:"时间",render:r=>stamp(r.time)},
        {key:"source",label:"来源",render:r=><span title={r.source_basis}>{r.source}</span>},
        {key:"domain",label:"域名 / 类型",render:r=><button type="button" className="link-button" aria-pressed={selected?.id===r.id} onClick={()=>setSelected(selected?.id===r.id?null:r)}>{r.domain} · {r.type}</button>},
        {key:"answers",label:"解析 IP",render:r=>{const a=formatDNSAnswers(r.answers,r.answer_ips);return <span title={a.full||undefined}>{a.display}</span>}},
        {key:"rule",label:"命中规则",render:r=>r.rule},
        {key:"upstream",label:"实际应答上游",render:r=>r.upstream||"—"},
        {key:"action",label:"转发动作",render:r=>actionName(r.final_action)+(r.fallback?" · 回退":r.failover?" · 备用":"")},
        {key:"duration",label:"耗时",render:r=>r.duration_ms.toFixed(1)+" ms"},
        {key:"result",label:"结果",render:r=><span className={r.result==="NOERROR"?"accent":r.result==="NXDOMAIN"?"muted":"warning"}>{resultName(r.result)}</span>},
        {key:"actions",label:"操作",fixedWidth:96,inlineAction:true,render:r=><Button size="compact" onClick={()=>{setSelected(r);setDetail(r)}}>详情</Button>}]} />
      <div inert={paused}><Pagination value={{automatic:false,autoPageSize:undefined,items:data.items,page:current,pageSize:size,pageCount,start:total?(current-1)*size:0,end:Math.min(current*size,total),count:total,setPage:p=>{setPage(p);setSelected(null)},setPageSize:v=>{setSize(v||20);setPage(1)}}}/></div></>:!r.error&&<p className="muted">正在读取 DNS 观测…</p>}
    </>}
    {detail&&<DNSObservationDetail row={detail} onClose={()=>setDetail(null)}/>}
  </section>;
}
