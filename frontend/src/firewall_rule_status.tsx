import type { Dict } from "./api";

const temporaryHint = "这条规则只在当前防火墙中生效，未写入防火墙配置文件。重载后可能消失，WireGuard 等服务可在启动时重新创建。";
const snapshotOnly = (row: Dict) => !row.managed && (row.driver || row.rule_origin || "firewalld") !== "firewalld";

export function matchesConfigScope(row: Dict, scope: string, complete: boolean) {
  if (scope === "runtime") return !!(row.runtime || row.partial_runtime);
  if (scope === "permanent") return !!(row.permanent || row.partial_permanent);
  if (scope !== "difference") return true;
  return complete && !snapshotOnly(row) &&
    !!(row.drift || row.partial_runtime || row.partial_permanent || !!row.runtime !== !!row.permanent);
}

// Zone inventory omits absent flags on external rules. Managed cross-zone
// flags instead mean the policy matches the requested state, even when off.
export function firewallRuleStatus(row: Dict, complete: boolean) {
  if (!complete || (row.runtime == null && row.permanent == null)) {
    return { current: "未确认", saved: "读取不完整", tone: "muted", warning: false, hint: "暂时无法核对规则，请刷新后重试。" };
  }
  const cross = row.kind === "cross-zone" && row.managed;
  const off = row.enabled === false;
  let current: string;
  if (row.partial_runtime) current = "部分生效";
  else if (off && cross) current = row.runtime ? "已停用" : "停用未确认";
  else if (off && row.managed && row.runtime) current = "仍在生效";
  else if (off) current = "已停用";
  else if (row.runtime) current = "已生效";
  else current = row.permanent ? "待生效" : "未生效";

  let saved: string;
  let hint = "";
  let warning = false;
  if (snapshotOnly(row)) {
    saved = "保存未确认";
    hint = "当前工具只提供规则快照，无法判断是否已保存。";
  } else if (row.partial_permanent) {
    saved = "部分保存";
    warning = true;
  } else if (cross && !row.permanent) {
    saved = "保存状态异常";
    warning = true;
    hint = "防火墙中未找到与 FoXray 设置一致的已保存策略。";
  } else if (off && row.managed && !cross && row.permanent && (!row.driver || row.driver === "firewalld")) {
    saved = "停用未保存";
    warning = true;
    hint = "防火墙仍保存着这条规则，重载后可能再次生效。";
  } else if (row.permanent) {
    const different = !row.managed && row.runtime && row.runtime_raw && row.permanent_raw &&
      JSON.stringify(row.runtime_raw) !== JSON.stringify(row.permanent_raw);
    saved = different ? "保存内容不同" : "已保存";
    if (different) {
      warning = true;
      hint = "当前策略和已保存的同名策略内容不同。";
    }
  } else if (row.runtime || row.partial_runtime) {
    saved = "临时规则";
    warning = !!row.drift;
    hint = temporaryHint;
  } else if (row.managed) {
    saved = "仅存于 FoXray";
    hint = "FoXray 保留了规则，防火墙中没有对应的当前配置或已保存配置。";
  } else {
    saved = "未保存";
  }
  if (row.partial_runtime || row.partial_permanent) hint += "这条规则包含多个子项，部分子项缺失。";
  if (row.drift) hint += off ? "FoXray 已设为停用，防火墙配置与设置不一致。" : "防火墙配置与 FoXray 的启用设置不一致。";
  const tone = current === "已生效" ? "accent" : current === "已停用" ? "muted" : "fair";
  return { current, saved, tone, warning, hint };
}

export type RuleStatus = ReturnType<typeof firewallRuleStatus>;

export function FirewallStatusCell({ status }: { status: RuleStatus }) {
  return <>
    <span className={status.tone} title={status.hint || undefined}>{status.current}</span>
    <small className={status.warning ? "fair" : undefined} title={status.hint || undefined}>{status.saved}</small>
  </>;
}

export function FirewallStatusFacts({ status }: { status: RuleStatus }) {
  return <>
    <div><dt>当前状态</dt><dd className={status.tone}>{status.current}</dd></div>
    <div><dt>保存状态</dt><dd className={status.warning ? "fair" : undefined}>{status.saved}</dd></div>
  </>;
}

export function matchesStatus(status: RuleStatus, value: string) {
  return value === status.current || value === status.saved;
}

export function statusText(status: RuleStatus) {
  return status.current + " · " + status.saved;
}

export function FirewallStatusOptions({ rows, statusOf, value }: { rows: Dict[]; statusOf: (row: Dict) => RuleStatus; value: string }) {
  const statuses = rows.map(statusOf);
  const current = new Set(statuses.map(s => s.current));
  const saved = new Set(statuses.map(s => s.saved));
  return <>
    {value && !current.has(value) && !saved.has(value) && <option value={value}>{value}</option>}
    <optgroup label="当前状态">{[...current].map(label => <option key={label}>{label}</option>)}</optgroup>
    <optgroup label="保存状态">{[...saved].map(label => <option key={label}>{label}</option>)}</optgroup>
  </>;
}
