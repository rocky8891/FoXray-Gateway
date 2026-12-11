import { DNSMasqRules } from "./dnsmasq_rules";
import { DNSObservations } from "./dns_observations";
import { useEffect, useRef, useState } from "react";
import { RefreshCw } from "lucide-react";
import { api, errorMessage, list, type Dict, type Plan, type State } from "./api";
import { Button, ErrorLine, Field, Modal, PageHeader, Panel, SettingInfo, useResource } from "./ui";
import { DNSPage } from "./dns";
import { XrayObservationPolicy, XrayDNSPolicyInfo } from "./xray_observation_policy";
import type { Act } from "./nodes";

export function DNSManager({ state, value, onChange, act }: { state: State; value: Dict; onChange: (key: string, value: unknown) => void; act: Act }) {
  const r = useResource<Dict>("/api/network/dns/upstreams", 30000);
  const host = useResource<Dict>("/api/network/dns?scope=host", 15000);
  const warp = useResource<Dict>("/api/network/dns?scope=warp", 15000, state.components.warp);
  const capture = useResource<Dict>("/api/warp/host-mode", 5000, state.components.warp);
  const [editing, setEditing] = useState<Dict | null>(null), [fresh, setFresh] = useState(""), [ack, setAck] = useState(false);
  const [plan, setPlan] = useState<Plan | null>(null), [error, setError] = useState("");
  const addresses = (v: unknown) => Array.isArray(v) ? v.map(String).join(" → ") || "未配置" : "读取中";
  return <>
    <Panel className="dns-panel dns-path-panel">
      <PageHeader title="DNS管理" description={<><p>统一链路：本地 dnsmasq 缓存 → FoXray 当前分流策略 → 所选上游。DNS 与代理流量共用活动规则集，不另建国内域名清单。</p><p>直连、代理和域名指定上游在此编辑，页面末尾保存并应用。仅 WARP 模式遵循其 DNS 接管策略；未启用接管时使用直连上游。DNS诊断可验证实际查询路径。</p><XrayDNSPolicyInfo /></>} actions={<Button onClick={() => { void r.refresh(); void host.refresh(); void warp.refresh(); void capture.refresh(); }}><RefreshCw size={16} />刷新</Button>} />
      <ErrorLine error={r.error || host.error || capture.error || warp.error} />
      <div className="xray-runtime-summary proxy-dns-status-grid" aria-label="DNS 解析路径状态">
        <div><span>宿主机解析器</span><strong className={host.data?.servers?"accent":"muted"} title={addresses(host.data?.servers)}>{addresses(host.data?.servers)}</strong></div>
        <div><span>本地转发服务</span><div className="proxy-status-value"><strong className={r.data?.dnsmasq_active?"accent":"muted"}>{r.data?r.data.dnsmasq_active?"dnsmasq 运行中":"dnsmasq 未运行":"读取中"}</strong><small className="muted">{r.data?r.data.dnsmasq_enabled?"开机自启":"未开启自启":"未确认"}</small></div></div>
        <div><span className="proxy-status-label">本地 DNS 策略<SettingInfo label="本地 DNS 策略" text={!r.data?"读取中":r.data.managed_forwarder?({direct:"直连上游",xray:"FoXray 分流策略",warp:"WARP 接管策略",unknown:"状态未确认"}[String((r.data.system_policy as Dict)?.mode)]||"状态未确认")+"；统计为本地策略入口自启动后的累计查询与成功应答，不含 dnsmasq 缓存命中。":"尚未统一纳管"} /></span><div className="proxy-status-value dns-policy-counts"><span>查询 <strong>{(r.data?.system_policy as Dict)?.queries == null ? "—" : Number((r.data?.system_policy as Dict)?.queries).toLocaleString()}</strong></span><span>应答 <strong>{(r.data?.system_policy as Dict)?.answers == null ? "—" : Number((r.data?.system_policy as Dict)?.answers).toLocaleString()}</strong></span></div></div>
        <div><span>当前接管模块</span><strong className={capture.data?.active||state.proxy.enabled?"accent":"muted"}>{state.components.warp&&!capture.data?"未确认":capture.data?.active?"WARP":state.proxy.enabled?"Xray":"系统路径"}</strong></div>
        <div><span>LAN DNS 策略</span><strong className={capture.data?.active&&capture.data.lan_active&&capture.data.lan_dns_mode!=="client"||state.proxy.enabled&&state.config.capture_lan&&state.config.lan_dns_intercept!==false?"accent":"muted"}>{capture.data?.active?capture.data.lan_active?({client:"沿用客户端",smart:"智能接管",force:"公网强制 WARP"}[String(capture.data.lan_dns_mode) as "client"]||"未确认"):"未接管 LAN":state.proxy.enabled&&state.config.capture_lan?state.config.lan_dns_intercept===false?"未开启智能接管":state.config.dns_force_proxy?"智能接管 + 强制代理":"按分流规则选择上游":"沿用客户端"}</strong></div>
        {state.components.warp && <div><span className="proxy-status-label">WARP 隔离解析器<SettingInfo label="WARP 隔离解析器" text="仅供 WARP 网络空间使用" /></span><strong className={warp.data?.servers?"accent":"muted"} title={addresses(warp.data?.servers)}>{addresses(warp.data?.servers)}</strong></div>}
      </div>
      {r.data?.managed_forwarder === true && !(r.data?.system_policy as Dict)?.ready && <ErrorLine error="本地 DNS 策略监听未就绪，请检查 FoXray 服务" />}
      <DNSObservations />
      <div className="dns-policy-section">
      {state.components.xray && value.enabled === true && capture.data?.active !== true && <XrayObservationPolicy value={value} runtime={state.dns_proxy} onChange={onChange} disabled={state.read_only} hideUpstreams hideHeading />}
      <div className="dns-server-grid">
        {[["dns_direct_servers", "直连上游"], ["dns_proxy_servers", "代理上游"]].map(([key, label]) => <UpstreamField key={key} label={label} value={value[key]} disabled={state.read_only} onChange={next => onChange(key,next)} />)}
      </div>
      <div className="dns-private-upstream"><PrivateDNSField value={value.dns_private_upstreams} disabled={state.read_only} onChange={next => onChange("dns_private_upstreams",next)} /></div>
      </div>
    </Panel>
    {list(r.data?.groups).some(row=>row.source!=="/etc/dnsmasq.d/80-foxray-managed.conf") && <DNSMasqRules rows={list(r.data?.groups)} issues={Array.isArray(r.data?.issues)?r.data.issues.map(String):[]} readOnly={state.read_only} refresh={r.refresh} onEdit={row=>{setEditing(row);setFresh(String(row.upstream));setAck(false);setError("");}} />}
    {Array.isArray(r.data?.issues) && r.data.issues.map((issue,i)=><ErrorLine key={i} error={String(issue)} />)}
    <DNSPage collapsible act={act} readOnly={state.read_only} warpEnabled={state.components.warp} onApplied={()=>{void host.refresh();void warp.refresh();}} />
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
 return <Field label="域名指定上游" info="每行：域名后缀 DNS-IP[,备用IP]。最长后缀优先，通过系统路由访问（支持 VPN）；匹配失败不回退公网。用于内网域名等例外；常规域名统一复用活动分流策略。"><textarea aria-label="域名指定上游" rows={4} placeholder="corp.example 10.0.0.53,10.0.0.54" disabled={disabled} value={text} onFocus={()=>{focused.current=true}} onBlur={()=>{focused.current=false;setText(normalized)}} onChange={e=>{setText(e.target.value);onChange(e.target.value.split("\n").map(line=>line.trim()).filter(Boolean).map(line=>{const [suffix,...parts]=line.split(/\s+/);return {suffix,servers:parts.join(",").split(",").filter(Boolean)}}))}} /></Field>;
}
