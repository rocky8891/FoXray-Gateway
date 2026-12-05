import { useState } from "react";
import { list, record, type Dict } from "./api";
import { MultiSelect } from "./multi_select";
import { Button, Confirm, ErrorLine, Field, Modal, SettingsSection, Table, useResource } from "./ui";

function useInterfaceOptions() {
  const resource = useResource<Dict>("/api/network/interfaces", 0);
  const names = list(resource.data?.items)
    .map(row => String(row.ifname || row.name || ""))
    .filter(name => /^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,14}$/.test(name));
  return { names, error: resource.error };
}

export function VPNExclusionsEditor({ value, onChange, disabled }: {
  value: unknown;
  onChange: (value: Dict) => void;
  disabled: boolean;
}) {
  const policy = record(value);
  const { names, error } = useInterfaceOptions();
  const interfaces = Array.isArray(policy.interfaces) ? policy.interfaces.map(String) : [];
  const selected = policy.mode === "custom" || policy.interface_override === true ? interfaces : [];
  const legacy = Array.isArray(policy.domains) ? policy.domains.length : 0;
  return <SettingsSection className="vpn-exclusions-editor" title="接口排除"
    info="系统内置的 VPN 接口保护始终保留。这里选中的接口也沿用系统路由。">
    <div className="form-grid">
      <Field label="额外排除接口" checkboxGroup>
        <MultiSelect label="额外排除接口" options={[...new Set([...names, ...interfaces])]} value={selected} limit={100} disabled={disabled}
          onChange={items => onChange({ ...policy, interfaces: items, interface_override: true })} />
      </Field>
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

export function CaptureExclusionsEditor({ value, onChange, disabled }: {
  value: unknown;
  onChange: (value: Dict[]) => void;
  disabled: boolean;
}) {
  const rows = list(value);
  const { names } = useInterfaceOptions();
  const [editing, setEditing] = useState<{ index: number; rule: Dict }>();
  const [removing, setRemoving] = useState<number>();
  const change = (key: string, value: string) => setEditing(current => current && { ...current, rule: { ...current.rule, [key]: value } });
  const invalid = editing && (!validIP(editing.rule.ip) ? "请输入有效的 IPv4 或 CIDR。" :
    ![editing.rule.source_port, editing.rule.destination_port].every(validPort) ? "请输入 1–65535 的端口或连续范围。" :
    editing.rule.protocol === "tcp,udp" && ![editing.rule.interface, editing.rule.ip, editing.rule.source_port, editing.rule.destination_port].some(v => String(v || "").trim()) ? "请至少指定一项匹配条件。" : "");
  return <SettingsSection title="自定义排除" info="匹配的 IPv4 TCP/UDP 流量绕过 Xray，沿用系统选路。同一行所有已填条件必须同时满足。接口对本机表示出接口，对 LAN 表示入接口。端口留空表示不限。这里不改变防火墙放行和端口映射。">
    <Table rows={rows.map((rule, index) => ({ rule, index }))} rowKey={row => String(row.index)} keepHeaders columnSizingKey="xray-capture-exclusions"
      toolbar={<Button disabled={disabled || rows.length >= 100} onClick={() => setEditing({ index: rows.length, rule: fresh() })}>新增排除</Button>}
      columns={[
        { key: "enabled", label: "启用", render: ({rule,index}) => <input type="checkbox" aria-label={`启用排除 ${index + 1}`} checked={rule.enabled === true} disabled={disabled} onChange={e => onChange(rows.map((r,i) => i === index ? { ...r, enabled: e.target.checked } : r))} /> },
        { key: "scope", label: "范围", render: ({rule}) => scopes[String(rule.scope)] },
        { key: "interface", label: "接口", render: ({rule}) => String(rule.interface || "any") },
        { key: "ip", label: "目标 IP / CIDR", render: ({rule}) => String(rule.ip || "any") },
        { key: "protocol", label: "协议", render: ({rule}) => String(rule.protocol).toUpperCase() },
        { key: "source_port", label: "源端口", render: ({rule}) => String(rule.source_port || "any") },
        { key: "destination_port", label: "目标端口", render: ({rule}) => String(rule.destination_port || "any") },
        { key: "actions", label: "操作", render: ({rule,index}) => <><Button disabled={disabled} onClick={() => setEditing({ index, rule })}>编辑</Button><Button disabled={disabled} onClick={() => setRemoving(index)}>删除</Button></> },
      ]} />
    {editing && <Modal title={editing.index < rows.length ? "编辑排除" : "新增排除"} onClose={() => setEditing(undefined)}>
      <div className="form-grid">
        <Field label="范围"><select value={String(editing.rule.scope)} onChange={e => change("scope",e.target.value)}>{Object.entries(scopes).map(([key,label]) => <option key={key} value={key}>{label}</option>)}</select></Field>
        <Field label="接口"><select value={String(editing.rule.interface || "")} onChange={e => change("interface",e.target.value)}><option value="">any</option>{[...new Set([...names, String(editing.rule.interface || "")])].filter(Boolean).map(name => <option key={name}>{name}</option>)}</select></Field>
        <Field label="目标 IP / CIDR"><input placeholder="any" value={String(editing.rule.ip || "")} onChange={e => change("ip",e.target.value)} /></Field>
        <Field label="协议"><select value={String(editing.rule.protocol)} onChange={e => change("protocol",e.target.value)}><option value="tcp,udp">TCP + UDP</option><option value="tcp">TCP</option><option value="udp">UDP</option></select></Field>
        <Field label="源端口"><input placeholder="any" value={String(editing.rule.source_port || "")} onChange={e => change("source_port",e.target.value)} /></Field>
        <Field label="目标端口"><input placeholder="any" value={String(editing.rule.destination_port || "")} onChange={e => change("destination_port",e.target.value)} /></Field>
      </div>
      <ErrorLine error={invalid || ""} />
      <div className="modal-actions"><Button onClick={() => setEditing(undefined)}>取消</Button><Button variant="primary" disabled={disabled || !!invalid} onClick={() => {
        const next = [...rows]; next[editing.index] = editing.rule; onChange(next); setEditing(undefined);
      }}>保存到草稿</Button></div>
    </Modal>}
    {removing !== undefined && <Confirm title="删除排除" message="从草稿移除此条规则。" onClose={() => setRemoving(undefined)} onConfirm={() => { onChange(rows.filter((_, i) => i !== removing)); setRemoving(undefined); }} />}
  </SettingsSection>;
}
