import { SettingInfo } from "./ui";

export type FlowDecisionRow = {
  rule?: unknown;
  rule_named?: boolean;
  decision?: string;
  decision_tone?: string;
  rule_status?: unknown;
  rule_note?: unknown;
  association_status?: unknown;
  association_note?: unknown;
  flow_class?: unknown;
  result?: unknown;
  outbound?: unknown;
  outbound_tag?: unknown;
  expected_exit?: unknown;
  final_action?: unknown;
  rule_id?: unknown;
  rule_snapshot?: { position?: unknown; action?: unknown; quic_block?: boolean; explanation?: string };
  system_probe?: unknown;
  routing_classification?: unknown;
  routing_note?: unknown;
  route_reason?: unknown;
};

export type FlowDecisionTone = "normal" | "proxy" | "direct" | "neutral" | "warning" | "danger";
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
  if (/^default\s*·/i.test(raw)) {
    const tail = raw
      .split(/\s*·\s*/)
      .slice(1)
      .filter(part => part && !/^第\s*\d+\s*条$/.test(part))
      .join(" · ")
      .trim();
    return tail || "默认规则";
  }
  const compact = raw
    .split(/\s*·\s*/)
    .filter(part => part && !/^第\s*\d+\s*条$/.test(part))
    .join(" · ");
  return compact || raw;
}

function concreteRuleLabel(value: unknown): string | undefined {
  const label = displayRuleName(value);
  if (!label || ["规则未获取", "无法唯一关联", "归属未确认", "不适用", "默认直连", "默认代理", "默认WARP", "默认规则", "已确认阻断"].includes(label)) {
    return undefined;
  }
  if (/^默认(?:直连|代理|WARP|规则)/.test(label)) return undefined;
  if (/^(核心规则|WARP 规则)\b/.test(label) || label === "阻断") return undefined;
  return label;
}

function actionLabel(value: unknown): string | undefined {
  const raw = text(value).toLowerCase();
  if (!raw) return undefined;
  if (raw === "block" || raw === "blocked" || raw.includes("阻断")) return "阻断";
  if (raw === "warp" || raw.includes("warp")) return "WARP";
  if (raw === "direct" || raw.includes("直连")) return "直连";
  if (raw === "proxy" || raw.startsWith("proxy-node:") || raw.includes("代理") || raw.includes("指定节点")) return "代理";
  return undefined;
}

function observedOutcome(row: FlowDecisionRow): string | undefined {
  const result = text(row.result).toLowerCase();
  const outbound = text(row.outbound);
  const outboundLower = outbound.toLowerCase();
  const tag = text(row.outbound_tag).toLowerCase();
  const expected = text(row.expected_exit).toLowerCase();
  if (result === "blocked" || outbound === "阻断") return "阻断";
  const snapshotAction = actionLabel(row.rule_snapshot?.action);
  if (snapshotAction) return snapshotAction;
  const finalAction = actionLabel(row.final_action);
  if (finalAction) return finalAction;
  if (tag === "out-warp" || outboundLower === "warp" || expected.includes("warp")) return "WARP";
  if (outbound === "直连" || expected.includes("直连")) return "直连";
  if (tag === "out-direct") return "直连";
  if (tag.startsWith("out-") && outbound && !["未确认", "WARP", "直连", "阻断"].includes(outbound)) return "代理";
  return undefined;
}

function toneForOutcome(outcome: string | undefined): FlowDecisionTone {
  if (outcome === "阻断") return "danger";
  if (outcome === "直连") return "direct";
  if (outcome === "代理" || outcome === "WARP") return "proxy";
  return "neutral";
}

function contextualWarningLabel(row: FlowDecisionRow, label: string): string {
  const outcome = observedOutcome(row);
  return outcome && outcome !== "阻断" ? outcome + " · " + label : label;
}

function contextualWarningReason(row: FlowDecisionRow, label: string, fallback: string): string {
  const outcome = observedOutcome(row);
  if (outcome && outcome !== "阻断") return "已确认实际选择" + outcome + "，但" + label + "，不能把实际出站当作规则证据。";
  return fallback;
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
  if (row.decision && row.decision_tone) {
    const tone = row.decision_tone === "confirmed" ? "normal" : row.decision_tone as FlowDecisionTone;
    const reason = row.rule_snapshot?.quic_block ? text(row.rule_snapshot.explanation) :
      row.decision === "无法唯一关联" ? text(row.association_note) : text(row.rule_note);
    return {label: row.decision, tone, reason, info: tone === "warning", ruleOrder: ruleOrder(rawRule,row.rule_snapshot)};
  }
  const flowLabel = notApplicableLabel(row);
  if (flowLabel) {
    return { label: flowLabel, tone: "neutral", reason: "该流量属于网关本机、系统检测或隧道自身，不参与业务分流规则判断。", info: false };
  }

  const action = text(row.final_action).toLowerCase();
  // A DNS rule name may itself include "· 第 N 条". Only clean legacy summaries.
  if (row.rule_named && rawRule && row.rule_status === "confirmed") {
    return { label: rawRule, tone: toneForOutcome(observedOutcome(row)), reason: text(row.rule_note), info: false, ruleOrder: ruleOrder("", row.rule_snapshot) };
  }
  if (text(row.result).toLowerCase() === "blocked" || text(row.outbound) === "阻断" || action === "block") {
    return { label: concreteRuleLabel(rawRule) || "已确认阻断", tone: "danger", reason: text(row.rule_note) || "核心事件或 DNS 结果已确认该连接被阻断。", info: false, ruleOrder: ruleOrder(rawRule, row.rule_snapshot) };
  }

  const missing = text(row.rule_status) === "missing" || !rawRule || rawRule === "未采集" || rawRule === "规则未获取";
  if (missing) {
    const label = contextualWarningLabel(row, "规则未获取");
    return { label, tone: "warning", reason: text(row.rule_note) || contextualWarningReason(row, "没有取得事件时规则证据", "已发现连接，但没有取得事件时规则证据。"), info: true, ruleOrder: ruleOrder(rawRule, row.rule_snapshot) };
  }

  const ambiguous = rawRule === "多个候选，未确认" || rawRule === "无法唯一关联" || (text(row.association_status) === "unconfirmed" && text(row.rule_status) === "confirmed");
  if (ambiguous) {
    const label = contextualWarningLabel(row, "无法唯一关联");
    return { label, tone: "warning", reason: text(row.association_note) || contextualWarningReason(row, "存在多个候选连接或缺少唯一套接字证据", "存在多个候选连接，暂时不能唯一确认归属。"), info: true, ruleOrder: ruleOrder(rawRule, row.rule_snapshot) };
  }

  if (rawRule === "未确认" || (!rawRule && text(row.association_status) === "unconfirmed")) {
    const label = contextualWarningLabel(row, "归属未确认");
    return { label, tone: "warning", reason: text(row.association_note) || contextualWarningReason(row, "尚未取得足够的连接归属证据", "尚未取得足够的连接归属证据。"), info: true, ruleOrder: ruleOrder(rawRule, row.rule_snapshot) };
  }

  // A core rule ID without its immutable event-time snapshot is useful evidence,
  // but it is not a readable, verifiable rule name. Keep that distinction visible.
  if (!row.rule_snapshot && row.rule_id && text(row.rule_id) !== "unknown" && /^(核心规则|WARP 规则)\b/.test(rawRule)) {
    const label = contextualWarningLabel(row, "规则快照缺失");
    return { label, tone: "warning", reason: contextualWarningReason(row, "只取得规则标识，未取得事件时规则快照", "只取得规则标识，未取得事件时规则快照，不能确认具体规则名称。"), info: true, ruleOrder: ruleOrder(rawRule, row.rule_snapshot) };
  }

  const outcome = observedOutcome(row);
  const label = concreteRuleLabel(rawRule);
  if (label) {
    return { label, tone: toneForOutcome(outcome), reason: text(row.rule_note) || (outcome ? "已确认命中该规则，并按「" + outcome + "」动作执行。" : "已取得事件时规则标识或不可变规则快照。"), info: false, ruleOrder: ruleOrder(rawRule, row.rule_snapshot) };
  }

  if (/^default\s*·/i.test(rawRule) || outcome === "直连") {
    return { label: displayRuleName(rawRule) || "默认直连", tone: toneForOutcome(outcome || "直连"), reason: outcome === "直连" ? "已确认使用直连策略。" : "已确认使用默认策略。", info: false, ruleOrder: ruleOrder(rawRule, row.rule_snapshot) };
  }

  const display = displayRuleName(rawRule);
  return { label: display, tone: toneForOutcome(outcome), reason: text(row.rule_note) || "已取得事件时规则标识或不可变规则快照。", info: false, ruleOrder: ruleOrder(rawRule, row.rule_snapshot) };
}

const toneClass: Record<FlowDecisionTone, string> = {
  normal: "accent",
  proxy: "flow-proxy",
  direct: "flow-direct",
  neutral: "muted",
  warning: "fair",
  danger: "poor",
};

export function SimulatedDecision({ label, action, note }: { label: string; action: string; note?: string }) {
  const tone = toneForOutcome(actionLabel(action));
  return <span className={"flow-decision-status "+toneClass[tone]} title={note}>{label}</span>;
}

export function FlowDecisionStatus({ row, className = "", onClick }: { row: FlowDecisionRow; className?: string; onClick?: () => void }) {
  const decision = flowDecision(row);
  const classes = ["flow-decision-status", toneClass[decision.tone], className].filter(Boolean).join(" ");
  const label = onClick
    ? <button type="button" className={"link-button "+classes} title={decision.reason ? decision.reason+" · 查看命中规则" : "查看事件时的命中规则"} onClick={onClick}>{decision.label}</button>
    : <span className={classes} title={decision.info ? decision.reason : undefined}>{decision.label}</span>;
  return <span className="flow-decision-cell">
    {label}
    {decision.info && <SettingInfo label={decision.label} text={decision.reason} />}
  </span>;
}

export function routingStatus(row: FlowDecisionRow): FlowDecision {
  if (row.system_probe === true) return { label: "系统检测", tone: "neutral", reason: "该连接由 FoXray 主动检测产生。", info: false };
  if (text(row.routing_classification) === "blocked" || text(row.result).toLowerCase() === "blocked") return { label: "阻断", tone: "danger", reason: text(row.routing_note) || "已确认阻断出站。", info: false };
  if (text(row.outbound_tag).toLowerCase() === "out-warp") return { label: "WARP", tone: "proxy", reason: text(row.routing_note) || "已确认 WARP 出站。", info: false };
  if (text(row.routing_classification) === "proxy") return { label: "代理", tone: "proxy", reason: text(row.routing_note) || "已确认代理出站。", info: false };
  if (text(row.routing_classification) === "warp") return { label: "WARP", tone: "proxy", reason: text(row.routing_note) || "已确认 WARP 出站。", info: false };
  if (text(row.routing_classification) === "direct") return { label: "直连", tone: "direct", reason: text(row.routing_note) || "已确认直连出站。", info: false };
  return { label: "归属未确认", tone: "warning", reason: text(row.routing_note) || text(row.route_reason) || "尚未取得核心出站或完整 IP 连接元组证据。", info: true };
}

export function RoutingStatus({ row }: { row: FlowDecisionRow }) {
  const decision = routingStatus(row);
  return <span className="flow-decision-cell">
    <span className={"flow-decision-status "+toneClass[decision.tone]} title={decision.info ? decision.reason : undefined}>{decision.label}</span>
    {decision.info && <SettingInfo label={decision.label} text={decision.reason} />}
  </span>;
}
