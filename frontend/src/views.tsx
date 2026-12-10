import { DNSDiagnostic } from "./dns_diagnostic";
import { reconcileConfigDraft } from "./config_draft";
import { ModuleHeading } from "./hubs";
import { DNSManager } from "./dns_manager";
import { openProxyRouting } from "./proxy_navigation";
import { ProxySplitIcon, ProxyDirectIcon } from "./requirement_icons";
import { compareMonitorLatency, compareRecentWireGuard, validMonitorLatency } from "./monitor_latency_order";
import { LogDetailHeading } from "./log_detail_heading";
import { HomeHeaderToggleIcon } from "./home_header";
import { AdaptiveSearch } from "./adaptive_search";
import { Search } from "lucide-react";
import { ProductIcon } from "./product_icons";
import { DEFAULT_DIRECT_DNS, DEFAULT_PROXY_DNS } from "./xray_observation_policy";
import { ListFilter, ResetFilters, SortHeading } from "./list_controls";
import { MarkAllReadButton, ReadBadge, logReadKeys, switchReadKeys, useReadState } from "./read_state";
import { hasChanges } from "./settings_save";
import { ExportButton, PaginatedCards } from "./resource_controls";
import { NodeManagementIcon } from "./requirement_icons";
import { TrueLatencyIcon } from "./requirement_icons";
import { useMonitorSections } from "./monitor_sections";
import { CaptureExclusionsEditor, VPNExclusionsEditor } from "./vpn_exclusions";
import {
  useDiagnosticRunner,
  DiagnosticProgress,
  DiagnosticReport,
  diagnosticDisplayMessage,
} from "./diagnostic_result";
import { LogRetentionSettings } from "./log_settings";
import { NumberInput } from "./ui";
import { labelIcon } from "./ui_icons";
import { VersionPanel, versionLabel } from "./version_panel";
import { GlobalPreferencesCards } from "./monitoring_settings";
import { useTimeRange, TimeRangeControl, type TimeRange } from "./time_range";
import { TimeAxisTick, timeTicks, formatAxisTime } from "./chart_layout";
import { ModuleSettings } from "./modules";
import type { OperationNotice } from "./task_center";
import { explicitRoutingSets, RuleSetsEditor } from "./custom_rules";
import { SaveCard, SettingsSaveProvider } from "./settings_save";
import {
  AlignedAxisTick,
  CHART_AXIS_WIDTH,
  CHART_MARGIN,
} from "./chart_layout";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import {
  LineChart,
  Line,
  CartesianGrid,
  XAxis,
  YAxis,
  Tooltip,
  Legend,
  ResponsiveContainer,
} from "recharts";
import {
  RefreshCw,
  Activity,
  Timer,
  Radio,
  CircleCheck,
  CircleMinus,
} from "lucide-react";
import {
  api,
  errorMessage,
  list,
  record,
  text,
  timestamp,
  type Config,
  type Dict,
  type Node,
  type Operation,
  type Plan,
  type State,
} from "./api";
import {
  Button,
  AddressInput,
  Confirm,
  Empty,
  ErrorLine,
  Field,
  JsonDetails,
  Modal,
  PageHeader,
  SettingsSection,
  SettingInfo,
  Panel,
  Table,
  useResource,
  type Column,
} from "./ui";
import {
  filterDefaults,
  filterNodes,
  FilterBar,
  type Act,
  type Filters,
} from "./nodes";
const recentLatencyFormat = new Intl.NumberFormat("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2, useGrouping: false });

function RecentDots({ rows, kind }: { rows: Dict[]; kind: string }) {
  const ref = useRef<HTMLDivElement>(null);
  const [capacity, setCapacity] = useState(0);
  useLayoutEffect(() => {
    const element = ref.current;
    if (!element) return;
    const measure = () => {
      const style = getComputedStyle(element);
      const size = parseFloat(style.getPropertyValue("--dot-width")) || 10;
      const gap = parseFloat(style.columnGap) || 2;
      setCapacity(
        Math.max(
          0,
          Math.floor((element.clientWidth + gap) / (size + gap)),
        ),
      );
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => observer.disconnect();
  }, []);
  return (
    <div ref={ref} className="dots" style={{ marginInlineEnd: CHART_MARGIN.right }} aria-label="最近检测记录">
      {(capacity ? rows.slice(-capacity) : []).map((r, i) => (
        <span
          key={String(r.time) + "-" + i}
          className={
            "dot " +
            ((
              kind === "https"
                ? r.ok
                : r.latency != null && Number(r.latency) >= 0
            )
              ? ""
              : "bad")
          }
          title={timestamp(r.time) + " · " + (validMonitorLatency(r.latency) ? recentLatencyFormat.format(r.latency) + " ms" : "检测失败")}
        />
      ))}
    </div>
  );
}
export function History({
  state,
  act,
  module: selectedModule,
  range,
  viewControl,
  wireGuardPeers,
  wireGuardICMP,
}: {
  state: State;
  act: Act;
  module?: string;
  range?: TimeRange;
  viewControl?: React.ReactNode;
  wireGuardPeers?: Record<string, Dict[]>;
  wireGuardICMP?: Dict;
}) {
  const module =
    selectedModule ||
    (state.nodes.some((n) => n.id === "warp") ? "warp" : "xray");
  const isWarp = module === "warp",
    isWireGuard = module === "wireguard";
  const localRange = useTimeRange();
  const timeRange = range || localRange;
  const [filters, setFilters] = useState<Filters>({
      ...filterDefaults,
      sort: module !== "xray" ? "latency" : filterDefaults.sort,
      direction: isWireGuard ? 1 : filterDefaults.direction,
      status: module !== "xray" ? "all" : "enabled",
    }),
    [selectedKind, setKind] = useState("https"),
    [target, setTarget] = useState("all"),
    [peerTarget, setPeerTarget] = useState("all");
  const kind = isWireGuard ? "icmp" : selectedKind;

  const query =
    "/api/latency-history?module=" +
    module +
    "&kind=" +
    (kind === "https" ? "https" : "icmp") +
    (!isWireGuard && target !== "all" ? "&node=" + encodeURIComponent(target) : "");
  const { data, error, refresh } = useResource<{
    series: Record<string, Dict[]>;
    start: number;
    end: number;
  }>(query + "&" + timeRange.query, 10000);
  const recent = useResource<{ series: Record<string, Dict[]> }>(query + "&recent=1", 10000);
  const series = data?.series || {};
  const recentSeries = recent.data?.series || {};
  const peerGroups = new Map<string, string>();
  const peerLabels = new Map<string, string>();
  const wireGuardSeries: Node[] = [];
  if (isWireGuard) {
    for (const iface of state.nodes) {
      const peers = wireGuardPeers?.[iface.id] || [];
      const ids = new Set([...Object.keys(series), ...Object.keys(recentSeries)].filter(id => id.startsWith(iface.id + "|") && id.endsWith("|icmp")));
      for (const peer of peers) {
        const key = String(peer.public_key || "");
        if (!key) continue;
        const probe = record(record(wireGuardICMP?.peer_targets)[`${iface.id.slice(3)}|${key}`]);
        const address = String(probe.target || "");
        ids.add(`${iface.id}|${key}|${address}|icmp`);
      }
      for (const id of ids) {
        const [, key, address] = id.split("|");
        if (!key) continue;
        const index = peers.findIndex(peer => peer.public_key === key);
        const peer = peers[index];
        const probe = record(record(wireGuardICMP?.peer_targets)[`${iface.id.slice(3)}|${key}`]);
        const current = String(probe.target || "");
        const group = `${iface.id}|${key}`;
        const label = index >= 0 ? `Peer ${index + 1}` : `历史 Peer ${key.slice(0, 8)}`;
        peerGroups.set(id, group);
        peerLabels.set(group, `${iface.name} · ${label}`);
        wireGuardSeries.push({
          ...iface, id,
          name: `${iface.name} · ${label}${address ? ` · ${address}` : ""}`,
          enabled: wireGuardICMP?.enabled === true && iface.enabled && !!peer && peer.disabled !== true && probe.enabled === true && address === current,
        });
      }
    }
  }
  const filterState =
    isWireGuard
      ? {
          ...state,
          nodes: wireGuardSeries.map((n) => {
            const latency = series[n.id]?.at(-1)?.latency;
            return {
              ...n,
              metrics: {
                ...n.metrics,
                latency_ms:
                  typeof latency === "number" && Number.isFinite(latency) ? latency : null,
              },
            };
          }),
        }
      : state;
  const nodes = filterNodes(filterState, filters).filter(
    (n) => (target === "all" || n.id === target || (isWireGuard && n.id.startsWith(target + "|"))) &&
      (peerTarget === "all" || peerGroups.get(n.id) === peerTarget),
  );
  const usesMonitorLatencyOrder = filters.sort === "latency" && (isWireGuard || kind === "https");
  if (usesMonitorLatencyOrder) {
    nodes.sort((a, b) => compareMonitorLatency(a, b, filters.direction));
  }
  const recentNodes = isWireGuard
    ? nodes.map((node) => {
        const sample = recentSeries[node.id]?.at(-1);
        const latency = sample ? (validMonitorLatency(sample.latency) ? sample.latency : -1) : null;
        return { ...node, metrics: { ...node.metrics, latency_ms: latency } };
      }).sort(compareRecentWireGuard)
    : nodes;
  const legendOrder = new Map(nodes.map((node, index) => [node.id, index]));
  const domain: [number, number] = [
    Number(data?.start || Date.now() / 1000 - 86400),
    Number(data?.end || Date.now() / 1000),
  ];
  const chart = nodes
    .flatMap((n) => data?.series[n.id] || [])
    .map((r) => ({ time: r.time }))
    .sort((a, b) => Number(a.time) - Number(b.time));
  const colors = [
    "#00c99a",
    "#8b87ff",
    "#f6b65a",
    "#62b9ff",
    "#f082a9",
    "#bd99ec",
    "#9cc956",
    "#e2906d",
    "#38c5cd",
    "#da83cb",
  ];
  const layout = useMonitorSections(module, "latency", act, {
    trend: {
      kind: "line",
      title: kind === "https" ? "真连接延迟" : "ICMP 延迟",
      series: nodes.map((node) => node.name),
      colors,
    },
  });
  return (
    <>
      <Panel className="latency-controls">
        <PageHeader
          actions={layout.control}
          title="延迟监控"
          titleControl={viewControl}
          icon={<Activity size={20} />}
          tone="blue"
          description={isWireGuard
            ? "排序控件调整曲线图例。最近检测按有效延迟升序排列，检测失败与待检测随后，未启用排最后。"
            : "最近检测显示最新记录，时间范围用于历史曲线。"}
        />
        <FilterBar
          state={state}
          value={filters}
          onChange={setFilters}
          sortOptions={
            module !== "xray"
              ? [
                  ["latency", isWireGuard ? "ICMP 延迟" : "真连接延迟"],
                  ["name", "名称"],
                ]
              : undefined
          }
          monitor
          interfaceMode={isWireGuard}
          rangeControl={<TimeRangeControl range={timeRange} />}
          refreshControl={
            <Button onClick={() => { void refresh(); void recent.refresh(); }}>
              <RefreshCw size={14} /> 刷新
            </Button>
          }
          toolbar={
            <>
              {" "}
              <ResetFilters
                active={
                  !!filters.query ||
                  filters.group !== "all" ||
                  filters.protocol !== "all" ||
                  filters.status !== (module === "xray" ? "enabled" : "all") ||
                  target !== "all" ||
                  peerTarget !== "all" ||
                  timeRange.isChanged
                }
                summary={[
                  filters.query && `搜索：${filters.query}`,
                  `分组：${filters.group}`,
                  `协议：${filters.protocol}`,
                  `状态：${filters.status}`,
                  timeRange.label,
                ]
                  .filter(Boolean)
                  .join(" · ")}
                onClick={() => {
                  setFilters({
                    ...filterDefaults,
                    status: module !== "xray" ? "all" : "enabled",
                    sort: module !== "xray" ? "latency" : filterDefaults.sort,
                    direction: isWireGuard ? 1 : filterDefaults.direction,
                  });
                  setTarget("all");
                  setPeerTarget("all");
                  timeRange.reset();
                }}
              />
            </>
          }
        >
          <Field label={isWireGuard ? "接口" : "节点"}>
            <select value={target} onChange={(e) => { setTarget(e.target.value); setPeerTarget("all"); }}>
              <option value="all">
                {isWireGuard ? "全部接口" : "全部节点"}
              </option>
              {(isWireGuard ? state.nodes : filterNodes(filterState, filters)).map((n) => (
                <option key={n.id} value={n.id}>
                  {n.name}
                </option>
              ))}
            </select>
          </Field>
          {isWireGuard && <Field label="Peer">
            <select value={peerTarget} onChange={e => setPeerTarget(e.target.value)}>
              <option value="all">全部 Peer</option>
              {[...peerLabels].filter(([id]) => target === "all" || id.startsWith(target + "|")).map(([id, name]) => (
                <option key={id} value={id}>{name}</option>
              ))}
            </select>
          </Field>}
          {!isWireGuard && <Field label="指标">
            <select value={kind} onChange={(e) => setKind(e.target.value)}>
              <option value="https">真连接延迟</option>
              {!isWarp && <option value="icmp">ICMP 延迟</option>}
            </select>
          </Field>}
        </FilterBar>

        <ErrorLine error={error} />
      </Panel>
      {layout.render({
        trend: (
          <Panel className="monitor-chart-card">
            <PageHeader
              title={kind === "https" ? "真连接延迟" : "ICMP 延迟"}
              icon={
                kind === "https" ? (
                  <TrueLatencyIcon size={20} />
                ) : (
                  <Radio size={20} />
                )
              }
              tone={kind === "https" ? "blue" : "purple"}
              titleExtra={
                <div className="inline-metrics chart-inline-stats">
                  <span>
                    <NodeManagementIcon size={14} className="traffic-total" />
                    {isWireGuard ? "有记录的曲线" : "可读取节点"}{" "}
                    <strong>
                      {
                        nodes.filter(
                          (n) => (data?.series[n.id] || []).length > 0,
                        ).length
                      }{" "}
                      / {nodes.length}
                    </strong>
                  </span>
                </div>
              }
              description="延迟检测失败保留断点，不连线伪造数据"
            />
            {chart.length ? (
              <div className="large-chart">
                <ResponsiveContainer width="100%" height="100%">
                  <LineChart data={chart} margin={CHART_MARGIN}>
                    <CartesianGrid stroke="var(--line)" vertical={false} />
                    <XAxis
                      type="number"
                      dataKey="time"
                      domain={domain}
                      ticks={timeTicks(domain)}
                      interval={0}
                      tickFormatter={formatAxisTime}
                      allowDataOverflow={true}
                      tick={<TimeAxisTick />}
                      tickMargin={6}
                      height={28}
                    />
                    <YAxis
                      tick={<AlignedAxisTick format={(v) => v + " ms"} />}
                      width={CHART_AXIS_WIDTH}
                      domain={[0, "auto"]}
                      stroke="var(--muted)"
                    />
                    <Tooltip
                      labelFormatter={(v) => timestamp(v)}
                      contentStyle={{
                        background: "var(--card)",
                        border: "1px solid var(--line)",
                        borderRadius: "var(--radius)",
                      }}
                    />
                    <Legend itemSorter={isWireGuard || usesMonitorLatencyOrder
                      ? (item) => legendOrder.get(String(item.dataKey)) ?? nodes.length
                      : "value"} />
                    {nodes.map((n, i) => (
                      <Line
                        key={n.id}
                        data={(data?.series[n.id] || []).map((r) => ({
                          time: r.time,
                          [n.id]:
                            r.latency != null && Number(r.latency) >= 0
                              ? r.latency
                              : null,
                        }))}
                        name={n.name}
                        dataKey={n.id}
                        stroke={colors[i % colors.length]}
                        strokeWidth={1.6}
                        dot={false}
                        connectNulls={false}
                        isAnimationActive={false}
                      />
                    ))}
                  </LineChart>
                </ResponsiveContainer>
              </div>
            ) : (
              <Empty>所选时间范围暂无检测记录</Empty>
            )}
          </Panel>
        ),
        recent: (
          <Panel className="monitor-chart-card">
            <h3 className="metric-heading tone-blue">
              <Timer size={20} />
              最近检测
            </h3>
            <ErrorLine error={recent.error} />
            <PaginatedCards
              className="recent-node-list"
              resetKey={(isWireGuard ? nodes.map((n) => n.id).sort() : nodes.map((n) => n.id)).join(",")}
            >
              {recentNodes.map((n) => {
                const rows = recentSeries[n.id] || [];
                const status = isWireGuard
                  ? !n.enabled ? (rows.length ? "历史目标" : "未启用")
                    : !rows.length ? "待检测"
                      : validMonitorLatency(n.metrics.latency_ms) ? "可达" : "未取得有效延迟"
                  : n.enabled ? "已启用" : "已停用";
                return (
                  <div className="recent-row" key={n.id}>
                    <span className="ellipsis" title={n.name}>
                      {n.name}
                    </span>
                    <span
                      className={
                        "state-label " + (n.enabled ? "accent" : "muted")
                      }
                      title={status}
                    >
                      {n.enabled ? (
                        <CircleCheck size={16} aria-label={status} />
                      ) : (
                        <CircleMinus size={16} aria-label={status} />
                      )}
                    </span>
                    {isWireGuard && !rows.length
                      ? <small className="muted">{status}</small>
                      : <RecentDots rows={rows} kind={kind} />}
                  </div>
                );
              })}
            </PaginatedCards>
            {!nodes.length && <Empty />}
          </Panel>
        ),
      })}
    </>
  );
}
type LogValues<T> = Record<string, (row: T) => string | number>;

function useLogTable<T>(source: T[], values: LogValues<T>, defaultSort: string) {
  const [query, setQuery] = useState("");
  const [filters, setFilters] = useState<Record<string, string>>({});
  const [sort, setSort] = useState({ key: defaultSort, direction: -1 });
  const term = query.trim().toLocaleLowerCase();
  const rows = source.filter(row =>
    (!term || Object.values(values).some(value => String(value(row)).toLocaleLowerCase().includes(term))) &&
    Object.entries(filters).every(([key, choice]) => !choice || String(values[key](row)) === choice),
  ).sort((a, b) => {
    const x = values[sort.key](a), y = values[sort.key](b);
    return sort.direction * (typeof x === "number" && typeof y === "number" ? x - y : String(x).localeCompare(String(y), "zh-CN", { numeric: true }));
  });
  const columns = (items: Column<T>[], filterKeys: string[]) => items.map(column => {
    const key = column.key;
    if (!values[key]) return column;
    const direction = sort.key === key ? sort.direction : undefined;
    const choices = filterKeys.includes(key) ? [...new Set(source.map(row => String(values[key](row))))].filter(Boolean).sort() : [];
    return {
      ...column,
      sortDirection: direction === 1 ? "ascending" as const : direction === -1 ? "descending" as const : undefined,
      heading: <span className="table-heading-tools">
        <SortHeading label={column.label} direction={direction} onClick={() => setSort({ key, direction: direction === 1 ? -1 : 1 })} />
        {column.heading}
        {filterKeys.includes(key) && <ListFilter label={column.label + "筛选"} column active={!!filters[key]}>
          <Field label={column.label}>
            <select aria-label={column.label + "筛选选项"} value={filters[key] || ""} onChange={event => setFilters({ ...filters, [key]: event.target.value })}>
              <option value="">全部</option>
              {filters[key] && !choices.includes(filters[key]) && <option value={filters[key]}>{filters[key]}</option>}
              {choices.map(choice => <option key={choice} value={choice}>{choice}</option>)}
            </select>
          </Field>
          <Button onClick={() => setFilters({ ...filters, [key]: "" })}>重置</Button>
        </ListFilter>}
      </span>,
    };
  });
  const tools = (widthKey: string, name: string, exportColumns: [string, (row: T) => unknown][], resetExtra?: () => void) => <>
    <AdaptiveSearch tableWidthKey={widthKey}>
      <Search size={15} />
      <input aria-label="搜索日志" placeholder="搜索当前已加载的日志" value={query} onChange={event => setQuery(event.target.value)} />
    </AdaptiveSearch>
    <ResetFilters active={!!term || Object.values(filters).some(Boolean)} onClick={() => { setQuery(""); setFilters({}); setSort({ key: defaultSort, direction: -1 }); resetExtra?.(); }} />
    <ExportButton name={name} rows={rows} columns={exportColumns} />
  </>;
  return { rows, columns, tools };
}

export function Operations({
  kind = "",
  title = "操作日志",
}: {
  kind?: string;
  title?: string;
}) {
  const { isLogRead: isWithinReadState, markRead, markAllLogsRead } = useReadState();
  const [before, setBefore] = useState(""),
    [archive, setArchive] = useState<Operation[]>([]),
    [detail, setDetail] = useState<Dict | null>(null),
    [failure, setFailure] = useState("");
  const { data, error, refresh } = useResource<{
    items: Operation[];
    next: string;
  }>(
    (kind === "probe" ? "/api/detection-logs" : "/api/operations") +
      (before ? "?before=" + encodeURIComponent(before) : ""),
    10000,
  );
  useEffect(() => {
    if (data?.items && before)
      setArchive((old) => [
        ...new Map([...old, ...data.items].map((r) => [r.id, r])).values(),
      ]);
  }, [before, data]);
  const rows = [
    ...new Map(
      [...(before ? archive : []), ...(data?.items || [])].map((r) => [
        r.id,
        r,
      ]),
    ).values(),
  ];
  const widthKey = `logs-${kind || "operations"}`;
  const logScope = () => kind === "probe" ? "probes" : "operations";
  const isLogRead = (row: Operation) => isWithinReadState(logScope(), row.time, logReadKeys(row));
  const read = (row: Operation) => isLogRead(row) ? "已读" : "未读";
  const status = (row: Operation) => row.status === "partial" ? "部分成功" : row.status === "error" ? "失败" : "成功";
  const table = useLogTable(rows, { time: row => row.time, message: diagnosticDisplayMessage, read, status }, "time");
  return (
    <Panel className="log-table-panel">
      <PageHeader
        title={title}
        description="UI操作日志自动标为已读；其他日志查看详情后标为已读。阅读状态保存在当前浏览器，日志仍按服务器保留周期清理。"
        actions={<>
          <Button onClick={() => void refresh()}>刷新</Button>
          {table.tools(widthKey, title, [["时间", row => timestamp(row.time)], ["类型", row => row.action], ["操作内容", row => row.message], ["阅读状态", read], ["结果", status]])}
          <MarkAllReadButton disabled={!rows.some(r => !isLogRead(r))} onClick={() => markAllLogsRead(rows, logScope, r => r.time, logReadKeys)} />
        </>}
      />
      <ErrorLine error={error || failure} />
      <Table
        columnSizingKey={widthKey}
        footerActions={
          data?.next && (
            <Button
              onClick={() => {
                setArchive(rows);
                setBefore(data.next);
              }}
            >
              加载更早记录
            </Button>
          )
        }
        rows={table.rows}
        rowKey={(r) => r.id}
        columns={table.columns([
          { key: "serial", label: "序号", render: (_, i) => i + 1 },
          {
            key: "time",
            label: "时间 / 类型",
            render: (r) => (
              <>
                {timestamp(r.time)}
                <small>{r.action}</small>
              </>
            ),
          },
          { key: "message", label: "操作内容", width: "50%", render: (r) => r.message },
          { key: "read", label: "阅读状态", render: (r) => <ReadBadge read={isLogRead(r)} /> },
          {
            key: "status",
            label: "结果",
            render: (r) => (
              <span
                className={
                  r.status === "partial"
                    ? "fair"
                    : r.status === "error"
                      ? "poor"
                      : "accent"
                }
              >
                {r.status === "partial"
                  ? "部分成功"
                  : r.status === "error"
                    ? "失败"
                    : "成功"}
              </span>
            ),
          },
          {
            key: "details",
            label: "详情",
            className: "log-details-column",
            render: (r) => (
              <Button
                size="compact"
                iconOnly
                title="查看日志"
                ariaLabel="查看日志"
                onClick={() => {
                  void api<Dict>("/api/operations/" + encodeURIComponent(r.id))
                    .then((data) => { setDetail(data); markRead(logReadKeys(r)); })
                    .catch((e) => setFailure(errorMessage(e)));
                }}
              >
                {labelIcon("查看日志", 18)}
              </Button>
            ),
          },
        ], ["read", "status"])}
      />
      {detail && (
        <Modal
          title="操作日志详情"
          className="log-detail-modal"
          inlineCopy
          copyText={JSON.stringify(detail, null, 2)}
          onClose={() => setDetail(null)}
          wide
        >
          <LogDetailHeading title={text(detail.message)} copyText={JSON.stringify(detail, null, 2)} />
          <p>
            {timestamp(detail.time)} · {text(detail.action)}
          </p>
          <JsonDetails data={detail.details} copyData={detail} />
        </Modal>
      )}
    </Panel>
  );
}
export function Switches() {
  const { isLogRead: isWithinReadState, markRead, markAllLogsRead } = useReadState();
  const [detail, setDetail] = useState<Dict | null>(null);
  const { data, error, refresh } = useResource<{ items: Dict[] }>(
    "/api/switches",
    5000,
  );
  const isLogRead = (row: Dict) => isWithinReadState("switches", row.time, switchReadKeys(row));
  const read = (row: Dict) => isLogRead(row) ? "已读" : "未读";
  const method = (row: Dict) => row.method === "auto" ? "自动" : "手动";
  const status = (row: Dict) => row.status === "success" ? "成功" : "失败";
  const table = useLogTable(data?.items || [], { t: row => Number(row.time), method, source: row => text(row.source), target: row => text(row.target), duration: row => Number(row.duration) || 0, error: row => text(row.error), read, status }, "t");
  return (
    <Panel className="log-table-panel">
      <PageHeader
        title="切换日志"
        description="记录最近 500 次出口切换，含自动／手动与失败原因；保存于服务器"
        actions={<>
          <Button onClick={() => void refresh()}>刷新</Button>
          {table.tools("logs-switches", "切换日志", [["时间", row => timestamp(row.time)], ["方式", method], ["原出口", row => row.source], ["目标出口", row => row.target], ["耗时（秒）", row => row.duration], ["原因", row => row.error], ["阅读状态", read], ["结果", status]])}
          <MarkAllReadButton disabled={!(data?.items || []).some(r => !isLogRead(r))} onClick={() => markAllLogsRead(data?.items || [], () => "switches", r => r.time, switchReadKeys)} />
        </>}
      />
      <ErrorLine error={error} />
      <Table
        columnSizingKey="logs-switches"
        rows={table.rows}
        rowKey={(r) => String(r.time) + String(r.target)}
        columns={table.columns([
          { key: "i", label: "序号", render: (_, i) => i + 1 },
          { key: "t", label: "时间", render: (r) => timestamp(r.time) },
          {
            key: "method",
            label: "方式",
            render: (r) => (r.method === "auto" ? "自动" : "手动"),
          },
          { key: "source", label: "原出口", render: (r) => text(r.source) },
          { key: "target", label: "目标出口", render: (r) => text(r.target) },
          {
            key: "duration",
            label: "耗时",
            render: (r) => text(r.duration) + " 秒",
          },
          { key: "error", label: "原因", render: (r) => text(r.error) },
          { key: "read", label: "阅读状态", render: (r) => <ReadBadge read={isLogRead(r)} /> },
          { key: "status", label: "结果", render: (r) => (r.status === "success" ? "成功" : "失败") },
          { key: "details", label: "详情", render: (r) => <Button iconOnly title="查看日志" ariaLabel="查看日志" onClick={() => { setDetail(r); markRead(switchReadKeys(r)); }}>{labelIcon("查看日志", 18)}</Button> },
        ], ["method", "read", "status"])}
      />
      {detail && <Modal title="切换日志详情" className="log-detail-modal" inlineCopy copyText={JSON.stringify(detail, null, 2)} onClose={() => setDetail(null)}>
        <LogDetailHeading title={detail.status === "success" ? "出口切换成功" : "出口切换失败"} copyText={JSON.stringify(detail, null, 2)} />
        <p>{timestamp(detail.time)} · {detail.method === "auto" ? "自动" : "手动"} · {detail.status === "success" ? "成功" : "失败"}</p>
        <p>原出口：{text(detail.source)}</p>
        <p>目标出口：{text(detail.target)}</p>
        <p>耗时：{text(detail.duration)} 秒</p>
        <p>原因：{text(detail.error)}</p>
      </Modal>}
    </Panel>
  );
}
export function ServiceCard({
  service,
  data,
  act,
  scope = "all",
  flat = false,
  hideHeader = false,
}: {
  service: "warp" | "xray";
  data: Dict;
  act: Act;
  scope?: "all" | "service";
  flat?: boolean;
  hideHeader?: boolean;
}) {
  const [confirm, setConfirm] = useState("");
  const tasks = useResource<{ tasks: Dict[] }>("/api/tasks", 2000);
  const busy = tasks.data?.tasks.some(
    (t) => t.status === "running" && String(t.group).startsWith("service."),
  );
  const unavailable = (action: string) =>
    !!busy ||
    ["unknown", "activating", "deactivating", "reloading"].includes(
      String(data.state),
    ) ||
    (action === "start" && data.state === "active") ||
    (["stop", "restart"].includes(action) && data.state !== "active") ||
    (action === "enable" && !!data.autostart) ||
    (action === "disable" && !data.autostart) ||
    (action === "connect" &&
      (data.state !== "active" || !!record(data.tunnel).connected)) ||
    (action === "disconnect" &&
      (data.state !== "active" || !record(data.tunnel).connected)) ||
    (action === "upgrade" &&
      (!data.update_available || !!data.proxy_enabled)) ||
    (action === "rollback" &&
      (!data.rollback_available || !!data.proxy_enabled));
  const state = String(data.state || "unknown"),
    tunnel = record(data.tunnel);
  const actions =
    service === "warp"
      ? [
          "start",
          "stop",
          "restart",
          "connect",
          "disconnect",
          "enable",
          "disable",
          "check",
          "upgrade",
          "rollback",
        ]
      : [
          "start",
          "stop",
          "restart",
          "enable",
          "disable",
          "check",
          "upgrade",
          "rollback",
        ];
  const labels: Record<string, string> = {
    start: "启动",
    stop: "停止",
    restart: "重启",
    connect: "连接隧道",
    disconnect: "断开隧道",
    enable: "启用",
    disable: "停用",
    check: "检查更新",
    upgrade: "升级",
    rollback: "回退",
  };
  return (
    <article className={"service-card" + (flat ? " flat" : "")}>
      {!hideHeader && (
        <div className="page-heading">
          <h3>
            {service === "xray"
              ? "Xray-core 服务"
              : scope === "service"
                ? "WARP 服务"
                : "WARP 服务与隧道"}
          </h3>
        </div>
      )}
      <div className="service-control-frame">
        <dl className="service-values">
          <div>
            <dt>服务名称</dt>
            <dd title={versionLabel(data.version, "")}>
              {service === "xray"
                ? "foxray-engine.service"
                : "warp-svc.service"}
            </dd>
          </div>
          <div>
            <dt>进程状态</dt>
            <dd>
              <span
                className={
                  state === "active"
                    ? "accent"
                    : ["inactive", "failed", "dead"].includes(state)
                      ? "poor"
                      : "muted"
                }
              >
                {state}
              </span>{" "}
              /{" "}
              <span
                className={
                  data.substate === "running"
                    ? "accent"
                    : data.substate === "dead"
                      ? "poor"
                      : "muted"
                }
              >
                {text(data.substate)}
              </span>
            </dd>
          </div>
          <div>
            <dt>开机自启</dt>
            <dd className={data.autostart ? "accent" : "metric-orange"}>
              {data.autostart ? "enabled" : "disabled"}
            </dd>
          </div>
          {service === "warp" && scope !== "service" && (
            <div>
              <dt>隧道状态</dt>
              <dd>{tunnel.connected ? "已连接" : text(tunnel.state)}</dd>
            </div>
          )}
        </dl>
        <div className="service-actions">
          {actions
            .filter(
              (action) =>
                !["check", "upgrade", "rollback"].includes(action) &&
                (scope !== "service" ||
                  !["connect", "disconnect"].includes(action)),
            )
            .map((action) => (
              <Button
                key={action}
                disabled={unavailable(action)}
                title={
                  action === "upgrade" && !data.update_available
                    ? "请先检查更新；当前没有已确认的新版本"
                    : action === "rollback" && !data.rollback_available
                      ? "没有可用回退版本"
                      : undefined
                }
                onClick={() =>
                  action === "check"
                    ? void act("/api/services/action", { service, action })
                    : setConfirm(action)
                }
              >
                {labels[action]}
              </Button>
            ))}
        </div>
      </div>
      <VersionPanel
        service={service}
        act={act}
        current={String(data.version || "")}
        rollback={
          <Button
            disabled={unavailable("rollback")}
            title={
              !data.rollback_available ? "没有可用回退版本" : "恢复此前版本"
            }
            onClick={() => setConfirm("rollback")}
          >
            回退
          </Button>
        }
      />
      {confirm && (
        <Confirm
          title={
            labels[confirm] + (service === "xray" ? " Xray-core" : " WARP")
          }
          message={
            <>
              <p>服务状态与代理接管状态分别管理。</p>
              <p>
                {service === "warp"
                  ? "WARP 只在隔离网络空间内操作，不回放 Xray 的配置或路由。"
                  : "停止或重启核心会中断它承载的代理连接；接管排除保持独立。"}
              </p>
            </>
          }
          ack={
            service === "xray" && ["stop", "restart"].includes(confirm)
              ? "我确认本次核心维护可能中断代理连接"
              : undefined
          }
          danger={["stop", "disconnect"].includes(confirm)}
          onClose={() => setConfirm("")}
          onConfirm={() => {
            const action = confirm;
            setConfirm("");
            void act("/api/services/action", {
              service,
              action,
              allow_outage: true,
            });
          }}
        />
      )}
    </article>
  );
}
export function ServicePanel({
  service,
  data,
  act,
  error,
}: {
  service: "xray" | "warp";
  data?: Dict;
  act: Act;
  error?: string;
}) {
  return (
    <Panel className={"component-service-panel " + service + "-service-panel"}>
      <PageHeader
        title="服务管理"
        icon={<ProductIcon product={service} size={20}/>}
        description={
          service === "xray"
            ? "启动／停止／重启分别执行 systemctl start／stop／restart foxray-engine.service，影响核心连接；启用／停用分别执行 systemctl enable／disable foxray-engine.service，仅修改开机自启。代理接管单独控制。"
            : "启动／停止／重启分别执行 systemctl start／stop／restart warp-svc.service；启用／停用分别执行 systemctl enable／disable warp-svc.service，仅修改开机自启。隧道连接在隧道管理中通过 warp-cli --accept-tos connect／disconnect 控制。"
        }
      />
      {data ? (
        <ServiceCard
          service={service}
          data={data}
          act={act}
          scope="service"
          flat
          hideHeader
        />
      ) : (
        <Empty>正在读取服务状态</Empty>
      )}
      <ErrorLine error={error} />
    </Panel>
  );
}
export function XrayPage({ state, act, variant = "service" }: { state: State; act: Act; variant?: "service" | "network" }) {
  const network = variant === "network";
  const [proxyTab,setProxyTab]=useState(()=>{const saved=localStorage.getItem("foxray.proxy.tab")||"routing";return ["routing","exclusions","dns","exits","dns-diagnostic"].includes(saved)?saved:"routing"});
  const warpMode = useResource<{ active: boolean; dns_active?: boolean; lan_active?: boolean; lan_dns_mode?: string; restore_on_start?: boolean }>("/api/warp/host-mode", 2500, state.components.warp);
  const [warpPlan, setWarpPlan] = useState<Plan>();
  const [warpDraft, setWarpDraft] = useState<{
    mode: string; captureLAN: boolean; lanDNSMode: string;
  }>();
  const [prepareXray, setPrepareXray] = useState(false);
  const [warpModeError, setWarpModeError] = useState("");
  const [warpModeBusy, setWarpModeBusy] = useState(false);
  const changeWarpMode = async (enable: boolean, upgrade = false, captureLAN?: boolean, lanDNSMode?: string) => {
    setWarpModeBusy(true); setWarpModeError("");
    try { setWarpPlan(await api<Plan>("/api/network/plan", {kind:"warp-host", operation:upgrade ? "replace" : enable ? "enable" : "disable", capture_lan: captureLAN, lan_dns_mode: lanDNSMode})); }
    catch (e) {
      setWarpModeError(e instanceof Error ? e.message : "无法生成接管预览");
      return false;
    }
    finally { setWarpModeBusy(false); }
    return true;
  };
  const [ruleSaveFeedback, setRuleSaveFeedback] = useState<OperationNotice | null>(null);
  const [draft, setDraft] = useState<Config>(structuredClone(state.config)),
    [dirty, setDirty] = useState(false),
    [icmpDraft, setIcmpDraft] = useState<Dict>(
      structuredClone(state.icmp_policy),
    ),
    [confirm, setConfirm] = useState("");
  const services = useResource<{ services: Record<string, Dict> }>(
    "/api/services",
    3000,
  );
  const bypass = useResource<{ targets: Dict[]; manual: string[] }>(
    "/api/bypass",
    60000,
  );
  const current = state.nodes.find((node) => node.active);
  const xrayService = record(services.data?.services?.xray);
  const previousSaved = useRef({ config: state.config, icmp: state.icmp_policy });
  const submittedConfig = useRef<Dict>({});
  useEffect(() => {
    const written = (event: Event) => {
      const detail = (event as CustomEvent).detail;
      if (detail.path === "/api/config") Object.assign(submittedConfig.current, detail.body);
    };
    window.addEventListener("foxray:config-written", written);
    return () => window.removeEventListener("foxray:config-written", written);
  }, []);
  useEffect(() => {
    const previous = previousSaved.current, submitted = submittedConfig.current;
    setDraft(old => reconcileConfigDraft(old, previous.config, state.config, submitted));
    setIcmpDraft(old => reconcileConfigDraft(old, previous.icmp, state.icmp_policy, record(submitted.icmp_policy)));
    previousSaved.current = { config: state.config, icmp: state.icmp_policy };
    submittedConfig.current = {};
  }, [state.config, state.icmp_policy]);
  const update = (key: keyof Config, value: unknown) => {
    setDraft((old) => ({ ...old, [key]: value }));
    setDirty(true);
  };
  const restoreCard = (defaults: Dict, discard = false) => {
    setDraft((old) => ({
      ...old,
      ...Object.fromEntries(
        Object.keys(defaults).map((k) => [
          k,
          discard ? state.config[k] : defaults[k],
        ]),
      ),
    }));
    setDirty(true);
  };
  const proxySave = useRef<((ok: boolean) => void) | null>(null);
  const routingSets = useMemo(() => explicitRoutingSets(list(draft.rule_sets), String(draft.active_rule_set || ""), String(draft.route_profile), list(draft.custom_rules)), [draft.rule_sets, draft.active_rule_set, draft.route_profile, draft.custom_rules]);
  const routingSetID = String(draft.active_rule_set || "current");
  const chooseRoutingSet = (sets: Dict[], active: string, enabled?: boolean) => {
    const chosen = sets.find(set => set.id === active);
    setDraft(previous => ({ ...previous, rule_sets: sets, active_rule_set: active,
      route_profile: String(chosen?.profile ?? previous.route_profile), enabled: enabled ?? previous.enabled }));
    setDirty(true);
  };
  const xrayActive = state.proxy.enabled === true;
  const takeover = warpMode.data?.active ? "warp-host" : draft.enabled ? "xray" : "off";
  const savedWarp = {
    mode: takeover,
    captureLAN: warpMode.data?.lan_active === true,
    lanDNSMode: warpMode.data?.lan_dns_mode || "client",
  };
  const warpConfig = warpDraft ?? savedWarp;
  const showWarpSave = takeover === "warp-host" || warpDraft !== undefined ||
    (!warpMode.data?.active && warpMode.data?.restore_on_start === true);
  const canSaveWarp = warpDraft !== undefined ||
    (warpMode.data?.active === true && (!warpMode.data.restore_on_start || warpMode.data.dns_active === false)) ||
    (warpMode.data?.active === false && warpMode.data.restore_on_start === true);
  const showXrayPolicy = network && takeover === "xray" && !warpDraft;
  const saveWarpConfig = async () => {
    const enable = warpConfig.mode === "warp-host";
    setPrepareXray(!enable && warpConfig.mode === "xray" && warpMode.data?.active === true);
    if (enable && xrayActive) {
      setConfirm("disable-for-warp");
      return true;
    }
    return changeWarpMode(enable, enable && warpMode.data?.active === true,
      warpConfig.captureLAN, warpConfig.lanDNSMode);
  };
  const proxyDefaults = {
    enabled: false,
    custom_rules: [],
    rule_sets: [],
    active_rule_set: "",
    route_profile: "bypass_cn",
    bypass_ips: [],
    capture_host: true,
    capture_lan: true,
    capture_exclusions: [],
    subscription_download_route: "current",
    vpn_exclusions: { mode: "default", interfaces: [], cidrs: [], domains: [] },
    dns_private_upstreams: [],
    dns_direct_servers: DEFAULT_DIRECT_DNS,
    domain_identification: false,
    dns_force_proxy: false,
    block_proxy_quic: false,
    lan_dns_intercept: true,
    dns_proxy_servers: DEFAULT_PROXY_DNS,
  };
  const detectDefaults = {
    latency_enabled: true,
    interval: 30,
    timeout: 10,
    latency_url: "https://www.google.com/generate_204",
    latency_concurrency: 4,
    speed_url: "https://cachefly.cachefly.net/100mb.test",
    speed_timeout: 15,
    speed_enabled: true,
    speed_size_mb: 50,
    speed_concurrency: 1,
  };
  const dnsKeys = ["dns_direct_servers", "dns_proxy_servers", "dns_private_upstreams", "lan_dns_intercept", "dns_force_proxy", "domain_identification", "block_proxy_quic"];
  const dnsPage = network && proxyTab === "dns";
  const dnsDefaults = Object.fromEntries(dnsKeys.map(key => [key, proxyDefaults[key as keyof typeof proxyDefaults]]));
  const dnsDirty = hasChanges(Object.fromEntries(dnsKeys.map(key => [key, draft[key]])), state.config);
  const switchDefaults = {
    mode: "manual",
    exit_order: [],
    selected: state.config.selected,
    failures: 3,
    hold: 300,
    improvement: 5,
    confirmations: 3,
    score_latency_window_minutes: 30,
    score_latency_min_samples: 1,
    score_metrics: ["latency"],
    score_weights: { latency: 80, loss: 10, speed: 10 },
  };
  const weights = draft.score_weights,
    sum = Object.values(weights).reduce((a, b) => a + b, 0);
  const scope =
    [
      state.config.capture_host ? "本机" : "",
      state.config.capture_lan ? "LAN" : "",
    ]
      .filter(Boolean)
      .join(" + ") || "未选范围";
  const changed =
    Object.keys(draft).filter(
      (key) => JSON.stringify(draft[key]) !== JSON.stringify(state.config[key]),
    ).length +
    (JSON.stringify(icmpDraft) !== JSON.stringify(state.icmp_policy) ? 1 : 0);
  useEffect(() => {
    if (dirty && changed === 0) setDirty(false);
  }, [dirty, changed]);
  const numbers = (fields: (string | number)[][], disabled = false) => (
    <div className="form-grid xray-numeric-grid">
      {fields.map(([key, label, min, max]) => (
        <Field
          key={key}
          label={String(label)}
          hint={
            key === "interval"
              ? "0 表示关闭周期真连接检测与自动选优"
              : undefined
          }
        >
          <NumberInput
            type="number"
            min={Number(min)}
            max={Number(max)}
            disabled={disabled || state.read_only}
            value={Number(
              draft[String(key)] ??
                (key === "score_latency_window_minutes"
                  ? 30
                  : key === "score_latency_min_samples"
                    ? 1
                    : 0),
            )}
            onChange={(e) => update(String(key), Number(e.target.value))}
          />
        </Field>
      ))}
    </div>
  );
  return (
    <div className={"xray-settings-page module-service-settings"+(network?" proxy-page":"")}>
      {network && <ModuleHeading title="代理" description="流量接管与 DNS" tabs={[["routing","分流"],["exclusions","直连"],["exits","自动切换"],["dns","DNS"],["dns-diagnostic","DNS诊断"]]} value={proxyTab} onChange={v=>{setProxyTab(v);localStorage.setItem("foxray.proxy.tab",v)}} />}
      {network && <Panel className="proxy-overview"><PageHeader title="代理状态" description="显示已应用状态；下方表单中的修改保存后生效。" />            <div className="xray-runtime-summary" aria-label="当前代理状态">
              <div>
                <span>当前出口</span>
                <strong className={current?.name ? "accent" : undefined} title={current?.name}>
                  {warpMode.data?.active ? warpMode.data.lan_active ? "WARP（本机 + LAN）" : "WARP（本机 TCP/UDP 流量）" : current?.name || "未启用 Xray 出口"}
                </strong>
              </div>
              <div>
                <span>Xray 代理状态</span>
                <strong className={state.proxy.enabled ? "accent" : "muted"}>
                  {state.proxy.enabled ? "已启用" : "未启用"}
                </strong>
              </div>
              <div>
                <span>已保存的接管范围</span>
                <strong className="accent">{warpMode.data?.active ? (warpMode.data.lan_active ? "本机 + LAN" : "本机") : scope}</strong>
              </div>
              <div>
                <span>入站嗅探</span>
                <div className="xray-sniffing-value">
                  <strong className={xrayService.sniffing_enabled === true ? "accent" : "muted"}>
                    {xrayService.sniffing_enabled === true ? "已启用" : xrayService.sniffing_enabled === false ? "未启用" : xrayService.state === "inactive" ? "核心未运行" : "未确认"}
                  </strong>
                  {xrayService.sniffing_enabled === true && <small className="muted" title={String(xrayService.sniffing_reason || "核心配置")}>{String(xrayService.sniffing_reason || "核心配置")}</small>}
                </div>
              </div>
            </div>
</Panel>}

      {warpPlan && <Confirm title={warpPlan.summary} message={<>
        <ul role="list">{warpPlan.warnings.map(w => <li key={w}>{w}</li>)}
          {prepareXray && <li>关闭 WARP 接管后，主机先恢复系统路径。确认保留变更后，再选择「Xray 接管」并保存分流设置。</li>}</ul>
        {!!warpPlan.preview?.length && <details><summary>查看变更明细</summary><pre className="command-preview">{warpPlan.preview.join("\n")}</pre></details>}
      </>}
        onClose={() => setWarpPlan(undefined)} onConfirm={() => {
          setWarpPlan(undefined);
          setWarpModeBusy(true);
          void act("/api/network/apply", {id: warpPlan.id}).then(async ok => {
            if (ok) setWarpDraft(undefined);
            await warpMode.refresh();
          }).finally(() => setWarpModeBusy(false));
        }} />}
      {!network && state.components.xray && <ServicePanel
        service="xray"
        data={services.data?.services.xray}
        error={services.error}
        act={act}
      />}
      {!network && <Panel className="panel-action-bar"><PageHeader title="代理设置" description="代理、接管排除、DNS 和分流统一在一级菜单「代理」中配置。" actions={<Button onClick={openProxyRouting}>前往代理</Button>} /></Panel>}
      <div className="xray-config-form">
        {network && ["routing","exclusions"].includes(proxyTab) && <Panel className="xray-proxy-panel">
          <PageHeader
            title={proxyTab === "exclusions" ? "直连" : "分流"}
            icon={proxyTab === "exclusions" ? <ProxyDirectIcon size={20} /> : <ProxySplitIcon size={20} />}
            description="选择接管流量的模块，再按模式配置分流、DNS 和出口。"
          />
          {proxyTab === "routing" && <><SettingsSection title="接管模式" className="xray-routing-section">
            <div className="form-grid" aria-label="分流与接管">
              <Field label="接管模式" info={warpConfig.mode === "warp-host"
                ? "接管本机公网 IPv4 的 TCP 80/443 和 UDP 443。选中本机 + LAN 时，也接管经本机转发的同类流量。确认保存后，开机等待 WARP 连通再恢复。"
                : takeover === "xray"
                  ? "按接管范围和规则集转发流量。启用后可使用 Xray 节点或内置 WARP 出口。"
                  : "主机使用系统路由；WARP 隧道仍可独立连接。"}>
                <select aria-label="接管模式" value={warpConfig.mode}
                  disabled={state.read_only || warpModeBusy || (state.components.warp && !warpMode.data)}
                  onChange={event => {
                    const next = event.target.value;
                    setWarpModeError("");
                    if (next === "warp-host" || warpMode.data?.active || warpMode.data?.restore_on_start) {
                      setWarpDraft({ ...warpConfig, mode: next });
                    } else if (warpDraft) {
                      setWarpDraft(undefined);
                      update("enabled", next === "xray");
                    } else if (next === "off" && xrayActive) {
                      setConfirm("disable");
                    } else {
                      update("enabled", next === "xray");
                    }
                  }}>
                  <option value="off">关闭接管</option>
                  {state.components.warp && <option value="warp-host">仅 WARP 接管</option>}
                  {state.components.xray && <option value="xray">Xray 接管</option>}
                </select>
                <ErrorLine error={warpModeError || warpMode.error} />
              </Field>
              {warpConfig.mode === "warp-host" && (
                <Field label="WARP 接管范围" info="LAN 客户端需将 FoXray 设为 IPv4 网关。启用后请从客户端验证 HTTPS，再确认保留变更。">
                  <select aria-label="WARP 接管范围" value={warpConfig.captureLAN ? "host-lan" : "host"}
                    disabled={state.read_only || warpModeBusy}
                    onChange={event => setWarpDraft({ ...warpConfig, captureLAN: event.target.value === "host-lan" })}>
                    <option value="host">仅本机</option>
                    <option value="host-lan">本机 + LAN</option>
                  </select>
                </Field>
              )}
              {warpConfig.mode === "warp-host" && warpConfig.captureLAN && (
                <Field label="LAN DNS 模式" info="接管经过 FoXray 的 IPv4 TCP/UDP 53 查询。内网域名使用内网 DNS。智能接管允许公网查询在 WARP 失败时回退直连，强制模式仅走 WARP。">
                  <select aria-label="LAN DNS 模式" value={warpConfig.lanDNSMode}
                    disabled={state.read_only || warpModeBusy}
                    onChange={event => setWarpDraft({ ...warpConfig, lanDNSMode: event.target.value })}>
                    <option value="client">沿用客户端设置</option>
                    <option value="smart">智能接管</option>
                    <option value="force">公网 DNS 强制走 WARP</option>
                  </select>
                </Field>
              )}
              {showXrayPolicy && (
                <Field
                  checkboxGroup
                  label="接管范围"
                  hint="可以只接管本机、只接管 LAN，或同时接管"
                >
                  <div className="checks xray-capture-options">
                    <label className="check">
                      <input
                        type="checkbox"
                        disabled={state.read_only}
                        checked={draft.capture_host}
                        onChange={(e) => update("capture_host", e.target.checked)}
                      />
                      本机流量
                    </label>
                    <label className="check">
                      <input
                        type="checkbox"
                        disabled={state.read_only}
                        checked={draft.capture_lan}
                        onChange={(e) => update("capture_lan", e.target.checked)}
                      />
                      LAN 流量
                    </label>
                  </div>
                </Field>
              )}
            </div>
            {showXrayPolicy && (
              <RuleSetsEditor
                value={routingSets}
                active={routingSetID}
                appliedID={String(state.config.active_rule_set || "current")}
                legacy={list(draft.custom_rules)}
                profile={draft.route_profile}
                saved={list(state.config.rule_sets)}
                nodes={state.nodes}
                readOnly={Boolean(state.read_only)}
                saveFeedback={ruleSaveFeedback}
                onClearSaveFeedback={() => setRuleSaveFeedback(null)}
                onSave={() => setConfirm("rules")}
                onChange={chooseRoutingSet}
              />
            )}
          </SettingsSection>
          {showWarpSave && <SaveCard
            title="WARP 代理配置"
            dirty={canSaveWarp}
            disabled={state.read_only || warpModeBusy || !warpMode.data || !canSaveWarp}
            localActionsEnabled={!state.read_only && !warpModeBusy && !!warpMode.data}
            defaults={() => setWarpDraft({ ...warpConfig, captureLAN: false, lanDNSMode: "client" })}
            discard={() => { setWarpDraft(undefined); setWarpModeError(""); }}
            save={saveWarpConfig}
          />}
          </>}
          {showXrayPolicy && <>
          {proxyTab === "exclusions" && <>
          <SettingsSection
            className="xray-capture-exclusions"
            title="Xray Bypass"
            info="在接管前绕过 Xray。系统自动保留本机与 LAN、规则集启用的私网及保留网段、受保护的 VPN 接口，以及已识别的节点地址。依赖域名、GeoSite 或应用协议识别的直连规则仍由 Xray 判断。"
          >
            <div className="xray-capture-exclusions-groups">
              <SettingsSection
                className="capture-node-section"
                title="节点直连"
                info="VPS／隧道入口必须直连，避免代理循环。手动项与自动项分开维护。"
              >
                <details className="xray-advanced">
                  <summary className="capture-node-trigger">查看与编辑直连地址</summary>
                  <div className="form-grid">
                    <Field
                      label="手动直连地址"
                      hint="每行一个 IPv4 或 CIDR；不会被自动项覆盖"
                    >
                      <textarea
                        rows={6}
                        disabled={state.read_only}
                        value={draft.bypass_ips.join("\n")}
                        onChange={(e) =>
                          update(
                            "bypass_ips",
                            e.target.value.split(/\s+/).filter(Boolean),
                          )
                        }
                      />
                    </Field>
                    <Field label="自动识别节点（只读）" hint="域名保留并独立解析">
                      <textarea
                        readOnly
                        rows={6}
                        value={(bypass.data?.targets || [])
                          .map(
                            (target) =>
                              text(target.host) +
                              " → " +
                              text(target.ips) +
                              " · " +
                              text(target.status),
                          )
                          .join("\n")}
                      />
                    </Field>
                  </div>
                  <ErrorLine error={bypass.error} />
                </details>
              </SettingsSection>
              <SettingsSection title="订阅直连" info="只影响 FoXray 下载订阅。代理故障时可改为直连并保存，再重试更新订阅。">
                <div className="capture-interface-picker capture-subscription-picker">
                  <select aria-label="订阅下载路径" disabled={state.read_only} value={String(draft.subscription_download_route || "current")} onChange={e => update("subscription_download_route", e.target.value)}>
                    <option value="current">跟随当前出口</option>
                    <option value="direct">直连</option>
                  </select>
                </div>
              </SettingsSection>
              <VPNExclusionsEditor
                value={draft.vpn_exclusions}
                onChange={(v) => update("vpn_exclusions", v)}
                disabled={state.read_only}
              />
              <CaptureExclusionsEditor value={draft.capture_exclusions} onChange={v => update("capture_exclusions", v)} disabled={state.read_only} captureHost={draft.capture_host} captureLAN={draft.capture_lan} />
            </div>
          </SettingsSection>

          </>}
          {dirty && !state.proxy.enabled && (
            <p className="small muted">有待保存配置，请先保存，再启用代理。</p>
          )}
          <SaveCard
            dirty={hasChanges(
              Object.fromEntries(
                Object.keys(proxyDefaults).map((k) => [k, draft[k]]),
              ),
              state.config,
            )}
            title="代理设置"
            defaults={() => restoreCard({ ...proxyDefaults, rule_sets: draft.rule_sets, active_rule_set: draft.active_rule_set, route_profile: draft.route_profile })}
            discard={() => restoreCard(proxyDefaults, true)}
            disabled={state.read_only}
            save={() =>
              new Promise<boolean>((resolve) => {
                proxySave.current = resolve;
                setConfirm("proxy");
              })
            }
          />
          </>}
        </Panel>}
        {network && proxyTab === "dns" && <DNSManager state={state} value={draft} onChange={update} act={act} />}
        {network && proxyTab === "dns-diagnostic" && <DNSDiagnostic state={state} act={act} />}
        {!network && state.components.xray && <Panel className="xray-detection-panel">
          <PageHeader
            title="节点检测"
            description="真连接延迟和 ICMP 独立采集；关闭周期检测后仍可手动检测"
          />
          <SettingsSection className="detection-section" title="真连接延迟检测">
            <label className="check">
              <input
                type="checkbox"
                checked={draft.latency_enabled !== false}
                disabled={state.read_only}
                onChange={(e) => update("latency_enabled", e.target.checked)}
              />
              启用真连接延迟检测
            </label>
            <Field label="真连接检测地址">
              <AddressInput
                kind="latency"
                value={draft.latency_url}
                disabled={state.read_only}
                onChange={(v) => update("latency_url", v)}
              />
            </Field>
            {numbers(
              [
                ["interval", "检测间隔（秒）", 0, 3600],
                ["timeout", "单次超时（秒）", 1, 60],
              ],
              draft.latency_enabled === false,
            )}
            {numbers([["latency_concurrency", "延迟检测并发数", 1, 10]])}
          </SettingsSection>
          <SettingsSection className="detection-section" title="速度检测">
            <label className="check">
              <input
                type="checkbox"
                checked={draft.speed_enabled !== false}
                disabled={state.read_only}
                onChange={(e) => update("speed_enabled", e.target.checked)}
              />
              启用速度检测
            </label>
            <Field label="测速文件地址">
              <AddressInput
                kind="speed"
                value={String(draft.speed_url || "")}
                disabled={state.read_only}
                onChange={(v) => update("speed_url", v)}
              />
            </Field>
            {numbers([
              ["speed_timeout", "测速时长（秒）", 1, 120],
              ["speed_size_mb", "最大下载量（MiB）", 1, 500],
              ["speed_concurrency", "测速并发数", 1, 4],
            ])}
          </SettingsSection>
          <ICMPSettings
            state={state}
            act={act}
            embedded
            value={icmpDraft}
            onChange={(value) => {
              setIcmpDraft(value);
              setDirty(true);
            }}
          />
          <SaveCard
            dirty={
              hasChanges(
                Object.fromEntries(
                  Object.keys(detectDefaults).map((k) => [k, draft[k]]),
                ),
                state.config,
              ) || hasChanges(icmpDraft, state.icmp_policy)
            }
            title="节点检测"
            defaults={() => {
              restoreCard(detectDefaults);
              setIcmpDraft({
                enabled: false,
                interval: 300,
                count: 20,
                size: 56,
                timeout: 2,
              });
            }}
            discard={() => {
              restoreCard(detectDefaults, true);
              setIcmpDraft(structuredClone(state.icmp_policy));
            }}
            disabled={state.read_only}
            save={() =>
              act("/api/config", {
                speed_enabled: draft.speed_enabled !== false,
                speed_url: draft.speed_url,
                speed_timeout: draft.speed_timeout,
                speed_size_mb: draft.speed_size_mb,
                speed_concurrency: draft.speed_concurrency,
                latency_concurrency: draft.latency_concurrency,
                latency_enabled: draft.latency_enabled !== false,
                interval: draft.interval,
                timeout: draft.timeout,
                latency_url: draft.latency_url,
                icmp_policy: icmpDraft,
              })
            }
          />
        </Panel>}
        {showXrayPolicy && proxyTab === "exits" && <Panel className="xray-selection-panel">
          <PageHeader
            title="自动切换"
            description="配置主出口和备选出口。按优先级切换时，以连续的真实连接检测为准。"
          />
          <SettingsSection title="节点选择">
            <div className="form-grid">
              <Field label="节点选择方式">
                <select
                  disabled={state.read_only}
                  value={draft.mode}
                  onChange={(e) => update("mode", e.target.value)}
                >
                  <option value="manual">手动选择</option>
                  <option value="auto">按综合评分自动选择</option>
                  <option value="ordered">按主备顺序自动切换</option>
                </select>
              </Field>
              <Field
                label="手动选择节点"
                hint={
                  draft.mode === "auto"
                    ? "自动模式由评分决定，切回手动模式时沿用此选择"
                    : undefined
                }
              >
                <select
                  disabled={state.read_only || draft.mode === "auto"}
                  value={draft.selected}
                  onChange={(e) => update("selected", e.target.value)}
                >
                  {state.nodes
                    .filter((node) => node.id !== "warp" && node.enabled)
                    .map((node) => (
                      <option
                        key={node.id}
                        value={node.id}
                        className={
                          node.active ? "current-exit-option" : undefined
                        }
                      >
                        {node.name}
                        {node.active ? "（当前出口）" : ""}
                      </option>
                    ))}
                  {state.components.warp && <option value="warp">WARP（内置出口）</option>}
                </select>
              </Field>
            </div>
            {draft.mode === "ordered" && <Field label="主备出口排序" checkboxGroup hint="从上到下依次为主出口和备用出口。全部不可用时保留当前出口。">
              <div>
                {(Array.isArray(draft.exit_order) ? draft.exit_order.map(String) : []).map((id, index, order) => <div className="actions" key={id}>
                  <span>{index + 1}. {id === "warp" ? "WARP（内置出口）" : state.nodes.find(node => node.id === id)?.name || "已移除的出口"}</span>
                  <Button disabled={state.read_only || index === 0} onClick={() => {const next = [...order]; [next[index-1], next[index]] = [next[index], next[index-1]]; update("exit_order", next);}}>上移</Button>
                  <Button disabled={state.read_only} onClick={() => update("exit_order", order.filter(e => e !== id))}>移除</Button>
                </div>)}
                <select aria-label="添加主备出口" value="" disabled={state.read_only} onChange={e => {if (e.target.value) update("exit_order", [...(Array.isArray(draft.exit_order) ? draft.exit_order : []), e.target.value]);}}>
                  <option value="">添加出口…</option>
                  {([...state.nodes.filter(node => node.enabled && node.id !== "warp" && node.id !== "direct"), ...(state.components.warp ? [{id:"warp",name:"WARP（内置出口）"}] : [])]).filter(node => !(Array.isArray(draft.exit_order) && draft.exit_order.includes(node.id))).map(node => <option key={node.id} value={node.id}>{node.name}</option>)}
                </select>
              </div>
            </Field>}
          </SettingsSection>
          <div className="xray-section-divider settings-section">
            <div className="xray-subheading">
              <h3 className="settings-section-title">
                评分依据与权重{" "}
                <SettingInfo
                  label="评分依据与权重"
                  text="勾选至少一项；按实际可用指标归一为100分，带宽使用最近一次成功测速。窗口内取最近20次检测的成功样本计算延迟均值；少于门槛的节点暂不参与延迟评分。默认30分钟、至少1次。"
                />
              </h3>
              <span className={sum === 100 ? "small muted" : "small poor"}>
                权重合计 {sum} / 100
              </span>
            </div>

            <div className="score-controls">
              {[
                ["latency", "真连接延迟"],
                ["loss", "ICMP 成功率"],
                ["speed", "最近有效带宽"],
              ].map(([key, label]) => (
                <div key={key}>
                  <label className="check">
                    <input
                      type="checkbox"
                      disabled={state.read_only}
                      checked={draft.score_metrics.includes(key)}
                      onChange={(e) =>
                        update(
                          "score_metrics",
                          e.target.checked
                            ? [...draft.score_metrics, key]
                            : draft.score_metrics.filter(
                                (value) => value !== key,
                              ),
                        )
                      }
                    />
                    {label}
                  </label>
                  <input
                    aria-label={label + "权重"}
                    disabled={state.read_only}
                    type="number"
                    min={0}
                    max={100}
                    value={weights[key]}
                    onChange={(e) =>
                      update("score_weights", {
                        ...weights,
                        [key]: Number(e.target.value),
                      })
                    }
                  />
                </div>
              ))}
            </div>
            {numbers([
              [
                "score_latency_window_minutes",
                "评分延迟统计窗口（分钟）",
                1,
                1440,
              ],
              ["score_latency_min_samples", "最少成功样本数（次）", 1, 20],
            ])}

            {(sum !== 100 || !draft.score_metrics.length) && (
              <p className="error-line">
                至少勾选一项评分依据，三个权重的合计必须为 100。
              </p>
            )}
          </div>
          <div className="xray-section-divider settings-section">
            <h3 className="settings-section-title">
              自动切换条件{" "}
              <SettingInfo
                label="自动切换条件"
                text={
                  draft.mode === "auto"
                    ? "满足保持时间、改善分数和确认次数后切换；连续失败达到阈值时触发故障处理。"
                    : "当前为手动模式，不自动切换；参数保留。"
                }
              />
            </h3>
            {numbers(
              [
                ["failures", "连续失败阈值", 1, 20],
                ["hold", "最短保持时间（秒）", 0, 86400],
                ["improvement", "评分改善阈值（分）", 0, 100],
                ["confirmations", "连续确认次数", 1, 20],
              ],
              draft.mode === "manual",
            )}
          </div>
          <SaveCard
            dirty={hasChanges(
              Object.fromEntries(
                Object.keys(switchDefaults).map((k) => [k, draft[k]]),
              ),
              state.config,
            )}
            title="自动切换"
            defaults={() => restoreCard(switchDefaults)}
            discard={() => restoreCard(switchDefaults, true)}
            disabled={state.read_only}
            save={() =>
              act(
                "/api/config",
                Object.fromEntries(
                  [
                    "mode",
                    "exit_order",
                    "selected",
                    "failures",
                    "hold",
                    "improvement",
                    "confirmations",
                    "score_metrics",
                    "score_weights",
                    "score_latency_window_minutes",
                    "score_latency_min_samples",
                  ].map((key) => [key, draft[key]]),
                ),
              )
            }
          />
        </Panel>}
        {network && !showXrayPolicy && ["exclusions","exits"].includes(proxyTab) && <Panel><PageHeader title={proxyTab === "exclusions" ? "直连" : "自动切换"} description="当前未启用 Xray 接管；请先在分流中选择 Xray。" /></Panel>}
        {(state.components.xray || dnsPage) && !(network && proxyTab === "dns-diagnostic") && (dnsPage || !(takeover === "warp-host" && draft.enabled)) && <div
          className="save-all-footer xray-savebar"
          role="region"
          aria-label={network ? "代理与分流配置保存" : "Xray 检测配置保存"}
        >
          <div>
            <h2 className="metric-heading tone-green">
              {labelIcon("配置与同步", 20)}
              配置与同步
              <SettingInfo label="配置与同步" text={dnsPage ? "保存本页 DNS 策略与上游草稿。系统解析器和 dnsmasq 转发规则通过各自的网络变更预览应用。" : network ? "统一保存本页代理、分流、DNS 上游与出口草稿；系统解析器和 dnsmasq 采用各自的网络变更预览。" : "保存节点检测与 ICMP 配置。"} />
            </h2>
            {dirty && <span role="status">{`涉及 ${changed} 个配置项；保存后统一应用。`}</span>}
          </div>
          <div className="actions">
            <Button
              disabled={state.read_only}
              onClick={() => {
                if (dnsPage) { restoreCard(dnsDefaults); return; }
                restoreCard({
                  ...(network ? { ...proxyDefaults, ...switchDefaults, rule_sets: draft.rule_sets, active_rule_set: draft.active_rule_set, route_profile: draft.route_profile } : detectDefaults),
                });
                setIcmpDraft({
                  enabled: false,
                  interval: 300,
                  count: 20,
                  size: 56,
                  timeout: 2,
                });
              }}
            >
              {dnsPage ? "恢复默认" : "全部恢复默认"}
            </Button>
            <Button
              disabled={state.read_only}
              onClick={() => {
                if (dnsPage) { restoreCard(dnsDefaults, true); return; }
                setDraft(structuredClone(state.config));
                setIcmpDraft(structuredClone(state.icmp_policy));
                setDirty(false);
              }}
            >
              放弃保存
            </Button>
            <Button
              variant="primary"
              highlighted={dnsPage ? dnsDirty : dirty}
              disabled={
                state.read_only || (!dnsPage && (sum !== 100 || !draft.score_metrics.length))
              }
              onClick={() => {
                if (dnsPage ? dnsDirty : dirty) setConfirm(dnsPage ? "save-dns" : "save");
              }}
            >
              {dnsPage ? "保存并应用" : "全部保存并应用"}
            </Button>
          </div>
        </div>}
      </div>
      {confirm && (
        <Confirm
          title={
            confirm === "disable-for-warp"
              ? "先关闭 Xray 接管"
              : confirm === "rules"
              ? "保存并应用规则集"
              : confirm === "save-dns"
              ? "应用 DNS 策略与上游"
              : confirm === "save" || confirm === "proxy"
              ? network ? "应用代理与分流配置" : "应用 Xray 检测配置"
              : confirm === "enable"
                ? "启用 Xray 代理"
                : "关闭 Xray 代理"
          }
          message={
            <p>
              {confirm === "disable-for-warp"
                ? "关闭 Xray 后，流量会暂时恢复系统路径；随后打开 WARP 预览。取消 WARP 预览不会重新启用 Xray。WARP 应用后仍须在 120 秒内确认。"
                : confirm === "rules"
                ? "应用白名单与规则集。已有代理连接可能短暂中断。"
                : confirm === "save-dns"
                ? "保存并应用 DNS 策略与上游；已有解析请求可能短暂重试。"
                : confirm === "proxy"
                ? "应用本卡片的代理开关、分流模式、接管范围与规则集；已有代理连接可能短暂中断。"
                : confirm === "save"
                  ? network ? "保存并应用本页代理、分流、DNS 上游和出口配置；已有代理连接可能短暂中断。" : "保存并应用节点检测与 ICMP 配置。"
                  : confirm === "enable"
                    ? "使用已保存的配置启用所选本机／LAN 接管范围。"
                    : "关闭已保存范围的 Xray 接管，恢复系统路径；未保存修改会保留。"}{" "}
              VPN 接口和专用路由保持排除。
            </p>
          }
          onClose={() => {
            proxySave.current?.(false);
            proxySave.current = null;
            setConfirm("");
          }}
          onConfirm={() => {
            const action = confirm;
            setConfirm("");
            if (action === "disable-for-warp" || action === "disable") {
              setWarpModeBusy(true);
              void act("/api/config", { enabled: false }).then(async ok => {
                if (!ok) return;
                setDraft(previous => ({ ...previous, enabled: false }));
                if (action === "disable-for-warp") await changeWarpMode(true, false, warpConfig.captureLAN, warpConfig.lanDNSMode);
              }).finally(() => setWarpModeBusy(false));
              return;
            }
            void act(
              action === "save" || action === "save-dns" || action === "proxy" || action === "rules"
                ? "/api/config"
                : "/api/proxy",
              action === "save-dns"
                ? Object.fromEntries(dnsKeys.map(key => [key, draft[key]]))
                : action === "save"
                ? { ...Object.fromEntries(Object.keys(network ? {...proxyDefaults, ...switchDefaults} : detectDefaults).map(k => [k, draft[k]])), ...(!network ? {icmp_policy: icmpDraft} : {}) }
                : action === "rules"
                  ? { rule_sets: routingSets, active_rule_set: routingSetID, route_profile: draft.route_profile }
                  : action === "proxy"
                  ? Object.fromEntries(
                      [
                        "enabled",
                        "route_profile",
                        "capture_host",
                        "capture_lan",
                        "custom_rules",
                        "rule_sets",
                        "active_rule_set",
                        "vpn_exclusions",
                        "capture_exclusions",
                        "subscription_download_route",
                        "bypass_ips",
                        "dns_direct_servers",
                        "dns_private_upstreams",
                        "domain_identification",
                        "dns_force_proxy",
                        "block_proxy_quic",
                        "lan_dns_intercept",
                        "dns_proxy_servers",
                      ].map((k) => [k, draft[k]]),
                    )
                  : { ...state.config, enabled: action === "enable" },
              undefined,
              action === "rules" ? setRuleSaveFeedback : undefined,
            ).then((ok) => {
              if (action === "proxy") {
                proxySave.current?.(ok);
                proxySave.current = null;
              }
            });
          }}
        />
      )}
    </div>
  );
}
export function Diagnostics({ act }: { act: Act }) {
  const diagnostic = useDiagnosticRunner(act);
  const [data, setData] = useState<Dict>({
    target: "www.google.com",
    port: 443,
    protocol: "tls",
    query: "www.google.com",
    scope: "host",
    source: "",
  });
  const isICMP = data.protocol === "icmp";
  const set = (k: string, v: unknown) => setData((old) => ({ ...old, [k]: v }));
  return (
    <>
      <Panel>
        <PageHeader
          title="路径探测"
          description="区分配置预计路径、核心事件确认的实际出站和目标响应；HTTPS测量首字节，DNS实际查询并验证A记录应答，TCP仅测建连、不代表应用可用。LAN来源只做规则模拟，实际请求由网关发起。"
        />
        <div className="form-grid">
          <Field label="目标 IP 或域名">
            <input
              value={String(data.target)}
              onChange={(e) => set("target", e.target.value)}
            />
          </Field>
          <Field label="协议">
            <select
              value={String(data.protocol)}
              onChange={(e) => {
                const protocol=e.target.value;
                setData(old=>({...old,protocol,port: [53,443].includes(Number(old.port)) ? protocol.startsWith("dns") ? 53 : 443 : old.port}));
              }}
            >
              <option value="tls">HTTPS端到端（TLS＋首字节）</option>
              <option value="dns">DNS查询（UDP，必要时TCP）</option>
              <option value="dns_tcp">DNS查询（TCP）</option>
              <option value="tcp">TCP（仅建连）</option>
              <option value="icmp">ICMP</option>
            </select>
          </Field>
          <Field label="目标端口" hint={isICMP ? "ICMP 探测不使用端口。" : undefined}>
            <input
              aria-label="目标端口"
              className="diagnostic-target-port"
              disabled={isICMP}
              type="number"
              min={1}
              max={65535}
              value={isICMP ? "" : Number(data.port)}
              onChange={(e) => set("port", Number(e.target.value))}
            />
          </Field>
          {String(data.protocol).startsWith("dns") && <Field label="DNS查询域名"><input aria-label="DNS查询域名" value={String(data.query || "")} onChange={e=>set("query",e.target.value)} /></Field>}
          <Field label="判断范围">
            <select
              value={String(data.scope)}
              onChange={(e) => set("scope", e.target.value)}
            >
              <option value="host">本机</option>
              <option value="lan">LAN 客户端（规则模拟）</option>
            </select>
          </Field>
          <Field label="LAN 客户端来源 IP">
            <input
              value={String(data.source)}
              onChange={(e) => set("source", e.target.value)}
              placeholder="192.168.1.10"
            />
          </Field>
        </div>
        <Button
          variant="primary"
          disabled={diagnostic.pending}
          onClick={() => void diagnostic.run("/api/diagnostics", { ...data, port: isICMP ? undefined : data.port })}
        >
          {diagnostic.pending ? "正在诊断…" : "开始探测"}
        </Button>
        <DiagnosticProgress
          pending={diagnostic.pending}
          message={diagnostic.message}
        />
      </Panel>
      {diagnostic.result && <DiagnosticReport operation={diagnostic.result} />}
      <DiagnosticLog act={act} pathOnly />
    </>
  );
}
export function DiagnosticLog({ act, firewallOnly = false, pathOnly = false, dnsOnly = false, readOnly = false }: { act: Act; firewallOnly?: boolean; pathOnly?: boolean; dnsOnly?: boolean; readOnly?: boolean }) {
  const scope = firewallOnly ? "firewall" : dnsOnly ? "dns" : pathOnly ? "path" : "";
  const widthKey = scope ? `logs-${scope}-diagnostics` : "logs-diagnostics";
  const { isLogRead: isWithinReadState, markRead, markAllLogsRead } = useReadState();
  const diagnostic = useDiagnosticRunner(act);
  const [detail, setDetail] = useState<Operation | null>(null);
  const [kind, setKind] = useState("");
  const history = useResource<{ items: Operation[] }>(
    "/api/diagnostics/history?kind=" + (scope || kind),
    10000,
  );
  useEffect(() => {
    const refresh = () => void history.refresh();
    window.addEventListener("foxray:diagnostic-completed", refresh);
    return () =>
      window.removeEventListener("foxray:diagnostic-completed", refresh);
  }, [history.refresh]);
  useEffect(() => {
    if (diagnostic.result) {
      setDetail(diagnostic.result);
      markRead(logReadKeys(diagnostic.result));
    }
  }, [diagnostic.result, markRead]);
  const diagnosticKind = (row: Operation) => {const kind=record(row.details?.parameters).kind;return kind === "firewall" ? "firewall" : kind === "dns" ? "dns" : "path"};
  const isFirewall = (row: Operation) => diagnosticKind(row) === "firewall";
  const logScope = (row: Operation) => diagnosticKind(row) === "firewall" ? "diagnostics-firewall" : diagnosticKind(row) === "dns" ? "diagnostics-dns" : "diagnostics-path";
  const isLogRead = (row: Operation) => (isFirewall(row) && Boolean(row.details?.ui_action)) || isWithinReadState(logScope(row), row.time, logReadKeys(row));
  const rows = (history.data?.items || []).filter(row =>
    (row.action === "diagnostic.result" || row.action === "diagnostic.finished") &&
    (!(scope || kind) || diagnosticKind(row) === (scope || kind)),
  );
  const read = (row: Operation) => isLogRead(row) ? "已读" : "未读";
  const type = (row: Operation) => ({firewall:"防火墙规则诊断",dns:"DNS诊断",path:"转发路径诊断"}[diagnosticKind(row)]);
  const status = (row: Operation) => row.status === "success" ? "通过" : "未全部通过";
  const table = useLogTable(rows, { time: row => row.time, type, message: row => row.message, read, status }, "time");
  const exportColumns: [string, (row: Operation) => unknown][] = [["时间", row => timestamp(row.time)]];
  if (!scope) exportColumns.push(["诊断类型", type]);
  exportColumns.push(["内容", diagnosticDisplayMessage], ["阅读状态", read], ["结果", status]);
  return (
    <>
      {" "}
      <Panel className="log-table-panel diagnostic-log-panel">
        <PageHeader
          title="诊断日志"
          actions={<>
            <Button onClick={() => void history.refresh()}>刷新</Button>
            {table.tools(widthKey, "诊断日志", exportColumns, () => setKind(""))}
            <MarkAllReadButton disabled={!rows.some(row => !isLogRead(row))} onClick={() => markAllLogsRead(rows, logScope, r => r.time, logReadKeys)} />
          </>}
        />
        <DiagnosticProgress
          pending={diagnostic.pending}
          message={diagnostic.message}
        />
        <ErrorLine error={history.error} />
        <Table
          columnSizingKey={widthKey}
          rows={table.rows}
          rowKey={(r) => r.id}
          columns={table.columns([
            { key: "serial", label: "序号", fixedWidth: 42, className: "diagnostic-log-serial", render: (_, index) => index + 1 },
            { key: "time", label: "时间", className: "diagnostic-log-time", render: (r) => <span className="diagnostic-log-timestamp">{timestamp(r.time)}</span> },
            ...(!scope ? [{
              key: "type",
              label: "诊断类型",
              heading: (
                <span className="table-heading-tools">
                  <ListFilter label="诊断类型筛选" column active={kind !== ""}>
                    <Field label="诊断类型">
                      <select aria-label="诊断类型" value={kind} onChange={event => setKind(event.target.value)}>
                        <option value="">全部诊断类型</option>
                        <option value="firewall">防火墙规则诊断</option>
                        <option value="path">转发路径诊断</option>
                        <option value="dns">DNS诊断</option>
                      </select>
                    </Field>
                    <Button onClick={() => setKind("")}>重置</Button>
                  </ListFilter>
                </span>
              ),
              render: type,
            }] : []),
            { key: "message", label: "内容", render: diagnosticDisplayMessage },
            { key: "read", label: "阅读状态", render: (row) => <ReadBadge read={isLogRead(row)} /> },
            {
              key: "status",
              label: "结果",
              render: (r) => (r.status === "success" ? "通过" : "未全部通过"),
            },
            {
              key: "actions",
              label: "操作",
              className: "diagnostic-log-actions",
              render: (r) => (
                <div className="actions">
                  <Button onClick={() => { setDetail(r); markRead(logReadKeys(r)); }}>查看日志</Button>
                  <Button
                    disabled={
                      readOnly || diagnostic.pending || !record(r.details).parameters
                    }
                    onClick={() =>
                      void diagnostic.run("/api/diagnostics/replay", {
                        id: r.id,
                      })
                    }
                  >
                    重新执行
                  </Button>
                </div>
              ),
            },
          ], ["read", "status"])}
        />
        {detail && (
          <Modal
            title="诊断详情"
            className="log-detail-modal"
            copyText={JSON.stringify(detail, null, 2)}
            inlineCopy
            onClose={() => setDetail(null)}
            wide
          >
            <DiagnosticReport operation={detail} embedded copyText={JSON.stringify(detail, null, 2)} />
          </Modal>
        )}
      </Panel>
    </>
  );
}

export function LogSettings({ act }: { state: State; act: Act }) {
  return <LogRetentionSettings act={act} />;
}
export function NodeBackups({ act }: { act: Act }) {
  const backups = useResource<{ items: Dict[] }>("/api/backups", 10000),
    [restore, setRestore] = useState<Dict | null>(null),
    [remove, setRemove] = useState<Dict | null>(null);
  return (
    <Panel className="node-backups-panel">
      <PageHeader
        title="节点与订阅备份"
        description="仅保存在服务器受限目录，最多 10 份；恢复前自动备份，不恢复 VPN 密钥或系统路由"
        actions={
          <Button
            onClick={() =>
              void act("/api/backups/create", { name: "手动备份" }).then(() =>
                backups.refresh(),
              )
            }
          >
            创建备份
          </Button>
        }
      />
      <Table
        rows={backups.data?.items || []}
        rowKey={(r) => String(r.id)}
        columnSizingKey="node-backups"
        showAutoWidth={false}
        columns={[
          { key: "name", label: "名称", fixedWidth: 104, render: (r) => text(r.name) },
          {
            key: "created",
            label: "时间",
            render: (r) => timestamp(r.created),
          },
          {
            key: "counts",
            label: "节点 / 订阅",
            render: (r) =>
              text(r.node_count) + " / " + text(r.subscription_count),
          },
          {
            key: "version",
            label: "版本",
            render: (r) => text(r.app_version),
          },
          {
            key: "actions",
            label: "操作",
            render: (r) => (
              <>
                <Button onClick={() => setRestore(r)}>恢复</Button>
                <Button variant="danger" onClick={() => setRemove(r)}>
                  删除
                </Button>
              </>
            ),
          },
        ]}
      />
      {remove && (
        <Confirm
          title="删除节点与订阅备份"
          message={<p>永久删除「{text(remove.name)}」（{timestamp(remove.created)}）这份备份？</p>}
          danger
          onClose={() => setRemove(null)}
          onConfirm={() => {
            const id = remove.id;
            setRemove(null);
            void act("/api/backups/delete", { id }).then((ok) => {
              if (ok) return backups.refresh();
            });
          }}
        />
      )}
      {restore && (
        <Confirm
          title="恢复节点与订阅"
          message={
            <p>
              恢复“{text(restore.name)}
              ”。恢复前会创建自动备份，当前出口不在备份中时将拒绝恢复。
            </p>
          }
          onClose={() => setRestore(null)}
          onConfirm={() => {
            const id = restore.id;
            setRestore(null);
            void act("/api/backups/restore", { id });
          }}
        />
      )}
    </Panel>
  );
}
export function ICMPSettings({
  state,
  act,
  value,
  onChange,
  save,
  embedded = false,
}: {
  state: State;
  act: Act;
  value?: Dict;
  onChange?: (value: Dict) => void;
  save?: () => Promise<boolean>;
  embedded?: boolean;
}) {
  const [local, setLocal] = useState<Dict>(state.icmp_policy);
  const icmp = value || local,
    setIcmp = (next: Dict) => (onChange ? onChange(next) : setLocal(next));
  const content = (
    <>
      {!embedded ? (
        <PageHeader
          title="ICMP 检测"
          description="用于代理入口质量检测；禁 Ping 或无响应不会当作有效 100% 丢包参与评分"
        />
      ) : (
        <>
          <h3 className="settings-section-title">
            ICMP 检测
            <SettingInfo
              label="ICMP 检测"
              text="控制入口成功率与平均延迟的独立探测。"
            />
          </h3>
        </>
      )}
      <label className="check">
        <input
          type="checkbox"
          checked={!!icmp.enabled}
          onChange={(e) => setIcmp({ ...icmp, enabled: e.target.checked })}
        />
        启用 ICMP 检测
      </label>
      <div className="form-grid">
        {[
          ["interval", "检测间隔（秒，0 为仅手动）", 0, 3600],
          ["count", "每轮包数", 1, 20],
          ["size", "包大小（字节）", 0, 1400],
          ["timeout", "每包超时（秒）", 1, 5],
        ].map(([key, label, min, max]) => (
          <Field key={key} label={String(label)}>
            <NumberInput
              type="number"
              min={Number(min)}
              max={Number(max)}
              value={Number(icmp[String(key)])}
              onChange={(e) =>
                setIcmp({ ...icmp, [String(key)]: Number(e.target.value) })
              }
            />
          </Field>
        ))}
      </div>
      {save && (
        <SaveCard
          dirty={hasChanges(icmp, state.icmp_policy)}
          title="ICMP 检测"
          disabled={state.read_only}
          defaults={() =>
            setIcmp({
              enabled: false,
              interval: 300,
              count: 20,
              size: 56,
              timeout: 2,
            })
          }
          discard={() => setIcmp(structuredClone(state.icmp_policy))}
          save={save}
        />
      )}
      {!onChange && (
        <SaveCard
          dirty={hasChanges(icmp, state.icmp_policy)}
          title="ICMP 检测"
          defaults={() =>
            setIcmp({
              enabled: false,
              interval: 300,
              count: 20,
              size: 56,
              timeout: 2,
            })
          }
          discard={() => setIcmp(structuredClone(state.icmp_policy))}
          disabled={state.read_only}
          save={() => act("/api/icmp-policy", icmp)}
        />
      )}
    </>
  );
  return embedded ? (
    <section className="monitor-icmp-section settings-section">
      {content}
    </section>
  ) : (
    <Panel>{content}</Panel>
  );
}
function ManagerServicePanel({ state, act }: { state: State; act: Act }) {
  const resource = useResource<Dict>("/api/manager/service", 5000);
  const [confirm, setConfirm] = useState("");
  const [pending, setPending] = useState(false);
  const [scheduled, setScheduled] = useState(false);
  const [message, setMessage] = useState("");
  const [failure, setFailure] = useState("");
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  useEffect(
    () => () => {
      if (timer.current) clearTimeout(timer.current);
    },
    [],
  );
  const data = resource.data;
  const labels: Record<string, string> = {
    start: "启动",
    stop: "停止",
    restart: "重启",
    enable: "启用",
    disable: "停用",
  };
  return (
    <Panel className="component-service-panel manager-service-panel">
      <PageHeader
        title="服务管理"
        icon={<span className="settings-foxray-logo"><HomeHeaderToggleIcon /></span>}
        description={
          <ul>
            <li><strong>管理范围：</strong>这里只控制 FoXray 网页管理服务；Xray 核心和 VPN 接口由各自的服务单元维护。</li>
            <li><strong>立即操作：</strong><ul>
              <li>启动、停止、重启分别执行 <code>systemctl start / stop / restart foxray.service</code> 中对应的操作。</li>
              <li>停止管理服务后，当前网页将无法响应。</li>
            </ul></li>
            <li><strong>开机自启：</strong>启用、停用分别执行 <code>systemctl enable / disable foxray.service</code>；只修改自启状态，不立即启动或停止服务。</li>
            <li><strong>恢复网页：</strong><ol>
              <li>使用 SSH 或服务器控制台登录。</li>
              <li>执行 <code>systemctl start foxray.service</code>，再重新访问管理地址。</li>
            </ol></li>
          </ul>
        }
      />
      <div className="service-control-frame">
        <dl className="service-values">
          <div>
            <dt>服务名称</dt>
            <dd>foxray.service</dd>
          </div>
          <div>
            <dt>服务状态</dt>
            <dd>
              <span
                className={
                  data?.state === "active"
                    ? "accent"
                    : ["inactive", "failed", "dead"].includes(
                          String(data?.state),
                        )
                      ? "poor"
                      : "muted"
                }
              >
                {text(data?.state)}
              </span>{" "}
              /{" "}
              <span
                className={
                  data?.substate === "running"
                    ? "accent"
                    : data?.substate === "dead"
                      ? "poor"
                      : "muted"
                }
              >
                {text(data?.substate)}
              </span>
            </dd>
          </div>
          <div>
            <dt>开机自启</dt>
            <dd
              className={
                data ? (data.autostart ? "accent" : "metric-orange") : "muted"
              }
            >
              {data ? (data.autostart ? "enabled" : "disabled") : "读取中"}
            </dd>
          </div>
        </dl>
        <div className="service-actions">
          {Object.entries(labels).map(([action, label]) => (
            <Button
              key={action}
              disabled={
                pending ||
                scheduled ||
                state.read_only ||
                !data?.available ||
                (action === "start" && data?.state === "active") ||
                (action === "stop" && data?.state !== "active") ||
                (action === "enable" && !!data?.autostart) ||
                (action === "disable" && !data?.autostart)
              }
              variant={action === "stop" ? "danger" : "secondary"}
              onClick={() => setConfirm(action)}
            >
              {label}
            </Button>
          ))}
        </div>
      </div>
      <VersionPanel service="foxray" act={act} current={state.version} />
      {message && <p className="hint">{message}</p>}
      <ErrorLine error={failure || resource.error} />
      {confirm && (
        <Confirm
          title={labels[confirm] + " FoXray 管理服务"}
          danger={confirm === "stop"}
          message={
            <p>
              {confirm === "stop"
                ? "约 3 秒后停止管理服务，网页随之断开。请确保可以通过 SSH 执行 systemctl start foxray.service 恢复。"
                : confirm === "restart"
                  ? "约 3 秒后重启管理服务，页面会短暂断开并自动重连。"
                  : confirm === "enable" || confirm === "disable"
                    ? "仅修改 FoXray 管理服务的开机启动状态，不立即启停服务。"
                    : "启动 FoXray 管理服务。"}
            </p>
          }
          onClose={() => setConfirm("")}
          onConfirm={() => {
            const action = confirm;
            setConfirm("");
            setPending(true);
            setFailure("");
            void api<Dict>("/api/manager/service", { action, confirmed: true })
              .then((result) => {
                setMessage(String(result.message || "操作已完成"));
                if (result.scheduled) {
                  setScheduled(true);
                  timer.current = setTimeout(() => {
                    setScheduled(false);
                    void resource.refresh();
                  }, 10000);
                } else void resource.refresh();
              })
              .catch((error) => setFailure(errorMessage(error)))
              .finally(() => setPending(false));
          }}
        />
      )}
    </Panel>
  );
}

export function Settings({ state, act }: { state: State; act: Act }) {
  return (
    <SettingsSaveProvider>
      <ManagerServicePanel state={state} act={act} />
      <ModuleSettings state={state} act={act} />
      <GlobalPreferencesCards act={act} />
    </SettingsSaveProvider>
  );
}

export const unusedColumns: Column<Dict>[] = [];
void list;
