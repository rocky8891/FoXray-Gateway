import { useState } from "react";
import { record, timestamp } from "./api";
import { Button, Field } from "./ui";
import { CopyButton } from "./resource_controls";
import probe from "./dns_probe_v0.9.277.py?raw";

const filename = "dns_probe_v0.9.277.py";
const messages: Record<string,string> = {
  ok:"解析成功", closed:"连接提前关闭", refused:"拒绝连接", reset:"连接重置",
  timeout:"超时", truncated:"应答截断", invalid:"无效应答", no_a:"无 A 记录",
  network_error:"网络错误", rcode_2:"服务器失败", rcode_3:"域名不存在", rcode_5:"拒绝查询"
};

function ipv4(s: unknown): s is string {
  return typeof s==="string" && s.split(".").length===4 &&
    s.split(".").every(p=>/^(0|[1-9]\d{0,2})$/.test(p) && Number(p)<=255);
}

export function clientErrors(domain: string, server: string) {
  const name=domain.trim().replace(/\.$/,"");
  const valid=name.length<=253 && name.split(".").every(p=>/^[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?$/i.test(p));
  const first=Number(server.split(".")[0]);
  return {
    domain:valid?"":"请填写有效域名，国际化域名请用 Punycode",
    server:ipv4(server) && first>0 && first<224?"":"请填写客户端实际使用的 DNS IPv4"
  };
}

function parseRow(raw: unknown) {
  const {source,ips,ms,status}=record(raw);
  if ((source!=="" && !ipv4(source)) || !Array.isArray(ips) || ips.length>16 || !ips.every(ipv4)
      || typeof ms!=="number" || !Number.isFinite(ms) || ms<0 || ms>600000
      || typeof status!=="string" || !(Object.hasOwn(messages,status) || /^rcode_([1-9]|1[0-5])$/.test(status))
      || (status==="ok")!==(ips.length>0) || (status==="ok" && !source)) throw Error();
  return {source,ips,ms,status};
}

function parseReport(text: string, domain: string, server: string) {
  if (!text.trim()) return {};
  try {
    if(text.length>8192) throw Error();
    const data=record(JSON.parse(text));
    if(data.format!=="foxray-dns-1" || typeof data.at!=="number" || !Number.isSafeInteger(data.at)
      || data.at<=0 || data.at>=1e11) throw Error();
    if(data.domain!==domain || data.server!==server) return {error:"报告中的域名或 DNS 地址与当前输入不一致。"};
    return {time:timestamp(data.at),rows:[parseRow(data.udp),parseRow(data.tcp)]};
  } catch { return {error:"报告无效，请粘贴脚本输出的完整一行 JSON。"}; }
}

function download() {
  const a=document.createElement("a");
  a.href=URL.createObjectURL(new Blob([probe], {type:"text/plain;charset=utf-8"}));
  a.download=filename;
  a.click();
  window.setTimeout(()=>URL.revokeObjectURL(a.href),30000);
}

export function DNSClientProbe({domain,server}:{domain:string;server:string}) {
  const [text,setText]=useState("");
  const name=domain.trim().toLowerCase().replace(/\.$/,"");
  const command=(navigator.platform.includes("Win")?"python":"python3")+" -I "+filename+" "+server+" "+name;
  const report=parseReport(text,name,server);
  return <div className="dns-client-probe">
    <p className="muted small">在目标电脑的下载目录运行命令（Python 3.9+）。脚本分别用 UDP 和 TCP 查询 A 记录，不经过浏览器缓存或 DoH。结果仅在本页解析，不上传。</p>
    <div className="actions">
      <Button onClick={download}>下载实测脚本</Button>
      <CopyButton label="复制命令" text={command}/>
    </div>
    <code className="command-preview">{command}</code>
    <Field label="客户端实测结果" error={report.error}>
      <textarea aria-label="客户端实测结果" rows={2} maxLength={8192} placeholder="粘贴命令输出的完整一行 JSON" value={text} onChange={e=>setText(e.target.value)}/>
    </Field>
    {report.rows && <div className="dns-forwarding-path" aria-live="polite">
      <strong>客户端导入 · {report.time}</strong>
      {report.rows.map((r,i)=><p key={i}>
        <strong>{i?"TCP":"UDP"} · </strong>
        <span className={r.status==="ok"?"good":"fair"}>{messages[r.status]||"DNS 错误 "+r.status.slice(6)}</span>
        {" · "+r.ms+" ms · 来源 "+(r.source||"未取得")}{r.ips.length>0 && " · "+r.ips.join("、")}
      </p>)}
    </div>}
  </div>;
}
