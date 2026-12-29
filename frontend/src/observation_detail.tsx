import { useEffect, useRef } from "react";
import { FlowDecisionStatus, type FlowDecisionRow } from "./flow_decision_status";

export type RuleSnapshot = {
  name: string; explanation?: string; quic_block?: boolean; position: number; action: string; outbound_tag: string;
  conditions: { field: string; label: string; values: string[]; total: number }[];
  unshown_conditions: boolean;
};
export type DetailField = [label: string, value: string, decision?: boolean];
type RuleEvidence = { rule_id: string; policy_version: string; rule_snapshot?: RuleSnapshot; rule_status?: string; rule_note?: string };

export function ruleEvidence(row: RuleEvidence, kind: "dns" | "proxy"): DetailField[] {
  const dns = kind === "dns", snapshot = row.rule_snapshot;
  const fields: DetailField[] = [];
  if (row.rule_status === "not_applicable") return fields;
  if (row.rule_status) fields.push(["规则状态", row.rule_status === "confirmed" ? "已确认" : "规则未获取"]);
  if (row.rule_note) fields.push(["规则说明", row.rule_note]);
  const hasID = row.rule_id && row.rule_id !== "unknown";
  if (hasID) fields.push([dns ? "规则标识" : "核心规则标识", row.rule_id]);
  if (row.policy_version) fields.push([dns ? "策略版本" : "配置版本", row.policy_version]);
  if (!snapshot) {
    if (hasID) fields.push(["快照状态", "未取得此事件对应版本的规则快照，仅保留已采集标识；不使用当前规则重算历史命中。"]);
    return fields;
  }
  if (snapshot.position) fields.push(["核心匹配顺序", "第 " + snapshot.position + " 条（事件时" + (dns ? "策略" : "核心") + "顺序）"]);
  fields.push(["规则含义", snapshot.explanation || (dns ? "满足以下条件时按本条策略解析。" : "满足以下各字段条件时选择本条出口。")]);
  fields.push([dns ? "转发动作" : "规则动作", snapshot.action]);
  if (snapshot.outbound_tag) fields.push([dns ? "策略目标组" : "规则指定出口", snapshot.outbound_tag]);
  const conditions = snapshot.conditions ?? [];
  for (const c of conditions) {
    fields.push([c.label, c.values.join("\n") + (c.total > c.values.length ? "\n… 共 " + c.total + " 项，仅展示前 " + c.values.length + " 项" : "")]);
  }
  if (!dns) {
    const seen = new Set(conditions.map(c => c.field));
    for (const [field, label] of [["domain","目标域名"],["ip","目标 IP"],["port","目标端口"],["network","传输协议"],["protocol","应用协议"]]) {
      if (!seen.has(field)) fields.push([label, "any（不限）"]);
    }
  }
  fields.push(["快照说明", "按事件时版本与规则标识取得，不使用当前规则重算历史命中。不同字段共同约束，不表示所列每一项均命中。" + (snapshot.unshown_conditions ? "含未展示的其他条件，公开快照不是完整规则。" : "")]);
  return fields;
}

export function detailText(fields: DetailField[]) {
  return fields.map(([label,value]) => label + "：" + value).join("\n");
}

// Both entry points read the same event. Opening a disclosure never fetches the current policy.
export function ObservationDetails({ row, fields, evidence, domain = [], focusRule, noRule = false }: {
  row: FlowDecisionRow; fields: DetailField[]; evidence: DetailField[]; domain?: DetailField[];
  focusRule: boolean; noRule?: boolean;
}) {
  const section = useRef<HTMLDetailsElement>(null);
  function revealRule() {
    const el = section.current;
    if (!el) return;
    el.open = true;
    el.querySelector("summary")?.focus({ preventScroll: true });
    el.scrollIntoView({ block: "start" });
  }
  useEffect(() => { if (focusRule) revealRule(); }, [focusRule]);
  const canJump = !noRule && row.rule_id && row.rule_id !== "unknown" && evidence.length > 0;
  const list = (items: DetailField[]) => <dl className="dns-live-detail">
    {items.map(([label,value,decision],i) => <div key={i}>
      <dt>{label}</dt><dd>{decision ? <FlowDecisionStatus row={row} onClick={canJump ? revealRule : undefined}/> : value}</dd>
    </div>)}
  </dl>;
  return <>
    {list(fields)}
    {evidence.length > 0 && <details className="disclosure-stack observation-evidence" ref={section} open={focusRule || noRule}>
      <summary>{noRule ? "识别依据" : "分流依据"}</summary>
      {list(evidence)}
    </details>}
    {domain.length > 0 && <details className="disclosure-stack observation-evidence">
      <summary>域名识别依据</summary>
      {list(domain)}
    </details>}
  </>;
}
