import { useEffect, useRef, useState } from "react";
import { RefreshCw } from "lucide-react";
import { api, errorMessage, list, type Dict, type Plan, type State } from "./api";
import { Button, Confirm, ErrorLine, Field, Modal, PageHeader, Panel, Table, useResource } from "./ui";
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
  const [domain, setDomain] = useState("www.cloudflare.com"), [server, setServer] = useState(""), [mode, setMode] = useState("system");
  const saveDNS = useRef<((ok:boolean)=>void) | null>(null);
  const [confirmDNS, setConfirmDNS] = useState(false);
  const [testing, setTesting] = useState(false), [result, setResult] = useState<Dict>();
  const defaults = { dns_private_upstreams: [] as Dict[], dns_direct_servers: DEFAULT_DIRECT_DNS, dns_proxy_servers: DEFAULT_PROXY_DNS };
  const selected = Object.fromEntries(Object.keys(defaults).map(key => [key, value[key]]));
  const reset = (discard: boolean) => Object.entries(defaults).forEach(([key, next]) => onChange(key, discard ? state.config[key] : next));
  const addresses = (v: unknown) => Array.isArray(v) ? v.map(String).join(" → ") || "未配置" : "读取中";
  return <>
    <Panel className="dns-panel">
      <PageHeader title="DNS 解析路径" description="显示当前配置链路。实际可达性请用下方查询测试验证；系统解析器地址不一定是最终上游。" actions={<Button onClick={() => { void r.refresh(); void host.refresh(); void warp.refresh(); void capture.refresh(); }}><RefreshCw size={16} />刷新</Button>} />
      <ErrorLine error={r.error || host.error || capture.error} />
      <div className="proxy-dns-status-grid">
        <Field label="宿主机解析器"><div>{addresses(host.data?.servers)}</div></Field>
        <Field label="本地转发服务"><div>{r.data ? r.data.dnsmasq_active ? "dnsmasq 运行中" : "dnsmasq 未运行" : "读取中"} · {r.data?.dnsmasq_enabled ? "开机自启" : "未确认开机自启"}</div></Field>
        <Field label="当前接管模块"><div>{state.components.warp && !capture.data ? "未确认" : capture.data?.active ? "WARP" : state.proxy.enabled ? "Xray" : "系统路径"}</div></Field>
        <Field label="LAN DNS 策略"><div>{capture.data?.active ? capture.data.lan_active ? ({client:"沿用客户端",smart:"智能接管，故障可回退直连",force:"公网强制 WARP"}[String(capture.data.lan_dns_mode) as "client"] || "未确认") : "未接管 LAN" : state.proxy.enabled && state.config.capture_lan ? state.config.lan_dns_intercept === false ? "未开启智能接管" : state.config.dns_force_proxy ? "智能接管 + 强制代理" : "按分流规则选择上游" : "沿用客户端"}</div></Field>
      </div>
      <p className="small muted">{r.data?.managed_forwarder ? "本机 DNS：dnsmasq 缓存 → 当前代理分流策略 → 所选上游" : "现有 dnsmasq 按原转发规则运行；下方可编辑实际读取的上游。"}</p>
      {r.data?.managed_forwarder === true && !(r.data?.system_policy as Dict)?.ready && <ErrorLine error="本地 DNS 策略监听未就绪，请检查 FoXray 服务" />}
      {state.components.warp && <details className="xray-advanced"><summary>WARP 隔离解析器</summary><p className="small muted">{addresses(warp.data?.servers)} · 仅供 WARP 网络空间使用</p></details>}
    </Panel>
    <Panel className="dns-panel">
      <PageHeader title="DNS 上游" description="Xray 与仅 WARP 接管共用这两组上游。本机 dnsmasq 与 LAN 接管共用同一策略；已有外部转发规则在下方保留。" />
      {state.components.xray && value.enabled === true && capture.data?.active !== true && <XrayObservationPolicy value={value} runtime={state.dns_proxy} onChange={onChange} disabled={state.read_only} hideUpstreams />}
      <div className="dns-server-grid">
        {[["dns_direct_servers", "直连上游"], ["dns_proxy_servers", "代理上游"]].map(([key, label]) => <UpstreamField key={key} label={label} value={value[key]} disabled={state.read_only} onChange={next => onChange(key,next)} />)}
      </div>
      <PrivateDNSField value={value.dns_private_upstreams} disabled={state.read_only} onChange={next => onChange("dns_private_upstreams",next)} />
      <SaveCard title="DNS 上游" dirty={hasChanges(selected, state.config)} disabled={state.read_only} defaults={() => reset(false)} discard={() => reset(true)} save={() => new Promise<boolean>(resolve => {saveDNS.current=resolve;setConfirmDNS(true)})} />
    </Panel>
    <Panel className="dns-panel">
      <PageHeader title="dnsmasq 转发规则" description="按配置文件及上游汇总现有 dnsmasq 转发项。修改上游保留全部域名条件；未识别的配置保持只读。" />
      {Array.isArray(r.data?.issues) && r.data.issues.map((v: unknown, i: number) => <ErrorLine key={"issue"+i} error={String(v)} />)}
      <Table showAutoWidth={false} rows={list(r.data?.groups)} rowKey={row => String(row.id)} columns={[
        {key:"source", label:"配置来源", render:row => <span title={String(row.source)}>{String(row.source).split("/").pop()}</span>},
        {key:"upstream", label:"上游", render:row => String(row.upstream || "本地域名")},
        {key:"domain_count", label:"匹配范围", render:row => <>{Number(row.default_count)>0 ? "默认转发" : ""}{Number(row.domain_count)>0 ? ` · ${row.domain_count} 个域名条件` : ""}<small title={(row.samples as string[] || []).join(", ")}>{(row.samples as string[] || []).join(", ")}</small></>},
        {key:"action", label:"操作", width:"90px", render:row => <Button disabled={state.read_only || !row.editable} onClick={() => {setEditing(row);setFresh(String(row.upstream));setAck(false);setError("");}}>编辑上游</Button>},
      ]} />
      {r.data && list(r.data.groups).length===0 && <p className="small muted">未读取到受支持的 dnsmasq server 转发项。</p>}
    </Panel>
    <Panel className="dns-panel">
      <PageHeader title="DNS 查询测试" description="执行真实 A 记录查询，显示响应、耗时和连接端点。路径选择代表测试使用的绑定方式；结果不等于 LAN 客户端端到端测试。" />
      <div className="form-grid">
        <Field label="查询域名"><input aria-label="DNS 查询域名" value={domain} onChange={e => setDomain(e.target.value)} /></Field>
        <Field label={mode.startsWith("policy") ? "客户端原 DNS 服务器" : "DNS 服务器"}><input aria-label="DNS 测试服务器" value={server} placeholder="1.1.1.1" onChange={e => setServer(e.target.value)} /></Field>
        <Field label="测试路径"><select aria-label="DNS 测试路径" value={mode} onChange={e => setMode(e.target.value)}><option value="system">系统当前路径（含接管）</option><option value="policy">本机 DNS 接管规则</option><option value="policy-lan">LAN DNS 接管规则</option><option value="direct">物理出口直连</option><option value="vpn">系统路由（绕过代理接管）</option>{state.components.warp && <option value="warp">WARP</option>}</select></Field>
      </div>
      <div className="actions"><Button disabled={state.read_only || testing || !domain || !server} onClick={async () => {setTesting(true);setResult(undefined);setError("");try {setResult(await api<Dict>("/api/network/dns/test",{domain,server,mode}));}catch(e){setError(errorMessage(e));}finally{setTesting(false);}}}>{testing ? "查询中…" : "测试 DNS"}</Button></div>
      <ErrorLine error={error} />
      {result && <div role="status" className={result.ok ? "small accent" : "error-line"}>{result.ok ? "查询成功" : "查询失败"} · {String(result.path)} · {Number(result.dns_query_ms || 0).toFixed(1)} ms<br />{addresses(result.dns_answers)}{result.dns_actual_upstream ? ` · 实际上游 ${result.dns_actual_upstream} · ${result.fallback_used ? "使用备用" : "首选响应"}` : ""}{result.error ? ` · ${result.error}` : ""}<br />{list(result.probe_connections).map((flow,i) => <div key={i}>{String(flow.network)} · {String(flow.source)} → {String(flow.target)}</div>)}</div>}
    </Panel>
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
