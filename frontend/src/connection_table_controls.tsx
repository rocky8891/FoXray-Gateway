import { useEffect, useState } from "react";
import { Search } from "lucide-react";
import { type Dict } from "./api";
import { AdaptiveSearch } from "./adaptive_search";
import { FilterInput, ListFilter, ResetFilters, SortHeading } from "./list_controls";
import { Button, Field, type Column } from "./ui";
import { routingStatus } from "./flow_decision_status";

export type Filter = { text?: string; min?: string; max?: string; rate?: boolean };
export type HistoryTableView = { filters: Record<string, Filter>; sort: { key: string; direction: number } | null };
const numeric = new Set(["upload", "download", "age", "destination_port"]);
const descendingFirst = new Set(["upload", "download", "first_seen", "last_packet"]);
const exact = new Set(["protocol", "state", "routing", "application_protocol"]);
const collator = new Intl.Collator("zh-CN", { numeric: true, sensitivity: "base" });

export function useConnectionTableControls(rows: Dict[], resetKey: string, tableWidthKey: string, history?: { query: string; setQuery: (text: string) => void; view: HistoryTableView; setView: (view: HistoryTableView) => void }) {
  const [localQuery, setLocalQuery] = useState("");
  const [localView, setLocalView] = useState<HistoryTableView>({ filters: {}, sort: null });
  const query = history?.query ?? localQuery;
  const setQuery = history?.setQuery ?? setLocalQuery;
  const view = history?.view ?? localView;
  const setView = history?.setView ?? setLocalView;
  const { filters } = view;
  // History already arrives in last-packet order. Keep the default query free of an extra SQL sort.
  const sort = view.sort ?? (history ? { key: "last_packet", direction: -1 } : { key: "source", direction: 1 });
  const setFilters = (fn: (old: HistoryTableView["filters"]) => HistoryTableView["filters"]) => setView({ ...view, filters: fn(filters) });
  const toggleSort = (key: string) => setView({
    ...view,
    sort: { key, direction: sort.key === key ? -sort.direction : descendingFirst.has(key) ? -1 : 1 },
  });
  const reset = () => { setQuery(""); setView({ filters: {}, sort: null }); };
  useEffect(() => { setLocalQuery(""); setLocalView({ filters: {}, sort: null }); }, [resetKey]);
  const value = (row: Dict, key: string): string | number | null => {
    if (key === "application_protocol") return String(row[key] || "未识别");
    if (key === "interface") return String(row.interface || "未识别");
    if (key === "routing") return routingStatus(row).label;
    if (key === "state") return ["近期有流量", "Active"].includes(String(row.state)) ? "Active" : String(row.state || "");
    if (numeric.has(key)) {
      const v = row[key === "age" ? "observed_seconds" : filters[key]?.rate ? key + "_bps" : key];
      return v == null || !Number.isFinite(Number(v)) ? null : Number(v);
    }
    return String(row[key] || (key === "domain" ? "未观测" : ""));
  };
  const filtered = history ? rows : rows.filter(row => {
    const haystack = [...["source", "destination", "domain", "protocol", "application_protocol", "destination_port", "state", "node_name", "node_id", "interface", "upload", "download", "observed_seconds"].map(key => row[key]), value(row,"interface"), value(row,"routing"), value(row,"state")].join(" ").toLowerCase();
    if (!query.trim().toLowerCase().split(/\s+/).every(term => haystack.includes(term))) return false;
    return Object.entries(filters).every(([key, filter]) => {
      const v = value(row, key);
      if (numeric.has(key)) return (filter.min == null || filter.min === "" || v != null && Number(v) >= Number(filter.min)) && (filter.max == null || filter.max === "" || v != null && Number(v) <= Number(filter.max));
      const text = (filter.text || "").trim().toLowerCase();
      return !text || (exact.has(key) ? String(v).toLowerCase() === text : String(v).toLowerCase().includes(text));
    });
  });
  if (!history) filtered.sort((a, b) => {
    const av = value(a, sort.key), bv = value(b, sort.key);
    if (av == null) return bv == null ? 0 : 1;
    if (bv == null) return -1;
    const compared = typeof av === "number" && typeof bv === "number" ? av - bv : collator.compare(String(av), String(bv));
    return compared * sort.direction || collator.compare(String(a.id), String(b.id));
  });
  const active = !!query || !!view.sort || Object.values(filters).some(f => f.text || f.min || f.max || f.rate);
  const toolbar = <div className="connections-detail-tools">
    <AdaptiveSearch tableWidthKey={tableWidthKey}><Search size={18} /><input aria-label="搜索连接详情" placeholder={history ? "搜索所选时间范围内的全部历史连接" : "搜索源、目标、域名、接口或协议"} value={query} onChange={e => setQuery(e.target.value)} /></AdaptiveSearch>
    <ResetFilters active={active} summary="连接详情排序、搜索和列筛选" onClick={reset} />
  </div>;
  const column = (c: Column<Dict>): Column<Dict> => {
    if (["serial", "actions"].includes(c.key)) return c;
    const f = filters[c.key] || {};
    const set = (patch: Filter) => setFilters(old => ({ ...old, [c.key]: { ...old[c.key], ...patch } }));
    return { ...c, sortDirection: sort.key === c.key ? sort.direction === 1 ? "ascending" : "descending" : "none", heading: <span className="table-heading-tools">
      <SortHeading label={c.label} direction={sort.key === c.key ? sort.direction : undefined} onClick={() => toggleSort(c.key)} />
      <ListFilter label={c.label + "筛选"} column active={!!(f.text || f.min || f.max || f.rate)}>
        {history && ["first_seen", "last_packet"].includes(c.key) ? <>
          <Field label="从"><FilterInput type="datetime-local" value={f.min || ""} onCommit={v => set({ min: v })} /></Field>
          <Field label="至"><FilterInput type="datetime-local" value={f.max || ""} onCommit={v => set({ max: v })} /></Field>
        </> : numeric.has(c.key) ? <>
          {["upload", "download"].includes(c.key) && <Field label="数值依据"><select aria-label={c.label + "数值依据"} value={f.rate ? "rate" : "bytes"} onChange={e => set({rate:e.target.value === "rate"})}><option value="bytes">累计字节</option><option value="rate">每秒速率（B/s）</option></select></Field>}
          <Field label={c.key === "destination_port" ? "最小端口" : c.key === "age" ? "最小时长（秒）" : f.rate ? "最小速率（B/s）" : "最小字节数"}><FilterInput type="number" min="0" aria-label={c.label + "最小值"} value={f.min || ""} onCommit={v => set({min:v})} /></Field>
          <Field label={c.key === "destination_port" ? "最大端口" : "最大值（相同单位）"}><FilterInput type="number" min="0" aria-label={c.label + "最大值"} value={f.max || ""} onCommit={v => set({max:v})} /></Field>
        </> : <Field label={c.label}>{exact.has(c.key) ? <select aria-label={c.label + "筛选值"} value={f.text || ""} onChange={e => set({text:e.target.value})}><option value="">全部</option>{[...new Set(history ? (c.key === "protocol" ? ["TCP", "UDP", "ICMP", "ICMPv6", f.text] : c.key === "application_protocol" ? ["HTTP", "TLS", "QUIC", "BitTorrent", "未识别", f.text] : c.key === "state" ? ["Active", "ESTABLISHED", "Closed", "未知", f.text] : ["代理", "归属未确认", "系统检测", f.text]).filter(Boolean) as string[] : rows.map(r => String(value(r,c.key))))].sort(collator.compare).map(v => <option key={v} value={v}>{v}</option>)}</select> : <FilterInput aria-label={c.label + "筛选值"} placeholder="包含关键词（回车或点完成）" value={f.text || ""} onCommit={v => set({text:v})} />}</Field>}
        <Button onClick={() => setFilters(old => {const next={...old};delete next[c.key];return next})}>清除此列筛选</Button>
      </ListFilter>
    </span> };
  };
  return { rows: filtered, toolbar, active, reset, direction: sort.direction, toggleDirection: () => toggleSort(sort.key), columns: (columns: Column<Dict>[]) => columns.map(column), paginationKey: JSON.stringify({resetKey,query,filters,sort}) };
}
