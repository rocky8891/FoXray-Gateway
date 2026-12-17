import "./dns_diagnostic.css";
import { useEffect, useRef, useState } from "react";
import { list, record, type Dict, type State } from "./api";
import { Button, ErrorLine, Field, PageHeader, Panel, useResource } from "./ui";
import { DiagnosticProgress, DiagnosticReport, useDiagnosticRunner } from "./diagnostic_result";
import { DiagnosticLog } from "./views";
import type { Act } from "./nodes";
import { RouteSimulation, type SimulationQuery } from "./route_simulation";
import { DNSClientProbe, clientErrors } from "./dns_client_probe";

export function DNSDiagnostic({state,act,draft,initial}:{state:State;act:Act;draft?:Dict;initial?:SimulationQuery}) {
 const [simulation,setSimulation]=useState(initial);
 const domainRef=useRef<HTMLInputElement>(null);
 const warpMode=useResource<{active:boolean}>("/api/warp/host-mode",0,!!state.components.warp);
 useEffect(()=>{if(simulation)domainRef.current?.focus()},[simulation]);
 const [domain,setDomain]=useState(initial?.domain??"www.google.com"),[server,setServer]=useState(initial?.resolver||"1.1.1.1"),[mode,setMode]=useState("system");
 const [scope,setScope]=useState("host"),[source,setSource]=useState(""),[ingress,setIngress]=useState<string|null>(null),[transport,setTransport]=useState(initial?.dns_network??"udp"),[sourcePort,setSourcePort]=useState(53000);
 const context=useResource<Dict>("/api/diagnostics/dns/context",0);
 const topology=record(context.data?.topology),lan=scope==="lan",client=scope==="client";
 const selectedIngress=ingress??String(topology.interface||"");
 const interfaces=[...new Set([...list(context.data?.interfaces).map(row=>String(row.ifname||row.name||"")),selectedIngress].filter(name=>name&&name!=="lo"))];
 const validIPv4=(value:string)=>{const parts=value.trim().split(".");return parts.length===4&&parts.every(p=>/^\d{1,3}$/.test(p)&&Number(p)<=255)&&![0,127].includes(Number(parts[0]))&&Number(parts[0])<224};
 const errors=client?{...clientErrors(domain,server.trim()),source:"",ingress:"",port:""}:{
   domain: !domain.trim()||domain.trim().length>253||/\s/.test(domain.trim())?"请输入有效的查询域名":"",
   server: !server.trim()?"请输入 DNS 服务器":lan&&!validIPv4(server)?"请输入有效的客户端 DNS IPv4":"",
   ingress: lan&&!selectedIngress?"请选择 LAN 入口接口":"",
   source: lan&&!validIPv4(source)?"请输入有效的客户端 IPv4":"",
   port: lan&&(!Number.isInteger(sourcePort)||sourcePort<1||sourcePort>65535)?"源端口需为 1～65535 的整数":"",
 };
 const invalid=Object.values(errors).some(Boolean);
 const diagnostic=useDiagnosticRunner(act);
 const repeat=()=>{if(diagnostic.result)void diagnostic.run("/api/diagnostics/replay",{id:diagnostic.result.id})};
 return <>
  <Panel className="dns-panel dns-diagnostic-panel">
   <PageHeader title="DNS诊断" actions={<RouteSimulation value={draft??state.config}
     warp={simulation?.warp??warpMode.data?.active===true}
     initial={{...simulation,domain,ip:domain===simulation?.domain?simulation.ip:"",resolver:server,dns_network:transport}}
     onDiagnose={q=>{setSimulation(q);setDomain(q.domain);setServer(q.resolver||server);setTransport(q.dns_network)}}/>}
     description="选择网关本机、LAN PC 模拟或客户端实测。客户端实测使用目标电脑发出的请求。LAN 模式按客户端 IP、入口接口、原 DNS 和协议推演接管条件，再由网关真实查询解析器或客户端 DNS。假设请求已经到达网关，不伪造客户端发包；不验证 PC 缓存、DoH/DoT、到网关链路及其他防火墙。客户端 DNS 需手动填写，路由器内部上游无法自动获知。" />
   {simulation&&<p className="muted small">已带入模拟参数。网关诊断使用生效配置，不会提交草稿。{!simulation.resolver&&"模拟未指定 DNS，请核对服务器地址。"}</p>}
   <div className="form-grid">
    <Field label="诊断来源"><select aria-label="DNS诊断来源" value={scope} onChange={e=>setScope(e.target.value)}><option value="host">网关本机</option><option value="lan">LAN PC 模拟（网关代测）</option><option value="client">客户端实测</option></select></Field>
    <Field error={errors.domain} label="查询域名"><input ref={domainRef} aria-label="DNS诊断域名" value={domain} onChange={e=>setDomain(e.target.value)} /></Field>
    {!client&&<Field label="查询协议" hint={lan?"UDP 必要时转 TCP；端口或协议排除不同可另选 TCP 对照。":undefined}><select aria-label="DNS查询协议" value={transport} onChange={e=>setTransport(e.target.value)}><option value="udp">UDP（必要时 TCP）</option><option value="tcp">TCP</option></select></Field>}
    <Field error={errors.server} label={lan||client?"客户端 DNS（电脑实际填写）":"DNS 服务器"} hint={lan?"填写电脑配置的 DNS IPv4；127.0.0.1 表示电脑自身，不能由网关代测。":undefined}><input aria-label="DNS诊断服务器" value={server} onChange={e=>setServer(e.target.value)} /></Field>
    {client?null:lan?<Field error={errors.ingress} label="入口接口" hint={topology.interface?`当前 LAN 接管范围：${String(topology.interface)} · ${String(topology.lan_cidr||"未识别")}`:undefined}><select aria-label="LAN入口接口" value={selectedIngress} onChange={e=>setIngress(e.target.value)}><option value="">请选择入口接口</option>{interfaces.map(name=><option key={name} value={name}>{name}</option>)}</select></Field>:<Field label="诊断路径"><select aria-label="DNS诊断路径" value={mode} onChange={e=>setMode(e.target.value)}><option value="system">系统当前路径（含接管）</option><option value="policy">本机 DNS 接管规则</option><option value="direct">物理出口直连</option><option value="vpn">系统路由（绕过代理接管）</option>{state.components.warp&&<option value="warp">WARP</option>}</select></Field>}
    {lan&&<><Field error={errors.source} label="客户端 IP"><input aria-label="LAN客户端IP" value={source} placeholder="例如 192.168.1.10" onChange={e=>setSource(e.target.value)}/></Field><Field error={errors.port} label="模拟源端口" hint="仅用于匹配端口排除规则，不绑定或伪造该客户端端口。"><input aria-label="DNS模拟源端口" type="number" min={1} max={65535} value={sourcePort} onChange={e=>setSourcePort(Number(e.target.value))}/></Field></>}
   </div>
   {lan&&<ErrorLine error={context.error}/>}
   {invalid&&<button type="button" className="link-button" onClick={e=>e.currentTarget.closest(".dns-diagnostic-panel")?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()}>定位第一个错误</button>}
   {client?(!invalid&&<DNSClientProbe key={domain+"|"+server} domain={domain} server={server.trim()}/>):<>
   <Button variant="primary" disabled={state.read_only||diagnostic.pending||invalid} onClick={()=>void diagnostic.run("/api/diagnostics",{kind:"dns",domain:domain.trim(),server:server.trim(),scope,mode:lan?"policy-lan":mode,transport,...(lan?{source:source.trim(),ingress:selectedIngress,source_port:sourcePort}:{})})}>{diagnostic.pending?"正在诊断…":"开始诊断"}</Button>
   <DiagnosticProgress pending={diagnostic.pending} message={diagnostic.message}/></>}
  </Panel>
  {!client&&diagnostic.result&&<DiagnosticReport operation={diagnostic.result} copyText={JSON.stringify(diagnostic.result,null,2)} onRefresh={state.read_only?undefined:(_params:Dict)=>repeat()}/>}
  {!client&&<DiagnosticLog act={act} dnsOnly readOnly={state.read_only}/>}
 </>;
}
