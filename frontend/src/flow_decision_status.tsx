import { SettingInfo } from "./ui";

export type FlowDecisionRow = {
  rule?: unknown;
  rule_status?: unknown;
  rule_note?: unknown;
  association_status?: unknown;
  association_note?: unknown;
  flow_class?: unknown;
  result?: unknown;
  outbound?: unknown;
  final_action?: unknown;
  rule_id?: unknown;
  rule_snapshot?: { position?: unknown };
  system_probe?: unknown;
  routing_classification?: unknown;
  routing_note?: unknown;
  route_reason?: unknown;
};

export type FlowDecisionTone = "normal" | "neutral" | "warning" | "danger";
export type FlowDecision = {
  label: string;
  tone: FlowDecisionTone;
  reason: string;
  info: boolean;
  ruleOrder?: number;
};

const text = (value: unknown) => String(value ?? "").trim();

/** Keep rule order in the detail view while making the list value compact. */
export function ruleOrder(value: unknown, snapshot?: { position?: unknown }): number | undefined {
  const position = Number(snapshot?.position);
  if (Number.isInteger(position) && position > 0) return position;
  const match = text(value).match(/第\s*(\d+)\s*条/);
  return match ? Number(match[1]) : undefined;
}

/** Normalize legacy rule summaries without changing the evidence stored by the backend. */
export function displayRuleName(value: unknown): string {
  const raw = text(value);
  if (!raw) return "规则未获取";
  if (raw === "未采集") return "规则未获取";
  if (raw === "多个候选，未确认") return "无法唯一关联";
  if (raw === "未确认") return "归属未确认";
  if (raw === "不适用") return "不适用";
  if (/^default\s*·/i.test(raw)) return "默认直连";
  const compact = raw
    .split(/\s*·\s*/)
    .filter(part => part && !/^第\s*\d+\s*条$/.test(part))
    .join(" · ");
  return compact || raw;
}

function notApplicableLabel(row: FlowDecisionRow): string | undefined {
  const flow = text(row.flow_class);
  if (flow === "访问本机") return "访问本机";
  if (flow === "系统检测" || row.system_probe === true) return "系统检测";
  if (flow === "隧道自身") return "隧道自身";
  return undefined;
}

export function flowDecision(row: FlowDecisionRow): FlowDecision {
  const rawRule = text(row.rule);
  const flowLabel = notApplicableLabel(row);
  if (flowLabel) {
    return { label: flowLabel, tone: "neutral", reason: "该流量属于网关本机、系统检测或隧道自身，不参与业务分流规则判断。", info: false };
  }

  const action = text(row.final_action).toLowerCase();
  if (text(row.result).toLowerCase() === "blocked" || text(row.outbound) === "阻断" || action === "block") {
    return { label: "已确认阻断", tone: "danger", reason: text(row.rule_note) || "核心事件或 DNS 结果已确认该连接被阻断。", info: false, ruleOrder: ruleOrder(rawRule, row.rule_snapshot) };
  }

  const missing = text(row.rule_status) === "missing" || rawRule === "未采集" || rawRule === "规则未获取";
  if (missing) {
    return { label: "规则未获取", tone: "warning", reason: text(row.rule_note) || "已发现连接，但没有取得事件时规则证据。", info: true, ruleOrder: ruleOrder(rawRule, row.rule_snapshot) };
  }

  const ambiguous = rawRule === "多个候选，未确认" || rawRule === "无法唯一关联" || (text(row.association_status) === "unconfirmed" && text(row.rule_status) === "confirmed");
  if (ambiguous) {
    return { label: "无法唯一关联", tone: "warning", reason: text(row.association_note) || "存在多个候选连接，暂时不能唯一确认归属。", info: true, ruleOrder: ruleOrder(rawRule, row.rule_snapshot) };
  }

  if (rawRule === "未确认" || (!rawRule && text(row.association_status) === "unconfirmed")) {
    return { label: "归属未确认", tone: "warning", reason: text(row.association_note) || "尚未取得足够的连接归属证据。", info: true, ruleOrder: ruleOrder(rawRule, row.rule_snapshot) };
  }

  if (action === "direct" || text(row.outbound) === "直连" || /^default\s*·/i.test(rawRule)) {
    return { label: "默认直连", tone: "normal", reason: "已确认使用默认直连策略。", info: false, ruleOrder: ruleOrder(rawRule, row.rule_snapshot) };
  }

  const label = displayRuleName(rawRule);
  return { label, tone: "normal", reason: text(row.rule_note) || "已取得事件时规则标识或不可变规则快照。", info: false, ruleOrder: ruleOrder(rawRule, row.rule_snapshot) };
}

const toneClass: Record<FlowDecisionTone, string> = {
  normal: "accent",
  neutral: "muted",
  warning: "fair",
  danger: "poor",
};

export function FlowDecisionStatus({ row, className = "", onClick }: { row: FlowDecisionRow; className?: string; onClick?: () => void }) {
  const decision = flowDecision(row);
  const classes = ["flow-decision-status", toneClass[decision.tone], className].filter(Boolean).join(" ");
  const label = onClick
    ? <button type="button" className={"link-button "+classes} title="查看事件时的命中规则" onClick={onClick}>{decision.label}</button>
    : <span className={classes} title={decision.info ? decision.reason : undefined}>{decision.label}</span>;
  return <span className="flow-decision-cell">
    {label}
    {decision.info && <SettingInfo label={decision.label} text={decision.reason} />}
  </span>;
}

export function routingStatus(row: FlowDecisionRow): FlowDecision {
  if (row.system_probe === true) return { label: "系统检测", tone: "neutral", reason: "该连接由 FoXray 主动检测产生。", info: false };
  if (text(row.routing_classification) === "proxy") return { label: "代理", tone: "normal", reason: text(row.routing_note) || "已确认代理出站。", info: false };
  return { label: "归属未确认", tone: "warning", reason: text(row.routing_note) || text(row.route_reason) || "尚未取得核心出站或完整 IP 连接元组证据。", info: true };
}

export function RoutingStatus({ row }: { row: FlowDecisionRow }) {
  const decision = routingStatus(row);
  return <span className="flow-decision-cell">
    <span className={"flow-decision-status "+toneClass[decision.tone]} title={decision.info ? decision.reason : undefined}>{decision.label}</span>
    {decision.info && <SettingInfo label={decision.label} text={decision.reason} />}
  </span>;
}
