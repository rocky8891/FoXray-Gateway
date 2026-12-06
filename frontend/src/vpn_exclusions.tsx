import { useState } from "react";
import { Search } from "lucide-react";
import { AdaptiveSearch } from "./adaptive_search";
import { ResetFilters } from "./list_controls";
import { list, record, type Dict } from "./api";
import { MultiSelect } from "./multi_select";
import { Button, Confirm, Empty, ErrorLine, Field, Modal, SettingsSection, Table, useResource } from "./ui";

function useInterfaceOptions(forBypass = false) {
  const resource = useResource<Dict>(forBypass ? "/api/network/interfaces?view=xray-bypass" : "/api/network/interfaces", 0);
  const names = list(resource.data?.items)
    .map(row => String(row.ifname || row.name || ""))
    .filter(name => /^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,14}$/.test(name));
  const automatic = resource.data?.automatic_bypass_interfaces;
  return { names, automatic: Array.isArray(automatic) ? names.filter(name => automatic.includes(name)) : [], error: resource.error };
}

export function VPNExclusionsEditor({ value, onChange, disabled }: {
  value: unknown;
  onChange: (value: Dict) => void;
  disabled: boolean;
}) {
  const policy = record(value);
  const { names, automatic, error } = useInterfaceOptions(true);
  const interfaces = Array.isArray(policy.interfaces) ? policy.interfaces.map(String) : [];
  const selected = policy.mode === "custom" || policy.interface_override === true ? interfaces : [];
  const manual = selected.filter(name => !automatic.includes(name));
  // Keep explicit settings for overlapping interfaces: they can also match LAN ingress.
  const overlapping = selected.filter(name => automatic.includes(name));
  const locked = Object.fromEntries(automatic.map(name => [name, "系统自动直连"]));
  const legacy = Array.isArray(policy.domains) ? policy.domains.length : 0;
  return <SettingsSection className="vpn-exclusions-editor" title="接口直连"
    info="系统内置的 VPN 接口保护始终保留。这里选中的接口也沿用系统路由。">
    <div className="capture-interface-row">
      <div className="capture-interface-picker">
        <MultiSelect label="额外直连接口" options={[...new Set([...automatic, ...names, ...interfaces])]} value={manual} locked={locked} limit={100 - overlapping.length} disabled={disabled}
          onChange={items => onChange({ ...policy, interfaces: [...overlapping, ...items], interface_override: true })} />
      </div>
      {(automatic.length > 0 || manual.length > 0) && <div className="tunnel-state-tiles capture-interface-status" aria-label="直连接口状态">
        {automatic.length > 0 && <div><span className="small muted">系统自动直连</span><strong>{automatic.join("、")}</strong></div>}
        {manual.length > 0 && <div><span className="small muted">手动选择（保存后应用）</span><strong>{manual.join("、")}</strong></div>}
      </div>}
    </div>
    <ErrorLine error={error} />
    {legacy > 0 && <p className="small muted capture-exclusion-legacy">旧版域名排除 {legacy} 项保留原来的{policy.mode === "custom" ? "启用" : "停用"}状态。</p>}
  </SettingsSection>;
}

const scopes: Record<string, string> = { both: "本机 + LAN", host: "本机", lan: "LAN" };
const fresh = (): Dict => ({ enabled: true, scope: "both", interface: "", ip: "", protocol: "tcp,udp", source_port: "", destination_port: "" });
const validPort = (value: unknown) => {
  const text = String(value || "").trim();
  if (!text) return true;
  if (!/^\d{1,5}(-\d{1,5})?$/.test(text)) return false;
  const [lo, hi = lo] = text.split("-").map(Number);
  return lo >= 1 && hi >= lo && hi <= 65535;
};
const validIP = (value: unknown) => {
  const text = String(value || "").trim();
  if (!text) return true;
  const match = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})(?:\/(0|[1-9]\d?))?$/.exec(text);
  return !!match && match.slice(1,5).every(n => Number(n) <= 255 && String(Number(n)) === n) && Number(match[5] || 0) <= 32;
};

export function CaptureExclusionsEditor({ value, onChange, disabled, captureHost, captureLAN }: {
  value: unknown;
  onChange: (value: Dict[]) => void;
  disabled: boolean;
  captureHost: boolean;
  captureLAN: boolean;
}) {
  const rows = list(value);
  const { names } = useInterfaceOptions();
  const [editing, setEditing] = useState<{ index: number; rule: Dict }>();
  const [removing, setRemoving] = useState<number>();
  const change = (key: string, value: string) => setEditing(current => current && { ...current, rule: { ...current.rule, [key]: value } });
  const invalid = editing && (!validIP(editing.rule.ip) ? "请输入有效的 IPv4 或 CIDR。" :
    ![editing.rule.source_port, editing.rule.destination_port].every(validPort) ? "请输入 1–65535 的端口或连续范围。" :
    editing.rule.protocol === "tcp,udp" && ![editing.rule.interface, editing.rule.ip, editing.rule.source_port, editing.rule.destination_port].some(v => String(v || "").trim()) ? "请至少指定一项匹配条件。" : "");
  const [query, setQuery] = useState("");
  const [status, setStatus] = useState("all");
  const [scope, setScope] = useState("all");
  const widthKey = "xray-capture-exclusions";
  const visible = rows.map((rule, index) => ({ rule, index })).filter(({rule}) => {
    const terms = query.toLowerCase().trim().split(/\s+/);
    const text = [scopes[String(rule.scope)], rule.interface, rule.ip, rule.protocol, rule.source_port, rule.destination_port].join(" ").toLowerCase();
    return (status === "all" || (rule.enabled === true) === (status === "enabled")) && (scope === "all" || rule.scope === scope || rule.scope === "both") && terms.every(term => text.includes(term));
  });
  const reset = () => { setQuery(""); setStatus("all"); setScope("all"); };
  const add = <Button variant="primary" disabled={disabled || rows.length >= 100} onClick={() => setEditing({ index: rows.length, rule: fresh() })}>新增排除</Button>;
  const unavailableScope = (rule: Dict) => !(rule.scope !== "lan" && captureHost || rule.scope !== "host" && captureLAN);
  return <SettingsSection className="capture-rules-section" title="Bypass 白名单" info="匹配的 IPv4 TCP/UDP 流量绕过 Xray，沿用系统选路。同一行所有已填条件必须同时满足。接口对本机表示出接口，对 LAN 表示入接口。端口留空表示不限。这里不改变防火墙放行和端口映射。">
    {!rows.length ? <div className="capture-rules-empty">
      <div><Empty>暂无Bypass 白名单</Empty><p className="small muted">可按接口、目标 IP 或端口，让指定流量绕过 Xray 接管。</p></div>
      {add}
    </div> : <Table rows={visible} rowKey={row => String(row.index)} keepHeaders paginate={visible.length > 10} paginationResetKey={JSON.stringify([query, scope, status])} columnSizingKey={widthKey}
      toolbar={<div className="management-toolbar capture-rules-toolbar">
        {add}<span className="table-width-slot" data-table-width-slot={widthKey} />
        <AdaptiveSearch><Search size={18} /><input aria-label="搜索排除规则" placeholder="搜索接口、IP 或端口" value={query} onChange={e => setQuery(e.target.value)} /></AdaptiveSearch>
        <select aria-label="筛选范围" value={scope} onChange={e => setScope(e.target.value)}><option value="all">全部范围</option><option value="host">含本机</option><option value="lan">含 LAN</option></select>
        <select aria-label="筛选启用状态" value={status} onChange={e => setStatus(e.target.value)}><option value="all">全部状态</option><option value="enabled">已启用</option><option value="disabled">已停用</option></select>
        <ResetFilters active={!!query || scope !== "all" || status !== "all"} onClick={reset} />
      </div>}
      columns={[
        { key: "enabled", label: "启用", render: ({rule,index}) => <input type="checkbox" aria-label={`启用排除 ${index + 1}`} checked={rule.enabled === true} disabled={disabled} onChange={e => onChange(rows.map((r,i) => i === index ? { ...r, enabled: e.target.checked } : r))} /> },
        { key: "scope", label: "范围", render: ({rule}) => <>{scopes[String(rule.scope)]}{rule.enabled === true && unavailableScope(rule) && <small className="muted">未选中对应接管范围</small>}</> },
        { key: "interface", label: "接口", render: ({rule}) => String(rule.interface || "any") },
        { key: "ip", label: "目标 IP / CIDR", render: ({rule}) => String(rule.ip || "any") },
        { key: "protocol", label: "协议", render: ({rule}) => String(rule.protocol).toUpperCase() },
        { key: "source_port", label: "源端口", render: ({rule}) => String(rule.source_port || "any") },
        { key: "destination_port", label: "目标端口", render: ({rule}) => String(rule.destination_port || "any") },
        { key: "actions", label: "操作", render: ({rule,index}) => <><Button disabled={disabled} onClick={() => setEditing({ index, rule })}>编辑</Button><Button disabled={disabled} onClick={() => setRemoving(index)}>删除</Button></> },
      ]} />}
    {editing && <Modal title={editing.index < rows.length ? "编辑排除" : "新增排除"} onClose={() => setEditing(undefined)}>
      <div className="form-grid">
        <Field label="范围"><select value={String(editing.rule.scope)} onChange={e => change("scope",e.target.value)}>{Object.entries(scopes).map(([key,label]) => <option key={key} value={key}>{label}</option>)}</select></Field>
        <Field label="接口"><select value={String(editing.rule.interface || "")} onChange={e => change("interface",e.target.value)}><option value="">any</option>{[...new Set([...names, String(editing.rule.interface || "")])].filter(Boolean).map(name => <option key={name}>{name}</option>)}</select></Field>
        <Field label="目标 IP / CIDR"><input placeholder="any" value={String(editing.rule.ip || "")} onChange={e => change("ip",e.target.value)} /></Field>
        <Field label="协议"><select value={String(editing.rule.protocol)} onChange={e => change("protocol",e.target.value)}><option value="tcp,udp">TCP + UDP</option><option value="tcp">TCP</option><option value="udp">UDP</option></select></Field>
        <Field label="源端口"><input placeholder="any" value={String(editing.rule.source_port || "")} onChange={e => change("source_port",e.target.value)} /></Field>
        <Field label="目标端口"><input placeholder="any" value={String(editing.rule.destination_port || "")} onChange={e => change("destination_port",e.target.value)} /></Field>
      </div>
      {!invalid && unavailableScope(editing.rule) && <p className="small muted">这个范围在当前接管设置中未选中。选中对应范围并应用后，规则才会生效。</p>}
      <ErrorLine error={invalid || ""} />
      <div className="modal-actions"><Button onClick={() => setEditing(undefined)}>取消</Button><Button variant="primary" disabled={disabled || !!invalid} onClick={() => {
        const next = [...rows]; next[editing.index] = editing.rule; onChange(next); setEditing(undefined);
      }}>保存到草稿</Button></div>
    </Modal>}
    {removing !== undefined && <Confirm title="删除排除" message="从草稿移除此条规则。" onClose={() => setRemoving(undefined)} onConfirm={() => { onChange(rows.filter((_, i) => i !== removing)); setRemoving(undefined); }} />}
  </SettingsSection>;
}
