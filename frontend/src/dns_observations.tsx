import "./dns_observations.css";
import { useLayoutEffect, useRef, useState } from "react";
import { Button, Empty, ErrorLine, Modal, Table, useResource } from "./ui";
import { CopyButton } from "./resource_controls";
import { FlowDecisionStatus, flowDecision, displayRuleName } from "./flow_decision_status";

export type RuleSnapshot = { name: string; explanation?: string; position: number; action: string; outbound_tag: string; conditions: { field: string; label: string; values: string[]; total: number }[]; unshown_conditions: boolean };
export type DNSNode = { id: string; kind: string; label: string; count: number; tone?: string; action?:string; configured?: number; measured?: number };
export type DNSEdge = { from: string; to: string; count: number; expected: boolean };
export type DNSRow = { id: string; time: number; source: string; source_basis: string; domain: string; type: string; answers?: string[]; answer_ips?: string[]; entry: string; rule: string; rule_id: string; policy_version: string; rule_status?: string; rule_note?: string; initial_action: string; final_action: string; upstream: string; expected_exit: string; result: string; duration_ms: number; failover: boolean; fallback: boolean };
export type DNSDetail = DNSRow & { original_dns: string; transport: string; exit_basis: string; rcode: number; answers: string[]; rule_snapshot?: RuleSnapshot; attempts: { action: string; server: string; transport: string; duration_ms: number; result: string; error?: string }[] };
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
const topologyStageLimit = 7;
const stages = [["source", "查询来源"], ["entry", "解析入口"], ["rule", "命中规则"], ["upstream", "应答上游"], ["exit", "查询出口"]];
const actionName = (action: string) => action?.startsWith("proxy-node:") ? "指定节点" : ({direct:"直连",proxy:"代理",warp:"WARP",private:"域名指定／系统路由",block:"阻断"}[action] || "未确认");
const resultName = (value: string) => ({NOERROR:"应答成功",NXDOMAIN:"域名不存在",BLOCKED:"已阻断",TIMEOUT:"超时",SERVFAIL:"解析失败",REFUSED:"上游拒绝",NO_RESPONSE:"无应答",INVALID:"无效应答"}[value] || value || "未确认");
function pathIDs(row: DNSRow) {
  return ["source:"+row.source,"entry:"+row.entry,"rule:"+row.policy_version+"|"+row.rule_id+"|"+row.rule,"upstream:"+(row.initial_action==="block"?"不查询上游":row.upstream||"未获有效上游应答"),"exit:"+row.expected_exit];
}

function nodeTitle(node:DNSNode){
  if (node.kind==="rule" && node.action) return node.label+" · "+node.action;
  return node.configured||node.measured ? node.label+" · 实测 "+(node.measured||0)+" 条 · 配置绑定 "+(node.configured||0)+" 条" : node.label;
}
export function DNSTopology({ data, filter, selected, onFilter, onClearHighlight, stageLabels=stages, selectedPath, selectedExpected, label="实时 DNS 分流拓扑" }: { data: Pick<DNSView,"nodes"|"edges"|"total">; filter: string; selected: DNSRow | null; onFilter: (id: string) => void; onClearHighlight: () => void; stageLabels?:string[][]; selectedPath?:string[]; selectedExpected?:boolean; label?:string }) {
  const root = useRef<HTMLDivElement>(null);
  const [focusedNode,setFocusedNode]=useState('');
  const [geometry, setGeometry] = useState<{ width:number; height:number; paths:{edge:DNSEdge; d:string; x:number; y:number}[] }>({width:0,height:0,paths:[]});
  const path = new Set(selectedPath ?? (selected ? pathIDs(selected) : []));
  const toggleNode = (id: string) => {
    if (id === filter) onFilter("");
    else if (path.has(id)) onClearHighlight();
    else onFilter(id);
  };
  const groups = stageLabels.map(([kind,label]) => {
    const nodes=data.nodes.filter(n=>n.kind===kind).sort((a,b)=>b.count-a.count||a.id.localeCompare(b.id));
    const priority=nodes.filter(n=>path.has(n.id)||n.id===filter);
    const shown=[...priority,...nodes.filter(n=>!priority.includes(n))].slice(0,topologyStageLimit);
    return {kind,label,shown,other:nodes.filter(n=>!shown.includes(n))};
  });
  const anchor=(count:number)=>Math.floor((Math.max(1,count)-1)/2);
  const maxAnchor=Math.max(0,...groups.map(g=>anchor(g.shown.length)));
  const slots=maxAnchor+Math.max(1,...groups.map(g=>g.shown.length-anchor(g.shown.length)));
  // Node counts, selection colors and refresh timestamps don't change the grid.
  // Only visible endpoints and their order affect line geometry.
  const visibleIDs=new Set(groups.flatMap(group=>group.shown.map(node=>node.id)));
  const visibleEdges=data.edges.filter(e=>visibleIDs.has(e.from)&&visibleIDs.has(e.to));
  const layoutKey=JSON.stringify([groups.map(group=>group.shown.map(node=>node.id)),visibleEdges.map(e=>[e.from,e.to,e.expected])]);
  useLayoutEffect(() => {
    const host=root.current;if(!host)return;
    const measure=()=>{
      const bounds=host.getBoundingClientRect(),scale=host.offsetWidth?bounds.width/host.offsetWidth:1;
      const boxes=new Map(Array.from(host.querySelectorAll<HTMLElement>("[data-dns-node]")).map(el=>[el.dataset.dnsNode!,el.getBoundingClientRect()]));
      const vertical=getComputedStyle(host).gridTemplateColumns.split(" ").length===1;
      const pairs=new Map<string,number>();
      const edgeKey=(edge:DNSEdge)=>JSON.stringify([edge.from,edge.to]);
      for(const edge of visibleEdges)pairs.set(edgeKey(edge),(pairs.get(edgeKey(edge))||0)+1);
      const paths=visibleEdges.flatMap(edge=>{
        const a=boxes.get(edge.from),b=boxes.get(edge.to);if(!a||!b)return [];
        const x1=((vertical?a.left+a.width/2:a.right)-bounds.left)/scale,y1=((vertical?a.bottom:a.top+a.height/2)-bounds.top)/scale;
        const x2=((vertical?b.left+b.width/2:b.left)-bounds.left)/scale,y2=((vertical?b.top:b.top+b.height/2)-bounds.top)/scale;
        const offset=pairs.get(edgeKey(edge))===2?(edge.expected?5:-5):0;
        const x=(x1+x2)/2,y=(y1+y2)/2;
        return [{edge,d:vertical?('M'+x1+','+y1+' C'+(x1+offset)+','+y+' '+(x2+offset)+','+y+' '+x2+','+y2):('M'+x1+','+y1+' C'+x+','+(y1+offset)+' '+x+','+(y2+offset)+' '+x2+','+y2),x,y}];
      });setGeometry({width:host.offsetWidth,height:host.offsetHeight,paths});
    };measure();const observer=new ResizeObserver(measure);observer.observe(host);return ()=>observer.disconnect();
  },[layoutKey]);
  if (!data.total) return <Empty>当前窗口暂无符合条件的观测记录</Empty>;
  return <><div className="dns-live-topology" style={{"--topology-slots":slots} as React.CSSProperties} ref={root} aria-label={label}>
    {geometry.width>0&&<svg className={"dns-live-links"+(path.size?" has-path":"")} width={geometry.width} height={geometry.height} aria-hidden="true">
      {geometry.paths.map(({edge,d})=><g key={edge.from+edge.to+String(edge.expected)} className={(edge.expected?"expected ":"")+(path.has(edge.from)&&path.has(edge.to)&&(!edge.to.startsWith("exit:")||selectedExpected===undefined||edge.expected===selectedExpected)?"selected":"")}><path d={d}/></g>)}
    </svg>}
    {groups.map(group=><div className="dns-live-stage" key={group.kind}><span className="small muted">{group.label}</span><div className="dns-live-nodes" style={{"--topology-offset":maxAnchor-anchor(group.shown.length)} as React.CSSProperties}>{group.shown.map(node=><button type="button" key={node.id} data-dns-node={node.id} onFocus={e=>{if(e.currentTarget.matches(":focus-visible"))setFocusedNode(nodeTitle(node))}} onBlur={()=>setFocusedNode("")} className={"dns-live-node"+(path.has(node.id)?" path-selected":"")+(node.kind==="rule"&&node.tone?" rule-tone-"+node.tone:"")} aria-pressed={filter===node.id||path.has(node.id)} title={nodeTitle(node)} aria-label={nodeTitle(node)+" · "+node.count+" 条"} onClick={()=>toggleNode(node.id)}><span>{node.label}</span><strong>{node.count}</strong></button>)}</div>{group.other.length>0&&<select aria-label={group.label+"更多"} value="" onChange={e=>onFilter(e.target.value)}><option value="">其他 {group.other.length} 项</option>{group.other.map(node=><option key={node.id} value={node.id}>{node.kind==="rule"?nodeTitle(node):node.label} · {node.count}</option>)}</select>}</div>)}
  </div>{focusedNode && <p className="topology-node-label small" role="status">节点 · {focusedNode}</p>}</>;
}

export function DNSObservationDetail({ row, onClose, ruleOnly = false }: { row:DNSRow; onClose:()=>void; ruleOnly?:boolean }) {
  const [showRule, setShowRule] = useState(ruleOnly);
  const r=useResource<DNSDetail>("/api/network/dns/observations/"+encodeURIComponent(row.id),0);
  const d=r.error?null:r.data;
  const attempts=d?.attempts??[], answers=d?.answers??[], snapshot=d?.rule_snapshot;
  const decision=d?flowDecision(d):null;
  const canViewRule = Boolean(d?.rule_id && d.rule_id !== "unknown");
  const ruleFields: [string, string][] = d ? [
    ["规则名称", decision?.label || displayRuleName(d.rule)],
    ["规则标识", d.rule_id || "未采集"],
    ["策略版本", d.policy_version || "未采集"],
    ["核心匹配顺序", snapshot?.position ? "第 " + snapshot.position + " 条（事件时策略顺序）" : "未取得事件时核心规则快照"],
    ...(snapshot ? [
      ["规则含义", snapshot.explanation || "满足以下条件时按本条策略解析。"] as [string, string],
      ["转发动作", snapshot.action] as [string, string],
      ["策略目标组", snapshot.outbound_tag] as [string, string],
      ...snapshot.conditions.map((c): [string, string] => [
        c.label,
        c.values.join("\n") + (c.total > c.values.length ? "\n… 共 " + c.total + " 项，仅展示前 " + c.values.length + " 项" : ""),
      ]),
      ["快照说明", "按事件时策略版本与规则标识取得的不可变规则快照；不使用当前规则重算历史命中。不同字段共同约束，不表示所列每一项均命中。" + (snapshot.unshown_conditions ? "含未展示的其他条件。" : "")] as [string, string],
    ] : [
      ["快照状态", "未取得此事件对应版本的规则快照，仅保留已采集标识；不使用当前规则重算历史命中。"] as [string, string],
    ]),
  ] : [];
  const fields: [string, string][]=showRule?ruleFields:d?[["查询",d.domain+" · "+d.type],["来源",d.source+" · "+d.source_basis],["入口目标 DNS",d.original_dns||"未确认"],["入口",d.entry+" · "+(d.transport?.toUpperCase()||"未确认")],["命中规则",decision?.label||displayRuleName(d.rule)],["规则状态",d.rule_status||"missing"],["规则说明",d.rule_note||decision?.reason||""],["策略版本",d.policy_version||"未确认"],["分流动作",actionName(d.initial_action)+" → "+actionName(d.final_action)],["实际应答上游",d.upstream||"未获有效应答"],["预计出口",d.expected_exit],["出口依据",d.exit_basis],["结果",resultName(d.result)+" · RCODE "+(d.rcode??"未确认")+" · "+(d.duration_ms==null?"耗时未确认":d.duration_ms.toFixed(1)+" ms")],["上游切换",d.fallback?"跨组回退":d.failover?"同组备用切换":"未切换"]]:[];
  const title = showRule ? "命中规则详情" : "DNS 查询详情";
  const copyText=d?(showRule
    ? [title, ...fields.map(([k,v])=>k+"："+v)].join("\n")
    : [title,...fields.map(([k,v])=>k+"："+v),"上游尝试："+(attempts.length?attempts.map((a,i)=>`${i+1}. ${a.server} (${actionName(a.action)} · ${a.transport.toUpperCase()}, ${a.duration_ms.toFixed(1)} ms, ${a.error||resultName(a.result)})`).join("；"):"无"),"DNS 应答："+(answers.length?answers.join("；"):"无可展示的应答记录")].join("\n")):"";
  return <Modal title={title} onClose={onClose} wide copyText={copyText} inlineCopy>
    <ErrorLine error={r.error}/>
    {!d&&!r.error&&<p className="muted">正在读取…</p>}
    {d&&<><dl className="dns-live-detail">
      {fields.map(([label,value])=><div key={label}><dt>{label}</dt><dd style={{whiteSpace:"pre-wrap",overflowWrap:"anywhere"}}>{(label==="命中规则"||label==="规则名称")&&decision?<FlowDecisionStatus row={d} onClick={!showRule&&label==="命中规则"&&canViewRule?()=>setShowRule(true):undefined}/>:value}</dd></div>)}
    </dl>
    {!showRule&&<><h3>上游尝试</h3><Table rows={attempts.map((r,i)=>({...r,id:String(i)}))} paginate={false} rowKey={r=>r.id} columns={[
      {key:"sequence",label:"序号",fixedWidth:42,render:(_r,i)=>i+1},{key:"server",label:"上游",render:r=>r.server},{key:"action",label:"动作 / 协议",render:r=>actionName(r.action)+" · "+r.transport.toUpperCase()},{key:"duration",label:"耗时",render:r=>r.duration_ms.toFixed(1)+" ms"},{key:"result",label:"结果",render:r=>r.error||resultName(r.result)}]}/>
    <h3>DNS 应答</h3><p className="dns-live-answers">{answers.length?answers.join("\n"):"无可展示的应答记录"}</p></>}</>}
    <div className="modal-actions">{showRule&&!ruleOnly&&<Button onClick={()=>setShowRule(false)}>返回查询详情</Button>}<CopyButton text={copyText}/></div>
  </Modal>;
}
