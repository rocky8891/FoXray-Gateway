import { RouteSimulation, type OpenDNS } from "./route_simulation";
import { DNSMasqRules } from "./dnsmasq_rules";
import { useEffect, useRef, useState } from "react";
import { api, errorMessage, list, type Dict, type Plan, type State } from "./api";
import { Button, ErrorLine, Field, Modal, PageHeader, Panel, useResource } from "./ui";
import { DNSPage } from "./dns";
import { XrayObservationPolicy, XrayDNSPolicyInfo } from "./xray_observation_policy";
import type { Act } from "./nodes";

export function DNSManager({ state, value, onChange, act, advanced=false, onDiagnose, onOpenDNS, focusDNS=0 }: { state: State; value: Dict; onChange: (key: string, value: unknown) => void; act: Act; advanced?:boolean; onDiagnose?:OpenDNS; onOpenDNS?:()=>void; focusDNS?:number }) {
  const policySection=useRef<HTMLDivElement>(null);
  useEffect(()=>{if(advanced||!focusDNS)return;const frame=requestAnimationFrame(()=>{policySection.current?.scrollIntoView({block:"start"});policySection.current?.focus({preventScroll:true});});return()=>cancelAnimationFrame(frame)},[advanced,focusDNS]);
  const [resolverScope,setResolverScope]=useState<string|null>(null);
  const r = useResource<Dict>("/api/network/dns/upstreams", 30000);
  const host = useResource<Dict>("/api/network/dns?scope=host", 15000);
  const warp = useResource<Dict>("/api/network/dns?scope=warp", 15000, state.components.warp);
  const capture = useResource<Dict>("/api/warp/host-mode", 5000, state.components.warp);
  const [editing, setEditing] = useState<Dict | null>(null), [fresh, setFresh] = useState(""), [ack, setAck] = useState(false);
  const [plan, setPlan] = useState<Plan | null>(null), [error, setError] = useState("");
  const extraRules=list(r.data?.groups).filter(row=>row.source!=="/etc/dnsmasq.d/80-foxray-managed.conf");
  return <>
    {!advanced && <Panel className="dns-panel dns-path-panel">
      <PageHeader title="DNS 分流" actions={onDiagnose && <RouteSimulation onDiagnose={onDiagnose} value={value} warp={capture.data?.active===true}/>} description={<><p>DNS 与代理共用活动规则集；域名指定上游为 DNS 专属例外。此处修改随分流配置与高级设置共同保存。</p><XrayDNSPolicyInfo /></>} />
      <div className="dns-policy-section" ref={policySection} tabIndex={-1} aria-label="DNS 分流配置">
      {state.components.xray && capture.data?.active !== true && <XrayObservationPolicy value={value} runtime={state.dns_proxy} onChange={onChange} disabled={state.read_only} hideUpstreams hideHeading section="dns" />}
      <div className="dns-server-grid">
        <Field label="上游传输协议" info="控制直连上游、域名指定上游及 WARP DNS 上游的查询传输顺序。默认 UDP 优先，收到截断响应（TC）自动转 TCP；选择 TCP 优先时，若 TCP 53 超时或不可达会自动回退 UDP。经 Xray 核心转发的代理上游固定使用 TCP。">
          <select aria-label="上游传输协议" disabled={state.read_only} value={String(value.dns_upstream_transport || "udp_prefer")} onChange={e => onChange("dns_upstream_transport", e.target.value)}>
            <option value="udp_prefer">UDP 优先（截断转 TCP）</option>
            <option value="tcp_prefer">TCP 优先（失败转 UDP）</option>
            <option value="udp_only">仅 UDP</option>
            <option value="tcp_only">仅 TCP</option>
          </select>
        </Field>
      </div>
      <div className="dns-server-grid">
        {[["dns_direct_servers", "直连上游"], ["dns_proxy_servers", "代理上游"]].map(([key, label]) => <UpstreamField key={key} label={label} value={value[key]} disabled={state.read_only} onChange={next => onChange(key,next)} />)}
      </div>
      <div className="dns-private-upstream"><PrivateDNSField value={value.dns_private_upstreams} disabled={state.read_only} onChange={next => onChange("dns_private_upstreams",next)} /></div>
      </div>
    </Panel>}
    {advanced && <>
      <Panel><PageHeader title="域名识别与协议"/><XrayObservationPolicy value={value} onChange={onChange} disabled={state.read_only} hideUpstreams hideHeading section="protocol" /></Panel>
      {[["host","系统 DNS",host],["warp","WARP 专用 DNS",warp]].map(([scope,title,res])=>{
        const resource=res as typeof host,disabled=scope==="warp"&&!state.components.warp;
        const failed=!!resource.error||!!resource.data?.error;
        const ready=!!resource.data&&!failed&&!disabled;
        const managed=scope==="host"&&(resource.data?.managed_by==="dnsmasq"||(!r.error&&r.data?.managed_forwarder===true));
        const servers=Array.isArray(resource.data?.servers)?resource.data.servers.map(String):[];
        const source=scope==="warp"?"WARP 独立网络空间":"主机解析配置 /etc/resolv.conf"+(managed?"\n本地转发：dnsmasq（FoXray 管理）":"");
        const edit=()=>{if(managed&&onOpenDNS)onOpenDNS();else setResolverScope(String(scope))};
        const editDisabled=!ready||(state.read_only&&!managed);
        return <Panel key={String(scope)} className="proxy-resolver-panel"><PageHeader title={String(title)} description={scope==="warp"?"仅供 WARP 隔离网络使用；配置已读取不代表隧道连通。":"地址读取自 /etc/resolv.conf；由 FoXray 管理时在分流配置修改上游，否则选择接口进行独立变更预览。"} actions={<Button disabled={editDisabled} onClick={edit}>{managed?"配置上游":"编辑"}</Button>}/>{!disabled&&<ErrorLine error={resource.error||String(resource.data?.error||"")}/>}<dl className="dns-live-detail proxy-resolver-detail">
          <div><dt>当前生效地址</dt><dd className="proxy-summary-value" data-tone={!ready?"muted":servers.length?"success":"warning"}>{disabled?"模块停用，配置保留":failed?"未确认":resource.data?servers.join("\n")||"未配置":"读取中"}</dd></div>
          <div><dt>配置来源</dt><dd className="proxy-summary-value" data-tone={ready?"success":"muted"}>{ready?source:disabled?"模块停用，配置保留":failed?"未确认":"读取中"}</dd></div>
          <div><dt>配置读取状态</dt><dd className="proxy-summary-value" data-tone={disabled?"muted":failed?"error":resource.data?"success":"muted"}>{disabled?"模块停用，配置保留":failed?"读取失败":resource.data?"配置已读取":"读取中"}</dd></div>
          <div><dt>上游配置入口</dt><dd><button type="button" className="proxy-config-link proxy-summary-value" data-tone={editDisabled?"muted":"success"} disabled={editDisabled} onClick={edit}>{disabled?"启用模块后可编辑":managed?"分流配置 → DNS 分流":scope==="warp"?"编辑 WARP 专用 DNS":"编辑系统 DNS → 选择网络接口"}</button></dd></div>
        </dl></Panel>})}
      {extraRules.length ? <DNSMasqRules title="额外 DNS 转发规则" rows={extraRules} issues={Array.isArray(r.data?.issues)?r.data.issues.map(String):[]} readOnly={state.read_only} refresh={r.refresh} onEdit={row=>{setEditing(row);setFresh(String(row.upstream));setAck(false);setError("");}} /> : <Panel><PageHeader title="额外 DNS 转发规则" description="仅列出 FoXray 统一配置之外的 dnsmasq 转发项；常规上游在分流配置中管理。"/><p className="proxy-dns-empty muted">{r.error?"额外规则读取失败":!r.data?"正在读取…":r.data.complete===false?"未完整读取，暂未发现额外规则":"无额外规则"}</p></Panel>}
      {Array.isArray(r.data?.issues) && r.data.issues.map((issue,i)=><ErrorLine key={i} error={String(issue)} />)}
    </>}
    {resolverScope && <Modal title={resolverScope==="warp"?"编辑 WARP 专用 DNS":"编辑系统 DNS"} onClose={()=>setResolverScope(null)} wide><DNSPage initialScope={resolverScope} fixedScope act={act} readOnly={state.read_only} warpEnabled={state.components.warp} onApplied={()=>{void host.refreshLatest();void warp.refreshLatest();void r.refreshLatest();}} /></Modal>}
    {editing && <Modal title="编辑 DNS 转发上游" onClose={() => setEditing(null)}>
      <p>{String(editing.source)} · {Number(editing.domain_count)} 个域名条件</p>
      <Field label="新上游" hint="IP 或 IP#端口；保留原域名条件"><input aria-label="dnsmasq 新上游" value={fresh} onChange={e => setFresh(e.target.value)} /></Field>
      <label className="check"><input type="checkbox" checked={ack} onChange={e => setAck(e.target.checked)} />确认变更；未确认将自动回退</label>
      <ErrorLine error={error} />
      <div className="modal-actions"><Button disabled={!ack || state.read_only || fresh===editing.upstream} onClick={async()=>{try{setPlan(await api<Plan>("/api/network/plan",{kind:"dns",operation:"replace",allow_protected:ack,item:{scope:"dnsmasq",id:editing.id,upstream:fresh}}));setEditing(null);setError("");}catch(e){setError(errorMessage(e));}}}>生成变更预览</Button></div>
    </Modal>}
    {plan && <Modal title="DNS 上游变更预览" onClose={() => setPlan(null)}><p>{plan.summary}</p>{plan.warnings.map((v,i)=><p className="hint" key={i}>{v}</p>)}<pre className="command-preview">{plan.preview.join("\n")}</pre><div className="modal-actions"><Button onClick={async()=>{if(await act("/api/network/apply",{id:plan.id})){setPlan(null);void r.refresh();}}}>应用并等待网络确认</Button></div></Modal>}
  </>;
}

function UpstreamField({label,value,disabled,onChange}:{label:string;value:unknown;disabled:boolean;onChange:(value:string[])=>void}) {
 const normalized=Array.isArray(value)?value.map(String).join("\n"):"";
 const [text,setText]=useState(normalized);const focused=useRef(false);
 useEffect(()=>{if(!focused.current)setText(normalized)},[normalized]);
 return <Field label={label} info="每行一个 IP，最多 32 项。直连组供分流直连和 WARP 智能模式故障回退使用；代理组通过当前 Xray 出口或 WARP 查询。强制 WARP 不会回退直连。"><textarea rows={5} aria-label={label} disabled={disabled} value={text} onFocus={()=>{focused.current=true}} onBlur={()=>{focused.current=false;setText(normalized)}} onChange={e=>{setText(e.target.value);onChange(e.target.value.split(/[\n,]+/).map(v=>v.trim()).filter(Boolean))}} /></Field>;
}

function PrivateDNSField({value,disabled,onChange}:{value:unknown;disabled:boolean;onChange:(value:Dict[])=>void}) {
 const normalized=list(value).map(row=>`${row.suffix} ${(row.servers as string[] || []).join(",")}`).join("\n");
 const [text,setText]=useState(normalized);const focused=useRef(false);
 useEffect(()=>{if(!focused.current)setText(normalized)},[normalized]);
 return <Field label="域名指定上游" info="每行：域名后缀 DNS-IP[,备用IP]。最长后缀优先，通过系统路由访问（支持 VPN）；匹配失败不回退公网。用于内网域名等例外；常规域名统一复用活动分流策略。"><textarea aria-label="域名指定上游" rows={4} placeholder="corp.example 10.0.0.53,10.0.0.54" disabled={disabled} value={text} onFocus={()=>{focused.current=true}} onBlur={()=>{focused.current=false;setText(normalized)}} onChange={e=>{setText(e.target.value);onChange(e.target.value.split("\n").map(line=>line.trim()).filter(Boolean).map(line=>{const [suffix,...parts]=line.split(/\s+/);return {suffix,servers:parts.join(",").split(",").filter(Boolean)}}))}} /></Field>;
}
