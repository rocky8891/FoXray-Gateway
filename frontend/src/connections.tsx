import { choices, MonitorActions } from "./monitor_actions";
import { Pagination } from "./resource_controls";
import { ResetFilters } from "./list_controls";
import { useConnectionTableControls, type HistoryTableView } from "./connection_table_controls";
import { AdaptiveSearch } from "./adaptive_search";
import { useMonitorSections } from "./monitor_sections";
import type { Act } from "./nodes";
import { ConnectionIcon } from "./monitor_icons";
import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  ArrowUp,
  ArrowDown,
  Clock,
  RefreshCw,
  ChartNoAxesCombined,
  List,
  Search,
} from "lucide-react";
import { api, list, record, timestamp, type Dict } from "./api";
import { TimeRangeControl, type TimeRange } from "./time_range";
import { formatCapacity, formatRate, HostChart } from "./host";
import {
  Button,
  Field,
  SettingInfo,
  Panel,
  PageHeader,
  Table,
  Empty,
  ErrorLine,
  Modal,
  JsonDetails,
  useResource,
} from "./ui";
export function ConnectionsPage({
  saveDetails,
  module,
  act,
  range,
  viewControl,
}: {
  module: string;
  saveDetails: boolean;
  act: Act;
  range: TimeRange;
  viewControl?: ReactNode;
}) {
  const [scope, setScope] = useState("business"),
    [iface, setIface] = useState("all"),
    [node, setNode] = useState("all"),
    [status, setStatus] = useState("all"),
    [metric, setMetric] = useState("count");
  const [stat, setStat] = useState("count");
  const [excludeProbes, setExcludeProbes] = useState(false);
  const layout = useMonitorSections(module, "connections", act, {
    trend:
      scope === "transport"
        ? {
            kind: "message",
            title: "活动连接",
            message: "隧道传输诊断仅展示当前列表；切换业务连接可查看历史曲线。",
          }
        : {
            kind: "area",
            title: "活动连接",
            series: metric === "count" ? ["活动连接"] : ["上传", "下载"],
          },
  });
  const [terms, setTerms] = useState<Record<string,string>>({});
  const query=terms[module]||"";
  const setQuery=(value:string)=>setTerms(old=>({...old,[module]:value}));
  const
    [protocol, setProtocol] = useState("all"),
    [detail, setDetail] = useState<Dict | null>(null),
    [detailRequest, setDetailRequest] = useState(false),
    [detailError, setDetailError] = useState(""),
    [historyPage, setHistoryPage] = useState({ key: "", number: 1 }),
    [historyPageSize, setHistoryPageSize] = useState(10),
    [historyCount, setHistoryCount] = useState<{ key: string; count: number; totals: Dict; options: Dict }>();
  const [historyTableView, setHistoryTableView] = useState<HistoryTableView>({ filters: {}, sort: null });
  useEffect(() => {
    setHistoryTableView({ filters: {}, sort: null });
    setNode("all");
    setIface("all");
    setStatus("all");
    setExcludeProbes(false);
    setProtocol("all");
  }, [module, scope]);

  const filters =
    "module=" +
    module +
    "&protocol=" +
    protocol +
    "&interface=" +
    encodeURIComponent(iface) +
    "&node=" +
    encodeURIComponent(node);
  const historyMode = scope === "business";
  const [submitted, setSubmitted] = useState<Record<string,string>>({});
  const settledQuery=submitted[module]||"";
  const setSettledQuery=(value:string)=>setSubmitted(old=>({...old,[module]:value}));
  useEffect(() => {
    const timer = window.setTimeout(() => setSettledQuery(query.trim()), 300);
    return () => window.clearTimeout(timer);
  }, [query,module]);
  const historyParams = new URLSearchParams({ query: settledQuery, status });
  if (module === "warp" && excludeProbes) historyParams.set("exclude_probes", "1");
  if (historyMode) {
    for (const [key, filter] of Object.entries(historyTableView.filters)) {
      if (filter.text?.trim()) historyParams.set(`f_${key}`, filter.text.trim());
      for (const bound of ["min", "max"] as const) {
        const value = filter[bound];
        if (value == null || value === "") continue;
        const number = key === "first_seen" || key === "last_packet" ? new Date(value).getTime() / 1000 : Number(value);
        if (Number.isFinite(number)) historyParams.set(`${bound}_${key}`, String(number));
      }
      if (filter.rate) historyParams.set(`rate_${key}`, "1");
    }
    if (historyTableView.sort) {
      historyParams.set("sort", historyTableView.sort.key);
      historyParams.set("direction", historyTableView.sort.direction < 0 ? "desc" : "asc");
    }
  }
  const queryKey = `${filters}&${range.query}&${historyParams}`;
  const page = historyPage.key === queryKey ? historyPage.number : 1;
  const start = (page - 1) * historyPageSize;
  const fetchDetail = async (row: Dict) => {
    if (!historyMode || row.live_snapshot) { setDetail({ ...row, historyDetail: historyMode }); return; }
    setDetailRequest(true);
    setDetailError("");
    try {
      const result = await api<Dict>(`/api/connections/history-detail?module=${module}&id=${encodeURIComponent(String(row.id))}`);
      if (!result.item) throw new Error(String(result.error || "连接详情不可用"));
      setDetail({ ...record(result.item), historyDetail: true });
    } catch (error) { setDetailError(String(error)); }
    finally { setDetailRequest(false); }
  };
  const path = `/api/connections?${filters}&scope=${scope}&${range.query}` + (historyMode ? `&limit=${historyPageSize}&page=${page}&${historyParams}` : "");
  const r = useResource<Dict>(path, historyMode ? 10000 : 2000, true, true);
  const pageData = r.dataPath === path && !r.error && (!historyMode||settledQuery===query.trim()) ? r.data : null;
  const lastHistoryResponse = useRef<Dict | null>(null);
  useEffect(() => {
    if (!pageData || pageData === lastHistoryResponse.current) return;
    lastHistoryResponse.current = pageData;
    if (!historyMode) return;
    const reportedCount = pageData.total;
    if (typeof reportedCount !== "number") {
      setHistoryCount(undefined);
      return;
    }
    setHistoryCount({ key: queryKey, count: reportedCount, totals: record(pageData.totals), options: record(pageData.filter_options) });
    const last = Math.max(1, Math.ceil(reportedCount / historyPageSize));
    if (page > last) setHistoryPage({ key: queryKey, number: last });
  }, [historyMode, pageData, queryKey, historyPageSize, page]);
  const historyStats = historyCount?.key === queryKey ? historyCount : undefined;
  const count = historyStats?.count;
  const filterOptions = record(pageData?.filter_options ?? historyStats?.options);
  const chart = useResource<Dict>(
    "/api/connections/business-history?" + filters + "&" + range.query,
    10000, scope !== "transport",
  );
  const summary = record(record(r.data?.summaries)[module]);
  const chartRows = list(chart.data?.items);
  const width = Number(chart.data?.bucket_seconds);
  const trend: Dict[] = [];
  let previous = 0;
  for (const row of chartRows) {
    const stamp = Number(row.time);
    if (previous && width && stamp - previous > 1.5 * width) trend.push({time:previous+width});
    trend.push(row);
    previous = stamp;
  }
  const rounds = (key: string) => chartRows.reduce((sum, row) => sum + Number(row[key] ?? 0), 0);
  const peak = chartRows.reduce<number | null>((max, row) => row.count == null ? max : Math.max(max ?? 0, Number(row.count)), null);
  const statName = stat === "count" ? "采样峰值" : stat === "mean" ? "区间均值" : "末次采样";
  const hasQuality = chartRows.some(row => row.failed_rounds != null);
  const legacyWarning = chartRows.some(row => row.partial && row.pending_rounds == null);
  const legacyProxyScope = module === "xray" && historyMode && summary.available === true && summary.count_scope !== "confirmed-proxy-v2";
  const proxyReady = !legacyProxyScope;
  const rows = list(pageData?.items).filter(
    (v) => historyMode || (
      (status === "all" || v.state === status) &&
      (protocol === "all" || v.protocol === protocol) &&
      [
        v.source,
        v.destination,
        v.node_id,
        v.interface,
        v.domain,
      ]
        .join(" ")
        .toLowerCase()
        .includes(query.toLowerCase())),
  );
  const total = (key: string) => {
    if (historyMode) return formatCapacity(historyStats?.totals[key]);
    const valid = rows.filter((v) => v[key] != null);
    if (!historyMode && !proxyReady) return "—";
    return valid.length
      ? formatCapacity(valid.reduce((n, v) => n + Number(v[key]), 0))
      : "—";
  };
  const detailsTable = useConnectionTableControls(rows, module + "|" + scope, "connections-" + module, historyMode ? { query, setQuery, view: historyTableView, setView: setHistoryTableView } : undefined);
  return (
    <div className="connections-page">
      <Panel className="connections-controls">
        <PageHeader
          actions={layout.control}
          title="活动连接监控"
          titleControl={viewControl}
          icon={<ConnectionIcon size={20} />}
          description={
            <>
              查看真实业务连接、双向流量和历史趋势；可切换到隧道传输诊断。
              {scope === "transport" && (
                <p>隧道传输诊断仅展示当前列表；切换业务连接可查看历史曲线。</p>
              )}
              <p>
                {String(
                  summary.note ||
                    "实际经过隧道的业务IP连接，Xray不猜测出站节点。",
                )}
              </p>
              <p>{String(r.data?.note || "")}</p>
              <p>
                域名识别可在Xray代理模式中开启；从核心Webhook的HTTP／TLS／QUIC握手目标提取，已有访问日志仅作补充。不反查IP，不解密HTTPS正文；ECH外层名称可能不是真实域名。将鼠标移到域名或“未观测”上可查看识别依据。Xray
                模块仅统计已确认代理出站的业务连接，直连及阻断已剔除；归属未确认的单列且不计入代理数。确认依据为Xray核心Webhook或访问日志的完整IP连接元组；不以配置推断出站，未收到事件时不猜测归属。
              </p>
              <p>
                字节为连接观测累计，不等于所选范围内新增量；“—”表示尚无计数。首个采样不显示虚构速率。
              </p>
              <p>
                图表跟随时间、协议和接口筛选；关键词、状态用于明细。详情每5秒批量保存，曲线按实际汇总窗口展示，均值按采样周期加权，缺失采样不补零，保留周期和大小以本模块监控设置为准。
              </p>
            </>
          }
        />
        <ErrorLine
          error={
            r.error ||
            String(pageData?.error || "") ||
            (!proxyReady ? "当前采集端仍为入口统计口径；需配套更新后端，才能显示剔除直连后的代理业务连接数。" : "")
          }
        />
        {query && <div className="small path-summary">{module} · {query}{historyMode && settledQuery!==query.trim()?" · 搜索中…":""}<button type="button" className="link-button" onClick={()=>{setQuery("");setSettledQuery("")}}>清除搜索</button></div>}
        <div className="monitor-search-row">
          <AdaptiveSearch>
            <Search size={18} />
            <input
              aria-label="查询连接"
              value={query}
              onKeyDown={e=>{if(e.key==="Enter"&&!e.nativeEvent.isComposing)setSettledQuery(query.trim())}}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="查询源、目标、域名、接口或节点"
            />
          </AdaptiveSearch>
          <TimeRangeControl range={range} />
          <ResetFilters
            active={
              excludeProbes || stat !== "count" || !!query || Object.keys(historyTableView.filters).length>0 || !!historyTableView.sort ||
              protocol !== "all" ||
              iface !== "all" ||
              node !== "all" ||
              status !== "all" ||
              scope !== "business" ||
              range.isChanged
            }
            summary={[
              query && `搜索：${query}`,
              `协议：${protocol}`,
              `接口：${iface}`,
              `状态：${status}`,
            ]
              .filter(Boolean)
              .join(" · ")}
            onClick={() => {
              setQuery("");setSettledQuery("");setHistoryTableView({filters:{},sort:null});
              setProtocol("all");
              setIface("all");
              setNode("all");
              setStatus("all");
              setMetric("count");
              setStat("count");
              setExcludeProbes(false);
              range.reset();
              setScope("business");
            }}
          />
          <Button
            onClick={() => {
              void r.refresh();
              void chart.refresh();
            }}
          >
            <RefreshCw size={14} />
            刷新
          </Button>
        </div>
        <div className="filter-bar connections-filters">
          <Field label="连接范围">
            <select
              value={scope}
              onChange={(e) => {
                setScope(e.target.value);
                setNode("all");
                setStatus("all");
              }}
            >
              <option value="business">业务连接</option>
              <option value="transport">隧道传输诊断</option>
            </select>
          </Field>
          <Field label="接口">
            <select value={iface} onChange={(e) => setIface(e.target.value)}>
              <option value="all">全部接口</option>
              {[
                ...new Set([
                  ...(iface !== "all" ? [iface] : []),
                  ...(historyMode ? (Array.isArray(filterOptions.interfaces) ? filterOptions.interfaces.map(String) : []) : list(pageData?.items)
                    .map((v) => String(v.interface || ""))
                    .filter(Boolean)),
                ]),
              ].map((v) => (
                <option key={v}>{v}</option>
              ))}
            </select>
          </Field>
          <Field label="状态">
            <select value={status} onChange={(e) => setStatus(e.target.value)}>
              <option value="all">全部状态</option>
              {[
                ...new Set(historyMode ? ["Active", "ESTABLISHED", "Closed", "未知"] : list(pageData?.items).map((v) => String(v.state))),
              ].map((v) => (
                <option key={v} value={v}>
                  {v === "近期有流量" ? "Active" : v}
                </option>
              ))}
            </select>
          </Field>
          <Field label="协议">
            <select
              value={protocol}
              onChange={(e) => setProtocol(e.target.value)}
            >
              <option value="all">全部协议</option>
              <option value="tcp">TCP</option>
              <option value="udp">UDP</option>
            </select>
          </Field>
          <Field
            label="节点"
            info={
              module === "xray" && scope !== "transport"
                ? <ul><li><strong>业务流归属：</strong>没有逐连接出站标签时，不根据当前出口推断节点。</li><li><strong>识别依据：</strong>接入核心路由日志并成功匹配后，才显示对应节点。</li><li><strong>隧道传输：</strong>可按已经识别出的节点筛选。</li></ul>
                : "按已识别的节点或WireGuard接口筛选。"
            }
          >
            <select
              aria-label="活动连接节点"
              value={node}
              disabled={module === "xray" && scope !== "transport"}
              onChange={(e) => setNode(e.target.value)}
            >
              <option value="all">
                {module === "xray" && scope !== "transport"
                  ? "模块业务总量（节点未归属）"
                  : "全部已识别节点"}
              </option>
              {[
                ...new Map<string, string>([
                  ...(node !== "all" ? [[node, node] as [string, string]] : []),
                  ...(historyMode ? Object.entries(record(filterOptions.nodes)).map(([id,name]): [string,string] => [id,String(name)]) : list(pageData?.items)
                    .filter((v) => v.node_id)
                    .map((v): [string,string] => [
                      String(v.node_id),
                      String(v.node_name || v.node_id),
                    ])),
                ]).entries(),
              ].map(([id, name]) => (
                <option value={id} key={id}>
                  {name}
                </option>
              ))}
            </select>
          </Field>
          <Field label="指标">
            <select
              aria-label="连接图表指标"
              value={metric}
              onChange={(e) => setMetric(e.target.value)}
            >
              <option value="count">连接数</option>
              <option value="rate">上传 / 下载速率</option>
            </select>
          </Field>
        </div>
      </Panel>
      {layout.render({
        trend: (
          <Panel className="connections-chart-panel monitor-chart-card">
            <PageHeader
              title="活动连接"
              description={scope !== "transport" && width > 0 && (
                <ul>
                  <li>实际汇总 {width} 秒{hasQuality && <>，有效采样 {rounds("sample_count")} 轮</>}。</li>
                  {hasQuality && module === "xray" && <li>出口待确认 {rounds("pending_rounds")} 轮。</li>}
                  {hasQuality && <li>采集受限 {rounds("limited_rounds")} 轮，失败 {rounds("failed_rounds")} 轮。</li>}
                  {legacyWarning && <li>旧版记录未保存具体异常原因。</li>}
                  {stat !== "count" && metric === "count" && chartRows.some(row => row[stat] == null && row.count != null) && <li>旧数据仅有峰值。</li>}
                </ul>
              )}
              titleExtra={
                <div className="inline-metrics chart-inline-stats">
                  <span>
                    <ConnectionIcon size={14} className="traffic-total" />
                    {scope === "transport" ? "传输连接" : module === "xray" ? "当前已确认代理" : "当前活动"}
                    <strong>{scope === "transport" ? rows.length : summary.available && proxyReady ? String(summary.count ?? "—") : "—"}</strong>
                  </span>
                  {historyMode && module === "xray" && summary.available === true && <span>出口待确认 <strong>{String(summary.unclassified_count ?? "—")}</strong></span>}
                  {historyMode && <span>范围峰值 <strong>{peak ?? "—"}</strong></span>}
                  {summary.limited === true && <span>当前采集受限</span>}
                  {!historyMode && <span>
                    <Clock size={14} className="traffic-total" />
                    采集时间 {timestamp(r.data?.time)}
                  </span>}
                </div>
              }
              actions={historyMode && metric === "count" && <MonitorActions label="连接统计方式" summary={statName}
                items={choices([["count", "采样峰值"], ["mean", "区间均值"], ["latest", "末次采样"]], stat, setStat)} />}
              icon={<ChartNoAxesCombined size={20} />}
            />
            {scope !== "transport" && (
              <>
                <ErrorLine
                  error={chart.error || String(chart.data?.error || "")}
                />
                {chartRows.some(row => row.aggregation === "legacy_group_peak_sum") && <p className="small muted">部分旧记录为分组峰值之和，可能高估同时并发。</p>}
                {proxyReady ? <HostChart
                  data={trend}
                  adaptiveTimeLabels
                  fields={
                    metric === "count" ? [stat] : ["upload", "download"]
                  }
                  labels={metric === "count" ? [(module === "xray" ? "已确认代理" : "活动连接") + statName] : ["上传峰值", "下载峰值"]}
                  unit={metric === "count" ? "count" : "rate"}
                  domain={[
                    Number(chart.data?.start || Date.now() / 1000 - 86400),
                    Number(chart.data?.end || Date.now() / 1000),
                  ]}
                /> : <div className="host-chart"><Empty>等待新的代理业务连接采样，旧入口总量不作为代理曲线展示。</Empty></div>}
              </>
            )}
          </Panel>
        ),
        details: (
          <Panel className="connections-table-panel">
            <PageHeader title="连接详情"
              titleExtra={<div className="inline-metrics chart-inline-stats">
                <span>匹配 {historyMode ? count ?? "—" : rows.length} 条</span>
                <span><ArrowUp size={14} className="traffic-up" />观测上传 {total("upload")}</span>
                <span><ArrowDown size={14} className="traffic-down" />观测下载 {total("download")}</span>
              </div>}
              actions={historyMode && module === "warp" && <label className="inline-metrics"><input type="checkbox" checked={excludeProbes} onChange={e=>setExcludeProbes(e.target.checked)} />隐藏系统检测</label>}
              icon={<List size={20} />}
              description={<ul>
                {historyMode && !saveDetails && <li>历史连接明细已关闭。仍显示实时连接及保留期内的已有明细，连接趋势继续采集。</li>}
                <li><strong>排序筛选：</strong>通过列头按字段操作；字节、速率和时长按数值比较。</li>
                <li><strong>数据范围：</strong>历史搜索、列头筛选、排序与顶部汇总都覆盖所选时间范围内的明细。字节为匹配连接的观测累计值，可能包含所选时间之外的字节。趋势曲线仍显示模块采样，不随明细关键词或列筛选变化。历史明细最长保留 7 天，最多 256 MiB，按活动连接设置中的更低上限执行。开始与结束时间分别取首次观测和最后观测到数据包的时间。 Xray 历史搜索 youtube 时也包含已识别的 googlevideo.com。</li>
              </ul>}
            />
            <Table
              columnSizingKey={"connections-" + module}
              toolbar={detailsTable.toolbar}
              rows={detailsTable.rows}
              keepHeaders
              paginate={!historyMode}
              paginationResetKey={detailsTable.paginationKey + "|" + [query,protocol,iface,node,status].join("|")}
              total={list(pageData?.items).length}
              rowKey={(v) => `${v.id}:${v.first_seen ?? ""}`}
              columns={detailsTable.columns([
                {
                  key: "serial",
                  label: "序号",
                  render: (_, i) => (historyMode ? start : 0) + i + 1,
                },
                {
                  key: "source",
                  label: "源",
                  render: (v) => <span className="connection-address" title={String(v.source)}>{String(v.source)}</span>,
                },
                {
                  key: "destination",
                  label: "目标",
                  render: (v) => <span className="connection-address" title={String(v.destination)}>{String(v.destination)}</span>,
                },
                {
                  key: "protocol",
                  label: "协议",
                  render: (v) => String(v.protocol).toUpperCase(),
                },
                {
                  key: "destination_port",
                  label: "端口",
                  render: v => String(v.destination_port || "any"),
                },
                {
                  key: "application_protocol",
                  label: "应用",
                  render: v => v.application_protocol === "bittorrent" ? "BitTorrent" : v.application_protocol ? String(v.application_protocol).toUpperCase() : "未识别",
                },
                {
                  key: "domain",
                  label: "域名",
                  render: (v) => (
                    <span className="connection-domain" title={[String(v.domain || "未观测"), String(v.domain_note || "")].filter(Boolean).join("\n")}>
                      {String(v.domain || "未观测")}{v.domain_basis === "DNS 推断" && "（DNS 推断）"}
                    </span>
                  ),
                },
                {
                  key: "state",
                  label: "状态",
                  render: (v) =>
                    ["近期有流量", "Active"].includes(String(v.state)) ? (
                      <span className="connection-active-status">
                        Active <SettingInfo label="Active" text={String(v.state_note || "近期有流量")} />
                      </span>
                    ) : (
                      <span title={String(v.state_note || "")}>{String(v.state)}</span>
                    ),
                },
                ...(module === "xray" && scope !== "transport" ? [{key:"routing",label:"出站",render:(v: Dict)=><span title={String(v.routing_note || "旧记录未采集出站归属")}>{v.routing_classification === "proxy" ? "代理" : "未确认"}</span>}] : []),
                {
                  key: "interface",
                  label: "接口",
                  render: (v) => (
                    <>
                      <span>
                        {String(
                          v.interface || "未识别",
                        )}
                      </span>
                      <small>{v.system_probe === true ? "系统检测 · FoXray" : String(v.kind || "")}</small>
                    </>
                  ),
                },
                {
                  key: "upload",
                  label: "上传数据／速率",
                  render: (v) => (
                    <>
                      {v.upload == null ? "—" : formatCapacity(v.upload)}
                      <small>
                        {v.upload_bps == null ? "—" : formatRate(v.upload_bps)}
                      </small>
                    </>
                  ),
                },
                {
                  key: "download",
                  label: "下载数据／速率",
                  render: (v) => (
                    <>
                      {v.download == null ? "—" : formatCapacity(v.download)}
                      <small>
                        {v.download_bps == null
                          ? "—"
                          : formatRate(v.download_bps)}
                      </small>
                    </>
                  ),
                },
                ...(historyMode ? [
                  {
                    key: "first_seen",
                    label: "开始时间",
                    render: (row: Dict) => <time title="首次观测时间">{timestamp(row.first_seen)}</time>,
                  },
                  {
                    key: "last_packet",
                    label: "结束时间",
                    render: (row: Dict) => <time title="最后观测到数据包的时间">{timestamp(row.last_packet)}</time>,
                  },
                ] : []),
                {
                  key: "age",
                  label: "观测时长",
                  render: (v) =>
                    Math.floor(Number(v.observed_seconds || 0)) + " 秒",
                },
                {
                  key: "actions",
                  label: "操作",
                  render: (v) => (
                    <Button disabled={detailRequest} onClick={() => void fetchDetail(v)}>详情</Button>
                  ),
                },
              ])}
            />

            {historyMode && count !== undefined && <Pagination value={{
              automatic: false,
              autoPageSize: undefined,
              items: [],
              page,
              pageSize: historyPageSize,
              pageCount: Math.max(1, Math.ceil(count / historyPageSize)),
              start: Math.min(start, Math.max(0, count - 1)),
              end: Math.min(start + historyPageSize, count),
              count,
              setPage: (number) => setHistoryPage({ key: queryKey, number }),
              setPageSize: (size) => {
                setHistoryPageSize(size ?? 10);
                setHistoryPage({ key: queryKey, number: 1 });
              },
            }} />}
            {historyMode && count === undefined && pageData && !pageData.error && <ErrorLine error="历史连接总数暂不可用，请刷新或缩小时间范围。" />}
            <ErrorLine error={detailError} />
            {detail && (
              <Modal
                title="活动连接详情"
                copyText={JSON.stringify(detail, null, 2)}
                onClose={() => setDetail(null)}
                wide
              >
                {detail.historyDetail === true && <dl>
                  <dt>开始时间（首次观测）</dt>
                  <dd>{timestamp(detail.first_seen)}</dd>
                  <dt>结束时间（最后观测到数据包）</dt>
                  <dd>{timestamp(detail.last_packet)}</dd>
                </dl>}
                <JsonDetails data={detail} />
              </Modal>
            )}
          </Panel>
        ),
      })}
    </div>
  );
}
