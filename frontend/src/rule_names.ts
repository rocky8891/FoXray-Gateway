import type { Dict } from "./api";

export const directExceptionName = "GFWList 直连例外";

// Same layer-scoped legacy defaults as routingRuleName in routing_plan.go.
// Feed metadata survives a rename, so it cannot substitute for the saved name.
export function ruleEditorName(row: Dict): string {
  const name = String(row.name || "").trim() || String(row.remark || "").trim();
  if (row.layer === "direct_exception" && name === directExceptionName) return "直连域名列表";
  if (row.layer === "public_list" && row.type === "domain" && name === "公共域名列表") {
    if (row.action === "direct") return "直连域名列表";
    if (row.action === "proxy") return "代理域名列表";
  }
  return name;
}

export const ruleDisplayName = (row: Dict) => ruleEditorName(row) || "未命名规则";
