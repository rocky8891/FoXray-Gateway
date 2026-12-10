import "./dns_diagnostic.css";
import { useState } from "react";
import { type Dict, type State } from "./api";
import { Button, Field, PageHeader, Panel } from "./ui";
import { DiagnosticProgress, DiagnosticReport, useDiagnosticRunner } from "./diagnostic_result";
import { DiagnosticLog } from "./views";
import type { Act } from "./nodes";
export function DNSDiagnostic({state,act}:{state:State;act:Act}) {
 const [domain,setDomain]=useState("www.google.com"),[server,setServer]=useState("1.1.1.1"),[mode,setMode]=useState("system");
 const diagnostic=useDiagnosticRunner(act);
 const repeat=()=>{if(diagnostic.result)void diagnostic.run("/api/diagnostics/replay",{id:diagnostic.result.id})};
 return <>
  <Panel className="dns-panel dns-diagnostic-panel">
   <PageHeader title="DNS诊断" description="通过真实 A 记录查询验证 DNS 应答，记录查询路径、耗时、应答地址与执行日志。结果可在诊断日志中查看并按原参数重新执行；规则模拟不等于 LAN 客户端端到端测试。" />
   <div className="form-grid">
    <Field label="查询域名"><input aria-label="DNS诊断域名" value={domain} onChange={e=>setDomain(e.target.value)} /></Field>
    <Field label={mode.startsWith("policy")?"客户端原 DNS 服务器":"DNS 服务器"}><input aria-label="DNS诊断服务器" value={server} onChange={e=>setServer(e.target.value)} /></Field>
    <Field label="诊断路径"><select aria-label="DNS诊断路径" value={mode} onChange={e=>setMode(e.target.value)}><option value="system">系统当前路径（含接管）</option><option value="policy">本机 DNS 接管规则</option><option value="policy-lan">LAN DNS 接管规则</option><option value="direct">物理出口直连</option><option value="vpn">系统路由（绕过代理接管）</option>{state.components.warp&&<option value="warp">WARP</option>}</select></Field>
   </div>
   <Button variant="primary" disabled={state.read_only||diagnostic.pending||!domain.trim()||!server.trim()} onClick={()=>void diagnostic.run("/api/diagnostics",{kind:"dns",domain:domain.trim(),server:server.trim(),mode})}>{diagnostic.pending?"正在诊断…":"开始诊断"}</Button>
   <DiagnosticProgress pending={diagnostic.pending} message={diagnostic.message}/>
  </Panel>
  {diagnostic.result&&<DiagnosticReport operation={diagnostic.result} copyText={JSON.stringify(diagnostic.result,null,2)} onRefresh={state.read_only?undefined:(_params:Dict)=>repeat()}/>}
  <DiagnosticLog act={act} dnsOnly readOnly={state.read_only}/>
 </>;
}
