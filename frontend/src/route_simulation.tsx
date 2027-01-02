import { useState } from "react";
import { api, errorMessage, type Dict } from "./api";
import { Button, ErrorLine, Field, Modal } from "./ui";
import { SimulatedDecision } from "./flow_decision_status";

type Result = { source?:string; dns_source?:string; dns: string; fallback: boolean; action: string; rule: string; rule_label?:string; rule_note?:string; warnings: string[] };
const selectors = ["rule_sets", "active_rule_set", "custom_rules", "route_profile", "dns_rewrites", "dns_private_upstreams",
  "dns_direct_servers", "dns_proxy_servers", "dns_force_proxy", "dns_direct_fallback", "vpn_exclusions",
  "capture_exclusions", "bypass_ips", "block_proxy_quic", "geo_strategy"];

export interface SimulationQuery {
  domain: string; ip: string; network: string; port: string; protocol: string;
  resolver: string; dns_network: string; warp: boolean;
}
export type OpenDNS = (query: SimulationQuery) => void;

export function RouteSimulation({value,warp,initial,onDiagnose,onDismiss}:{
  value: Dict; warp: boolean; initial?: Partial<SimulationQuery>; onDiagnose: OpenDNS; onDismiss?:()=>void;
}) {
  const [open,setOpen] = useState(!!onDismiss);
  const close=()=>{setOpen(false);onDismiss?.()};
  const [busy,setBusy] = useState(false);
  const [result,setResult] = useState<Result>();
  const [error,setError] = useState("");
  const [query,setQuery] = useState({domain:"",ip:"",network:"tcp",port:"443",protocol:"",resolver:"",dns_network:"udp",warp,...initial});
  function edit(change: Partial<typeof query>) {
    setQuery({...query,...change});
    setError("");
    setResult(undefined);
  }
  async function run() {
    setBusy(true);
    setError("");
    setResult(undefined);
    try {
      const draft = Object.fromEntries(selectors.map(k=>[k,value[k]]));
      setResult(await api<Result>("/api/rulesets/simulate",{...query,port:Number(query.port),draft}));
    } catch(e) { setError(errorMessage(e)); }
    finally { setBusy(false); }
  }
  return <>
    {!onDismiss&&<Button onClick={()=>{edit({warp,...initial});setOpen(true)}}>分流模拟</Button>}
    {open && <Modal title="分流模拟" onClose={close}
      intro="输入域名或目标 IP，按当前草稿检查规则和冲突。模拟不会连接目标或应用配置。">
      <div className="form-grid routing-simulation-fields">
        <Field label="接管方式"><select disabled={busy} value={query.warp?"warp":"xray"} onChange={e=>edit({warp:e.target.value==="warp"})}><option value="xray">Xray</option><option value="warp">仅 WARP</option></select></Field>
        <Field label="目标域名"><input disabled={busy} placeholder="www.example.org" value={query.domain} onChange={e=>edit({domain:e.target.value})}/></Field>
        <Field label="目标 IP" info="同时填写域名和 IP 时，按业务连接已有目标地址和识别域名推演。"><input disabled={busy} value={query.ip} onChange={e=>edit({ip:e.target.value})}/></Field>
        <Field label="业务端口"><input type="number" min={1} max={65535} disabled={busy} value={query.port} onChange={e=>edit({port:e.target.value})}/></Field>
        <Field label="传输协议"><select disabled={busy} value={query.network} onChange={e=>edit({network:e.target.value,protocol:""})}><option value="tcp">TCP</option><option value="udp">UDP</option></select></Field>
        {!query.warp && <>
          <Field label="应用协议"><select disabled={busy} value={query.protocol} onChange={e=>edit({protocol:e.target.value})}><option value="">未识别</option>{(query.network==="udp"?["quic","bittorrent"]:["http","tls","bittorrent"]).map(s=><option key={s} value={s}>{s.toUpperCase()}</option>)}</select></Field>
          <Field label="原 DNS 地址"><input disabled={busy} placeholder="可选" value={query.resolver} onChange={e=>edit({resolver:e.target.value})}/></Field>
          <Field label="DNS 请求协议"><select disabled={busy} value={query.dns_network} onChange={e=>edit({dns_network:e.target.value})}><option value="udp">UDP</option><option value="tcp">TCP</option></select></Field>
        </>}
      </div>
      <ErrorLine error={error}/>
      {result && <div className="settings-section" aria-live="polite">
        <div><strong>DNS 分流</strong>　{result.dns}{result.fallback?" · 允许回退代理":""}</div>
        <div><strong>业务分流</strong>　<SimulatedDecision label={result.rule_label || result.rule} action={result.action} note={result.rule_note} /> · {result.action}</div>
        {result.dns_source && result.dns_source!==result.source && <div>DNS 来源　{result.dns_source}</div>}
        {result.source && <div>命中来源　{result.source}</div>}
        {result.warnings.length===0 && <div className="small muted">未发现明确的重复或覆盖。正则和不同协议条件的交集需另行核对。</div>}
        {result.warnings.map((w,i)=><div key={i} className="hint">{w}</div>)}
      </div>}
      {!query.domain.trim() && query.ip.trim() && <p className="hint">要继续诊断 DNS，请补充目标域名。</p>}
      <div className="modal-actions"><Button onClick={close}>关闭</Button>
        <Button disabled={busy||!query.domain.trim()} onClick={()=>{
          close();
          onDiagnose({...query,domain:query.domain.trim(),resolver:query.warp?(initial?.resolver??""):query.resolver.trim(),dns_network:query.warp?(initial?.dns_network??"udp"):query.dns_network});
        }}>带入 DNS 诊断</Button>
        <Button variant="primary" disabled={busy} onClick={()=>void run()}>{busy?"正在检查":"开始模拟"}</Button></div>
    </Modal>}
  </>;
}
