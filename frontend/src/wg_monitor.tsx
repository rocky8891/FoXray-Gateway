import { hasChanges } from "./settings_save";
import { NumberInput } from "./ui";
import { WireGuardServicePanel } from "./version_panel";
import type { TimeRange } from "./time_range";
import { TrafficPage } from "./traffic";
import { History } from "./views";
import { useEffect, useState } from "react";
import { NetworkPage } from "./network";
import { ModuleHeading } from "./hubs";
import { SaveCard, SettingsSaveProvider } from "./settings_save";
import { Search } from "lucide-react";
import { AdaptiveSearch } from "./adaptive_search";
import { CompactFilters, FilterInput, ListFilter, ResetFilters, SortHeading } from "./list_controls";
import { useRowSelection } from "./resource_controls";
import {
  Button,
  Panel,
  PageHeader,
  Field,
  ErrorLine,
  SettingsSection,
  Table,
  type Column,
  useResource,
} from "./ui";
import { list, record, type Dict, type State, type Node } from "./api";
import type { Act } from "./nodes";
const defaults = {
  enabled: false,
  interval: 60,
  count: 3,
  size: 56,
  timeout: 2,
  peer_targets: {},
};
type PeerICMPRow = {
  id: string;
  name: string;
  enabled: boolean;
  mode: string;
  target: string;
  recognitionError: string;
};
const peerICMPTableKey = "wg-peer-icmp-targets-v2";
const peerICMPFields = [
  { key: "name", label: "接口 / Peer" },
  { key: "enabled", label: "ICMP 延迟检测", options: [["true", "已开启"], ["false", "已关闭"]] },
  { key: "mode", label: "识别方式", options: [["auto", "自动识别"], ["manual", "手动指定"]] },
  { key: "target", label: "对端隧道 IP" },
] as const;
type PeerICMPField = (typeof peerICMPFields)[number]["key"];

function PeerICMPTargets({ interfaces, policy, onChange, onRefresh }: {
  interfaces: Dict[];
  policy: Dict;
  onChange: (targets: Dict) => void;
  onRefresh: () => void;
}) {
  const [query, setQuery] = useState("");
  const [filters, setFilters] = useState<Partial<Record<PeerICMPField, string>>>({});
  const [sort, setSort] = useState<{ key: PeerICMPField; direction: 1 | -1 }>({ key: "name", direction: 1 });
  const [narrow,setNarrow]=useState(()=>innerWidth<700);
  useEffect(()=>{
    const media=matchMedia("(max-width:699px)");
    const update=()=>setNarrow(media.matches);
    media.addEventListener("change",update);
    return ()=>media.removeEventListener("change",update);
  },[]);
  const targets = record(policy.peer_targets);
  const settings = (id: string) => ({ enabled: false, mode: "auto", target: "", recognition_error: "", ...record(targets[id]) });
  const allRows: PeerICMPRow[] = interfaces.flatMap(iface => list(iface.peers).flatMap((peer, index) => {
    if (!peer.public_key) return [];
    const id = `${iface.name}|${peer.public_key}`;
    const cfg = settings(id);
    return [{
      id, name: `${iface.name} · Peer ${index + 1}`, enabled: cfg.enabled === true,
      mode: String(cfg.mode), target: String(cfg.target || ""),
      recognitionError: cfg.enabled === true && cfg.mode === "auto" ? String(cfg.recognition_error || "") : "",
    }];
  }));
  const term = query.trim().toLowerCase();
  const compare = (a: string, b: string) => a.localeCompare(b, "zh-CN", { numeric: true });
  const rows = allRows.filter(row =>
    `${row.name} ${row.target}`.toLowerCase().includes(term) &&
    peerICMPFields.every(({ key }) => String(row[key]).toLowerCase().includes(filters[key]?.trim().toLowerCase() || ""))
  ).sort((a, b) => sort.direction * (compare(String(a[sort.key]), String(b[sort.key])) || compare(a.name, b.name)));
  const selection = useRowSelection(rows, row => row.id);
  const update = (id: string, field: Dict) => onChange({
    ...targets, [id]: { ...settings(id), recognition_error: "", ...field },
  });
  const setFilter = (key: PeerICMPField, value: string) => setFilters(current => ({ ...current, [key]: value }));
  const setEnabled = (enabled: boolean) => {
    const next = { ...targets };
    for (const row of selection.chosen) {
      if (row.enabled !== enabled) next[row.id] = { ...settings(row.id), enabled, recognition_error: "" };
    }
    onChange(next);
  };
  const cells: Record<PeerICMPField, Pick<Column<PeerICMPRow>, "render" | "fixedWidth" | "maxWidth" | "className">> = {
    name: { maxWidth: 8192, render: row => <span title={row.name}>{row.name}</span> },
    enabled: { className: "peer-icmp-toggle", render: row =>
      <span><input type="checkbox" aria-label={`${row.name} ICMP 延迟检测`} checked={row.enabled}
        onChange={e => update(row.id, { enabled: e.target.checked })} /></span> },
    mode: { render: row =>
        <select aria-label={`${row.name} 识别方式`} value={row.mode}
          onChange={e => update(row.id, { mode: e.target.value, target: "" })}>
          <option value="auto">自动识别</option>
          <option value="manual">手动指定</option>
        </select> },
    target: { fixedWidth: narrow ? 114 : 280, className: "peer-icmp-target", render: row => <>
      <input aria-label={`${row.name} 对端隧道 IP`} value={row.target} title={row.recognitionError || row.target || undefined}
        placeholder={row.mode === "auto" ? (row.recognitionError ? "识别失败" : "保存后显示识别结果") : "IPv4 或 IPv6"}
        readOnly={row.mode === "auto"}
        onChange={e => update(row.id, { target: e.target.value })} />
    </> },
  };
  const columns = peerICMPFields.map((field): Column<PeerICMPRow> => {
    const { key, label } = field;
    const direction = sort.key === key ? sort.direction : undefined;
    return {
      key, label: narrow && key==="target"?"隧道 IP":label, ...cells[key],
      sortDirection: direction === 1 ? "ascending" : direction === -1 ? "descending" : undefined,
      heading: <span className="table-heading-tools">
        <SortHeading label={label} direction={direction} onClick={() => setSort({ key, direction: direction === 1 ? -1 : 1 })} />
        <ListFilter label={`${label}筛选`} column active={!!filters[key]}>
          <Field label={label}>
            {"options" in field
              ? <select aria-label={`${label}筛选条件`} value={filters[key] || ""} onChange={e => setFilter(key, e.target.value)}>
                  <option value="">全部</option>
                  {field.options.map(([value, text]) => <option key={value} value={value}>{text}</option>)}
                </select>
              : <FilterInput aria-label={`${label}筛选条件`} placeholder="包含关键词（回车或点完成）" value={filters[key] || ""} onCommit={v => setFilter(key, v)} />}
          </Field>
          <Button onClick={() => setFilter(key, "")}>重置</Button>
        </ListFilter>
      </span>,
    };
  });
  return <section className="wg-probe-target-table peer-icmp-table">
    <CompactFilters label="Peer 筛选"
      before={<>
        <Button onClick={onRefresh}>刷新</Button>
        <Button disabled={!selection.chosen.some(row => !row.enabled)} onClick={() => setEnabled(true)} title="开启所选 Peer 的 ICMP 延迟检测">开启</Button>
        <Button disabled={!selection.chosen.some(row => row.enabled)} onClick={() => setEnabled(false)} title="关闭所选 Peer 的 ICMP 延迟检测">关闭</Button>
      </>}
      reset={<ResetFilters active={!!query || Object.values(filters).some(Boolean) || sort.key !== "name" || sort.direction !== 1}
        selectedCount={selection.chosen.length}
        onClick={() => {
          setQuery("");
          setFilters({});
          setSort({ key: "name", direction: 1 });
          selection.setSelected(new Set());
        }} />}>
      <AdaptiveSearch tableWidthKey={peerICMPTableKey}>
        <Search size={16} />
        <input aria-label="搜索 Peer" placeholder="查询接口、Peer 或隧道 IP" value={query} onChange={e => setQuery(e.target.value)} />
      </AdaptiveSearch>
    </CompactFilters>
    <Table columnSizingKey={peerICMPTableKey} keepHeaders rows={rows} rowKey={row => row.id}
      total={allRows.length} selectedCount={selection.chosen.length}
      paginationResetKey={JSON.stringify([query, filters, sort])}
      columns={[selection.column, { key: "serial", label: "序号", render: (_, index) => index + 1 }, ...columns]} />
  </section>;
}
export function WireGuardSettings({ act }: { act: Act }) {
  const r = useResource<Dict>("/api/wireguard/monitor-policy", 10000),
    wg = useResource<Dict>("/api/network/wireguard", 10000);
  const [draft, setDraft] = useState<Dict | null>(null);
  const p: Dict = draft || r.data || defaults;
  const set = (k: string, v: unknown) => setDraft({ ...p, [k]: v });
  return (
    <div className="module-service-settings wireguard-service-settings">
    <SettingsSaveProvider expected={1}>
      <WireGuardServicePanel act={act} />
      <Panel className="compact-settings-card">
        <PageHeader
          title="ICMP 探测"
          description="每个 Peer 可单独开启延迟检测，目标为其对端隧道 IP。自动识别需要唯一候选。Peer 状态探测在接口编辑中独立配置。"
        />
        <ErrorLine error={r.error || wg.error} />
        <SettingsSection>
          <label className="check">
            <input
              type="checkbox"
              checked={!!p.enabled}
              onChange={(e) => set("enabled", e.target.checked)}
            />
            启用 WireGuard ICMP 探测
          </label>
          <div className="form-grid wg-probe-intervals">
            {[
              ["interval", "探测间隔（秒）", 10, 3600],
              ["count", "每轮包数", 1, 10],
              ["size", "包大小（字节）", 0, 1400],
              ["timeout", "每包超时（秒）", 1, 5],
            ].map(([k, l, min, max]) => (
              <Field key={String(k)} label={String(l)}>
                <NumberInput
                  type="number"
                  min={Number(min)}
                  max={Number(max)}
                  value={Number(p[String(k)])}
                  onChange={(e) => set(String(k), Number(e.target.value))}
                />
              </Field>
            ))}
          </div>
          <PeerICMPTargets
            interfaces={list(wg.data?.items)}
            policy={p}
            onChange={targets => set("peer_targets", targets)}
            onRefresh={() => { void Promise.all([wg.refresh(), r.refresh()]); }}
          />
        </SettingsSection>
        <SaveCard
 dirty={hasChanges(draft,r.data || defaults)}
          title="WireGuard ICMP"
          defaults={() => setDraft(structuredClone(defaults))}
          discard={() => setDraft(null)}
          save={async () => {
            const ok = await act("/api/wireguard/monitor-policy", p);
            if (ok) {
              await r.refresh();
              setDraft(null);
            }
            return ok;
          }}
        />
      </Panel>
    </SettingsSaveProvider>
    </div>
  );
}
export function WireGuardHub({ act }: { act: Act }) {
  const [tab, setTab] = useState(() =>
    localStorage.getItem("foxray.wireguard.tab") === "settings" ? "settings" : "interfaces",
  );
  return (
    <div className="module-page">
      <ModuleHeading
        title="WireGuard"
        description="独立管理多个 VPN 接口"
        tabs={[
          ["interfaces", "接口"],
          ["settings", "设置"],
        ]}
        value={tab}
        onChange={(value) => {
          localStorage.setItem("foxray.wireguard.tab", value);
          setTab(value);
        }}
      />
      {tab === "settings" ? (
        <WireGuardSettings act={act} />
      ) : (
        <NetworkPage kind="wireguard" act={act} />
      )}
    </div>
  );
}
export function WireGuardMonitor({
  state,
  act,
  view,
  range,
  viewControl,
}: {
  state: State;
  act: Act;
  view: string;
  range: TimeRange;
  viewControl?: React.ReactNode;
}) {
  const wg = useResource<Dict>("/api/network/wireguard", 10000);
  const policy = useResource<Dict>("/api/wireguard/monitor-policy", 10000);
  const nodes: Node[] = list(wg.data?.items).map((r) => ({
    id: "wg:" + r.name,
    name: String(r.name),
    protocol: "wireguard",
    source: "WireGuard",
    native: false,
    enabled: r.active === true,
    priority: 0,
    active: false,
    status: r.active ? "运行中" : "已停止",
    metrics: {},
    score: {
      id: "wg:" + r.name,
      score: null,
      eligible: false,
      complete: false,
      basis: [],
      selected: [],
      caps: {},
      missing: [],
      reason: "",
      latency_average_ms: 0,
      latency_average_samples: 0,
    },
  }));
  const scoped = { ...state, nodes };
  return (
    <>
      <ErrorLine error={wg.error || policy.error} />
      {view === "traffic" ? (
        <TrafficPage
          state={scoped}
          act={act}
          module="wireguard"
          viewControl={viewControl}
          range={range}
        />
      ) : (
        <>
          <History
            act={act}
            state={scoped}
            module="wireguard"
            range={range}
            viewControl={viewControl}
            wireGuardPeers={Object.fromEntries(list(wg.data?.items).map(row => [`wg:${row.name}`, list(row.peers)]))}
            wireGuardICMP={policy.data || undefined}
          />
        </>
      )}
    </>
  );
}
