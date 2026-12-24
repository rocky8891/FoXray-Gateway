import {ResourcePicker} from "./rule_resources";
import { groupLabel, RuleSubscriptions } from "./rule_subscriptions";
import type { OperationNotice } from "./task_center";
import ngPresets from "./v2rayng_presets.json";
import { GeoLibraryDialog, GeoTagPicker, GeoTagTargetsModal } from "./geo_library";
import { SettingInfo } from "./ui";
import { AlertCircle, CheckCircle2, Download, Globe, LoaderCircle, Search, X } from "lucide-react";
import { ActionMenu } from "./action_menu";
import { AdaptiveSearch } from "./adaptive_search";
import { NumberInput } from "./ui";
import { useEffect, useMemo, useRef, useState } from "react";
import { downloadFile, usePagination, Pagination, useRowSelection } from "./resource_controls";
import {
  Button,
  Field,
  Modal,
  Confirm,
  Table,
  type Column,
  ErrorLine,
  useResource,
} from "./ui";
import { api, errorMessage, list, record, timestamp, type Dict, type Node } from "./api";
import { FilterInput, ListFilter, ResetFilters, SortHeading } from "./list_controls";
import directExceptions from "./gfwlist_direct_exceptions.json";

const canBind=(r:Dict)=>["domain","ip"].includes(String(r.type)) && ["","builtin"].includes(String(r.layer || ""));
const validBinding=(r:Dict)=> !canBind(r)||!r.feed_url||(/^https:\/\/[^\s]+$/i.test(String(r.feed_url))&&Number.isInteger(r.feed_hours ?? 0)&&Number(r.feed_hours || 0)>=0&&Number(r.feed_hours || 0)<=168);
function cleanBinding(r:Dict):Dict{
  if(canBind(r)&&r.feed_url) return {...r,feed_id:r.feed_id||newSetID()};
  const {feed_id,feed_url,feed_hours,feed_updated,...rest}=r;
  return rest;
}
function FeedFields({rule,onChange}:{rule:Dict;onChange:(r:Dict)=>void}) {
  return <>
    <Field label="订阅地址（可选）" info="填写公开 HTTPS 地址，每行一个域名或 IP/CIDR，单条规则最多 500 项。清空地址保留当前目标。">
      <input type="url" value={String(rule.feed_url||"")} onChange={e=>onChange({...rule,feed_url:e.target.value.trim()})}/>
    </Field>
    {Boolean(rule.feed_url)&&<Field label="自动更新间隔（小时）" info="0 为手动更新；自动更新范围为 1～168 小时。">
      <NumberInput min={0} max={168} value={Number(rule.feed_hours||0)} onChange={e=>onChange({...rule,feed_hours:Number(e.target.value)})}/>
    </Field>}
  </>;
}
const directExceptionSource = "https://raw.githubusercontent.com/gfwlist/gfwlist/master/gfwlist.txt";
function defaultAction(set: Dict) {
  const legacy = list(set.rules).find(rule => rule.layer === "fallback" && rule.enabled === true);
  return String(legacy?.action || set.default_action || (set.explicit_rules || set.profile === "gfwlist" ? "direct" : "proxy"));
}
function withDefaultAction(set: Dict, action: string): Dict {
  return { ...set, explicit_rules: true, default_action: action, rules: list(set.rules).filter(rule => rule.layer !== "fallback") };
}
const directExceptionName = "GFWList 直连例外";
const applicationProtocols = { http: "HTTP", tls: "TLS", quic: "QUIC", bittorrent: "BitTorrent" } as const;
const applicationProtocolLabel = (value: unknown) => Object.hasOwn(applicationProtocols, String(value)) ? applicationProtocols[String(value) as keyof typeof applicationProtocols] : "any";
const normalizeRulePort = (value: unknown) => {
  const port = String(value || "").trim();
  return port.toLowerCase() === "any" ? "" : port;
};
const ipTogglePolicy = (policy: unknown, enabled: boolean) => {
  const { cidrs } = record(policy);
  const custom = Array.isArray(cidrs) && cidrs.length > 0;
  return { mode: enabled ? (custom ? "custom" : "default") : "off", ...(custom ? { cidrs } : {}) };
};
const ruleTypeLabel = (type: unknown) => type === "subscription" ? "订阅引用" : type === "any" ? "any" : type === "geoip" ? "GeoIP 标签" : type === "geosite" ? "GeoSite 标签" : type === "ip" ? "IP / CIDR" : "域名";
const ruleDisplayName = (row: Dict) => {
  if (row.layer === "direct_exception" && (row.name === directExceptionName || row.source_kind === "gfwlist_exceptions")) return "直连域名列表";
  if (row.layer === "public_list" && row.type === "domain" && row.name === "公共域名列表") {
    if (row.action === "direct") return "直连域名列表";
    if (row.action === "proxy") return "代理域名列表";
  }
  return String(row.name || "未命名规则");
};
const ruleSourceLabel = (set: Dict) => set.profile === "gfwlist" ? "代理规则源" : set.profile === "bypass_cn" && set.source_format === "domain-list" ? "直连规则源" : "规则源";
const exceptionSource = (set: Dict) => String(set.direct_exceptions_source || directExceptionSource);

const ruleLayers = ["", "direct_exception", "builtin", "public_list", "fallback"];
const ruleLayer = (row: Dict) => String(row.layer || "");
export function orderRoutingRules(rules: Dict[]) {
  return ruleLayers.flatMap(layer => rules.filter(rule => ruleLayer(rule) === layer));
}
export function explicitRoutingSets(sets: Dict[], active: string, profile: string, legacy: Dict[]) {
  const current: Dict = { id: "current", name: "当前规则", profile, rules: legacy, source: "", auto_update: false, interval_hours: 24 };
  const existing = active ? sets : [current, ...sets.filter(set => set.id !== "current")];
  const available = [...existing].sort((a, b) => Number(a.id === "preset_global") - Number(b.id === "preset_global"));
  const publicProxy = list(available.find(set => set.id === "preset_gfwlist")?.rules).filter(row => row.layer === "public_list" || row.name === "公共域名列表");
  return available.map(original => {
    const set = original.id === "preset_gfwlist" && ["GFWList 分流", "GFWList分流"].includes(String(original.name))
      ? { ...original, name: "GFW 分流" } : original;
    if (set.explicit_rules) {
      const ordered = set.manual_order ? set : { ...set, rules: orderRoutingRules(list(set.rules)) };
      const action = defaultAction(set);
      return action === "direct" || action === "proxy" ? withDefaultAction(ordered, action) : ordered;
    }
    const rules = list(set.rules).map(row => row.name === "公共域名列表" ? { ...row, layer: "public_list" } : row);
    if (set.profile === "gfwlist") {
      rules.push({ ...freshRule(), name: directExceptionName, layer: "direct_exception", source: directExceptionSource, targets: directExceptions });
      if (!rules.some(row => row.layer === "public_list")) {
        rules.push(...publicProxy.map(row => ({ ...row, layer: "public_list" })));
      }
    }
    return withDefaultAction({ ...set, rules: orderRoutingRules(rules) }, defaultAction(set));
  });
}
function newSetID() {
  const values = new Uint32Array(4);
  globalThis.crypto.getRandomValues(values);
  return (
    "set_" + Array.from(values, (n) => n.toString(16).padStart(8, "0")).join("")
  );
}
const emptyRules: Dict[] = [];
// Expand both feeds in place. Layer sorting is for legacy sets only.
function templateRules(profile: unknown, exceptions: Dict[], main: Dict[], warpOnly = false): Dict[] {
  const rows: Dict[] = ngPresets[String(profile) as keyof typeof ngPresets] || [];
  if (profile !== "gfwlist") {
    const filtered=profile==="bypass_cn"&&main.length?rows.filter(r=>!(r.type==="geosite"&&String(r.targets)==="cn")):rows;
    return orderRoutingRules([...filtered.map(row => warpOnly && row.protocol
      ? { ...structuredClone(row), enabled: false } : structuredClone(row)), ...main]);
  }
  return rows.flatMap(row => row.layer === "direct_exception" ? exceptions :
    row.layer === "public_list" ? (main.length?main:[{...freshRule(),name:"境外域名代理",layer:"builtin",action:"proxy",type:"geosite",targets:["geolocation-!cn"]}]) : [structuredClone(row)]);
}
const extraTemplates: Dict[] = [
  { name: "BitTorrent 直连", type: "any", protocol: "bittorrent" },
  { name: "IP 查询与测速网站代理", action: "proxy", targets: ["ipinfo.io", "speedtest.net"] },
  { name: "Apple 全球直连", type: "geosite", targets: ["apple"] },
];

// Only coalesce adjacent fragments with identical policy. Keep the source
// objects and P numbers for selection, export, saved payloads and diagnostics.
function publicGroups(rows: Dict[]) {
  const groups = new Map<Dict, Dict[]>();
  let last = "";
  let group: Dict[] = [];
  for (const row of rows) {
    if (row.layer !== "public_list" || row.type !== "domain") { last = ""; continue; }
    const key = JSON.stringify([row.name, row.action, row.node_id || "", row.enabled, row.network,
      row.protocol || "", row.port || "", row.source, row.source_kind, row.feed_id]);
    if (key !== last) group = [];
    group.push(row);
    if (group.length === 2) groups.set(group[0], group);
    if (group.length >= 2) groups.set(row, group);
    last = key;
  }
  return groups;
}
const freshRule = (): Dict => ({
  name: "",
  enabled: true,
  action: "direct",
  type: "domain",
  targets: [],
  port: "",
  network: "tcp,udp",
});
export function CustomRulesEditor({
  value,
  onChange,
  readOnly = false,
  systemRows = emptyRules,
  editSystemRow,
  toggleSystemRow,
  nodes = [],
  profile = "",
  onImport,
  warpOnly = false,
  onOpenGeoLibrary,
}: {
  value: Dict[];
  onChange: (v: Dict[], systemEnabled?: { ip?: boolean; domain?: boolean }) => void;
  readOnly?: boolean;
  systemRows?: Dict[];
  nodes?: Node[];
  profile?: string;
  onImport?: () => void;
  warpOnly?: boolean;
  editSystemRow?: (row: Dict) => void;
  toggleSystemRow?: (row: Dict, enabled: boolean) => void;
  onOpenGeoLibrary?: (kind: "geoip" | "geosite") => void;
}) {
  const displayRows = [...systemRows.filter(row => row.system !== "default"), ...value, ...systemRows.filter(row => row.system === "default")];
  const priorities = new Map(displayRows.map((row, index) => [row, index + 1]));
  const editableIndexes = new Map(value.map((row, index) => [row, index]));
  const priorityOf = (row: Dict) => priorities.get(row) ?? 0;
  const [editing, setEditing] = useState<{ index: number; row: Dict; priority: number; template?: string } | null>(
      null,
    ),
    [deleting, setDeleting] = useState<number | null>(null),
    [targetsView, setTargetsView] = useState<{
      targets: string[];
      index: number;
      systemRow?: Dict;
      geoKind?: "geoip" | "geosite";
      ruleName?: string;
      edit?: boolean;
      text?: string;
    } | null>(null);
  const [targetError, setTargetError] = useState("");
  const [exporting, setExporting] = useState(false);
  const [query, setQuery] = useState("");
  const [columnFilters, setColumnFilters] = useState<Record<string,string>>({});
  const [sort, setSort] = useState<{key: string; direction: number}>();
  const sharedLists = useResource<Dict>("/api/rulesets/resources", 0, value.some(row=>row.type==="subscription"));
  const resourceNames = new Map(list(sharedLists.data?.items).map(r=>[String(r.id),String(r.name)]));
  const viewValue = (row: Dict, key: string) => {
    if(key==="targets" && row.type==="subscription" && Array.isArray(row.targets))
      return row.targets.map(id=>resourceNames.get(String(id)) || (sharedLists.loading?"加载中…":"引用不可用")).join("、");
    if (key === "name") return ruleDisplayName(row);
    if (key === "priority") return priorityOf(row);
    if (key === "layer") return groupLabel(row);
    if (key === "enabled") return row.enabled ? "启用" : "停用";
    if (key === "action" && row.action === "proxy" && row.node_id) return `代理 · ${nodes.find(n => n.id === row.node_id)?.name || row.node_id}${nodes.some(n => n.id === row.node_id && n.enabled) ? "" : "（不可用）"}`;
    if (key === "action") return ({ direct: "直连", proxy: "代理", block: "阻断", warp: "WARP" })[String(row.action)];
    if (key === "network") return String(row.network || "tcp,udp").toUpperCase();
    if (key === "protocol") return applicationProtocolLabel(row.protocol);
    if (key === "type") return row.system === "default" ? "any" : ruleTypeLabel(row.type);
    if (key === "targets") return String(row.targets_preview || listText(row.targets) || (row.type === "any" ? "any" : ""));
    return String(row[key] || (key === "port" ? "any" : ""));
  };
  const resetView = () => { setQuery(""); setColumnFilters({}); setSort(undefined); scope.clear(); };
  const [search, setSearch] = useState<{ query: string; matches: Record<string, string> }>({ query: "", matches: {} });
  const selectionKey = (row: Dict) => row.system ? String(row.system) : row;
  const [bulkDelete, setBulkDelete] = useState<Dict[] | null>(null);
  const targetCache = useRef(new Map<string, string[]>());
  const targetFilter = columnFilters.targets || "";
  const normalizedQuery = query.trim().toLowerCase();
  const normalizedTarget = targetFilter.trim().toLowerCase();
  const searchKey = JSON.stringify([normalizedQuery, normalizedTarget]);
  const targetPage = usePagination(targetsView?.targets ?? [], String(targetsView?.index ?? ""), 100, 100);
  const [position, setPosition] = useState<{
    index: number;
    value: number;
  } | null>(null);
  const loadTargets = async (row: Dict): Promise<string[]> => {
    if (row.system === "ip") {
      const policy = record(row.ipPolicy);
      if (Array.isArray(policy.cidrs) && policy.cidrs.length) return policy.cidrs.map(String);
    }
    if (row.system === "domain" && Array.isArray(row.domainTargets)) return row.domainTargets.map(String);
    if (row.system === "ip" || row.system === "domain") {
      const result = await api<Dict>(`/api/rulesets/system-targets?kind=${row.system}&profile=${encodeURIComponent(profile)}`);
      return Array.isArray(result.items) ? result.items.map(String) : [];
    }
    if (!row.targets_ref)
      return Array.isArray(row.targets) ? (row.targets as string[]) : [];
    const data = await api<Dict>(
      "/api/rulesets/targets?ref=" +
        encodeURIComponent(String(row.targets_ref)),
    );
    if (data.error) throw new Error(String(data.error));
    return (data.items as string[]) || [];
  };
  const editRule = async (index: number, row: Dict) => {
    try {
      const targets = await loadTargets(row);
      const { targets_ref, targets_count, targets_preview, ...rest } = row;
      setEditing({ index, row: { ...rest, targets }, priority: offset + index + 1 });
      setTargetError("");
    } catch (error) {
      setTargetError(errorMessage(error));
    }
  };
  const referenceKey = useMemo(() => [...new Set(value.flatMap(row => row.targets_ref ? [String(row.targets_ref)] : []))].sort().join(","), [value]);
  useEffect(() => {
    if (!normalizedQuery && !normalizedTarget) {
      setSearch({ query: searchKey, matches: {} });
      return;
    }
    const refs = referenceKey ? referenceKey.split(",") : [];
    const controller = new AbortController();
    let cursor = 0;
    const matches: Record<string, string> = {};
    const timer = window.setTimeout(async () => {
      const worker = async () => {
        while (!controller.signal.aborted && cursor < refs.length) {
          const ref = refs[cursor++];
          try {
            let targets = targetCache.current.get(ref);
            if (!targets) {
              const data = await api<Dict>("/api/rulesets/targets?ref=" + encodeURIComponent(ref), undefined, controller.signal);
              if (!Array.isArray(data.items)) throw new Error("无法读取规则目标");
              targets = data.items as string[];
              targetCache.current.set(ref, targets);
            }
            for (const term of new Set([normalizedQuery, normalizedTarget])) {
              if (!term) continue;
              const match = targets.find(target => target.toLowerCase().includes(term));
              if (match) matches[JSON.stringify([ref, term])] = match;
            }
          } catch { /* Keep other target groups searchable. */ }
        }
      };
      await Promise.all(Array.from({ length: Math.min(4, refs.length) }, worker));
      if (!controller.signal.aborted) {
        setSearch({ query: searchKey, matches });
      }
    }, 250);
    return () => { window.clearTimeout(timer); controller.abort(); };
  }, [normalizedQuery, normalizedTarget, referenceKey, searchKey]);
  const findTarget = (row: Dict, term: string) => {
    if (!term) return undefined;
    return (Array.isArray(row.targets) ? row.targets as string[] : [])
      .find(target => target.toLowerCase().includes(term))
      ?? (search.query === searchKey ? search.matches[JSON.stringify([String(row.targets_ref ?? ""), term])] : undefined);
  };
  const matchesTarget = (row: Dict, term: string) =>
    !term || Boolean(findTarget(row, term)) || String(viewValue(row, "targets")).toLowerCase().includes(term);
  const groups = useMemo(() => publicGroups(value), [value]);
  const [expanded, setExpanded] = useState(false);
  const canCollapse = !sort && !normalizedQuery && !Object.values(columnFilters).some(Boolean);
  const groupFor = (row: Dict) => canCollapse && !expanded ? groups.get(row) : undefined;
  const matches = displayRows.map(row => ({ row, index: editableIndexes.get(row) ?? -1 })).filter(({ row }) =>
    (matchesTarget(row, normalizedQuery) || (ruleDisplayName(row).toLowerCase().includes(normalizedQuery) || String(row.name || "").toLowerCase().includes(normalizedQuery)))
    && matchesTarget(row, normalizedTarget)
    && Object.entries(columnFilters).every(([key, filter]) =>
      key === "targets" || !filter || String(viewValue(row,key)).toLowerCase().includes(filter.trim().toLowerCase())));
  const filteredRows = matches.filter(({row}) => !groupFor(row) || groupFor(row)?.[0] === row);
  if (sort) filteredRows.sort((a,b) => {
    const left = viewValue(a.row, sort.key), right = viewValue(b.row, sort.key);
    const compared = typeof left === "number" && typeof right === "number" ? left - right : String(left).localeCompare(String(right), "zh-CN", { numeric: true });
    return compared * sort.direction || priorityOf(a.row) - priorityOf(b.row);
  });
  const selectable = matches.map(({ row }) => row);
  const tableRows = filteredRows.map(({row}) => row);
  const { chosen: visibleSelection, column: selectionColumn, scope } =
    useRowSelection(tableRows, selectionKey, {
      label: "规则", rowLabel: row => `选择优先级 ${priorityOf(row)} 的规则`,
      group: groupFor, summary: false,
    });
  const applyBulkEnabled = (enabled: boolean) => {
    const selected = new Set(visibleSelection);
    onChange(value.map(row => selected.has(row) ? { ...row, enabled } : row), {
      ip: visibleSelection.some(row => row.system === "ip") ? enabled : undefined,
      domain: visibleSelection.some(row => row.system === "domain") ? enabled : undefined,
    });
    scope.clear();
  };
  const offset = systemRows.filter(row => row.system !== "default").length;
  const maxPriority = offset + value.length + (editing?.index === -1 ? 1 : 0);
  const validPriority = editing !== null && Number.isInteger(editing.priority) &&
    editing.priority > offset && editing.priority <= maxPriority;
  const move = (i: number, step: number) => {
    const rows = [...value];
    const distance = groupFor(rows[i + step])?.length ?? 1;
    const [row] = rows.splice(i, 1);
    rows.splice(i + step * distance, 0, row);
    onChange(rows);
  };
  const exportRules = async () => {
    setExporting(true);
    setTargetError("");
    try {
      const rows = visibleSelection.length ? visibleSelection : sort ? filteredRows.map(({row}) => row) : selectable;
      const records = [["优先级", "分组", "启用", "名称", "动作", "类型", "目标", "协议", "端口", "应用"]];
      for (const row of rows) {
        const targets = await loadTargets(row);
        records.push([String(viewValue(row,"priority")), String(viewValue(row,"layer")), String(viewValue(row,"enabled")), ruleDisplayName(row), String(viewValue(row,"action")), String(viewValue(row,"type")), row.type==="subscription"?String(viewValue(row,"targets")):targets.join("\n") || (row.type === "any" ? "any" : ""), String(viewValue(row,"network")), String(viewValue(row,"port")), String(viewValue(row,"protocol"))]);
      }
      const cell = (value: string) => `"${(/^(?:\s*[=+\-@]|[\t\r\n])/.test(value) ? "'" + value : value).replaceAll('"', '""')}"`;
      downloadFile("Xray分流规则.csv", "\ufeff" + records.map(row => row.map(cell).join(",")).join("\r\n"), "text/csv;charset=utf-8");
    } catch (error) {
      setTargetError(errorMessage(error));
    } finally {
      setExporting(false);
    }
  };
  const toolbar = (
      <div className="management-toolbar rules-search-toolbar">
        <Button disabled={readOnly} onClick={() => setEditing({ index: -1, row: freshRule(), priority: offset + value.filter(r => !ruleLayer(r)).length + 1 })}>
          新增规则
        </Button>
        {onImport && <Button disabled={readOnly} onClick={onImport}>导入规则</Button>}
        {expanded && canCollapse && groups.size > 0 && <Button onClick={() => setExpanded(false)}>折叠分片</Button>}
        <Button disabled={readOnly || !visibleSelection.some(row => !row.system || row.system === "ip" || row.system === "domain")} onClick={() => applyBulkEnabled(true)}>启用</Button>
        <Button disabled={readOnly || !visibleSelection.some(row => !row.system || row.system === "ip" || row.system === "domain")} onClick={() => applyBulkEnabled(false)}>停用</Button>
        <ActionMenu
          label="所选规则"
          triggerLabel="批量操作"
          items={[{
            label: "删除所选",
            disabled: readOnly || !visibleSelection.some(row => !row.system),
            onClick: () => setBulkDelete(visibleSelection.filter(row => !row.system)),
          }]}
        />
        <AdaptiveSearch tableWidthKey="xray-routing-rules">
          <Search size={18} />
          <input
            type="search"
            aria-label="搜索规则"
            placeholder="查询规则名称、域名或 IP"
            value={query}
            onChange={event => setQuery(event.target.value)}
          />
        </AdaptiveSearch>
        <div className="rules-search-actions">
          <ResetFilters active={!!(query || sort || Object.values(columnFilters).some(Boolean))} onClick={resetView} summary="规则明细搜索、排序和筛选" />
          <Button disabled={exporting || !filteredRows.length} onClick={() => void exportRules()}><Download size={15} />{exporting ? "正在导出" : "导出"}</Button>
        </div>
      </div>
  );
  return (
    <div className="rules-table-editor">
      <ErrorLine error={targetError} />
      <Table<Dict>
        columnSizingKey="xray-routing-rules"
        resizeInModal
        toolbar={toolbar}
        rows={tableRows}
        rowKey={(row) => String(row.system ?? editableIndexes.get(row))}
        paginationResetKey={JSON.stringify([query, search.query, columnFilters, sort, expanded])}
        keepHeaders
        selectedCount={visibleSelection.length}
        columns={([
          selectionColumn,
          { key: "priority", label: "优先级", fixedWidth: 88, className: "rule-priority-cell",
            render: row => groupFor(row) ? `${priorityOf(row)}–${priorityOf(groupFor(row)!.at(-1)!)}` : priorityOf(row) },
          { key: "layer", label: "分组", render: row => viewValue(row, "layer") },
          {
            key: "enabled",
            label: "启用",
            render: (r, i) => (
              <input
                type="checkbox"
                disabled={readOnly || (Boolean(r.system) && (!["ip", "domain"].includes(String(r.system)) || !toggleSystemRow))}
                aria-label={`${r.enabled === false ? "启用" : "停用"} ${ruleDisplayName(r)}`}
                checked={r.enabled !== false}
                onChange={(e) =>
                  r.system ? toggleSystemRow?.(r, e.target.checked) : onChange(
                    value.map((v, n) =>
                      (n === filteredRows[i].index || groupFor(r)?.includes(v))
                        ? { ...v, enabled: e.target.checked }
                        : v,
                    ),
                  )
                }
              />
            ),
          },
          {
            key: "name",
            label: "名称",
            render: ruleDisplayName,
          },
          {
            key: "action",
            label: "动作",
            render: r => viewValue(r, "action"),
          },
          {
            key: "type",
            label: "类型",
            render: (r) => viewValue(r, "type"),
          },
          {
            key: "targets",
            label: "目标",
            render: (r, i) => groupFor(r) ? (
              <button type="button" className="rule-target-link" onClick={() => setExpanded(true)}>
                <Globe size={14}/>{groupFor(r)!.reduce((n, row) => n + Number(row.targets_count ?? (row.targets as string[])?.length ?? 0), 0).toLocaleString()} 项
              </button>
            ) : r.type === "subscription" ? (
              <button type="button" className="rule-target-link" disabled={readOnly} onClick={()=>void editRule(filteredRows[i].index,r)}>
                <Globe size={14}/><span>{String(viewValue(r,"targets"))}</span>
              </button>
            ) : r.system === "default" || r.type === "any" ? String(listText(r.targets) || "any") : (
              <button
                className="rule-target-link"
                type="button"
                onClick={async () => {
                  try {
                    setTargetsView({
                      targets: await loadTargets(r),
                      index: filteredRows[i].index,
                      systemRow: r.system === "ip" || r.system === "domain" ? r : undefined,
                      geoKind: r.type === "geoip" || r.type === "geosite" ? r.type : undefined,
                      ruleName: ruleDisplayName(r),
                    });
                    setTargetError("");
                  } catch (error) {
                    setTargetError(errorMessage(error));
                  }
                }}
              >
                <Globe size={14} />
                <span>
                  {String(
                    findTarget(r, normalizedTarget || normalizedQuery) || (Array.isArray(r.targets) && r.targets[0]) ||
                      r.targets_preview ||
                      "查看目标",
                  )}
                  {Number(
                    r.targets_count || (r.targets as unknown[])?.length || 0,
                  ) > 1
                    ? "…"
                    : ""}
                </span>
              </button>
            ),
          },
          {
            key: "network",
            label: "协议",
            render: r => viewValue(r, "network"),
          },
          {
            key: "port",
            label: "端口",
            render: (r) => String(r.port || "any"),
          },
          {
            key: "protocol",
            label: "应用",
            render: r => viewValue(r, "protocol"),
          },
          {
            key: "actions",
            label: "操作",
            render: (r, i) => groupFor(r) ? <Button onClick={() => setExpanded(true)}>展开 {groupFor(r)!.length} 个分片</Button>
              : r.system ? <Button disabled={readOnly} onClick={() => editSystemRow?.(r)}>编辑</Button> : (
              <div className="actions">
                <Button disabled={readOnly} onClick={() => void editRule(filteredRows[i].index, r)}>
                  编辑
                </Button>
                <Button
                  disabled={readOnly || filteredRows[i].index === 0}
                  onClick={() => move(filteredRows[i].index, -1)}
                >
                  上移
                </Button>
                <Button
                  disabled={readOnly || filteredRows[i].index === value.length - 1}
                  onClick={() => move(filteredRows[i].index, 1)}
                >
                  下移
                </Button>
                <Button
                  disabled={readOnly}
                  onClick={() =>
                    setPosition({ index: filteredRows[i].index, value: offset + filteredRows[i].index + 1 })
                  }
                >
                  优先级
                </Button>
                <Button disabled={readOnly} onClick={() => setDeleting(filteredRows[i].index)}>删除</Button>
              </div>
            ),
          },
        ] satisfies Column<Dict>[]).map(column => {
          if (column.key === "selected" || column.key === "actions") return column;
          const key = column.key;
          const filter = columnFilters[key] || "";
          const direction = sort?.key === key ? sort.direction : undefined;
          return { ...column, sortDirection: direction === 1 ? "ascending" : direction === -1 ? "descending" : "none", heading: <span className="table-heading-tools">
            <SortHeading label={column.label} direction={direction} onClick={() => setSort({ key, direction: direction === 1 ? -1 : 1 })} />
            <ListFilter column label={column.label + "筛选"} active={!!filter}>
              <Field label={column.label}><FilterInput aria-label={column.label + "筛选值"} placeholder="包含关键词（回车或点完成）" value={filter} onCommit={v => setColumnFilters(old => ({ ...old, [key]: v }))} /></Field>
              <Button onClick={() => setColumnFilters(old => ({ ...old, [key]: "" }))}>清除此列筛选</Button>
            </ListFilter>
          </span> };
        })}
      />
      {position && (
        <Modal title="设置规则优先级" onClose={() => setPosition(null)}>
          <Field label={`规则位置（${offset+1}～${offset+value.length}，数字越小优先）`}>
            <NumberInput
              min={offset+1}
              max={offset+value.length}
              value={position.value}
              onChange={(e) =>
                setPosition({ ...position, value: Number(e.target.value) })
              }
            />
          </Field>
          <div className="modal-actions"><Button
            variant="primary"
            disabled={
              !Number.isInteger(position.value) ||
              position.value <= offset ||
              position.value > offset + value.length
            }
            onClick={() => {
              const rows = [...value];
              const [row] = rows.splice(position.index, 1);
              rows.splice(position.value - offset - 1, 0, row);
              onChange(rows);
              setPosition(null);
            }}
          >
            保存到草稿
          </Button></div>
        </Modal>
      )}
      {targetsView && targetsView.geoKind && (
        <GeoTagTargetsModal
          kind={targetsView.geoKind}
          tags={targetsView.targets}
          ruleName={targetsView.ruleName}
          readOnly={readOnly}
          canEdit={targetsView.index >= 0}
          onOpenGeoLibrary={onOpenGeoLibrary}
          onClose={() => setTargetsView(null)}
          onSaveTags={(nextTags) => {
            const original = value[targetsView.index];
            if (!original) {
              setTargetError("规则已变更，请重新打开");
              return;
            }
            const { targets_ref, targets_count, ...row } = original;
            onChange(
              value.map((r, i) =>
                i === targetsView.index ? { ...row, targets: nextTags } : r,
              ),
            );
            setTargetsView({ ...targetsView, targets: nextTags });
            setTargetError("");
          }}
        />
      )}
      {targetsView && !targetsView.geoKind && (
        <Modal
          title={`IP & 域名 · 共 ${targetsView.targets.length} 个`}
          onClose={() => setTargetsView(null)}
          className={targetsView.edit ? "" : "rule-target-dialog"}
          wide
        >
          {targetsView.edit ? (
            <>
              <textarea
                className="rule-target-editor"
                aria-label="编辑IP与域名"
                rows={14}
                value={targetsView.text}
                onChange={(e) =>
                  setTargetsView({ ...targetsView, text: e.target.value })
                }
              />
              <div className="modal-actions">
                <Button
                  onClick={() =>
                    setTargetsView({
                      ...targetsView,
                      edit: false,
                      text: undefined,
                    })
                  }
                >
                  取消编辑
                </Button>
                <Button
                  variant="primary"
                  onClick={() => {
                    const targets = (targetsView.text || "")
                      .split(/\s+/)
                      .filter(Boolean);
                    if (!targets.length || targets.length > 500) {
                      setTargetError("每条规则须包含1～500个目标");
                      return;
                    }
                    const original = value[targetsView.index];
                    if (!original) {
                      setTargetError("规则已变更，请重新打开");
                      return;
                    }
                    const { targets_ref, targets_count, ...row } = original;
                    onChange(
                      value.map((r, i) =>
                        i === targetsView.index ? { ...row, targets } : r,
                      ),
                    );
                    setTargetsView({
                      ...targetsView,
                      targets,
                      edit: false,
                      text: undefined,
                    });
                    setTargetError("");
                  }}
                >
                  保存到草稿
                </Button>
              </div>
            </>
          ) : (
            <>
              <pre key={targetPage.page} className="rule-target-full" tabIndex={0} aria-label="IP 与域名列表">{targetPage.items.join("\n")}</pre>
              <Pagination value={targetPage} />
              <div className="modal-actions">
                <Button
                  disabled={readOnly || (targetsView.systemRow ? !editSystemRow : targetsView.index < 0)}
                  onClick={() => {
                    if (targetsView.systemRow) {
                      setTargetsView(null);
                      editSystemRow?.(targetsView.systemRow);
                    } else {
                      setTargetsView({ ...targetsView, edit: true, text: targetsView.targets.join("\n") });
                    }
                  }}
                >
                  {targetsView.systemRow?.system === "ip" ? "编辑 IPv4 网段" : targetsView.systemRow?.system === "domain" ? "编辑域名" : "编辑 IP & 域名"}
                </Button>
              </div>
            </>
          )}
          <ErrorLine error={targetError} />
        </Modal>
      )}
      {editing && (
        <Modal
          title={editing.index < 0 ? "新增规则" : "编辑规则"}
          onClose={() => setEditing(null)}
          wide
        >
          <div className="form-grid">
            {editing.index < 0 && profile === "gfwlist" && <Field label="可选模板" info="选择后可继续编辑，切换模板会替换当前输入。">
              <select aria-label="可选模板" value={editing.template ?? ""} onChange={e => {
                const template = e.target.value;
                const option = extraTemplates.find(r => r.name === template);
                setEditing({ ...editing, template, row: { ...freshRule(), ...option } });
              }}>
                <option value="">空白规则</option>
                {extraTemplates.filter(r => !warpOnly || !r.protocol).map(r =>
                  <option key={String(r.name)} value={String(r.name)}>{String(r.name)}</option>)}
              </select>
            </Field>}
            <Field label="名称">
              <input value={String(editing.row.name || "")}
                onChange={event => setEditing({ ...editing, row: { ...editing.row, name: event.target.value } })} />
            </Field>
            <Field label="优先级" info={`可选位置 ${offset+1}～${maxPriority}，数字越小越先匹配。`}>
              <NumberInput min={offset+1} max={maxPriority} value={editing.priority}
                onChange={event => setEditing({ ...editing, priority: Number(event.target.value) })} />
            </Field>
            <Field label="规则分组" info="根据数据来源自动分类。分组不改变优先级。将订阅列表中的规则转为自定义后，可独立维护它的匹配目标。">
              {!editing.row.feed_url && !["geoip","geosite","subscription"].includes(String(editing.row.type)) && ["public_list","direct_exception","builtin"].includes(ruleLayer(editing.row)) ?
                <select value={ruleLayer(editing.row)} onChange={() => setEditing({...editing,row:{...editing.row,layer:"",source:undefined,source_kind:undefined}})}>
                  <option value={ruleLayer(editing.row)}>{groupLabel(editing.row)}</option><option value="">转为自定义规则</option>
                </select> : <input value={groupLabel(editing.row)} readOnly />}
            </Field>
            <Field label="动作" info="仅处理已接管且命中本规则的流量。">
              <select value={String(editing.row.action)} onChange={e => setEditing({ ...editing, row: { ...editing.row, action: e.target.value } })}>
                <option value="direct">直连</option><option value="proxy" disabled={editing.row.network==="icmp"}>代理</option><option value="warp">WARP</option><option value="block">阻断（Block）</option>
              </select>
            </Field>
            {editing.row.action === "proxy" && <div className="routing-rule-target-field">
              <Field label="代理节点" info="固定节点不可用时阻断命中的流量。">
                <select value={String(editing.row.node_id || "")} onChange={e => setEditing({ ...editing, row: { ...editing.row, node_id: e.target.value } })}>
                  <option value="">跟随当前代理出口</option>
                  {Boolean(editing.row.node_id) && !nodes.some(n => n.enabled && n.id === editing.row.node_id) && <option value={String(editing.row.node_id)} disabled>节点不可用</option>}
                  {nodes.filter(n => n.enabled && n.id !== "warp" && n.id !== "direct").map(n => <option key={n.id} value={n.id}>{n.name}</option>)}
                </select>
              </Field>
            </div>}
            <div className="routing-rule-target-field routing-rule-match-grid">
              <Field label="目标类型">
                <select value={String(editing.row.type)} onChange={e => setEditing({ ...editing, row: { ...editing.row, type: e.target.value, targets_text: "" } })}>
                  <option value="domain">域名及子域名</option><option value="ip">IP / CIDR</option><option value="any">any（不限目标）</option><option value="subscription">订阅引用</option><option value="geoip">GeoIP 标签</option><option value="geosite">GeoSite 标签</option>
                </select>
              </Field>
              <Field label="传输协议" info="仅 WARP 模式下，不限端口的 TCP + UDP 域名/IP 规则也适用于 ICMP。ICMP 专用规则仅由 WARP 内核接管处理。"><select value={String(editing.row.network)} onChange={e => setEditing({ ...editing, row: { ...editing.row, network: e.target.value, ...(["icmp","all"].includes(e.target.value) ? { port:"", protocol:"", ...(e.target.value==="icmp" && editing.row.action==="proxy" ? { action:"warp", node_id:"" } : {}) } : {}) } })}>
                <option value="tcp,udp">TCP + UDP</option><option value="tcp">TCP</option><option value="udp">UDP</option>{(warpOnly || ["all","icmp"].includes(String(editing.row.network))) && <><option value="all" disabled={!warpOnly}>TCP + UDP + ICMP（仅 WARP 接管）</option><option value="icmp" disabled={!warpOnly}>ICMP（仅 WARP 接管）</option></>}
              </select></Field>
              <Field label="目标端口" info="留空或输入 any 表示不限端口。"><input disabled={["icmp","all"].includes(String(editing.row.network))} placeholder="any" value={String(editing.row.port || "")} onChange={e => setEditing({ ...editing, row: { ...editing.row, port: e.target.value } })} /></Field>
              <Field label="应用协议" info="依据 Xray 嗅探结果匹配。"><select disabled={["icmp","all"].includes(String(editing.row.network))} value={String(editing.row.protocol || "")} onChange={e => setEditing({ ...editing, row: { ...editing.row, protocol: e.target.value } })}>
                <option value="">any</option>{Object.entries(applicationProtocols).map(([value, name]) => <option key={value} value={value}>{name}</option>)}
              </select></Field>
            </div>
            {canBind(editing.row) && <FeedFields rule={editing.row} onChange={row=>setEditing({...editing,row})} />}
            {editing.row.type !== "any" && <div className="routing-rule-target-field">
              <Field label="目标（每行一个）">
                {editing.row.type==="subscription" ? <ResourcePicker value={String(editing.row.targets_text ?? listText(editing.row.targets, "\n"))} onChange={value=>setEditing({...editing,row:{...editing.row,targets_text:value}})}/> : editing.row.type === "geoip" || editing.row.type === "geosite" ? (
                  <GeoTagPicker key={String(editing.row.type)} kind={editing.row.type} value={String(editing.row.targets_text ?? listText(editing.row.targets, "\n"))}
                    onChange={value => setEditing({ ...editing, row: { ...editing.row, targets_text: value } })} />
                ) : <textarea rows={4} value={String(editing.row.targets_text ?? listText(editing.row.targets, "\n"))} onChange={e => setEditing({ ...editing, row: { ...editing.row, targets_text: e.target.value } })} />}
              </Field>
            </div>}
          </div>
          <div className="modal-actions">
            <Button onClick={() => setEditing(null)}>取消</Button>
            <Button
              variant="primary"
              disabled={
                !validPriority || !validBinding(editing.row) || (editing.row.type === "any" ? !(normalizeRulePort(editing.row.port) || editing.row.protocol || editing.row.network === "icmp") : !String(
                  editing.row.targets_text ?? listText(editing.row.targets),
                ).trim())
              }
              onClick={() => {
                const { targets_text, ...draft } = cleanBinding(editing.row);
                const row = {
                  ...draft,
                  ...(draft.action !== "direct" && ruleLayer(draft) === "direct_exception" ? { layer: "", source: "", source_kind: "" } : {}),
                  port: normalizeRulePort(draft.port),
                  node_id: draft.action === "proxy" ? draft.node_id || "" : "",
                  targets: draft.type === "any" ? [] : String(targets_text ?? listText(draft.targets, "\n"))
                    .split(/\s+/)
                    .filter(Boolean),
                };
                const rows = [...value];
                if (editing.index >= 0) rows.splice(editing.index, 1);
                rows.splice(editing.priority - offset - 1, 0, row);
                onChange(rows);
                setEditing(null);
              }}
            >
              保存到草稿
            </Button>
          </div>
        </Modal>
      )}
      {bulkDelete && (
        <Confirm title="批量删除规则" danger
          message={`从草稿删除所选的 ${bulkDelete.length} 条规则？保存并应用后生效。`}
          onClose={() => setBulkDelete(null)}
          onConfirm={() => {
            const selected = new Set(bulkDelete);
            onChange(value.filter(row => !selected.has(row)));
            scope.clear();
            setBulkDelete(null);
          }} />
      )}
      {deleting !== null && (
        <Confirm
          title="删除规则"
          message={String(value[deleting]?.name || "未命名规则")}
          onClose={() => setDeleting(null)}
          onConfirm={() => {
            onChange(value.filter((_, i) => i !== deleting));
            setDeleting(null);
          }}
        />
      )}
    </div>
  );
}
function listText(v: unknown, separator = "、") {
  return Array.isArray(v) ? v.join(separator) : "";
}
export function ruleSetPresets(): Dict[] {
  return [
    ["bypass_cn", "大陆白名单"],
    ["gfwlist", "GFW 分流"],
    ["global", "全局代理"],
  ].map(([id, name]) => ({
    id: "preset_" + id,
    name,
    profile: id,
    predefined: true,
    source: "",
    source_format: "domain-list",
    auto_update: false,
    interval_hours: 24,
    explicit_rules: true,
    default_action: id === "gfwlist" ? "direct" : "proxy",
    private_domain_bypass: false,
    ...(id === "gfwlist" ? { manual_order: true } : {}),
    rules: templateRules(id, [{ ...freshRule(), name: directExceptionName, layer: "direct_exception", source: directExceptionSource, targets: directExceptions }], []),
  }));
}
export function RuleSetsEditor({
  value,
  active,
  onChange,
  legacy,
  profile,
  saved,
  appliedID,
  nodes = [],
  saveFeedback,
  draftOnly = false,
  warpOnly = false,
  onClearSaveFeedback,
  onSave,
  readOnly,
}: {
  value: Dict[];
  active: string;
  onChange: (sets: Dict[], active: string) => void;
  legacy: Dict[];
  profile: string;
  saved: Dict[];
  appliedID: string;
  nodes?: Node[];
  onSave: () => void;
  draftOnly?: boolean;
  warpOnly?: boolean;
  saveFeedback?: OperationNotice | null;
  onClearSaveFeedback?: () => void;
  readOnly: boolean;
}) {
  const defaults: Dict[] = [
    {
      id: "current",
      name: "当前规则",
      profile,
      rules: legacy,
      source: "",
      auto_update: false,
      interval_hours: 24,
    },
  ];
  const sets = value.length ? value : defaults,
    activeID = active || String(sets[0]?.id || "current");
  const savedName = String(saved.find(r => r.id === appliedID)?.name || "当前规则");
  const appliedName = appliedID === "preset_gfwlist" && ["GFWList 分流", "GFWList分流"].includes(savedName) ? "GFW 分流" : savedName;
  const [selected, setSelected] = useState(""),
    [edit, setEdit] = useState<Dict | null>(null),
    [manageSources, setManageSources] = useState(false),
    [exceptionEdit, setExceptionEdit] = useState<{ id: string; url: string; hours:number } | null>(null),
    [remove, setRemove] = useState<string | null>(null),
    [updating, setUpdating] = useState<string | null>(null),
    [presets, setPresets] = useState(false);
  const [importOpen, setImportOpen] = useState(false);
  const [importText, setImportText] = useState("");
  const [importError, setImportError] = useState("");
  const [importURL, setImportURL] = useState("");
  const [importBusy, setImportBusy] = useState(false);
  const [restoreOpen, setRestoreOpen] = useState(false);
  const [systemEdit, setSystemEdit] = useState<"ip" | "domain" | "default">();
  const [geoLibraryOpen, setGeoLibraryOpen] = useState(false);
  const chosen = sets.find((r) => r.id === selected);
  const hasPrivateDomainRule = list(chosen?.rules).some(row => row.layer === "builtin" && (row.name === "绕过局域网域名" || row.name === "私有域名直连" || (row.type === "geosite" && (listText(row.targets) === "private" || row.targets_preview === "private"))));
  const showPrivateDomainRow = chosen && (chosen.private_domain_bypass !== false || Array.isArray(chosen.private_domain_targets) || (chosen.profile === "global" && !hasPrivateDomainRule));
  const hasRuleChanges = stableJSON(sets) !== stableJSON(saved) || activeID !== appliedID;
  const templates = ruleSetPresets().map(set=>warpOnly?{...set,rules:list(set.rules).map(row=>row.protocol?{...row,enabled:false}:row)}:set);
  const missingTemplates = templates.filter(template => !sets.some(set => set.id === template.id));
  const [rowFeed,setRowFeed]=useState<{set:Dict; rule:Dict} | null>(null);
  const [feedReview,setFeedReview]=useState<{summary:string;apply:()=>void}>();
  const [updatePending, setUpdatePending] = useState(false);
  const [updateError, setUpdateError] = useState("");
  const [updateMessage, setUpdateMessage] = useState("");
  const latestRules = useRef({ sets, activeID, onChange });
  latestRules.current = { sets, activeID, onChange };
  const protectedSet = (set: Dict) => set.predefined === true || templates.some(template => template.id === set.id);
  const updateable = (set: Dict) => !readOnly && !updatePending && Boolean(String(set.source || "").trim());
  const openDetails = (id: string) => {
    setUpdateError("");
    setUpdateMessage("");
    setSelected(id);
  };
  const previewUpdate = async (id: string, slot="main", rollback=false) => {
    const set = sets.find(row=>row.id===id);
    if(!set||readOnly||updatePending)return;
    setUpdateError(""); setUpdateMessage(""); setUpdatePending(true);
    try {
      const result=await api<Dict>("/api/rulesets/feed-preview",{set,slot,rollback});
      const latest=latestRules.current;
      const current=latest.sets.find(s=>s.id===id);
      if(!current||stableJSON(current)!==stableJSON(set))throw new Error("更新期间规则已变化，请重试。");
      if(!Array.isArray(result.rules))throw new Error("未收到可用的订阅数据。");
      const next={...current, rules:result.rules, ...(slot==="main"? {updated:result.updated, ...(rollback?{auto_update:false}:{})} :slot==="exceptions"?{direct_exceptions_updated:result.updated,...(rollback?{exception_hours:0}:{})}:{})};
      const diff=record(result.diff);
      const summary=diff.count===undefined?"":("共 "+diff.count+" 项，新增 "+diff.added+" 项，移除 "+diff.removed+" 项。");
      const apply=()=>{
        const view=latestRules.current;
        if(stableJSON(view.sets.find(s=>s.id===id))!==stableJSON(set)){setUpdateError("规则已变化，请重新预览。");return}
        view.onChange(view.sets.map(s=>s.id===id?next:s),view.activeID);
        setUpdateMessage(String(set.name)+(rollback?" 已回退到上一版数据，自动更新已关闭":" 的匹配数据已更新")+"。"+summary+"请保存分流配置后生效。");
      };
      if(diff.abnormal&&!rollback)setFeedReview({summary:summary+(Array.isArray(diff.sample)?diff.sample.join("、"):""),apply});
      else apply();
    }catch(e){setUpdateError(errorMessage(e));}finally{setUpdatePending(false);}
  };
  const restoreRules = async (set: Dict, adding = false) => {
    if (readOnly || updatePending) return;
    setRestoreOpen(false);
    setUpdatePending(true);
    setUpdateError("");
    setUpdateMessage("");
    try {
      const oldSource = String(set.source || "").trim();
      const useTags = !!set.predefined && !set.auto_update && oldSource === "https://raw.githubusercontent.com/Loyalsoldier/v2ray-rules-dat/release/"+(set.profile==="bypass_cn"?"direct":"proxy")+"-list.txt";
      const source = useTags ? "" : oldSource;
      const format = source === directExceptionSource ? "gfwlist-base64" : set.source_format;
      const request = (body: Dict) => api<Dict>("/api/rulesets/update-preview", { id: set.id, profile: set.profile, ...body }).then(result => {
        if (!Array.isArray(result.rules) || !result.rules.length) throw new Error(String(result.error || "规则源未返回可用规则"));
        return result;
      });
      const [publicList, exceptions] = await Promise.all([
        source ? request({ source, source_format: format }) : undefined,
        set.profile === "gfwlist" ? request({ layer: "direct_exception", source: exceptionSource(set) }) : undefined,
      ]);
      const latest = latestRules.current;
      const existing = latest.sets.find(row => row.id === set.id);
      if (adding && existing) throw new Error("规则集已添加，请刷新后查看。");
      const current = adding ? set : existing;
      if (!current || stableJSON(current) !== stableJSON(set)) throw new Error("更新期间规则集已修改，请重新恢复默认。");
      const rules = list(current.rules).filter(row => !ruleLayer(row));
      const gfw = set.profile === "gfwlist";
      const publicRules = !useTags && !source && gfw ? list(current.rules).filter(r => r.layer === "public_list")
        : list(publicList?.rules).map(row => ({ ...row, layer: "public_list" }));

      const next = withDefaultAction({ ...current, private_domain_bypass: false, private_domain_targets: undefined, private_ip_bypass: { mode: "default" },
        manual_order:true, ...(useTags?{source:"",updated:0}:{}),
        rules: [...rules, ...templateRules(set.profile, list(exceptions?.rules), publicRules, warpOnly)],
        ...(publicList ? { updated: publicList.updated, source_format: format } : {}),
        ...(exceptions ? { direct_exceptions_updated: exceptions.updated } : {}),
      }, set.profile === "gfwlist" ? "direct" : "proxy");
      if (adding) {
        latest.onChange(explicitRoutingSets([...latest.sets, next], latest.activeID, profile, legacy), latest.activeID);
        setPresets(false);
        openDetails(String(next.id));
        return;
      }
      latest.onChange(latest.sets.map(row => row.id === set.id ? next : row), latest.activeID);
      setUpdateMessage("已恢复默认规则并更新配置的规则源，自定义规则保留。请保存并应用。");
    } catch (error) {
      setUpdateError(`${adding ? "未添加模板" : "未恢复默认"}：${errorMessage(error)}`);
    } finally {
      setUpdatePending(false);
    }
  };
  const change = (id: unknown, k: string, v: unknown) =>
    onChange(
      sets.map((r) => (r.id === id ? { ...r, [k]: v } : r)),
      activeID,
    );
  return (
    <details className="custom-routing" open>
      <summary>
        <span className="rule-sets-caption">规则集</span>
        <SettingInfo
          label="分流规则使用"
          text={
            <ul>
              <li><strong>匹配顺序：</strong>规则从上到下匹配已接管的 TCP / UDP 流量。VPN、私网、DNS 与入口直连优先排除。</li>
              <li><strong>新增规则集：</strong>可创建空白规则集。缺少内置规则集时，可从模板补齐。</li>
              <li><strong>保存与更新：</strong>
                <ol>
                  <li>修改先保存到草稿，再点击「保存并应用」。</li>
                  <li>规则源可使用公共域名列表或 JSON。预定义规则源由上游项目维护。</li>
                  <li>订阅只更新匹配数据，保留本地动作、代理节点、启用状态和顺序。</li>
                </ol>
              </li>
            </ul>
          }
        />
        <span className="rule-sets-active" title="已保存并应用的规则集">活动：{appliedName}</span>
        {activeID !== appliedID && <span className="rule-sets-active rule-sets-draft">待应用：{String(sets.find(r => r.id === activeID)?.name || "当前规则")}</span>}
      </summary>

      <div className="management-toolbar">
        <Button onClick={() => setManageSources(true)}>规则订阅管理</Button>
        <Button
          onClick={() =>
            setEdit({
              explicit_rules: true,
              default_action: "direct",
              id: newSetID(),
              name: "自定义规则集",
              profile: "bypass_cn",
              rules: [],
              source: "",
              auto_update: false,
              interval_hours: 24,
            })
          }
        >
          新增规则集
        </Button>
        {!readOnly && missingTemplates.length > 0 && <Button onClick={() => setPresets(true)}>从内置模板添加</Button>}
        <span className="table-width-slot" data-table-width-slot="xray-rule-sets" />
      </div>
      <div className="rule-set-list">
        <Table
          rows={sets}
          columnSizingKey="xray-rule-sets"
          rowKey={(r) => String(r.id)}
          columns={[
            { key: "serial", label: "序号", fixedWidth: 72, render: (_, i) => i + 1 },
            {
              key: "active",
              label: "切换选择",
              render: (r) => (
                <input
                  type="radio"
                  name="active-rule-set"
                  aria-label={"选择待应用规则集 " + r.name}
                  disabled={readOnly}
                  checked={r.id === activeID}
                  onChange={() => onChange(sets, String(r.id))}
                />
              ),
            },
            {
              key: "name",
              label: "规则集",
              render: (r) => (
                <button
                  type="button"
                  className="rule-set-name"
                  data-applied={r.id === appliedID || undefined}
                  title="查看规则明细"
                  onClick={() => setSelected(String(r.id))}
                >
                  {String(r.name)}
                </button>
              ),
            },
            {
              key: "kind",
              label: "类型",
              render: (r) => (r.predefined ? "预定义" : "自定义"),
            },
            {
              key: "count",
              label: "规则数",
              render: (r) => list(r.rules).length,
            },
            {
              key: "auto",
              label: "更新方式",
              render: (r) =>
                r.auto_update ? `${r.interval_hours} 小时自动更新` : "手动更新",
            },
            {
              key: "updated",
              label: "上次更新",
              render: (r) => timestamp(r.updated),
            },
            {
              key: "actions",
              label: "操作",
              render: (r) => (
                <div className="actions">
                  <Button
                    onClick={() => {
                      setSelected(String(r.id));
                    }}
                  >
                    编辑
                  </Button>
                  <Button disabled={!updateable(r)} onClick={() => {
                    openDetails(String(r.id));
                    setUpdating(String(r.id));
                  }}>
                    更新
                  </Button>
                  <Button
                    disabled={readOnly || protectedSet(r) || r.id === activeID || r.id === appliedID}
                    onClick={() => setRemove(String(r.id))}
                  >
                    删除
                  </Button>
                </div>
              ),
            },
          ]}
        />
      </div>
      {geoLibraryOpen && <GeoLibraryDialog readOnly={readOnly} onClose={() => setGeoLibraryOpen(false)} />}
      {chosen && (
        <Modal
          description={<ol>
            <li>私网 IP、VPN 排除和入口直连优先处理；DNS 按 DNS 分流设置处理。</li>
            <li>已接管流量先检查私有域名，再按优先级从小到大匹配，命中即停止。系统规则固定在首尾，预置、订阅、自定义规则可跨组调整顺序。</li>
            <li>默认规则排在最后：前面的规则都未匹配时，按其动作处理流量。表头排序只改变显示顺序。</li>
          </ol>}
          title={String(chosen.name) + " · 规则明细"}
          feedback={saveFeedback && <div className={"modal-save-feedback " + saveFeedback.kind}>
            {saveFeedback.kind === "info" ? <LoaderCircle size={18} className="spin" /> : saveFeedback.kind === "error" ? <AlertCircle size={18} /> : <CheckCircle2 size={18} />}
            <div role={saveFeedback.kind === "error" ? "alert" : "status"}>
              <strong>{saveFeedback.kind === "info" ? "正在保存并应用规则集…" : saveFeedback.kind === "error" ? "规则集应用失败" : "规则集已保存并应用"}</strong>
              {saveFeedback.message && saveFeedback.kind === "error" && <div>{saveFeedback.message}</div>}
            </div>
            {saveFeedback.kind !== "info" && <Button variant="ghost" size="compact" title="关闭保存结果" onClick={onClearSaveFeedback}><X size={16} /></Button>}
          </div>}
          onClose={() => { setSelected(""); setManageSources(false); setRestoreOpen(false); setSystemEdit(undefined); setImportOpen(false); onClearSaveFeedback?.(); }}
          wide
        >
          <div className="management-toolbar modal-top-actions">
            <Button disabled={updatePending} onClick={() => setManageSources(true)}>规则订阅管理</Button>
            <Button variant="primary" highlighted={hasRuleChanges} disabled={updatePending || (!draftOnly && (readOnly || saveFeedback?.kind === "info" || !hasRuleChanges))} onClick={draftOnly ? () => setSelected("") : onSave}>{draftOnly ? "完成编辑" : "保存并应用"}</Button>
            <Button disabled={readOnly || updatePending} onClick={() => { setUpdateError(""); setUpdateMessage(""); setRestoreOpen(true); }}>{updatePending ? "正在更新规则…" : "恢复默认"}</Button>
          </div>
          <ErrorLine error={updateError} />
          {updateMessage && <p className="small" role="status">{updateMessage}</p>}
          <CustomRulesEditor
            warpOnly={warpOnly}
            key={String(chosen.id)}
            value={Array.isArray(chosen.rules) ? chosen.rules as Dict[] : emptyRules}
            onChange={(v, systemEnabled) => onChange(sets.map(set => set.id !== chosen.id ? set : {
              ...set,
              rules: v, manual_order: true,
              ...(systemEnabled?.ip === undefined ? {} : { private_ip_bypass: ipTogglePolicy(set.private_ip_bypass, systemEnabled.ip) }),
              ...(systemEnabled?.domain === undefined ? {} : { private_domain_bypass: systemEnabled.domain }),
            }), activeID)}
            nodes={nodes}
            profile={String(chosen.profile)}
            onImport={() => {setImportText(""); setImportURL(""); setImportError(""); setImportOpen(true);}}
            systemRows={[
              { system: "ip", name: "私网 IP 排除", enabled: record(chosen.private_ip_bypass).mode !== "off", action: "direct", type: "ip", ipPolicy: chosen.private_ip_bypass, targets: [record(chosen.private_ip_bypass).mode === "off" ? "已停用" : record(chosen.private_ip_bypass).mode === "custom" ? "自定义 IPv4 网段" : "系统私网及保留网段"], network: "TCP,UDP" },
              ...(showPrivateDomainRow ? [{
                system: "domain", name: "私有域名直连", enabled: chosen.private_domain_bypass !== false, action: "direct", type: "domain",
                domainTargets: chosen.private_domain_targets, targets: Array.isArray(chosen.private_domain_targets) ? chosen.private_domain_targets : ["内置私有域名列表"],
              }] : []),
              ...(list(chosen.rules).some(row => row.layer === "fallback" && row.enabled === true) ? [] : [{ system: "default", name: "默认规则", enabled: true, action: defaultAction(chosen), type: "any", targets: ["any"] }]),
            ]}
            toggleSystemRow={(row, enabled) => {
              if (row.system === "domain") { change(chosen.id, "private_domain_bypass", enabled); return; }
              change(chosen.id, "private_ip_bypass", ipTogglePolicy(chosen.private_ip_bypass, enabled));
            }}
            editSystemRow={row => setSystemEdit(row.system === "ip" ? "ip" : row.system === "domain" ? "domain" : "default")}
            onOpenGeoLibrary={(kind) => {
              sessionStorage.setItem("foxray:geo-kind", kind);
              setGeoLibraryOpen(true);
            }}
            readOnly={readOnly || updatePending}
          />
        </Modal>
      )}
      {chosen && importOpen && <Modal title="导入 v2rayNG 规则" onClose={() => {if (!importBusy) setImportOpen(false);}} wide>
        <Field label="JSON 文件"><input type="file" accept=".json,application/json" onChange={async e => { const file = e.target.files?.[0]; if (file && file.size <= 2 * 1024 * 1024) setImportText(await file.text()); else if (file) setImportError("文件最大 2 MiB"); }} /></Field>
        <Field label="或从 HTTPS 地址读取"><input type="url" value={importURL} onChange={e => setImportURL(e.target.value)} disabled={importBusy} /></Field>
        <Button disabled={importBusy || !importURL.trim()} onClick={async () => {
          setImportBusy(true); setImportError("");
          try {const result = await api<Dict>("/api/rulesets/import-preview", {source: importURL}); setImportText(String(result.json || ""));}
          catch (e) {setImportError(errorMessage(e));} finally {setImportBusy(false);}
        }}>读取规则</Button>
        <Field label="或粘贴规则 JSON"><textarea rows={8} value={importText} onChange={e => setImportText(e.target.value)} /></Field>
        <ErrorLine error={importError} />
        <div className="modal-actions"><Button disabled={importBusy || !importText.trim()} onClick={() => {
          try {
            const result = importNGRules(importText, nodes);
            const next = { ...chosen, manual_order: true, rules: [...list(chosen.rules), ...result.rules] };
            onChange(sets.map(set => set.id !== chosen.id ? set : result.fallback ? withDefaultAction(next, result.fallback) : next), activeID);
            setImportOpen(false);
          } catch (e) {setImportError(errorMessage(e));}
        }}>导入到草稿</Button></div>
      </Modal>}
      {chosen && restoreOpen && <Confirm title="恢复默认规则" message={chosen.profile === "gfwlist"
        ? "将重建 GFW 模板，保留自定义规则和自定义源。手动更新的默认公共列表改用共享标签。默认直连，需安装共享规则库。模板不阻断全部 UDP 443，沿用当前代理 QUIC 开关。保存并应用后生效。"
        : "重建模板并保留自定义规则。大陆白名单优先使用共享标签，不再额外阻断全部 UDP 443。结果保存到草稿。"}
        onClose={() => setRestoreOpen(false)} onConfirm={() => void restoreRules(chosen)} />}
      {chosen && systemEdit === "ip" && <PrivateIPBypassEditor set={chosen} onClose={() => setSystemEdit(undefined)} onSave={policy => { change(chosen.id, "private_ip_bypass", policy); setSystemEdit(undefined); }} />}
      {chosen && systemEdit === "domain" && <PrivateDomainEditor set={chosen} onClose={() => setSystemEdit(undefined)} onSave={targets => {
        onChange(sets.map(set => set.id !== chosen.id ? set : { ...set, private_domain_targets: targets }), activeID);
        setSystemEdit(undefined);
      }} />}
      {chosen && systemEdit === "default" && <Modal title="编辑默认规则" onClose={() => setSystemEdit(undefined)}>
        <Field label="动作" info="前面的规则都未匹配时，执行此动作。"><select value={defaultAction(chosen)} onChange={e => onChange(sets.map(set => set.id === chosen.id ? withDefaultAction(set, e.target.value) : set), activeID)}><option value="direct">直连</option><option value="proxy">代理</option></select></Field>
        <div className="modal-actions"><Button onClick={() => setSystemEdit(undefined)}>完成</Button></div>
      </Modal>}
      {manageSources && <RuleSubscriptions sets={sets} readOnly={readOnly} pending={updatePending} error={updateError} message={updateMessage}
        update={(id,slot,rollback)=>void previewUpdate(id,slot,rollback)}
        configure={(set,slot)=>{
          if(slot==="main") setEdit(structuredClone(set));
          else if(slot==="exceptions") setExceptionEdit({id:String(set.id),url:exceptionSource(set),hours:Number(set.exception_hours||0)});
          else { const rule=list(set.rules).find(r=>"row-"+r.feed_id===slot); if(rule)setRowFeed({set,rule}); }
        }}
        onClose={()=>setManageSources(false)} />}
      {feedReview && <Confirm title="订阅变化较大，确认更新草稿？" message={feedReview.summary} onClose={()=>setFeedReview(undefined)} onConfirm={()=>{feedReview.apply();setFeedReview(undefined)}}/>}
      {rowFeed && <Modal title="配置规则订阅" onClose={()=>setRowFeed(null)}>
        <div className="form-grid"><FeedFields rule={rowFeed.rule} onChange={rule=>setRowFeed({...rowFeed,rule})}/></div>
        <div className="modal-actions"><Button onClick={()=>setRowFeed(null)}>取消</Button>
        <Button variant="primary" disabled={readOnly||!validBinding(rowFeed.rule)} onClick={()=>{
          const next=sets.map(s=>s.id!==rowFeed.set.id?s:{...s,rules:list(s.rules).map(r=>r.feed_id===rowFeed.rule.feed_id?cleanBinding({...r,feed_url:rowFeed.rule.feed_url,feed_hours:rowFeed.rule.feed_hours}):r)});
          onChange(next,activeID);setRowFeed(null);
        }}>保存到草稿</Button></div>
      </Modal>}
      {presets && !readOnly && missingTemplates.length > 0 && (
        <Modal
          description={
            <>
              <p>选择模板后可查看、编辑规则及更新地址，保存并应用后生效。{warpOnly&&"仅 WARP 接管支持 IPv4 TCP、UDP、ICMP；模板中的应用协议规则默认停用。"}</p>
            </>
          }
          title="从内置模板添加"
          className="rule-template-dialog"
          wide
          onClose={() => { if (!updatePending) setPresets(false); }}
        >
          <ErrorLine error={updateError} />
          {updatePending && <p role="status">正在读取代理域名列表和直连例外…</p>}
          <Table
            rows={missingTemplates}
            paginate={false}
            rowKey={(r) => String(r.id)}
            columns={[
              { key: "name", label: "规则集", render: (r) => String(r.name) },
              {
                key: "description",
                label: "模板用途",
                render: (r) =>
                  r.profile === "global"
                    ? "公网流量代理"
                    : r.profile === "gfwlist"
                      ? "按 GFWList 域名分流"
                      : "直连标记优先排除，其余代理",
              },
              {
                key: "actions",
                label: "操作",
                width: "110px",
                inlineAction: true,
                render: (r) => (
                  <Button disabled={updatePending} onClick={() => {
                    if (r.profile === "gfwlist") { void restoreRules(r, true); return; }
                    onChange(explicitRoutingSets([...sets, r], activeID, profile, legacy), activeID);
                    openDetails(String(r.id));
                    setPresets(false);
                  }}>添加</Button>
                ),
              },
            ]}
          />
        </Modal>
      )}
      {edit && (
        <Modal title={sets.some(row => row.id === edit.id) ? `配置${ruleSourceLabel(edit)}` : "新增规则集"} wide onClose={() => setEdit(null)}>
          <div className="form-grid">
            <Field label="名称">
              <input
                value={String(edit.name)}
                onChange={(e) => setEdit({ ...edit, name: e.target.value })}
              />
            </Field>
            {!sets.some(row => row.id === edit.id) && <Field label="默认规则动作" info="前面的规则都未匹配时，执行此动作。">
              <select value={defaultAction(edit)} onChange={event => setEdit(withDefaultAction(edit, event.target.value))}>
                <option value="direct">直连</option><option value="proxy">代理</option>
              </select>
            </Field>}
            <Field label={`${ruleSourceLabel(edit)} URL`} hint="可选">
              <input
                type="url"
                value={String(edit.source || "")}
                onChange={(e) => setEdit({ ...edit, source: e.target.value, ...(e.target.value.trim() === directExceptionSource ? { source_format: "gfwlist-base64" } : {}) })}
              />
            </Field>
            <Field label="规则源格式">
              <select
                value={String(edit.source_format || "json")}
                onChange={(e) =>
                  setEdit({ ...edit, source_format: e.target.value })
                }
              >
                <option value="json">JSON规则集</option>
                <option value="domain-list">域名列表</option>
                <option value="ip-list">IP / CIDR 列表</option>
                <option value="gfwlist-base64">GFWList（Base64 编码）</option>
              </select>
            </Field>
            <Field label="更新间隔（小时）" hint="0 表示关闭自动更新；启用时为 1～168 小时。">
              <NumberInput min={0} max={168} value={edit.auto_update ? Number(edit.interval_hours ?? 24) : 0}
                onChange={e => setEdit({ ...edit, auto_update: Number(e.target.value) !== 0, interval_hours: e.target.value === "" ? "" : Number(e.target.value) || 24 })} />
            </Field>
          </div>
          <div className="modal-actions">
            <Button disabled={readOnly} onClick={() => {
              const preset = templates.find(row => row.id === edit.id);
              setEdit({ ...edit, source: preset?.source ?? "", source_format: preset?.source_format ?? "json", auto_update: preset?.auto_update ?? false, interval_hours: preset?.interval_hours ?? 24 });
            }}>恢复默认</Button>
            <Button onClick={() => setEdit(null)}>取消</Button>
            <Button
              variant="primary"
              disabled={!edit.name || (!!edit.auto_update && (!String(edit.source || "").trim() || !Number.isInteger(edit.interval_hours) || Number(edit.interval_hours) < 1 || Number(edit.interval_hours) > 168))}
              onClick={() => {
                onChange(
                  sets.some((r) => r.id === edit.id)
                    ? sets.map((r) => (r.id === edit.id ? { ...edit, source: String(edit.source || "").trim() } : r))
                    : [...sets, edit],
                  activeID,
                );
                if(!manageSources)setSelected(String(edit.id));
                setEdit(null);
              }}
            >
              保存到草稿
            </Button>
          </div>
        </Modal>
      )}
      {remove && (
        <Confirm
          title="删除规则集"
          message="从草稿移除此规则集；在代理模式中保存并应用后生效。内置和活动规则集不能删除。"
          onClose={() => setRemove(null)}
          onConfirm={() => {
            onChange(
              sets.filter((r) => r.id !== remove || protectedSet(r) || r.id === activeID || r.id === appliedID),
              activeID,
            );
            setRemove(null);
          }}
        />
      )}
      {exceptionEdit && <Modal title="配置直连规则源" onClose={() => setExceptionEdit(null)}>
        <Field label="直连规则源 URL" hint="填写公开的 HTTPS 地址。清单须为 GFWList 格式。">
          <input type="url" value={exceptionEdit.url} onChange={event => setExceptionEdit({ ...exceptionEdit, url: event.target.value })} />
        </Field>
        <Field label="规则源格式">
          <input value="GFWList（Base64 编码）" readOnly />
        </Field>
        <Field label="更新间隔（小时）" info="0 表示手动更新。"><NumberInput min={0} max={168} value={exceptionEdit.hours} onChange={e=>setExceptionEdit({...exceptionEdit,hours:Number(e.target.value)})}/></Field>
        <div className="modal-actions">
          <Button onClick={() => setExceptionEdit({ ...exceptionEdit, url: directExceptionSource })}>恢复默认</Button>
          <Button onClick={() => setExceptionEdit(null)}>取消</Button>
          <Button variant="primary" disabled={!Number.isInteger(exceptionEdit.hours)||exceptionEdit.hours<0||exceptionEdit.hours>168||!/^https:\/\/[^\s]+$/i.test(exceptionEdit.url.trim())} onClick={() => {
            onChange(sets.map(s=>s.id===exceptionEdit.id?{...s,direct_exceptions_source:exceptionEdit.url.trim(),exception_hours:exceptionEdit.hours}:s),activeID);
            setExceptionEdit(null);
          }}>保存到草稿</Button>
        </div>
      </Modal>}
      {updating && (
        <Confirm
          title={`更新${ruleSourceLabel(sets.find(row => row.id === updating) || {})}`}
          message="校验后只更新草稿的订阅数据，保留已有策略。保存分流配置后生效。"
          onClose={() => setUpdating(null)}
          onConfirm={() => {
            void previewUpdate(updating);
            setUpdating(null);
          }}
        />
      )}
    </details>
  );
}

function stableJSON(value: unknown): string {
  return JSON.stringify(value);
}

function importNGRules(text: string, nodes: Node[]) {
  if (text.length > 2 * 1024 * 1024) throw new Error("规则 JSON 最大 2 MiB");
  const parsed = JSON.parse(text);
  const input = Array.isArray(parsed) ? parsed : parsed?.routing?.rules ?? parsed?.rules;
  if (!Array.isArray(input) || !input.length || input.length > 100) throw new Error("需要包含 1～100 条规则的 JSON");
  const rules: Dict[] = [];
  let fallback: string | undefined;
  for (const [index, raw] of input.entries()) {
    const fail = (message: string): never => { throw new Error(`第 ${index + 1} 条：${message}`); };
    if (!raw || typeof raw !== "object" || Array.isArray(raw)) fail("规则格式无效");
    const fields = new Set(["remarks", "enabled", "type", "outboundTag", "domain", "ip", "port", "network", "protocol"]);
    if (Object.keys(raw).some(k => !fields.has(k) && raw[k] != null && raw[k] !== "" && (!Array.isArray(raw[k]) || raw[k].length))) fail("包含暂不支持的匹配条件");
    const tag = raw.outboundTag;
    const fixed = nodes.filter(n => n.enabled && n.id !== "warp" && (n.id === tag || n.name === tag));
    if (!["direct", "proxy", "block"].includes(tag) && fixed.length !== 1) fail("找不到唯一的代理节点");
    const port = String(raw.port || ""), protocol = Array.isArray(raw.protocol) ? raw.protocol.join(",") : String(raw.protocol || "");
    const network = String(raw.network || "tcp,udp");
    if (!["tcp", "udp", "tcp,udp"].includes(network) || (protocol && !Object.hasOwn(applicationProtocols, protocol))) fail("传输或应用协议不受支持");
    if (raw.ip?.length && raw.domain?.length) fail("暂不支持同一行同时限定 IP 和域名");
    const targets: string[] = raw.domain?.length ? raw.domain : raw.ip?.length ? raw.ip : [];
    if (!Array.isArray(targets) || targets.some(t => typeof t !== "string")) fail("目标格式无效");
    if (!targets.length && !protocol && network === "tcp,udp" && (!port || port === "0-65535")) {
      if (index !== input.length - 1 || !["direct", "proxy"].includes(tag)) fail("仅支持末行无条件直连或代理");
      if (raw.enabled !== false) fallback = tag;
      continue;
    }
    const prefixes = targets.map(t => t.startsWith("geoip:") ? "geoip" : t.startsWith("geosite:") ? "geosite" : "");
    if (prefixes.some(t => t !== prefixes[0])) fail("混合 Geo 标签和普通目标请拆成多行");
    const kind = prefixes[0] || (raw.domain?.length ? "domain" : raw.ip?.length ? "ip" : "any");
    rules.push({ ...freshRule(), name: String(raw.remarks || `导入规则 ${index + 1}`), enabled: raw.enabled !== false,
      action: fixed.length === 1 && !["direct", "proxy", "block"].includes(tag) ? "proxy" : tag,
      node_id: !["direct", "proxy", "block"].includes(tag) ? fixed[0].id : "", type: kind,
      targets: prefixes[0] ? targets.map(t => t.slice(kind.length + 1).toLowerCase()) : targets, port, network, protocol });
  }
  return { rules, fallback };
}

function PrivateIPBypassEditor({ set, onClose, onSave }: { set: Dict; onClose: () => void; onSave: (policy: Dict) => void }) {
  const policy = record(set.private_ip_bypass);
  const enabled = policy.mode !== "off";
  const [mode, setMode] = useState(Array.isArray(policy.cidrs) && policy.cidrs.length ? "custom" : "default");
  const [text, setText] = useState<string | undefined>(Array.isArray(policy.cidrs) ? policy.cidrs.join("\n") : undefined);
  const defaults = useResource<Dict>(`/api/rulesets/system-targets?kind=ip&profile=${encodeURIComponent(String(set.profile))}`, 0);
  const defaultText = Array.isArray(defaults.data?.items) ? defaults.data.items.join("\n") : "";
  const ranges = (text ?? defaultText).split(/\s+/).filter(Boolean);
  const invalid = mode === "custom" && (ranges.length < 1 || ranges.length > 100 || ranges.some(cidr => {
    const m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})\/(0|[1-9]\d?)$/.exec(cidr);
    return !m || m.slice(1, 5).some(octet => Number(octet) > 255 || String(Number(octet)) !== octet) || Number(m[5]) > 32;
  }));
  return <Modal title="编辑私网 IP 排除" onClose={onClose}>
    <Field label="网段来源" info="请在规则表的「启用」列控制启停。此处只编辑当前规则集的 IPv4 网段。">
      <select value={mode} onChange={e => setMode(e.target.value)}>
        <option value="default">使用系统默认网段</option><option value="custom">自定义网段</option>
      </select>
    </Field>
    <Field label="IPv4 CIDR（每行一个）">
      <textarea rows={8} value={mode === "default" ? defaultText : text ?? defaultText} readOnly={mode === "default"} onChange={e => setText(e.target.value)} />
    </Field>
    <ErrorLine error={invalid && (text !== undefined || !defaults.loading) ? "请输入 1～100 个有效的 IPv4 CIDR 网段。" : defaults.error} />
    <div className="modal-actions">
      <Button onClick={() => { setMode("default"); setText(undefined); }}>恢复默认</Button>
      <Button onClick={onClose}>取消</Button>
      <Button variant="primary" disabled={invalid} onClick={() => onSave({ mode: enabled ? mode : "off", ...(mode === "custom" ? { cidrs: ranges } : {}) })}>保存到草稿</Button>
    </div>
  </Modal>;
}

function PrivateDomainEditor({ set, onClose, onSave }: { set: Dict; onClose: () => void; onSave: (targets?: string[]) => void }) {
  const defaults = useResource<Dict>("/api/rulesets/system-targets?kind=domain", 0);
  const [text, setText] = useState<string | undefined>(Array.isArray(set.private_domain_targets) ? set.private_domain_targets.join("\n") : undefined);
  const defaultText = Array.isArray(defaults.data?.items) ? defaults.data.items.join("\n") : "";
  const targets = (text ?? defaultText).split(/\r?\n/).map(line => line.trim()).filter(Boolean);
  return <Modal title="编辑私有域名直连" onClose={onClose}>
    <div className="form-grid">
      <div className="routing-rule-target-field"><Field label="域名（每行一个）" info="当前规则集优先直连这些域名。支持普通域名和 domain:、full:、keyword:、regexp: 匹配。启停请使用规则表的启用列。">
        <textarea rows={8} value={text ?? defaultText} disabled={text === undefined && !defaultText} onChange={e => setText(e.target.value)} />
      </Field></div>
    </div>
    <ErrorLine error={defaults.error} />
    <div className="modal-actions">
      <Button onClick={() => setText(undefined)}>恢复默认</Button>
      <Button onClick={onClose}>取消</Button>
      <Button variant="primary" disabled={text !== undefined && (!targets.length || targets.length > 500)} onClick={() => onSave(text === undefined ? undefined : targets)}>保存到草稿</Button>
    </div>
  </Modal>;
}
