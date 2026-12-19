import { GLOBAL_SETTINGS_ANCHORS, remember } from "./navigation";
import { PageBackgroundIcon } from "./page_background";
import { HomeClockIcon, PageDisplayRangeIcon } from "./requirement_icons";
import { ToolbarDrafts } from "./toolbar_drafts";
import { useDraftGuard } from "./drafts";
import { ProxyLive } from "./proxy_live";
import { LiveTopologySettings } from "./live_topology";
import type { SimulationQuery } from "./route_simulation";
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
import { NodeDetectionSettings, GlobalPreferencesCards } from "./monitoring_settings";
import { useTimeRange, TimeRangeControl, type TimeRange } from "./time_range";
import { TimeAxisTick, timeTicks, formatAxisTime } from "./chart_layout";
import { ModuleSettings } from "./modules";
import type { OperationNotice } from "./task_center";
import { explicitRoutingSets, RuleSetsEditor } from "./custom_rules";
import { SaveCard, SettingsSaveProvider, SettingsSavePanel } from "./settings_save";
import {
  AlignedAxisTick,
  CHART_AXIS_WIDTH,
  CHART_MARGIN,
  TREND_MARGIN,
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
  Users,
  Globe,
  Shield,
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
import { latencyText, latencySeries, LatencyStats, LatencyTip, NodeLatencyTip, phaseHelp, phases, type Phase } from "./latency_phases";

function RecentDots({ rows, kind, warp }: { rows: Dict[]; kind: string; warp: boolean }) {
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
            (r.first_request ? (!r.attempts ? "unmeasured" : !r.successes ? "bad" : r.successes < r.attempts ? "partial" : "") : (
              kind === "https"
                ? r.ok
                : r.latency != null && Number(r.latency) >= 0
            )
              ? ""
              : "bad")
          }
          title={timestamp(r.time) + " · " + (r.first_request ?
            "复用均值 "+(validMonitorLatency(r.reuse_ms) ? latencyText(r.reuse_ms) : r.reuse_attempts ? "检测失败" : "无复用样本")+
            " · 请求成功 "+r.successes+"/"+r.attempts+" · 末轮首访 "+(validMonitorLatency(r.latency) ? latencyText(r.latency) : r.latency==null ? "未检测" : "失败")
            : (warp || kind==="https" ? "旧口径 " : "") + (validMonitorLatency(r.latency) ? latencyText(r.latency) : "检测失败"))}
        />
      ))}
    </div>
  );
}
export function History({
  state,
  module: selectedModule,
  range,
  viewControl,
  wireGuardPeers,
  wireGuardICMP,
}: {
  state: State;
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
  const defaults: Filters = {
    ...filterDefaults,
    sort: module !== "xray" ? "latency" : filterDefaults.sort,
    direction: isWireGuard ? 1 : filterDefaults.direction,
    status: module !== "xray" ? "all" : "enabled",
  };
  const [filters, setFilters] = useState<Filters>(defaults),
    [selectedKind, setKind] = useState("reuse"),
    [target, setTarget] = useState("all"),
    [peerTarget, setPeerTarget] = useState("all");
  const kind = isWireGuard || !isWarp && selectedKind === "icmp" ? "icmp" : "https";
  const dual = isWarp;
  const monitor = record(state.monitoring_items);
  const paused = isWarp ? record(monitor.warp).latency === false
    : state.config.latency_enabled === false || Number(state.config.interval) === 0;
  const healthOnly = isWarp ? monitor._warp_health_only : state.config.latency_health_only;
  const byNode = !isWarp && kind === "https";
  const nodeMetric = selectedKind==="first" ? "首次访问" : selectedKind==="compare" ? "全部请求" : "连接复用";
  const [hidden, setHidden] = useState<Phase[]>(["first","legacy"]);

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
  const tunnel = latencySeries(isWarp ? [series.warp || []] : []);
  const {points, keys} = tunnel;
  const enabledKeys = keys.filter(k => !hidden.includes(k));
  const visible = enabledKeys.length ? enabledKeys : keys;
  const toggle = (key: Phase) => {
    const next = visible.includes(key) ? visible.filter(k => k !== key) : [...visible, key];
    setHidden(next.length ? keys.filter(k => !next.includes(k)) : []);
  };
  const domain: [number, number] = [
    Number(data?.start || Date.now() / 1000 - 86400),
    Number(data?.end || Date.now() / 1000),
  ];
  const otherChart = dual ? points : byNode ? [] : nodes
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
  const perNode = byNode ? nodes.map((node,index)=>{
    const rows = series[node.id] || [];
    const metric = (row: Dict) => selectedKind==="compare" ? row.latency : record(row[selectedKind]).latency;
    const line = rows.map(row=>({time:Number(row.time), value:validMonitorLatency(metric(row)) ? metric(row) : null}));
    return {node,index,rows,line,color:colors[index % colors.length],data:latencySeries([rows])};
  }) : [];
  const atTime = new Map<number,{name:string;color:string;row:Dict}[]>();
  for(const {node,rows,color} of perNode) for(const row of rows){
    const time=Number(row.time), entries=atTime.get(time) || [];
    entries.push({name:node.name,color,row});
    atTime.set(time,entries);
  }
  const chart = byNode ? Array.from(atTime.keys(),time=>({time})).sort((a,b)=>a.time-b.time) : otherChart;
  const hasMetric = !byNode || perNode.some(n=>n.line.some(r=>r.value!=null));
  return (
    <>
      {!isWarp && <Panel className="latency-controls">
        <PageHeader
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
                  filters.status !== defaults.status ||
                  filters.sort !== defaults.sort ||
                  filters.direction !== defaults.direction ||
                  (byNode && selectedKind!=="reuse") || kind==="icmp" && !isWireGuard ||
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
                  setFilters(defaults);
                  setKind("reuse");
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
            <select value={selectedKind} onChange={(e) => setKind(e.target.value)}>
              <option value="reuse">连接复用</option>
              <option value="first">首次访问</option>
              <option value="compare">全部请求（含旧记录）</option>
              <option value="icmp">ICMP 延迟</option>
            </select>
          </Field>}
        </FilterBar>
        <ErrorLine error={error || recent.error} />
      </Panel>}
      <div className="monitor-view-layout" data-module={module} data-view="latency">
        <Panel className={"monitor-chart-card"+(isWarp?" warp-latency-card":"")}>
          <PageHeader
            title={dual ? "延迟监控" : byNode ? nodeMetric+"延迟" : "ICMP 延迟"}
            actions={isWarp && <>
              <Button onClick={() => { void refresh(); void recent.refresh(); }}><RefreshCw size={14} /> 刷新</Button>
              <ResetFilters active={timeRange.isChanged || hidden.join()!=="first,legacy"} summary={timeRange.label}
                onClick={()=>{timeRange.reset();setHidden(["first","legacy"]);}} />
              <TimeRangeControl range={timeRange} />
            </>}
            icon={
              kind === "https" ? (
                <TrueLatencyIcon size={20} />
              ) : (
                <Radio size={20} />
              )
            }
            tone={kind === "https" ? "blue" : "purple"}
            titleExtra={dual ? <LatencyStats data={tunnel}/> :
              <div className="inline-metrics chart-inline-stats">
                <span>
                  <NodeManagementIcon size={14} className="traffic-total" />
                  {isWireGuard ? "有记录的曲线" : "有数据的节点"}{" "}
                  <strong>
                    {
                      byNode ? perNode.filter(n=>n.line.some(r=>r.value!=null)).length : nodes.filter(
                        (n) => (data?.series[n.id] || []).length > 0,
                      ).length
                    }{" "}
                    / {nodes.length}
                  </strong>
                </span>
              </div>
            }
            description={kind==="https" ? phaseHelp+(dual?" 点击图例查看首访和旧口径。":" 每条曲线对应一个节点，缺少该指标的窗口不补零。") : "按收到的包数加权，旧记录缺少收包数时沿用当轮代表值。全部失败时保留断点。"}
          />
          {isWarp && <ErrorLine error={error} />}
          {kind === "https" && (paused || healthOnly === true) && <small className="muted">
            {paused ? "真连接检测已关闭" : "仅健康检测"}，仅显示已有历史
          </small>}
          {dual && points.length > 0 && !points.some(point => visible.some(k => point[k] != null)) &&
            <small className="muted">{visible.length === 1 && visible[0] === "reuse"
              ? tunnel.summary.reuse.attempts ? "复用请求均失败" : "暂无确认复用的请求"
              : "所选指标暂无有效样本"}，可点击图例切换指标</small>}
          <div className="host-chart">
            {chart.length && hasMetric ? (
              <ResponsiveContainer width="100%" height="100%">
                <LineChart data={chart} margin={TREND_MARGIN}>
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
                  {dual ? <Tooltip filterNull={false} content={({active,activeIndex}) =>
                    active ? <LatencyTip point={points[Number(activeIndex)]} visible={visible}/> : null
                  }/> : byNode ? <Tooltip filterNull={false} content={({active,label})=>active ?
                    <NodeLatencyTip time={Number(label)} entries={atTime.get(Number(label)) || []}/> : null}/> : <Tooltip
                    labelFormatter={(v) => timestamp(v)}
                    formatter={(value) => latencyText(value)}
                    contentStyle={{background: "var(--card)", border: "1px solid var(--line)", borderRadius: "var(--radius)"}}
                  />}
                  {dual ? <Legend height={24} content={() => <div className="phase-legend">
                    {keys.map(key => <button key={key} type="button" aria-pressed={visible.includes(key)} onClick={() => toggle(key)}>
                      <i style={{borderColor: phases[key].color, borderTopStyle: key === "legacy" ? "dashed" : "solid"}} />
                      {phases[key].name}
                    </button>)}
                  </div>}/> : byNode ? null : <Legend height={24} itemSorter={isWireGuard || usesMonitorLatencyOrder
                    ? (item) => legendOrder.get(String(item.dataKey)) ?? nodes.length
                    : "value"} />}
                  {dual && visible.map(key => <Line key={key} name={phases[key].name} dataKey={key}
                    stroke={phases[key].color} strokeWidth={1.8} strokeDasharray={key === "legacy" ? "5 4" : undefined}
                    dot={({cx,cy,index}) => {
                      const isolated = points[index-1]?.[key] == null && points[index+1]?.[key] == null;
                      if (cx == null || cy == null || points[index]?.[key] == null || (!isolated && points.length >= 60)) return null;
                      return <circle key={index} cx={cx} cy={cy} r={2} fill={phases[key].color}/>;
                    }} connectNulls={false} isAnimationActive={false}/>)}
                  {byNode && perNode.map(({node,index,color,line})=>(
                    <Line key={node.id} name={node.name} dataKey={node.id}
                      data={line.map(r=>({time:r.time,[node.id]:r.value}))}
                      stroke={color} strokeWidth={1.8} isAnimationActive={false} connectNulls={false}
                      dot={({cx,cy,index:i})=>{
                        if(cx==null||cy==null||line[i]?.value==null||
                          (line.length>=60 && (line[i-1]?.value!=null || line[i+1]?.value!=null)))return null;
                        return <circle key={index+"-"+i} cx={cx} cy={cy} r={2} fill={color}/>;
                      }}/>
                  ))}
                  {!dual && !byNode && nodes.map((n, i) => (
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
            ) : (
              <Empty>{byNode && chart.length && selectedKind!=="compare" ? "所选时段没有有效的"+nodeMetric+"样本，可切换至「全部请求」查看旧记录。" : "所选时间范围暂无检测记录"}</Empty>
            )}
          </div>
          {byNode && !!perNode.length && <div className="node-latency-summary">
            {perNode.map(({node,data,color})=><div key={node.id}>
              <b title={node.name}><i style={{background:color}}/>{node.name}</b>
              <LatencyStats data={data}/>
            </div>)}
          </div>}
        </Panel>
        <Panel className="monitor-chart-card">
          <h3 className="metric-heading tone-blue">
            <Timer size={20} />
            最近检测
            {kind==="https" && <SettingInfo label="最近检测" text="每个点对应一个历史窗口。绿色为全部请求成功，橙色为部分失败，红色为全部失败，灰色为未检测。悬浮查看复用均值、请求成功数与末轮首访。旧点仅有代表值。"/>}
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
                    : <RecentDots rows={rows} kind={kind} warp={isWarp} />}
                </div>
              );
            })}
          </PaginatedCards>
          {!nodes.length && <Empty />}
        </Panel>
      </div>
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
      <input aria-label="搜索日志" placeholder="搜索已加载的时间、类型或内容" value={query} onChange={event => setQuery(event.target.value)} />
    </AdaptiveSearch>
    <ResetFilters active={!!term || Object.values(filters).some(Boolean)} onClick={() => { setQuery(""); setFilters({}); setSort({ key: defaultSort, direction: -1 }); resetExtra?.(); }} />
    <ExportButton name={name} rows={rows} columns={exportColumns} />
  </>;
  return { rows, columns, tools, filtered: !!term || Object.values(filters).some(Boolean) };
}

export function Operations({
  kind = "",
  title = "操作日志",
}: {
  kind?: string;
  title?: string;
}) {
  const { isLogRead: isWithinReadState, markRead, markAllLogsRead, saving } = useReadState();
  type LogPage = { items: Operation[]; next?: string };
  const path = kind === "probe" ? "/api/detection-logs" : "/api/operations";
  // The poller always owns the latest page. Only explicit history requests advance the cursor.
  const { data, error, refresh } = useResource<LogPage>(path, 10000);
  const [archive, setArchive] = useState<LogPage | null>(null);
  const [loadingOlder, setLoadingOlder] = useState(false);
  const [archiveError, setArchiveError] = useState("");
  const [detail, setDetail] = useState<Dict | null>(null);
  const [failure, setFailure] = useState("");
  const olderRequest = useRef<AbortController | null>(null);
  const detailRequest = useRef<AbortController | null>(null);
  useEffect(() => () => {
    olderRequest.current?.abort();
    detailRequest.current?.abort();
  }, []);
  const merge = (items: Operation[]) => [...new Map(items.map(row => [row.id, row])).values()];
  const rows = merge([...(archive?.items || []), ...(data?.items || [])]);
  const before = archive ? archive.next : data?.next;
  // Once history is expanded, retain rows displaced by incoming entries.
  useEffect(() => {
    if (!data) return;
    setArchive(old => {
      if (!old) return null;
      const latest = new Set(data.items.map(row => row.id));
      // Do not silently bridge a gap after a long absence or a burst larger than one page.
      if (!old.items.some(row => latest.has(row.id))) return null;
      return { ...old, items: merge([...old.items, ...data.items]) };
    });
  }, [data]);
  const loadOlder = async () => {
    if (!before || olderRequest.current) return;
    const controller = new AbortController();
    olderRequest.current = controller;
    setLoadingOlder(true);
    setArchiveError("");
    try {
      const page = await api<LogPage>(path + "?before=" + encodeURIComponent(before), undefined, controller.signal);
      if (!controller.signal.aborted) setArchive(old => ({
        next: page.next,
        items: merge([...page.items, ...rows, ...(old?.items || [])]),
      }));
    } catch (e) {
      if (!controller.signal.aborted) setArchiveError(errorMessage(e));
    } finally {
      if (!controller.signal.aborted) setLoadingOlder(false);
      olderRequest.current = null;
    }
  };
  const showDetail = async (row: Operation) => {
    detailRequest.current?.abort();
    const controller = new AbortController();
    detailRequest.current = controller;
    setFailure("");
    try {
      const result = await api<Dict>("/api/operations/" + encodeURIComponent(row.id), undefined, controller.signal);
      if (controller.signal.aborted) return;
      setDetail(result);
      if (kind === "probe") markRead(logReadKeys(row));
    } catch (e) {
      if (!controller.signal.aborted) setFailure(errorMessage(e));
    }
  };
  const widthKey = `logs-${kind || "operations"}`;
  const logScope = () => kind === "probe" ? "probes" : "operations";
  const isLogRead = (row: Operation) => kind !== "probe" || row.read === true || isWithinReadState(logScope(), row.time, logReadKeys(row));
  const read = (row: Operation) => isLogRead(row) ? "已读" : "未读";
  const status = (row: Operation) => row.status === "partial" ? "部分成功" : row.status === "error" ? "失败" : "成功";
  const table = useLogTable(rows, { time: row => row.time, date: row=>timestamp(row.time), action: row=>row.action, message: row=>row.message, read, status }, "time");
  return (
    <Panel className="log-table-panel">
      <PageHeader
        title={title}
        description={kind === "probe"
          ? "查看详情、标记筛选结果或确认整个分类后，已读状态保存到服务端，同环境共享。筛选只处理已加载记录，整类操作包含截止时间前未加载的记录。"
          : "操作日志统一自动标为已读，仅用于记录和追溯；成功、失败与部分成功结果均保留，按服务器日志保留策略清理。"}
        actions={<>
          <Button onClick={() => void refresh()}>刷新</Button>
          {table.tools(widthKey, title, [["时间", row => timestamp(row.time)], ["类型", row => row.action], ["操作内容", row => row.message], ["阅读状态", read], ["结果", status]])}
          {kind === "probe" && <MarkAllReadButton filtered={table.filtered} count={table.rows.length}
              disabled={saving || !(rows).some(r => !isLogRead(r))}
              canMatch={table.rows.some(r=>!isLogRead(r))}
              onMatch={()=>markRead(table.rows.filter(r=>!isLogRead(r)).flatMap(logReadKeys))}
              cutoff={Math.max(0,...(rows).map(r=>Number(r.time)))}
              onClick={() => markAllLogsRead(rows, logScope, r => r.time, logReadKeys)} />}
        </>}
      />
      <ErrorLine error={error || archiveError || failure} />
      <Table
        columnSizingKey={widthKey}
        footerActions={before && (
          <Button disabled={loadingOlder} onClick={() => void loadOlder()}>
            {loadingOlder ? "加载中…" : "加载更早记录"}
          </Button>
        )}
        rows={table.rows}
        rowKey={(r) => r.id}
        columns={table.columns([
          { key: "serial", label: "序号", render: (_, i) => i + 1 },
          {
            key: "time",
            label: "时间 / 类型",
            render: (r) => (
              <>
                <span className="compact-log-state">{status(r)} · {read(r)}</span>
                <span className="log-display-time">{timestamp(r.time)}</span>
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
                onClick={() => void showDetail(r)}
              >
                {labelIcon("查看日志", 18)}
              </Button>
            ),
          },
        ], ["read", "status"])}
      />
      {detail && (
        <Modal
          title={title + "详情"}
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
  const { isLogRead: isWithinReadState, markRead, markAllLogsRead, saving } = useReadState();
  const [detail, setDetail] = useState<Dict | null>(null);
  const { data, error, refresh } = useResource<{ items: Dict[] }>(
    "/api/switches",
    5000,
  );
  const isLogRead = (row: Dict) => row.read === true || isWithinReadState("switches", row.time, switchReadKeys(row));
  const read = (row: Dict) => isLogRead(row) ? "已读" : "未读";
  const method = (row: Dict) => row.method === "auto" ? "自动" : "手动";
  const status = (row: Dict) => row.status === "success" ? "成功" : "失败";
  const table = useLogTable(data?.items || [], { t: row => Number(row.time), date: row=>timestamp(row.time), method, source: row => text(row.source), target: row => text(row.target), duration: row => Number(row.duration) || 0, error: row => text(row.error), read, status }, "t");
  return (
    <Panel className="log-table-panel">
      <PageHeader
        title="切换日志"
        description="记录最近 500 次出口切换，含自动／手动与失败原因；保存于服务器"
        actions={<>
          <Button onClick={() => void refresh()}>刷新</Button>
          {table.tools("logs-switches", "切换日志", [["时间", row => timestamp(row.time)], ["方式", method], ["原出口", row => row.source], ["目标出口", row => row.target], ["耗时（秒）", row => row.duration], ["原因", row => row.error], ["阅读状态", read], ["结果", status]])}
          <MarkAllReadButton filtered={table.filtered} count={table.rows.length}
              disabled={saving || !(data?.items || []).some(r => !isLogRead(r))}
              canMatch={table.rows.some(r=>!isLogRead(r))}
              onMatch={()=>markRead(table.rows.filter(r=>!isLogRead(r)).flatMap(switchReadKeys))}
              cutoff={Math.max(0,...(data?.items || []).map(r=>Number(r.time)))}
              onClick={() => markAllLogsRead(data?.items || [], () => "switches", r => r.time, switchReadKeys)} />
        </>}
      />
      <ErrorLine error={error} />
      <Table
        columnSizingKey="logs-switches"
        rows={table.rows}
        rowKey={(r) => String(r.time) + String(r.target)}
        columns={table.columns([
          { key: "i", label: "序号", render: (_, i) => i + 1 },
          { key: "t", label: "时间", render: (r) => <><span className="compact-log-state">{status(r)} · {read(r)}</span><span className="log-display-time">{timestamp(r.time)}</span></> },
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
            <dd className="accent" title={versionLabel(data.version, "")}>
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
              <dd className={tunnel.connected ? "accent" : "muted"}>{tunnel.connected ? "已连接" : text(tunnel.state)}</dd>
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
  const [proxyTab,setProxyTab]=useState(()=>{
    const saved=localStorage.getItem("foxray.proxy.tab");
    if(saved==="live"||!saved)return "dns-live";
    if(saved==="dns")return "config";
    if(saved==="exclusions")return "advanced";
    if(saved==="exits")return "auto-switch";
    if(saved==="config"&&localStorage.getItem("foxray.proxy.config.tab")==="advanced")return "advanced";
    return ["dns-live","proxy-live","config","advanced","auto-switch","dns-diagnostic","path-diagnostic"].includes(saved)?saved:"dns-live";
  });
  useEffect(()=>{
    if(!network)return;
    const restore=(event:Event)=>{setSimulation(undefined);setProxyTab((event as CustomEvent).detail)};
    window.addEventListener("foxray:proxy-tab",restore);
    return ()=>window.removeEventListener("foxray:proxy-tab",restore);
  },[network]);
  const [simulation,setSimulation]=useState<SimulationQuery>();
  const openDiagnostic=(query: SimulationQuery)=>{
    setSimulation(query);
    setDNSFocus(0);
    setProxyTab("dns-diagnostic");
    localStorage.setItem("foxray.proxy.tab","dns-diagnostic");
    localStorage.removeItem("foxray.proxy.config.tab");
  };
  const [dnsFocus,setDNSFocus]=useState(0);
  const openDNSConfig=()=>{setDNSFocus(v=>v+1);setProxyTab("config");localStorage.setItem("foxray.proxy.tab","config");localStorage.removeItem("foxray.proxy.config.tab")};
  const basic=network && proxyTab==="config";
  const advanced=network && proxyTab==="advanced";
  const automatic=network && proxyTab==="auto-switch";
  const lastProxyConfigTab = useRef<string>("config");
  if (basic || advanced || automatic) lastProxyConfigTab.current = proxyTab;
  const warpMode = useResource<{ active: boolean; dns_active?: boolean; lan_active?: boolean; lan_dns_mode?: string; restore_on_start?: boolean }>("/api/warp/host-mode", 5000, state.components.warp && (basic || advanced || automatic));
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
    !network && state.components.xray,
  );
  const bypass = useResource<{ targets: Dict[]; manual: string[] }>(
    "/api/bypass",
    60000,
    advanced,
  );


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
  const canSaveWarp = (warpDraft !== undefined && hasChanges(warpDraft,savedWarp)) ||
    (warpMode.data?.active === true && (!warpMode.data.restore_on_start || warpMode.data.dns_active === false)) ||
    (warpMode.data?.active === false && warpMode.data.restore_on_start === true);
  useDraftGuard("代理与分流配置",network && ((dirty && hasChanges(draft,state.config)) || (!!warpDraft && canSaveWarp)));
  const showXrayPolicy = network && (state.components.xray || warpConfig.mode==="warp-host");
  const saveWarpConfig = async (xrayAlreadyDisabled = false) => {
    const enable = warpConfig.mode === "warp-host";
    setPrepareXray(!enable && warpConfig.mode === "xray" && warpMode.data?.active === true);
    if (enable && xrayActive && !xrayAlreadyDisabled) {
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
    dns_upstream_transport: "udp_prefer",
    domain_identification: false,
    dns_force_proxy: false,
    dns_direct_fallback: true,
    block_proxy_quic: false,
    lan_dns_intercept: true,
    dns_proxy_servers: DEFAULT_PROXY_DNS,
  };
  const detectDefaults = {
    speed_url: "https://cachefly.cachefly.net/100mb.test",
    speed_timeout: 15,
    speed_enabled: true,
    speed_size_mb: 50,
    speed_concurrency: 1,
  };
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
      {network && <ModuleHeading title="代理" description="实时观测与统一配置" tabs={[["dns-live","DNS分流"],["proxy-live","代理分流"],["config","分流配置"],["advanced","高级设置"],["auto-switch","自动切换"],["dns-diagnostic","DNS诊断"],["path-diagnostic","转发路径诊断"]]} value={proxyTab} onChange={v=>{setSimulation(undefined);setDNSFocus(0);setProxyTab(v);localStorage.setItem("foxray.proxy.tab",v);localStorage.removeItem("foxray.proxy.config.tab")}} />}
      {network && <ProxyLive state={state} active={proxyTab} onLocateDraft={() => {
        const targetTab = lastProxyConfigTab.current || "config";
        setDNSFocus(0);
        setProxyTab(targetTab);
        localStorage.setItem("foxray.proxy.tab", targetTab);
        localStorage.removeItem("foxray.proxy.config.tab");
      }} />}
      {advanced && <LiveTopologySettings state={state} />}
      {(basic||advanced||automatic) && !state.components.warp && (draft.selected==="warp"||JSON.stringify(draft.rule_sets).includes('"warp"')) && <p className="warning">配置仍引用 WARP；模块已停用，设置保留，请启用模块或修改引用。</p>}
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
        {(basic||advanced) && <Panel className="xray-proxy-panel">
          <PageHeader
            title={advanced ? "直连与接管排除" : "接管与代理分流"}
            icon={advanced ? <ProxyDirectIcon size={20} /> : <ProxySplitIcon size={20} />}
            description="选择接管流量的模块，再按模式配置分流、DNS 和出口。"
          />
          {basic && <><SettingsSection title="接管模式" className="xray-routing-section">
            <div className="form-grid" aria-label="分流与接管">
              <Field label="接管模式" info={warpConfig.mode === "warp-host"
                ? "公网 IPv4 TCP、UDP 和 ICMP 按活动规则选择直连、WARP 或阻断；DNS 按同一规则选择上游。域名规则需要查询经过 FoXray，IPv6 保留系统路由。"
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
                      update("enabled",false);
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
                <Field label="LAN DNS 模式" info="接管经过 FoXray 的 IPv4 TCP/UDP 53 查询，按活动分流规则选择直连或 WARP 上游。代理查询失败不回退直连；内网域名保留内网 DNS。">
                  <select aria-label="LAN DNS 模式" value={warpConfig.lanDNSMode}
                    disabled={state.read_only || warpModeBusy}
                    onChange={event => setWarpDraft({ ...warpConfig, lanDNSMode: event.target.value })}>
                    <option value="client">沿用客户端设置</option>
                    <option value="smart">智能接管</option>
                    <option value="force">强制接管（按规则选择上游）</option>
                  </select>
                </Field>
              )}
              {showXrayPolicy && warpConfig.mode==="xray" && (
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
                draftOnly
                warpOnly={warpConfig.mode === "warp-host"}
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
                onSave={() => setConfirm("save")}
                onChange={chooseRoutingSet}
              />
            )}
          </SettingsSection>
          </>}
          {showXrayPolicy && <>
          {advanced && <>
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
          </>}
        </Panel>}
        {network && proxyTab === "dns-diagnostic" && <DNSDiagnostic state={state} act={act} draft={draft} initial={simulation} />}
        {network && proxyTab === "path-diagnostic" && <Diagnostics act={act} />}
        {!network && state.components.xray && <SettingsSaveProvider expected={3}>
          <NodeDetectionSettings module="xray" act={act} serviceView />
          <Panel className="xray-detection-panel">
          <PageHeader title="速度检测" description="单独设置按需测速，不影响真连接延迟检测。" />
          <SettingsSection className="detection-section">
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
          <SaveCard
            dirty={Object.keys(detectDefaults).some(key=>draft[key]!==state.config[key])}
            title="速度检测"
            defaults={()=>restoreCard(detectDefaults)}
            discard={()=>restoreCard(detectDefaults,true)}
            disabled={state.read_only}
            save={()=>act("/api/config",Object.fromEntries(Object.keys(detectDefaults)
              .filter(k=>draft[k]!==state.config[k]).map(k=>[k,draft[k]])))}
          />
          </Panel>
          <ICMPSettings state={state} act={act} value={icmpDraft}
            onChange={setIcmpDraft} save={()=>act("/api/config",{icmp_policy:icmpDraft})} />
        </SettingsSaveProvider>}
        {state.components.xray && automatic && <Panel className="xray-selection-panel">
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
                  {(state.components.warp||draft.selected==="warp") && <option value="warp">WARP（内置出口{state.components.warp?"":" · 模块停用"}）</option>}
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
        </Panel>}
        {basic && <DNSManager state={state} value={draft} onChange={update} act={act} focusDNS={dnsFocus} onDiagnose={openDiagnostic} />}{advanced && <DNSManager state={state} value={draft} onChange={update} act={act} advanced onOpenDNS={openDNSConfig} />}
        {network && (basic||advanced||automatic) && <SettingsSavePanel className="xray-savebar" label="代理与分流配置保存"
          hint={dirty || canSaveWarp ? "代理页内保留草稿，离开模块前请保存。实时拓扑独立保存。" : undefined}
          feedback={<ErrorLine error={warpModeError}/>}>
            <Button disabled={state.read_only||warpModeBusy} onClick={()=>{restoreCard(network?{...proxyDefaults,...switchDefaults,rule_sets:draft.rule_sets,active_rule_set:draft.active_rule_set,route_profile:draft.route_profile}:detectDefaults);if(network){if(state.components.warp&&(warpMode.data?.active||warpMode.data?.restore_on_start))setWarpDraft({...warpConfig,mode:"off",captureLAN:false,lanDNSMode:"client"});else setWarpDraft(undefined)}else setIcmpDraft({enabled:false,interval:60,count:20,size:56,timeout:2})}}>全部恢复默认</Button>
            <Button disabled={state.read_only||warpModeBusy} onClick={()=>{setDraft(structuredClone(state.config));setIcmpDraft(structuredClone(state.icmp_policy));setDirty(false);setWarpDraft(undefined);setWarpModeError("")}}>放弃保存</Button>
            <Button variant="primary" highlighted={dirty||canSaveWarp} disabled={state.read_only||warpModeBusy||sum!==100||!draft.score_metrics.length||(!dirty&&!canSaveWarp)} onClick={()=>setConfirm("save")}>全部保存并应用</Button>
        </SettingsSavePanel>}
      </div>
      {confirm && (
        <Confirm
          title={
            confirm === "disable-for-warp"
              ? "先关闭 Xray 接管"
              : confirm === "rules"
              ? "保存并应用规则集"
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
            if (action === "save" && network && !dirty && canSaveWarp) {
              void saveWarpConfig();
              return;
            }
            void act(
              action === "save" || action === "proxy" || action === "rules"
                ? "/api/config"
                : "/api/proxy",
              action === "save"
                ? { ...Object.fromEntries(Object.keys(network ? {...proxyDefaults, ...switchDefaults} : detectDefaults).map(k => [k, k==="enabled" && network && (warpMode.data?.active||warpConfig.mode==="warp-host") ? false : draft[k]])), ...(!network ? {icmp_policy: icmpDraft} : {}) }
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
                        "dns_upstream_transport",
                        "dns_private_upstreams",
                        "domain_identification",
                        "dns_force_proxy",
                        "dns_direct_fallback",
                        "block_proxy_quic",
                        "lan_dns_intercept",
                        "dns_proxy_servers",
                      ].map((k) => [k, draft[k]]),
                    )
                  : { ...state.config, enabled: action === "enable" },
              undefined,
              action === "rules" ? setRuleSaveFeedback : undefined,
            ).then(async (ok) => {
              if (ok && action === "save" && network && canSaveWarp) await saveWarpConfig(true);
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
  const lan = data.scope === "lan", dns = String(data.protocol).startsWith("dns");
  const target = String(data.target).trim(), source = String(data.source).trim(), query = String(data.query).trim();
  const port = Number(data.port);
  const validSource = () => {
    if (!source.includes(":")) return source.split(".").length === 4 && source.split(".").every(p => /^(0|[1-9]\d{0,2})$/.test(p) && Number(p) <= 255);
    try { return /^[\da-f:.]+$/i.test(source) && new URL("http://[" + source + "]").hostname.startsWith("["); }
    catch { return false; }
  };
  const errors = {
    target: !target || /[\s/;]/.test(target) ? "请输入有效的目标 IP 或域名" : "",
    port: !isICMP && (!Number.isInteger(port) || port < 1 || port > 65535) ? "目标端口需为 1～65535 的整数" : "",
    source: lan && source && !validSource() ? "请输入有效的来源 IP 或留空" : "",
    query: dns && (!query || /\s/.test(query)) ? "请输入有效的 DNS 查询域名" : "",
  };
  const invalid = Object.values(errors).some(Boolean);
  const set = (k: string, v: unknown) => setData((old) => ({ ...old, [k]: v }));
  return (
    <>
      <Panel>
        <PageHeader
          title="路径探测"
          description="区分配置预计路径、核心事件确认的实际出站和目标响应；HTTPS测量首字节，DNS实际查询并验证A记录应答，TCP仅测建连、不代表应用可用。LAN来源只做规则模拟，实际请求由网关发起。"
        />
        <div className="form-grid">
          <Field label="判断范围">
            <select aria-label="路径判断范围"
              value={String(data.scope)}
              onChange={(e) => set("scope", e.target.value)}
            >
              <option value="host">本机</option>
              <option value="lan">LAN 客户端（规则模拟）</option>
            </select>
          </Field>
          {lan && <Field label="LAN 客户端来源 IP" hint="可留空，仅用于规则模拟。" error={errors.source}>
            <input aria-label="LAN 客户端来源 IP"
              value={String(data.source)}
              onChange={(e) => set("source", e.target.value)}
              placeholder="192.168.1.10"
            />
          </Field>}
          <Field label="目标 IP 或域名" error={errors.target}>
            <input
              value={String(data.target)}
              onChange={(e) => set("target", e.target.value)}
            />
          </Field>
          <Field label="协议">
            <select aria-label="路径探测协议"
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
          <Field error={errors.port} label="目标端口" hint={isICMP ? "ICMP 探测不使用端口。" : undefined}>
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
          {dns && <Field label="DNS查询域名" error={errors.query}><input aria-label="DNS查询域名" value={String(data.query || "")} onChange={e=>set("query",e.target.value)} /></Field>}
        </div>
        {invalid && <button className="link-button" type="button" onClick={e=>e.currentTarget.parentElement?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()}>定位第一个错误</button>}
        <Button
          variant="primary"
          disabled={diagnostic.pending || invalid}
          onClick={() => void diagnostic.run("/api/diagnostics", { ...data, target, source: lan ? source : undefined, query: dns ? query : undefined, port: isICMP ? undefined : port })}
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
  const { isLogRead: isWithinReadState, markRead, markAllLogsRead, saving } = useReadState();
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
  const isLogRead = (row: Operation) => row.read === true || (isFirewall(row) && Boolean(row.details?.ui_action)) || isWithinReadState(logScope(row), row.time, logReadKeys(row));
  const rows = (history.data?.items || []).filter(row =>
    (row.action === "diagnostic.result" || row.action === "diagnostic.finished") &&
    (!(scope || kind) || diagnosticKind(row) === (scope || kind)),
  );
  const read = (row: Operation) => isLogRead(row) ? "已读" : "未读";
  const type = (row: Operation) => ({firewall:"防火墙规则诊断",dns:"DNS诊断",path:"转发路径诊断"}[diagnosticKind(row)]);
  const status = (row: Operation) => row.status === "success" ? "通过" : "未全部通过";
  const table = useLogTable(rows, { time: row => row.time, date: row=>timestamp(row.time), type, action:row=>row.action, message: row => row.message+" "+diagnosticDisplayMessage(row), read, status }, "time");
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
            <MarkAllReadButton filtered={table.filtered} count={table.rows.length}
              disabled={saving || !(rows).some(r => !isLogRead(r))}
              canMatch={table.rows.some(r=>!isLogRead(r))}
              onMatch={()=>markRead(table.rows.filter(r=>!isLogRead(r)).flatMap(logReadKeys))}
              cutoff={Math.max(0,...(rows).map(r=>Number(r.time)))}
              onClick={() => markAllLogsRead(rows, logScope, r => r.time, logReadKeys)} />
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
            { key: "time", label: "时间", className: "diagnostic-log-time", render: (r) => <span className="diagnostic-log-timestamp"><span className="compact-log-state">{status(r)} · {read(r)}</span>{timestamp(r.time)}</span> },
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
              className: "diagnostic-log-actions", fixedWidth:96, inlineAction:true,
              render: (r) => (
                <div className="actions">
                  <Button iconOnly ariaLabel="查看日志" title="查看日志" size="compact" onClick={() => { setDetail(r); markRead(logReadKeys(r)); }}>{labelIcon("查看日志",18)}</Button>
                  <Button iconOnly ariaLabel="重新执行" title="重新执行" size="compact"
                    disabled={
                      readOnly || diagnostic.pending || !record(r.details).parameters
                    }
                    onClick={() =>
                      void diagnostic.run("/api/diagnostics/replay", {
                        id: r.id,
                      })
                    }
                  >
                    {labelIcon("刷新",18)}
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
              interval: 60,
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
              interval: 60,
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
            <dd className="accent">foxray.service</dd>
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

type SettingShortcut = {
  id: string;
  label: string;
  selector: string;
  icon: React.ReactNode;
};

const GLOBAL_SETTING_LINKS: SettingShortcut[] = [
  { id: "service", label: "服务管理", selector: GLOBAL_SETTINGS_ANCHORS.service, icon: labelIcon("服务管理", 14) },
  { id: "modules", label: "功能模块", selector: GLOBAL_SETTINGS_ANCHORS.modules, icon: labelIcon("功能模块", 14) },
  { id: "monitor", label: "监控总开关", selector: GLOBAL_SETTINGS_ANCHORS.monitor, icon: labelIcon("监控总开关", 14) },
  { id: "display", label: "显示范围", selector: GLOBAL_SETTINGS_ANCHORS.display, icon: <PageDisplayRangeIcon size={14} /> },
  { id: "background", label: "页面背景", selector: GLOBAL_SETTINGS_ANCHORS.background, icon: <PageBackgroundIcon size={14} /> },
  { id: "clock", label: "主页时钟", selector: GLOBAL_SETTINGS_ANCHORS.clock, icon: <HomeClockIcon size={14} /> },
  { id: "refresh", label: "读取与刷新", selector: GLOBAL_SETTINGS_ANCHORS.refresh, icon: labelIcon("刷新", 14) },
  { id: "data", label: "数据默认", selector: GLOBAL_SETTINGS_ANCHORS.data, icon: labelIcon("数据", 14) },
  { id: "account", label: "账号与登录", selector: GLOBAL_SETTINGS_ANCHORS.account, icon: <Users size={14} aria-hidden="true" /> },
  { id: "ddns", label: "DDNS", selector: GLOBAL_SETTINGS_ANCHORS.ddns, icon: <Globe size={14} aria-hidden="true" /> },
  { id: "https", label: "HTTPS", selector: GLOBAL_SETTINGS_ANCHORS.https, icon: <Shield size={14} aria-hidden="true" /> },
  { id: "backup", label: "配置备份", selector: GLOBAL_SETTINGS_ANCHORS.backup, icon: labelIcon("备份", 14) },
];

function SettingLinks() {
  const [active, setActive] = useState<string>("service");
  const [stuck, setStuck] = useState<boolean>(false);
  const navRef = useRef<HTMLElement | null>(null);
  const lockUntil = useRef<number>(0);

  const go = (id: string, selector: string) => {
    const node = document.querySelector<HTMLElement>(selector);
    if (!node) return;
    lockUntil.current = Date.now() + 700;
    setActive(id);
    remember("settings", "global", undefined, id);
    const scroller = document.querySelector<HTMLElement>(".page-scroll[data-scroll-page]");
    const navHeight = navRef.current ? navRef.current.getBoundingClientRect().height : 50;
    if (scroller) {
      const targetTop =
        scroller.scrollTop +
        node.getBoundingClientRect().top -
        scroller.getBoundingClientRect().top -
        navHeight -
        12;
      scroller.scrollTo({ top: Math.max(0, targetTop), behavior: "smooth" });
    } else {
      node.scrollIntoView({ behavior: "smooth", block: "start" });
    }
  };

  useEffect(() => {
    const scroller = document.querySelector<HTMLElement>(".page-scroll[data-scroll-page]");
    const target: EventTarget = scroller || window;
    let raf = 0;
    const sync = () => {
      raf = 0;
      const baseTop = scroller ? scroller.getBoundingClientRect().top : 0;
      const navRect = navRef.current?.getBoundingClientRect();
      const navHeight = navRect ? navRect.height : 50;
      const scrollTop = scroller ? scroller.scrollTop : window.scrollY;
      const isStuck = Boolean(navRect && scrollTop > 1 && navRect.top <= baseTop + 1);
      setStuck((old) => (old === isStuck ? old : isStuck));
      if (Date.now() < lockUntil.current) return;
      const threshold = baseTop + navHeight + 28;
      let current = GLOBAL_SETTING_LINKS[0].id;
      for (const item of GLOBAL_SETTING_LINKS) {
        const el = document.querySelector<HTMLElement>(item.selector);
        if (!el) continue;
        if (el.getBoundingClientRect().top <= threshold) current = item.id;
      }
      if (scroller && scroller.scrollTop + scroller.clientHeight >= scroller.scrollHeight - 24) {
        for (let i = GLOBAL_SETTING_LINKS.length - 1; i >= 0; i--) {
          if (document.querySelector(GLOBAL_SETTING_LINKS[i].selector)) {
            current = GLOBAL_SETTING_LINKS[i].id;
            break;
          }
        }
      }
      setActive((old) => (old === current ? old : current));
    };
    const onScroll = () => {
      if (!raf) raf = requestAnimationFrame(sync);
    };
    sync();
    target.addEventListener("scroll", onScroll, { passive: true });
    window.addEventListener("resize", onScroll, { passive: true });
    return () => {
      target.removeEventListener("scroll", onScroll);
      window.removeEventListener("resize", onScroll);
      if (raf) cancelAnimationFrame(raf);
    };
  }, []);

  useEffect(() => {
    const listEl = navRef.current?.querySelector<HTMLElement>(".section-shortcuts-list");
    const btn = listEl?.querySelector<HTMLElement>(`.section-shortcut-pill[data-anchor="${active}"]`);
    if (listEl && btn && listEl.scrollWidth > listEl.clientWidth) {
      const targetLeft = btn.offsetLeft - (listEl.clientWidth - btn.offsetWidth) / 2;
      listEl.scrollTo({ left: Math.max(0, targetLeft), behavior: "smooth" });
    }
  }, [active]);

  return (
    <nav ref={navRef} className={"section-shortcuts" + (stuck ? " is-stuck" : "")} aria-label="设置快速定位">
      <div className="section-shortcuts-list">
        {GLOBAL_SETTING_LINKS.map((item) => {
          const isActive = active === item.id;
          return (
            <button
              type="button"
              key={item.id}
              data-anchor={item.id}
              className={"section-shortcut-pill" + (isActive ? " is-active" : "")}
              aria-current={isActive ? "location" : undefined}
              onClick={() => go(item.id, item.selector)}
            >
              {item.icon}
              <span>{item.label}</span>
            </button>
          );
        })}
      </div>
      <ToolbarDrafts
        onLocateFallback={(item) => {
          const link = GLOBAL_SETTING_LINKS.find(
            (entry) => entry.label === item.title || item.title.includes(entry.label),
          );
          if (link) go(link.id, link.selector);
        }}
      />
    </nav>
  );
}
export function Settings({ state, act }: { state: State; act: Act }) {
  return (
    <SettingsSaveProvider>
      <SettingLinks />
      <ManagerServicePanel state={state} act={act} />
      <ModuleSettings state={state} act={act} />
      <GlobalPreferencesCards act={act} />
    </SettingsSaveProvider>
  );
}

export const unusedColumns: Column<Dict>[] = [];
void list;
