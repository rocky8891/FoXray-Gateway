import { DNSMasqRules } from "./dnsmasq_rules";
import { useEffect, useRef, useState } from "react";
import { RefreshCw } from "lucide-react";
import { api, errorMessage, list, type Dict, type Plan, type State } from "./api";
import { Button, Confirm, ErrorLine, Field, Modal, PageHeader, Panel, useResource } from "./ui";
import { SaveCard, hasChanges } from "./settings_save";
import { DNSPage } from "./dns";
import { DEFAULT_DIRECT_DNS, DEFAULT_PROXY_DNS, XrayObservationPolicy } from "./xray_observation_policy";
import type { Act } from "./nodes";

export function DNSManager({ state, value, onChange, act }: { state: State; value: Dict; onChange: (key: string, value: unknown) => void; act: Act }) {
  const r = useResource<Dict>("/api/network/dns/upstreams", 30000);
  const host = useResource<Dict>("/api/network/dns?scope=host", 15000);
  const warp = useResource<Dict>("/api/network/dns?scope=warp", 15000, state.components.warp);
  const capture = useResource<Dict>("/api/warp/host-mode", 5000, state.components.warp);
  const [editing, setEditing] = useState<Dict | null>(null), [fresh, setFresh] = useState(""), [ack, setAck] = useState(false);
  const [plan, setPlan] = useState<Plan | null>(null), [error, setError] = useState("");
  const saveDNS = useRef<((ok:boolean)=>void) | null>(null);
  const [confirmDNS, setConfirmDNS] = useState(false);
  const defaults = { dns_private_upstreams: [] as Dict[], dns_direct_servers: DEFAULT_DIRECT_DNS, dns_proxy_servers: DEFAULT_PROXY_DNS };
  const selected = Object.fromEntries(Object.keys(defaults).map(key => [key, value[key]]));
  const reset = (discard: boolean) => Object.entries(defaults).forEach(([key, next]) => onChange(key, discard ? state.config[key] : next));
  const addresses = (v: unknown) => Array.isArray(v) ? v.map(String).join(" → ") || "未配置" : "读取中";
  return <>
    <Panel className="dns-panel dns-path-panel">
      <PageHeader title="DNS 解析路径" description={<><p>显示当前配置链路。系统解析器地址不一定是最终上游；可达性在 DNS诊断中验证。</p><p>{r.data?.managed_forwarder?"本机 DNS：dnsmasq 缓存 → 当前代理分流策略 → 所选上游":"现有 dnsmasq 按原转发规则运行；下方可编辑实际读取的上游。"}</p></>} actions={<Button onClick={() => { void r.refresh(); void host.refresh(); void warp.refresh(); void capture.refresh(); }}><RefreshCw size={16} />刷新</Button>} />
      <ErrorLine error={r.error || host.error || capture.error} />
      <div className="xray-runtime-summary proxy-dns-status-grid" aria-label="DNS 解析路径状态">
        <div><span>宿主机解析器</span><strong className={host.data?.servers?"accent":"muted"} title={addresses(host.data?.servers)}>{addresses(host.data?.servers)}</strong></div>
        <div><span>本地转发服务</span><div className="proxy-status-value"><strong className={r.data?.dnsmasq_active?"accent":"muted"}>{r.data?r.data.dnsmasq_active?"dnsmasq 运行中":"dnsmasq 未运行":"读取中"}</strong><small className="muted">{r.data?r.data.dnsmasq_enabled?"开机自启":"未开启自启":"未确认"}</small></div></div>
        <div><span>当前接管模块</span><strong className={capture.data?.active||state.proxy.enabled?"accent":"muted"}>{state.components.warp&&!capture.data?"未确认":capture.data?.active?"WARP":state.proxy.enabled?"Xray":"系统路径"}</strong></div>
        <div><span>LAN DNS 策略</span><strong className={capture.data?.active&&capture.data.lan_active&&capture.data.lan_dns_mode!=="client"||state.proxy.enabled&&state.config.capture_lan&&state.config.lan_dns_intercept!==false?"accent":"muted"}>{capture.data?.active?capture.data.lan_active?({client:"沿用客户端",smart:"智能接管",force:"公网强制 WARP"}[String(capture.data.lan_dns_mode) as "client"]||"未确认"):"未接管 LAN":state.proxy.enabled&&state.config.capture_lan?state.config.lan_dns_intercept===false?"未开启智能接管":state.config.dns_force_proxy?"智能接管 + 强制代理":"按分流规则选择上游":"沿用客户端"}</strong></div>
      </div>
      {r.data?.managed_forwarder === true && !(r.data?.system_policy as Dict)?.ready && <ErrorLine error="本地 DNS 策略监听未就绪，请检查 FoXray 服务" />}
      {state.components.warp && <details className="xray-advanced"><summary>WARP 隔离解析器</summary><p className="small muted">{addresses(warp.data?.servers)} · 仅供 WARP 网络空间使用</p></details>}
    </Panel>
    <Panel className="dns-panel">
      <PageHeader title="DNS 上游" description="Xray 与仅 WARP 接管共用这两组上游。本机 dnsmasq 与 LAN 接管共用同一策略；已有外部转发规则在下方保留。" />
      {state.components.xray && value.enabled === true && capture.data?.active !== true && <XrayObservationPolicy value={value} runtime={state.dns_proxy} onChange={onChange} disabled={state.read_only} hideUpstreams />}
      <div className="dns-server-grid">
        {[["dns_direct_servers", "直连上游"], ["dns_proxy_servers", "代理上游"]].map(([key, label]) => <UpstreamField key={key} label={label} value={value[key]} disabled={state.read_only} onChange={next => onChange(key,next)} />)}
      </div>
      <div className="dns-private-upstream"><PrivateDNSField value={value.dns_private_upstreams} disabled={state.read_only} onChange={next => onChange("dns_private_upstreams",next)} /></div>
      <SaveCard title="DNS 上游" dirty={hasChanges(selected, state.config)} disabled={state.read_only} defaults={() => reset(false)} discard={() => reset(true)} save={() => new Promise<boolean>(resolve => {saveDNS.current=resolve;setConfirmDNS(true)})} />
    </Panel>
    <DNSMasqRules rows={list(r.data?.groups)} issues={Array.isArray(r.data?.issues)?r.data.issues.map(String):[]} readOnly={state.read_only} refresh={r.refresh} onEdit={row=>{setEditing(row);setFresh(String(row.upstream));setAck(false);setError("");}} />
    <details className="xray-advanced"><summary>系统与 WARP 解析器设置</summary><DNSPage act={act} readOnly={state.read_only} warpEnabled={state.components.warp} /></details>
    {confirmDNS && <Confirm title="应用 DNS 上游配置" message={<><p>更新 Xray 与 WARP 共用的 DNS 上游及域名指定上游。已有接管的 DNS 查询将使用新配置；系统解析器和 dnsmasq 配置通过各自的预览单独修改。</p><pre className="command-preview">{JSON.stringify(selected,null,2)}</pre></>} onClose={()=>{setConfirmDNS(false);saveDNS.current?.(false);saveDNS.current=null}} onConfirm={()=>{setConfirmDNS(false);void act("/api/network/dns/policy",selected).then(ok=>{saveDNS.current?.(ok);saveDNS.current=null})}} />}
    {editing && <Modal title="编辑 DNS 转发上游" onClose={() => setEditing(null)}>
      <p>{String(editing.source)} · {Number(editing.domain_count)} 个域名条件</p>
      <Field label="新上游" hint="IP 或 IP#端口；保留原域名条件"><input aria-label="dnsmasq 新上游" value={fresh} onChange={e => setFresh(e.target.value)} /></Field>
      <label className="check"><input type="checkbox" checked={ack} onChange={e => setAck(e.target.checked)} />确认变更；未确认将自动回退</label>
      <ErrorLine error={error} />
      <div className="actions"><Button disabled={!ack || state.read_only || fresh===editing.upstream} onClick={async()=>{try{setPlan(await api<Plan>("/api/network/plan",{kind:"dns",operation:"replace",allow_protected:ack,item:{scope:"dnsmasq",id:editing.id,upstream:fresh}}));setEditing(null);setError("");}catch(e){setError(errorMessage(e));}}}>生成变更预览</Button></div>
    </Modal>}
    {plan && <Modal title="DNS 上游变更预览" onClose={() => setPlan(null)}><p>{plan.summary}</p>{plan.warnings.map((v,i)=><p className="hint" key={i}>{v}</p>)}<pre className="command-preview">{plan.preview.join("\n")}</pre><div className="actions"><Button onClick={async()=>{if(await act("/api/network/apply",{id:plan.id})){setPlan(null);void r.refresh();}}}>应用并等待网络确认</Button></div></Modal>}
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
 return <Field label="域名指定上游" info="每行：域名后缀 DNS-IP[,备用IP]。最长后缀优先，通过系统路由访问（支持 VPN）；匹配失败不回退公网，避免泄漏内网域名。仅影响 FoXray 已接管的普通 DNS，原 dnsmasq 域名清单在下方管理。"><textarea aria-label="域名指定上游" rows={4} placeholder="corp.example 10.0.0.53,10.0.0.54" disabled={disabled} value={text} onFocus={()=>{focused.current=true}} onBlur={()=>{focused.current=false;setText(normalized)}} onChange={e=>{setText(e.target.value);onChange(e.target.value.split("\n").map(line=>line.trim()).filter(Boolean).map(line=>{const [suffix,...parts]=line.split(/\s+/);return {suffix,servers:parts.join(",").split(",").filter(Boolean)}}))}} /></Field>;
}
