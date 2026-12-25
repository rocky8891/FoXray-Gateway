import { NodeDetectionSettings } from "./monitoring_settings";
import { warpEndpoint } from "./warp_endpoint";
import { rememberTab } from "./navigation";
import { allowLeave } from "./drafts";
import { hasChanges } from "./settings_save";
import { AdaptiveSearch } from "./adaptive_search";
import { ResetFilters } from "./list_controls";
import { usePagination, useRowSelection } from "./resource_controls";
import {
  DetectionControl,
  useWarpMetricSelection,
  warpTaskProgress,
} from "./warp_detection_control";
import { ListFilter, SortHeading } from "./list_controls";
import { Search, RefreshCw, RotateCcw, PlugZap, Unplug, Trash2 } from "lucide-react";
import { ActionMenu } from "./action_menu";
import { NumberInput } from "./ui";
import { labelIcon } from "./ui_icons";
import { SaveCard, SettingsSaveProvider } from "./settings_save";
import { useEffect, useState } from "react";
import {
  api,
  errorMessage,
  list,
  record,
  text,
  timestamp,
  bandwidth,
  type Dict,
  type Task,
} from "./api";
import {
  SettingInfo,
  AddressInput,
  Button,
  Confirm,
  Empty,
  ErrorLine,
  Field,
  Modal,
  PageHeader,
  SettingsSection,
  SecondaryNav,
  Panel,
  Table,
  useResource,
} from "./ui";
import { ServicePanel } from "./views";
import { openProxyRouting } from "./proxy_navigation";
import type { Act } from "./nodes";

const warpProtocolOrder = ["masque-h2", "masque", "wg"] as const;
const candidateOrigins: Record<string, string> = {
  current: "当前对照", official: "客户端记录", history: "历史优选", builtin: "内置",
  rotation: "轮换入口", feed: "订阅", explore: "端口探索", manual: "手动导入", bestcf: "BestCF", online: "在线清单",
};
const warpProtocolLabels: Record<string, string> = {
  "masque-h2": "MASQUE TCP",
  masque: "MASQUE UDP",
  wg: "WireGuard UDP",
};
function warpProtocolLabel(value: unknown) {
  const key = String(value || "");
  return warpProtocolLabels[key] || key || "—";
}
function candidateProgress(r: Dict, profile: string) {
  if (r.prunable) return "失败且无有效数据";
  if (r.official_blocked) return "暂停切换";
  if (r.history_error) return "历史不可用";
  if (r.official_ok === false) return "需手动复验";
  if (r.probe_profile !== profile) return "待复测";
  const rounds = Number(r.verified_rounds || 0);
  const label = r.recommended ? (r.current || r.official_ok ? "推荐" : "独立预选")
    : r.eligible ? "备用" : rounds >= 3 || r.rounds_stale ? "待复测" : "分时验证";
  return label + " " + rounds + "/3";
}
function formatWarpTransport(current: Dict) {
  const tr = String(current.transport || "");
  if (tr === "MASQUE TCP" || tr === "MASQUE UDP" || tr === "WireGuard UDP") return tr;
  if (tr.startsWith("WireGuard") || String(current.protocol || "").startsWith("WireGuard")) return "WireGuard UDP";
  if (current.masque_options === "h2-only") return "MASQUE TCP";
  if (tr === "MASQUE" || current.protocol === "MASQUE") return "MASQUE UDP";
  return text(current.transport || current.protocol);
}
export function WarpPage({ act }: { act: Act }) {
  const scout = useResource<Dict>("/api/warp/scout", 15000);
  const [metrics, setMetrics] = useWarpMetricSelection(
    "foxray.warp.candidate-test.metrics",
    false,
  );
  const [currentMetrics, setCurrentMetrics] = useWarpMetricSelection(
    "foxray.warp.current-test.metrics",
  );
  const [sort, setSort] = useState({ key: "rank", direction: 1 });
  const [candidateQuery, setCandidateQuery] = useState(""),
    [candidateStatus, setCandidateStatus] = useState("all"),
    [candidateProtocol, setCandidateProtocol] = useState("all"),
    [candidateColo, setCandidateColo] = useState("all");
  const [tab, setTab] = useState(() => {
    const saved = localStorage.getItem("foxray.warp.tab");
    if (saved === "services" || saved === "mode") {
      localStorage.setItem("foxray.warp.tab", "settings");
      return "settings";
    }
    if (saved === "candidates") {
      localStorage.setItem("foxray.warp.tab", "tunnel");
      return "tunnel";
    }
    return saved && ["tunnel", "settings"].includes(saved)
      ? saved
      : "tunnel";
  });
  const current = record(scout.data?.current);
  const peer = warpEndpoint(current);
  const activeProtocol = String(current.protocol || "").startsWith("WireGuard") || String(current.transport || "").startsWith("WireGuard") ? "wg"
    : current.transport === "MASQUE TCP" || current.masque_options === "h2-only" ? "masque-h2"
    : String(current.protocol || "").startsWith("MASQUE") || String(current.transport || "").startsWith("MASQUE") ? "masque" : "masque-h2";
  const [chosenProtocol, setProtocol] = useState<string>();
  const protocol = chosenProtocol ?? activeProtocol;
  const [port, setPort] = useState(0),
    [confirm, setConfirm] = useState<Dict | null>(null),
    [failure, setFailure] = useState("");
  const [historyTarget, setHistoryTarget] = useState<Dict | null>(null);
  const [pruneSelection, setPruneSelection] = useState<Dict[] | null>(null);
  const [largeScan, setLargeScan] = useState<Dict | null>(null);
  const [deep,setDeep] = useState(false);
  const [discoveryOpen, setDiscoveryOpen] = useState(false);
  const [discoveryProtocol, setDiscoveryProtocol] = useState(protocol);
  const [discoveryPort, setDiscoveryPort] = useState(String(port || ""));
  const [candidateSource, setCandidateSource] = useState("builtin");
  const [candidateRangesDraft, setCandidateRanges] = useState<string | null>(null);
  const [candidateEntries, setCandidateEntries] = useState("");
  const isBestCF = candidateSource === "bestcf";
  const usesFeed = isBestCF || candidateSource === "online";
  const canUseListPorts = candidateSource !== "builtin";
  const useListPorts = canUseListPorts && discoveryPort === "";
  const selectedPort = Number(discoveryPort);
  const discoveryPortValid = useListPorts ||
    (/^[0-9]+$/.test(discoveryPort) && selectedPort >= 1 && selectedPort <= 65535);
  const feedPath = "/api/warp/candidate-feeds";
  const bestCFPath = feedPath + "?source=bestcf";
  const onlineFeeds = useResource<Dict>(feedPath, 5000, discoveryOpen && candidateSource === "online");
  const bestCFFeeds = useResource<Dict>(bestCFPath, 5000, discoveryOpen && isBestCF);
  const candidateFeeds = isBestCF ? bestCFFeeds : onlineFeeds;
  const candidateFeedPath = isBestCF ? bestCFPath : feedPath;
  const savedFeeds = list(candidateFeeds.data?.feeds);
  const savedURLs = savedFeeds.map((feed) => String(feed.url)).join("\n");
  const [feedURLsDraft, setFeedURLsDraft] = useState<string | null>(null);
  const [feedIntervalDraft, setFeedIntervalDraft] = useState<number | null>(null);
  const [feedSaving, setFeedSaving] = useState(false);
  const [feedResult, setFeedResult] = useState<{ message: string; failed: boolean } | null>(null);
  const feedURLs = feedURLsDraft ?? savedURLs;
  const savedInterval = Number(candidateFeeds.data?.interval_hours ?? 0);
  const feedInterval = feedIntervalDraft ?? savedInterval;
  const feedDirty = feedURLs.trim() !== savedURLs || feedInterval !== savedInterval;
  const defaultDiscoveryRanges = discoveryProtocol === "wg"
    ? "162.159.192.0/24"
    : discoveryProtocol === "masque" ? "162.159.198.1/32, 162.159.198.2/32, 162.159.199.1/32, 162.159.199.2/32, 2606:4700:103::1/128, 2606:4700:103::2/128, 2606:4700:104::1/128, 2606:4700:104::2/128"
    : "162.159.198.0/24, 162.159.199.0/24";
  const candidateRanges = candidateRangesDraft ?? (candidateSource === "builtin" ? defaultDiscoveryRanges : "");
  const [submitting, setSubmitting] = useState(false),
    [pendingTask, setPendingTask] = useState<string | null>(null);
  const [runningOperation, setRunningOperation] = useState("");
  const busy = submitting || pendingTask !== null;
  const feedUpdating = busy && runningOperation === "refresh-feeds";
  const roundTask = record(scout.data?.round_task);
  const roundId = String(roundTask.id || "");
  const [stoppingRounds, setStoppingRounds] = useState(false);
  const [showApplyReason, setShowApplyReason] = useState(false);
  const cancelRounds = async () => {
    if (!roundId || stoppingRounds) return;
    setStoppingRounds(true);
    setFailure("");
    try {
      await api("/api/tasks/cancel", { id: roundId });
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setStoppingRounds(false);
      await scout.refreshLatest();
    }
  };
  const [runningScope, setRunningScope] = useState<
      "current" | "candidate" | null
    >(null),
    [runningMetrics, setRunningMetrics] = useState<string[]>([]),
    [pendingTaskData, setPendingTaskData] = useState<Task | null>(null),
    [cancelling, setCancelling] = useState(false);
  const cancelDetection = async () => {
    if (!pendingTask || cancelling) return;
    setCancelling(true);
    try {
      await api("/api/tasks/cancel", { id: pendingTask });
    } catch (e) {
      setFailure(errorMessage(e));
      setCancelling(false);
    }
  };
  useEffect(() => {
    if (!pendingTask) return;
    const controller = new AbortController();
    let cancelled = false,
      rounds = 0;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const check = async () => {
      try {
        const data = await api<{ tasks: Task[] }>(
          "/api/tasks",
          undefined,
          controller.signal,
        );
        if (cancelled) return;
        const task = data.tasks.find((task) => task.id === pendingTask);
        setPendingTaskData(task || null);
        if (task && !["running", "queued"].includes(task.status)) {
          if (runningOperation === "refresh-feeds") {
            await candidateFeeds.refreshLatest();
            if (cancelled) return;
            setFeedResult(task.status === "success"
              ? { message: "清单已更新", failed: false }
              : { message: task.message || "清单更新未完成，请查看任务详情", failed: true });
          } else {
            await scout.refreshLatest();
          }
          if (cancelled) return;
          if (runningOperation !== "refresh-feeds" && !["success", "partial"].includes(task.status))
            setFailure(task.message || "任务未完成，请查看任务详情");
          setPendingTask(null);
          setRunningScope(null);
          setPendingTaskData(null);
          setCancelling(false);
          return;
        }
        if (++rounds >= 3600) throw new Error("任务仍未完成，请查看任务详情");
        timer = setTimeout(check, 500);
      } catch (e) {
        if (!cancelled && !controller.signal.aborted) {
          if (runningOperation === "refresh-feeds") {
            setFeedResult({ message: `无法读取更新状态。${errorMessage(e)}`, failed: true });
          } else {
            setFailure(errorMessage(e));
          }
          setPendingTask(null);
          setRunningScope(null);
          setPendingTaskData(null);
          setCancelling(false);
        }
      }
    };
    void check();
    return () => {
      cancelled = true;
      controller.abort();
      clearTimeout(timer);
    };
  }, [pendingTask, runningOperation, scout.refreshLatest, candidateFeeds.refreshLatest]);
  const effectiveProtocol = candidateProtocol !== "all" ? candidateProtocol : protocol;
  const orderedProtocols = [activeProtocol, ...warpProtocolOrder.filter((p) => p !== activeProtocol)];
  const collections = record(scout.data?.collections);
  const probeProfile = String(scout.data?.probe_profile || "official-sni-v1");
  const passedProbe = (r: Dict) => r.durable === true && r.probe_profile === probeProfile;
  const sourceRows = orderedProtocols
      .flatMap((proto) =>
        list(collections[proto]).map((r) => {
          const itemProto = String(r.protocol || proto);
          return {
            ...r,
            protocol: itemProto,
            transport: String(r.transport || warpProtocolLabel(itemProto)),
            key: `${itemProto}:${String(r.endpoint)}`,
          };
        }),
      )
      .map((r, index) => ({ ...r, rank: index + 1 })),
    protocols = record(scout.data?.protocols),
    discoveryPorts = Array.isArray(protocols[discoveryProtocol])
      ? (protocols[discoveryProtocol] as number[])
      : [discoveryProtocol === "wg" ? 2408 : 443];
  const candidates = list(collections[effectiveProtocol]);
  const recommendation = candidates.find(r=>r.recommended);
  const progress = Math.max(0, ...candidates.filter(r => r.can_complete_rounds).map(r => Number(r.verified_rounds || 0)));
  const candidateError = failure || scout.error;
  const guard = record(record(scout.data?.official_guards)[effectiveProtocol]);
  const missingBaseline = scout.data?.can_compare_current === false;
  const canComplete = candidates.some(r => r.can_complete_rounds);
  const applyReason = busy ? "请等待当前操作完成"
    : scout.error ? "候选状态读取失败，请刷新重试"
    : !scout.data ? "正在读取候选状态"
    : !current.connected ? "请先连接 WARP 隧道"
    : effectiveProtocol !== activeProtocol ? "请切回当前隧道协议 " + warpProtocolLabel(activeProtocol)
    : guard.unavailable ? "无法读取官方连接记录，已暂停切换"
    : guard.until ? "协议保护中，暂停切换至 " + timestamp(guard.until)
    : missingBaseline ? "无法确认当前端点或回退设置，暂不能安全对比"
    : roundId ? "正在自动复测，请等待本轮任务完成"
    : recommendation?.current ? "当前端点排名第一，无需切换"
    : !recommendation ? canComplete ? "分时验证 " + progress + "/3，可在行菜单选择「自动补齐验证」"
      : "没有近期连续三轮达标的候选，请运行智能优选"
    : "";
  let candidateStatusText = scout.data?.latency_enabled === false
    ? "延迟监控已关闭，仅执行单次检测"
    : canComplete ? `分时验证 ${progress}/3 · 可在行菜单选择「自动补齐验证」`
    : "暂无符合条件的近期结果，请运行智能优选";
  if (recommendation?.current) {
    candidateStatusText = "当前端点排名第一";
  } else if (recommendation) {
    const next = activeProtocol !== effectiveProtocol ? "跨协议切换需手动确认"
      : missingBaseline ? "原端点未确认，暂不能对比" : "待验证";
    candidateStatusText = `${recommendation.official_ok ? "官方已验证" : "独立预选"} ${text(recommendation.endpoint)}，${next}`;
  }
  if (guard.unavailable) candidateStatusText = "无法读取官方连接记录，已暂停切换";
  else if (guard.until) candidateStatusText = `${guard.failed_endpoints} 个端点官方连接失败，暂停切换至 ${timestamp(guard.until)}，仍可独立检测`;
  candidateStatusText = `${warpProtocolLabel(effectiveProtocol)} · ${candidateStatusText}`;
  if (roundId && !guard.unavailable && !guard.until) {
    candidateStatusText = String(roundTask.message || roundTask.title || "自动复测准备中");
  }
  if (busy && runningOperation === "activate") {
    candidateStatusText = "正在验证并切换端点，请等待客户端确认。";
  } else if (busy && runningOperation === "verify-best") {
    candidateStatusText = "正在验证推荐端点，完成后自动更新列表。";
  } else if (busy && runningScope === "candidate") {
    candidateStatusText = "检测进行中，完成后自动更新列表。";
  }
  const coloOf = (r: Dict) => /^[A-Z]{3}$/.test(String(r.colo)) ? displayColo(String(r.colo)) : "未确认";
  const colos = [...new Set(sourceRows.map(coloOf))].sort();
  if (candidateColo !== "all" && !colos.includes(candidateColo)) colos.push(candidateColo);
  const queryTerm = candidateQuery.trim().toLowerCase();
  const rows: Dict[] = sourceRows
    .filter(
      (r: Dict) =>
        `${String(r.endpoint)} ${String(r.transport)} ${coloOf(r)}`
          .toLowerCase()
          .includes(queryTerm) &&
        (candidateProtocol === "all" || String(r.protocol) === candidateProtocol) &&
        (candidateColo === "all" || coloOf(r) === candidateColo) &&
        (candidateStatus === "all" ||
          (candidateStatus === "empty"
            ? !!r.prunable
            : candidateStatus === "current"
            ? !!r.current
            : candidateStatus === "passed"
              ? passedProbe(r)
              : !passedProbe(r))),
    )
    .sort((a: Dict, b: Dict) => {
      const value = (r: Dict): string | number | null =>
        sort.key === "colo" ? coloOf(r) : sort.key === "endpoint"
          ? String(r.endpoint)
          : sort.key === "protocol"
            ? String(r.transport)
            : sort.key === "state"
              ? r.current
                ? 3
                : passedProbe(r)
                  ? 2
                  : r.handshake
                    ? 1
                    : 0
              : r[sort.key] == null
                ? null
                : Number(r[sort.key]);
      const x = value(a),
        y = value(b);
      if (x == null || y == null) return x == null ? (y == null ? 0 : 1) : -1;
      return (
        (typeof x === "string" && typeof y === "string"
          ? x.localeCompare(y, undefined, { numeric: true })
          : Number(x) - Number(y)) * sort.direction
      );
    });
  const pageScope = JSON.stringify([tab, protocol, candidateProtocol, candidateStatus, candidateColo, queryTerm, sort]);
  const pagination = usePagination(rows, pageScope);
  const { chosen: visibleSelectedRows, column: candidateSelection, scope } =
    useRowSelection(rows, row => String(row.key), {
      label: "候选端点",
      rowLabel: r => "选择 " + text(r.transport) + " " + text(r.endpoint),
      summary: false,
    });
  const { count: selectedCount, clear: clearSelection } = scope;
  const acrossPages = scope.across && pagination.pageCount > 1;
  useEffect(() => { if (tab !== "tunnel") clearSelection(); }, [tab]);
  const allSelected = acrossPages && selectedCount === rows.length;
  const prunable = visibleSelectedRows.filter(r => r.prunable === true);
  const visibleSelectedItems = visibleSelectedRows.map((r) => ({
    protocol: String(r.protocol),
    endpoint: String(r.endpoint),
  }));
  const candidateProtocolControl = (
    <Field label="隧道类型">
      <select
        aria-label="候选隧道类型"
        value={candidateProtocol}
        onChange={(e) => setCandidateProtocol(e.target.value)}
      >
        <option value="all">全部类型</option>
        <option value="masque-h2">MASQUE TCP</option>
        <option value="masque">MASQUE UDP</option>
        <option value="wg">WireGuard UDP</option>
      </select>
    </Field>
  );
  const candidateStatusControl = (
    <Field label="隧道状态">
      <select
        aria-label="候选端点状态"
        value={candidateStatus}
        onChange={(e) => setCandidateStatus(e.target.value)}
      >
        <option value="all">全部状态</option>
        <option value="current">当前隧道</option>
        <option value="passed">探测通过</option>
        <option value="failed">未通过或未测</option>
        <option value="empty">失败且无有效数据（可清理）</option>
      </select>
    </Field>
  );
  const heading = (key: string, label: string) => (
    <SortHeading
      label={label}
      direction={sort.key === key ? sort.direction : undefined}
      onClick={() =>
        setSort({
          key,
          direction:
            sort.key === key ? -sort.direction : key === "speed_kib_s" || key === "quality_score" ? -1 : 1,
        })
      }
    />
  );
  const runAction = async (path: string, data: Dict) => {
    if (busy) return;
    const refreshingFeeds = path.startsWith("/api/warp/candidate-feeds") && data.operation === "refresh";
    setSubmitting(true);
    setRunningOperation(refreshingFeeds ? "refresh-feeds" : String(data.operation || ""));
    if (refreshingFeeds) setFeedResult(null);
    setFailure("");
    setRunningScope(
      data.operation === "test-current"
        ? "current"
        : data.operation === "scan" || data.operation === "discover" || data.operation === "verify-best"
          ? "candidate"
          : null,
    );
    setRunningMetrics(
      Array.isArray(data.metrics) ? (data.metrics as string[]) : [],
    );
    setPendingTaskData(null);
    setCancelling(false);
    try {
      let taskId = "", backgroundRounds = false;
      const ok = await act(path, data, (result) => {
        taskId = String(result.id || "");
        backgroundRounds = result.round_task === true;
      });
      if (ok) {
        if (data.operation === "prune" || data.selected_only) clearSelection();
        if (taskId && !backgroundRounds) setPendingTask(taskId);
        else if (!refreshingFeeds) await scout.refreshLatest();
      }
      if (!ok || !taskId || backgroundRounds) {
        setRunningScope(null);
        if (refreshingFeeds) setFeedResult({ message: "未能启动清单更新，请重试", failed: true });
      }
    } finally {
      setSubmitting(false);
    }
  };
  const action = (operation: string, extra: Dict = {}) =>
    runAction("/api/warp/scout", {
      operation,
      protocol,
      port: port || undefined,
      count: 10,
      ...extra,
    });
  const stamp = (r: Dict, key: string) =>
    r[key]
      ? timestamp(r[key])
      : r.tested_at
        ? timestamp(r.tested_at)
        : "未记录";
  const defaultPortForSource = (source: string, tunnel: string) => {
    if (source !== "builtin") return "";
    const allowed = Array.isArray(protocols[tunnel]) ? (protocols[tunnel] as number[]) : [];
    const verified = list(record(scout.data?.collections)[tunnel]).find(row =>
      passedProbe(row) && allowed.includes(Number(String(row.endpoint).split(":").at(-1))));
    return verified ? String(verified.endpoint).split(":").at(-1)! : tunnel === "wg" ? "2408" : "443";
  };
  const protocolFields = (
    <div className="form-grid">
      <Field label="隧道类型">
        <select value={discoveryProtocol} disabled={busy} onChange={(e) => {
          const next = e.target.value;
          setDiscoveryProtocol(next);
          setDiscoveryPort(defaultPortForSource(candidateSource, next));
          setCandidateRanges(null);
        }}>
          <option value="masque-h2">MASQUE TCP</option>
          <option value="masque">MASQUE UDP</option>
          <option value="wg">WireGuard UDP</option>
        </select>
      </Field>
      <Field label="端口" hint={canUseListPorts
        ? "留空使用每条记录的端口，跳过未注明端口或所选协议不支持的条目。"
        : discoveryProtocol === "masque-h2" ? "默认 443，可输入 1～65535。" : undefined}>
        {discoveryProtocol === "masque-h2" ? (
          <input type="text" inputMode="numeric" value={discoveryPort} placeholder={canUseListPorts ? "留空使用清单端口" : "443"} disabled={busy} onChange={(e) => setDiscoveryPort(e.target.value)} />
        ) : (
          <select value={discoveryPort} disabled={busy} onChange={(e) => setDiscoveryPort(e.target.value)}>
            {canUseListPorts && <option value="">使用清单端口</option>}
            {discoveryPorts.map((p) => <option key={p} value={p}>{p}</option>)}
          </select>
        )}
        {!discoveryPortValid && <ErrorLine error="请输入 1～65535 之间的整数端口" />}
      </Field>
    </div>
  );
  useEffect(()=>rememberTab(tab),[tab]);
  return (
    <div className="module-page">
      <SecondaryNav label="WARP">
        <div className="module-tabs" role="tablist">
          {[
            ["tunnel", "隧道管理"],
            ["settings", "设置"],
          ].map(([id, label]) => (
            <button
              key={id}
              role="tab"
              aria-selected={tab === id}
              onClick={async () => {
                if(id!==tab&&!(await allowLeave()))return;
                setTab(id);
                localStorage.setItem("foxray.warp.tab", id);
              }}
            >
              {labelIcon(label, 14)}
              {label}
            </button>
          ))}
        </div>
      </SecondaryNav>
      {tab === "tunnel" && (
        <Panel className="warp-tunnel-panel">
          <PageHeader
            title="WARP 隧道管理"
            description={<ul><li><strong>连接管理：</strong>连接或断开当前官方 WARP 隧道。</li><li><strong>当前端点：</strong>优先显示客户端报告的地址和端口。仅报告 IP 时，从 WARP 双向连接中识别端口，无法唯一确认时只显示 IP。</li><li><strong>检测项目：</strong>RTT 和丢包经隧道探测 1.1.1.1。真延迟使用设置中的 HTTP(S) 目标，速度使用下载地址。</li><li><strong>操作方式：</strong>左侧按钮执行检测，右侧调整项目。首次全选，之后记住上次选择，运行时可取消。</li></ul>}
          />
          <div className="service-control-frame">
            <dl className="service-values tunnel-state-tiles">
              <div>
                <dt>当前状态</dt>
                <dd className={current.connected ? "accent" : "fair"}>
                  {current.connected ? "已连接" : text(current.state)}
                </dd>
              </div>
              <div>
                <dt>{peer.label}</dt>
                <dd className={current.connected && peer.value && !peer.configured ? "accent" : "muted"} title={peer.hint}>
                  {peer.value || "—"}
                </dd>
              </div>
              <div>
                <dt>隧道类型</dt>
                <dd className={current.connected && formatWarpTransport(current) !== "—" ? "accent" : "muted"}>{formatWarpTransport(current)}</dd>
              </div>
              <div>
                <dt>最近确认</dt>
                <dd className={current.connected && current.checked_at ? "accent" : "muted"}>{timestamp(current.checked_at)}</dd>
              </div>
            </dl>
            <dl className="service-values current-warp-metrics tunnel-state-tiles">
              {[
                ["rtt_ms", "RTT", " ms", "rtt_at"],
                ["loss_pct", "丢包", "%", "loss_at"],
                ["true_latency_ms", "真延迟", " ms", "true_latency_at"],
                ["speed_kib_s", "速度", "", "speed_at"],
              ].map(([key, label, unit, timeKey]) => {
                const metricsData = record(scout.data?.current_metrics);
                const val = metricsData[key];
                const attemptKey = (
                  {
                    rtt_ms: "latency",
                    loss_pct: "loss",
                    true_latency_ms: "true_latency",
                    speed_kib_s: "speed",
                  } as Record<string, string>
                )[key] + "_attempt_ok";
                const attemptFailed = metricsData[attemptKey] === false;
                const tone = val == null
                  ? (attemptFailed ? "poor" : "muted")
                  : key === "loss_pct"
                    ? (Number(val) === 0 ? "accent" : Number(val) >= 20 ? "poor" : "fair")
                    : "accent";
                return (
                  <div key={key}>
                    <dt>{label}</dt>
                    <dd className={tone}>
                      {val == null
                        ? "未测"
                        : key === "speed_kib_s"
                          ? bandwidth(val)
                          : text(val) + unit}
                      {attemptFailed && (
                        <SettingInfo
                          label={label + "本次检测未通过"}
                          text={String(
                            metricsData[
                              (
                                {
                                  true_latency_ms: "true_latency_error",
                                  speed_kib_s: "speed_error",
                                } as Record<string, string>
                              )[key]
                            ] || "本次未获得有效结果；有数值时为上次成功记录。",
                          )}
                        />
                      )}
                      <small className="warp-metric-time">
                        检测时间：{timestamp(metricsData[timeKey])}
                      </small>
                    </dd>
                  </div>
                );
              })}
            </dl>
            <div className="toolbar warp-tunnel-actions">
              <Button
                disabled={busy || !!current.connected}
                onClick={() => setConfirm({ service_action: "connect" })}
              >
                <PlugZap size={15} />
                连接
              </Button>
              <Button
                disabled={busy || !current.connected}
                onClick={() => setConfirm({ service_action: "disconnect" })}
              >
                <Unplug size={15} />
                断开
              </Button>
              <DetectionControl
                label="当前隧道"
                metrics={currentMetrics}
                onChange={setCurrentMetrics}
                disabled={busy || !current.connected}
                locked={busy}
                running={busy && runningScope === "current"}
                progress={warpTaskProgress(pendingTaskData, runningMetrics)}
                onCancel={
                  pendingTask ? () => void cancelDetection() : undefined
                }
                cancelling={cancelling}
                disabledReason={!current.connected ? "请先连接隧道" : undefined}
                onRun={() =>
                  void action("test-current", {
                    metrics: currentMetrics,
                  })
                }
              />
            </div>
          </div>
          <ErrorLine error={scout.error} />
          {!scout.data?.installed && (
            <p className="hint">
              独立探测工具未安装，当前官方隧道状态仍可查看。
            </p>
          )}
        </Panel>
      )}
      {tab === "tunnel" && (
        <>
          {historyTarget && <WarpQualityHistory row={historyTarget} onClose={()=>setHistoryTarget(null)}/>}
          {discoveryOpen && (
            <Modal
              title="发现 WARP 候选端点"
              description={useListPorts
                ? "按当前协议和清单端口复测，应用端点仍需单独确认。"
                : "按当前协议和所选端口复测，应用端点仍需单独确认。"}
              className="warp-discovery-modal"
              onClose={() => setDiscoveryOpen(false)}
              wide
            >
              {protocolFields}
              <div className="form-grid">
                <Field label="检测深度" hint="快速最多验证 10 个，深度最多 24 个。仅使用独立隧道。">
                  <select value={deep?"deep":"quick"} onChange={e=>setDeep(e.target.value==="deep")}>
                    <option value="quick">快速检测</option><option value="deep">深度检测</option>
                  </select>
                </Field>
                <Field label="候选来源">
                  <select value={candidateSource} disabled={busy || feedSaving} onChange={(e) => {
                    const nextSource = e.target.value;
                    setCandidateSource(nextSource);
                    setDiscoveryPort(defaultPortForSource(nextSource, discoveryProtocol));
                    setCandidateRanges(null);
                    setFeedURLsDraft(null);
                    setFeedIntervalDraft(null);
                    setFeedResult(null);
                  }}>
                    <option value="builtin">内置网段</option>
                    <option value="bestcf">BestCF WARP</option>
                    <option value="manual">粘贴 IP 或 CSV 清单</option>
                    <option value="online">在线清单 URL</option>
                  </select>
                </Field>
                <Field label="候选网段" hint={candidateSource === "builtin" ? "留空使用内置默认网段。内置网段用逗号分隔。MASQUE UDP 有 IPv6 上联时可探测双栈入口。" : "支持公网 IPv4 和 WARP 专用 IPv6 地址。可用逗号分隔多个 CIDR。"}>
                  <input type="text" value={candidateRanges} placeholder={candidateSource === "builtin" ? defaultDiscoveryRanges : "留空不按网段筛选"} onChange={(e) => setCandidateRanges(e.target.value)} />
                </Field>
              </div>
              {candidateSource === "manual" && <Field label="候选清单" hint="每行首列填 IPv4:端口 或 [IPv6]:端口。已选端口时可只填 IP。">
                <textarea rows={6} maxLength={16384} value={candidateEntries} onChange={(e) => setCandidateEntries(e.target.value)} />
              </Field>}
              {usesFeed && <SettingsSection className="warp-candidate-feed-settings">
                <Field label={isBestCF ? "BestCF 清单 URL" : "在线清单 URL"} hint={isBestCF ? "每行一个公开 HTTPS 地址，最多 4 个。恢复默认可载入 443 和 8443 两份清单，端口以条目为准。" : "每行一个公开 HTTPS 地址，最多 4 个，可带查询参数。支持 TXT 或以地址为首列的 CSV。"}>
                  <textarea rows={isBestCF ? 3 : 4} value={feedURLs} onChange={(e) => setFeedURLsDraft(e.target.value)} />
                </Field>
                <Field label="自动更新间隔（小时）" hint="设为 0 时只手动更新。">
                  <NumberInput min={0} max={168} step={1} value={feedInterval} onChange={(e) => setFeedIntervalDraft(Number(e.target.value))} />
                </Field>
                <div className="actions">
                  {isBestCF && <Button disabled={feedSaving || busy} onClick={() => {
                    setFeedURLsDraft("https://bestcf.pages.dev/WARP/WARP-MINI-443.txt\nhttps://bestcf.pages.dev/WARP/WARP-MINI-8443.txt");
                    setFeedIntervalDraft(0);
                    setFeedResult(null);
                  }}>恢复默认</Button>}
                  <Button disabled={!candidateFeeds.data || !feedDirty || feedSaving || busy} onClick={async () => {
                    setFeedSaving(true);
                    try {
                      if (await act(candidateFeedPath, { urls: feedURLs, interval_hours: feedInterval })) {
                        await candidateFeeds.refresh();
                        setFeedURLsDraft(null);
                        setFeedIntervalDraft(null);
                      }
                    } finally { setFeedSaving(false); }
                  }}>保存清单设置</Button>
                  <Button disabled={feedDirty || !savedFeeds.length || feedSaving || busy} onClick={() => void runAction(candidateFeedPath, { operation: "refresh" })}>{feedUpdating ? "更新中…" : "立即更新清单"}</Button>
                </div>
                <div role="status" aria-live="polite">
                  {feedUpdating ? <p>正在更新在线清单…</p> : feedResult && (
                    <p className={feedResult.failed ? "poor" : "accent"}>{feedResult.message}</p>
                  )}
                </div>
                <ErrorLine error={candidateFeeds.error} />
                {!!savedFeeds.length && <ul className="warp-feed-status" role="list">
                  {savedFeeds.map((feed) => <li key={String(feed.url)}>
                    <span>{String(feed.url)} · {feed.updated ? `上次成功 ${timestamp(feed.updated)}` : feed.error ? "无可用缓存" : "尚未下载"}
                    {feed.error ? ` · ${String(feed.error)}` : ""}</span>
                  </li>)}
                </ul>}
              </SettingsSection>}
              <div className="modal-actions">
                <Button onClick={() => setDiscoveryOpen(false)}>取消</Button>
                <Button variant="primary" disabled={busy || !discoveryPortValid || (candidateSource === "online" && (feedDirty || feedSaving || !savedFeeds.some((feed) => feed.updated))) || (isBestCF && (!candidateFeeds.data || feedDirty || feedSaving)) || (candidateSource === "manual" && !candidateEntries.trim())} onClick={() => {
                  setDiscoveryOpen(false);
                  setProtocol(discoveryProtocol);
                  setPort(selectedPort);
                  clearSelection();
                  void action("discover", { deep, protocol: discoveryProtocol, port: selectedPort || undefined, use_list_ports: useListPorts, candidate_source: candidateSource, candidate_ranges: candidateRanges, candidate_entries: candidateSource === "manual" ? candidateEntries : "" });
                }}>开始发现</Button>
              </div>
            </Modal>
          )}
          <Panel className="management-panel warp-candidates-panel">
            <PageHeader
              title="候选端点"
              titleExtra={candidateError ? (
                <ErrorLine error={candidateError} />
              ) : (
                <span role="status">{showApplyReason && applyReason ? applyReason : candidateStatusText}</span>
              )}
              description={
                <>
                  {"独立预选不能保证官方客户端连通。客户端只报告 IP 时，手动应用推荐可使用经进程套接字与双向连接交叉确认的端口对比。切换前会再次核对。原来使用自动端点时，回退恢复自动选择，地址或端口可能变化。"}
                  <p>MASQUE UDP 智能优选合并历史、客户端、订阅和轮换入口。每轮最多初筛 32 个端点，按握手响应选择端口，慢速补测后最多完整验证 24 个。任务详情列出各阶段通过率和失败原因。</p>
                  <p>数据中心是独立隧道观测到的 Cloudflare 出口代码，不代表固定机房或官方隧道。无记录显示「未确认」，可按列筛选。更多菜单中的「自定义优选」只使用所选来源，「恢复上次候选列表」只交换列表，不切换隧道。</p>
                  <p>官方连接失败后，该端点首次冷却 1 小时，连续失败逐次加倍，最长 24 小时。冷却结束可手动重试，未通过官方验证前 30 天内不再推荐。近 30 天内上次官方成功后有 3 个不同端点失败，暂停该协议切换 6 小时。</p>
                  <p>
                    RTT／丢包与带宽分别保留检测时间。未建立隧道不记作 0 ms 或
                    100% 丢包。预检域名与官方客户端一致；独立预检通过仍需实际切换确认。优选每轮最多抽样测速 3 个，每个最多 5 MiB。
                  </p>
                  <p>单击表头复选框只选本页；双击、Shift + 空格或更多菜单可全选筛选结果的所有页。切换筛选会清空选择。每次最多复测 100 个，每 10 个一批，按各行协议和端口依次执行。右侧箭头可选检测项目，下载测速会额外消耗流量。筛选「失败且无有效数据」后，可在更多菜单中清理已选的失败记录，仅移出候选列表，历史检测记录仍保留。</p>
                  <p>推荐需要连续 3 轮通过，每轮间隔至少 5 分钟，最近一轮在 30 分钟内。每轮需 HTTPS 三次成功、两次确认复用且丢包不超过 20%。开启真连接延迟后，「智能优选」会在后台自动复测排名靠前的最多 3 个合格候选，最多补两轮，不重复下载测速。关闭页面不影响任务，可在此取消。也可在行菜单选择「自动补齐验证」或「复测」。补测只更新推荐，不切换隧道。评分优先考虑 30 天内的独立检测和官方建联成功率、复用延迟、抖动及丢包。
                  </p>
                </>
              }
            />
            <div className="management-toolbar">
              {roundId ? (
                <Button disabled={stoppingRounds} onClick={() => void cancelRounds()}>
                  {stoppingRounds ? "取消中…" : "取消自动复测"}
                </Button>
              ) : (
                <Button variant="primary" disabled={busy || !scout.data?.installed} onClick={() => void action("discover",{protocol:effectiveProtocol,port:undefined,candidate_source:"builtin",smart:true,deep:true})}>
                  {busy && runningOperation==="discover" ? "优选中…" : "智能优选"}
                </Button>
              )}
              <span
                className="warp-apply-action"
                tabIndex={applyReason ? 0 : undefined}
                role={applyReason ? "group" : undefined}
                aria-label={applyReason ? "应用推荐：" + applyReason : undefined}
                title={applyReason || undefined}
                onMouseEnter={() => setShowApplyReason(true)}
                onMouseLeave={() => setShowApplyReason(false)}
                onFocus={() => setShowApplyReason(true)}
                onBlur={() => setShowApplyReason(false)}
              >
                <Button disabled={!!applyReason} title={applyReason || "验证并应用推荐端点"} onClick={() => setConfirm({operation:"verify-best",protocol:effectiveProtocol,candidate:recommendation?.endpoint,confirmed:true,official_ok:recommendation?.official_ok})}>
                  {busy && runningOperation === "verify-best" ? "验证中…" : "应用推荐"}
                </Button>
              </span>
              <div className="actions">
                <DetectionControl
                  label="候选端点"
                  selectedCount={selectedCount}
                  acrossPages={acrossPages && selectedCount > 0}
                  metrics={metrics}
                  onChange={setMetrics}
                  disabled={busy || !selectedCount || selectedCount > 100 || !scout.data?.installed}
                  locked={busy}
                  running={busy && runningScope === "candidate"}
                  progress={warpTaskProgress(pendingTaskData, runningMetrics)}
                  onCancel={
                    pendingTask ? () => void cancelDetection() : undefined
                  }
                  cancelling={cancelling}
                  disabledReason={!scout.data?.installed ? "未安装独立检测工具" : !selectedCount ? "请先勾选候选端点" : selectedCount > 100 ? "每次最多复测 100 个，请缩小选择范围" : undefined}
                  onRun={() => {
                    const request = { protocol: visibleSelectedItems[0].protocol, port: undefined,
                      items: visibleSelectedItems, selected_only: true, metrics };
                    if (selectedCount > 10 && metrics.includes("speed")) setLargeScan(request);
                    else void action("scan", request);
                  }}
                />
                <ActionMenu label="候选端点" triggerLabel="更多" items={[
                  ...(pagination.pageCount > 1 ? [{
                    label: allSelected ? "取消全选" : "全选所有页 · " + rows.length,
                    onClick: allSelected ? scope.clear : scope.selectAll,
                  }] : []),
                  {
                    label: "自定义优选", icon: <RefreshCw size={15} />, disabled: busy || !!roundId,
                    onClick: () => {
                      setDiscoveryProtocol(effectiveProtocol);
                      setDiscoveryPort(defaultPortForSource(candidateSource, effectiveProtocol));
                      setCandidateRanges(null);
                      setDiscoveryOpen(true);
                    },
                  },
                  {
                    label: "恢复上次候选列表", icon: <RotateCcw size={15} />,
                    disabled: busy || !!roundId || !list(record(scout.data?.previous)[effectiveProtocol]).length,
                    onClick: () => void action("restore", { protocol: effectiveProtocol, port: undefined }),
                  },
                  {
                    label: "清理已选失败端点" + (prunable.length ? " · " + prunable.length : ""),
                    icon: <Trash2 size={15} />, danger: true, divider: true,
                    disabled: busy || !!roundId || !prunable.length || prunable.length > 100,
                    title: roundId ? "请等待自动复测完成" : prunable.length > 100 ? "每次最多清理 100 个，请缩小选择范围" : "仅清理已选、失败且无有效数据的端点；只移出候选列表，历史记录保留",
                    onClick: () => setPruneSelection(prunable),
                  },
                ]} />
              </div>
              <div className="management-query-tools">
                <AdaptiveSearch tableWidthKey="warp-endpoints">
                  <Search size={16} />
                  <input
                    aria-label="搜索候选端点"
                    placeholder="搜索地址、协议或数据中心"
                    value={candidateQuery}
                    onChange={(e) => setCandidateQuery(e.target.value)}
                  />
                </AdaptiveSearch>
              </div>
              <ResetFilters
                active={sort.key!=="rank" || candidateQuery !== "" || candidateColo !== "all" || candidateStatus !== "all" || candidateProtocol !== "all"}
                selectedCount={selectedCount}
                summary={[
                  candidateQuery && `搜索：${candidateQuery}`,
                  candidateColo !== "all" && `数据中心：${candidateColo}`,
                  candidateProtocol !== "all" && `类型：${warpProtocolLabel(candidateProtocol)}`,
                  candidateStatus !== "all" && `状态：${candidateStatus}`,
                  `${rows.length} 项`,
                ]
                  .filter(Boolean)
                  .join(" · ")}
                onClick={() => {
                  clearSelection();
                  setSort({key:"rank",direction:1});
                  setCandidateQuery("");
                  setCandidateColo("all");
                  setCandidateProtocol("all");
                  setCandidateStatus("all");
                }}
              />
            </div>

            <Table columnSizingKey="warp-endpoints"
              reservePageHeight={false}
              rows={rows}
              pagination={pagination}
              paginationResetKey={pageScope}
              total={sourceRows.length}
              selectedCount={selectedCount}
              rowKey={(r) => String(r.key)}
              columns={[
                { ...candidateSelection, key: "select" },
                {
                  key: "serial",
                  label: "序号",
                  render: (_, i) => i + 1,
                },
                {
                  key: "endpoint",
                  label: "端点",
                  heading: heading("endpoint", "端点"),
                  render: (r) => (
                    <>
                      <strong>{text(r.endpoint)}</strong>
                      {r.current && <small className="accent">当前隧道</small>}
                      {!r.current && candidateOrigins[String(r.candidate_origin)] && <small className="muted">{candidateOrigins[String(r.candidate_origin)]}</small>}
                    </>
                  ),
                },
                {
                  key: "protocol",
                  label: "隧道类型",
                  heading: (
                    <span className="table-heading-tools">
                      {heading("protocol", "隧道类型")}
                      <ListFilter
                        label="候选隧道类型筛选"
                        column
                        active={candidateProtocol !== "all"}
                      >
                        {candidateProtocolControl}
                        <Button onClick={() => setCandidateProtocol("all")}>
                          重置
                        </Button>
                      </ListFilter>
                    </span>
                  ),
                  render: (r) => <span>{text(r.transport)}</span>,
                },
                {
                  key: "colo",
                  label: "数据中心",
                  heading: (
                    <span className="table-heading-tools">
                      {heading("colo", "数据中心")}
                      <ListFilter label="候选数据中心筛选" column active={candidateColo !== "all"}>
                        <Field label="数据中心">
                          <select aria-label="候选数据中心" value={candidateColo} onChange={e => setCandidateColo(e.target.value)}>
                            <option value="all">全部数据中心</option>
                            {colos.map(c => <option key={c} value={c}>{c}</option>)}
                          </select>
                        </Field>
                        <Button onClick={() => setCandidateColo("all")}>重置</Button>
                      </ListFilter>
                    </span>
                  ),
                  render: (r) => <span className={coloOf(r) === "未确认" ? "muted" : undefined}>{coloOf(r)}</span>,
                },
                {
                  key: "state",
                  label: "隧道状态",
                  heading: (
                    <span className="table-heading-tools">
                      {heading("state", "隧道状态")}
                      <ListFilter
                        label="候选隧道状态筛选"
                        column
                        active={candidateStatus !== "all"}
                      >
                        {candidateStatusControl}
                        <Button onClick={() => setCandidateStatus("all")}>
                          重置
                        </Button>
                      </ListFilter>
                    </span>
                  ),
                  render: (r) => <>
                    <span>{
                    r.current
                      ? "当前已连接"
                      : r.official_ok === false
                        ? `官方验证失败${Number(r.official_failures)>1 ? " × " + r.official_failures : ""}`
                      : r.official_ok === true
                        ? "官方连接已验证"
                      : r.discovery_unconfirmed
                        ? "上次通过，本次未确认"
                      : r.prunable
                        ? "检测失败"
                      : r.tested && r.probe_profile !== probeProfile
                        ? "旧检测结果，请重测"
                      : r.durable
                        ? "独立探测通过"
                        : r.handshake
                          ? "连接后中断"
                          : r.tested
                            ? "未建连"
                            : "未检测"}</span>
                    {!!r.independent_only && <small>仅独立检测 · 官方客户端无 IPv6 路由</small>}
                    {!!r.prunable && <small>上次检测 {timestamp(r.tested_at)}</small>}
                    {!!r.official_at && <small>{"官方验证：" + timestamp(r.official_at)}</small>}
                    {!!r.official_count && <small>官方成功率 {Number(Number(r.official_success).toFixed(1))}% · {text(r.official_count)} 次</small>}
                    {!!(r.cooldown_until || r.protocol_until) && <small className="fair">暂停切换至 {timestamp(Math.max(Number(r.cooldown_until || 0), Number(r.protocol_until || 0)))}</small>}
                  </>,
                },
                {
                  key: "quality",
                  label: "综合评分",
                  heading: heading("quality_score","综合评分"),
                  render: r => <>
                    <strong>{Number(r.quality_score)>=0 ? text(r.quality_score) : "—"}</strong>
                    <small className={r.recommended ? "accent" : undefined}>{candidateProgress(r, probeProfile)}</small>
                    {r.scheduled_round_at ? <small className="accent">自动复测 {timestamp(r.scheduled_round_at)}</small>
                      : r.can_complete_rounds && !roundId ? <small>{Number(r.next_round_at) > Date.now()/1000 ? "最早可复测 " + timestamp(r.next_round_at) : "可自动补齐"}</small> : null}
                  </>,
                },
                {
                  key: "rtt",
                  label: "隧道 RTT",
                  heading: heading("rtt_ms", "隧道 RTT"),
                  render: (r) => (
                    <>
                      {r.rtt_ms == null
                        ? r.latency_attempt_ok === false
                          ? "检测失败"
                          : "未测"
                        : text(r.rtt_ms) + " ms"}
                      {(r.rtt_at || r.rtt_ms != null) && (
                        <small>{stamp(r, "rtt_at")}</small>
                      )}
                    </>
                  ),
                },
                {
                  key: "loss",
                  label: "隧道丢包",
                  heading: heading("loss_pct", "隧道丢包"),
                  render: (r) => (
                    <>
                      {r.loss_pct == null
                        ? r.loss_attempt_ok === false
                          ? "检测失败"
                          : "未测"
                        : text(r.loss_pct) + "%"}
                      {(r.loss_at || r.loss_pct != null) && (
                        <small>{stamp(r, "loss_at")}</small>
                      )}
                    </>
                  ),
                },
                {
                  key: "speed",
                  label: "最近带宽",
                  heading: heading("speed_kib_s", "最近带宽"),
                  render: (r) => (
                    <>
                      {r.speed_kib_s == null
                        ? r.speed_attempt_ok === false ? "测速失败" : "未测"
                        : bandwidth(r.speed_kib_s)}
                      {r.speed_attempt_ok === false && (
                        <SettingInfo
                          label="下载测速结果"
                          text={`${text(r.speed_error)}；本次检测：${timestamp(r.speed_attempt_at)}${r.speed_kib_s != null ? "。当前数值为上次成功带宽。" : ""}`}
                        />
                      )}
                      {r.speed_kib_s != null && (
                        <small>{stamp(r, "speed_at")}</small>
                      )}
                    </>
                  ),
                },
                {
                  key: "true_latency",
                  label: "复用延迟",
                  heading: heading("median_ms", "复用延迟"),
                  render: (r) => (
                    <>
                      {r.probe_profile!==probeProfile ? "—" : r.median_ms!=null ? text(r.median_ms)+" ms"
                        : r.true_latency_attempt_ok === false ? "检测失败" : r.first_ms!=null ? "未确认复用" : "未测"}
                      {r.true_latency_attempt_ok === false && (
                        <SettingInfo
                          label="真延迟检测失败"
                          text={String(
                            r.true_latency_error ||
                              "本次未获得有效延迟；保留上次成功记录。",
                          )}
                        />
                      )}
                      {r.probe_profile===probeProfile && r.first_ms!=null && <small>首访 {text(r.first_ms)} ms</small>}
                      {r.true_latency_at != null && (
                        <small>{timestamp(r.true_latency_at)}</small>
                      )}
                    </>
                  ),
                },
                {
                  key: "actions",
                  label: "操作",
                  render: (r) => (
                    <ActionMenu
                      label={text(r.transport) + " " + text(r.endpoint)}
                      items={[
                        {
                          label: "质量历史", onClick:()=>setHistoryTarget(r),
                        },
                        ...(r.can_complete_rounds ? [{
                          label: "自动补齐验证",
                          disabled: busy || !!roundId,
                          onClick: () => void action("complete-rounds", {
                            protocol: String(r.protocol), port: undefined, endpoint: r.endpoint,
                          }),
                        }] : []),
                        {
                          label: "复测",
                          disabled: busy,
                          onClick: () =>
                            void action("scan", {
                              protocol: String(r.protocol),
                              port: undefined,
                              items: [{ protocol: String(r.protocol), endpoint: r.endpoint }],
                              endpoints: [r.endpoint],
                              metrics: ["latency", "loss","true_latency"],
                            }),
                        },
                        {
                          label: r.current ? "当前隧道" : r.official_blocked ? "暂停切换" : "切换",
                          disabled: busy || !!r.current || !!r.independent_only || !!r.official_blocked || !passedProbe(r),
                          onClick: () =>
                            setConfirm({
                              operation: "activate",
                              protocol: String(r.protocol),
                              endpoint: r.endpoint,
                              official_ok: r.official_ok,
                            }),
                        },
                      ]}
                    />
                  ),
                },
              ]}
            />
            {!rows.length && <Empty>{sourceRows.length ? "没有符合筛选条件的候选端点。" : "请选择协议并发现候选。"}</Empty>}
          </Panel>
        </>
      )}
      {largeScan && <Confirm
        title="批量复测并下载测速"
        message={`将对已选的 ${list(largeScan.items).length} 个端点分批复测。每个成功建隧的端点都会下载测速，可能消耗较多流量。可取消并在检测项中去掉「下载速度」。`}
        confirmLabel="开始复测"
        onClose={() => setLargeScan(null)}
        onConfirm={() => { setLargeScan(null); void action("scan", { ...largeScan, confirmed: true }); }}
      />}
      {pruneSelection && <Confirm
        title="清理失败且无有效数据的候选端点"
        message={<>
          <p>从候选列表移除以下 {pruneSelection.length} 个失败且无有效数据的端点。只移出候选列表，保留当前隧道、其他端点、质量历史和上次候选列表。再次发现时仍可能列出这些地址。</p>
          <ul>{pruneSelection.map(r => <li key={String(r.key)}>{text(r.transport)} · {text(r.endpoint)}</li>)}</ul>
        </>}
        danger confirmLabel="确认清理"
        onClose={() => setPruneSelection(null)}
        onConfirm={() => {
          setPruneSelection(null);
          void action("prune", { confirmed: true, port: undefined,
            items: pruneSelection.map(({ protocol, endpoint, tested_at }) => ({ protocol, endpoint, tested_at })) });
        }}
      />}
      {confirm && (
        <Confirm
          title={
            confirm.operation === "verify-best"
              ? "验证并优选 WARP 端点"
              : confirm.service_action === "connect"
              ? "连接 WARP 隧道"
              : confirm.service_action === "disconnect"
                ? "断开 WARP 隧道"
                : "切换 WARP 隧道"
          }
          message={
            <>
              <p>
                {confirm.operation === "verify-best"
                  ? `将短暂切换至推荐端点 ${text(confirm.candidate)}，复测真实连接、丢包及可用带宽。只有综合评分相对原端点稳定提升至少 ${Number(record(scout.data?.policy).improvement ?? 10)}% 才会保留，否则恢复原设置。`
                  : confirm.service_action
                  ? "将" +
                    (confirm.service_action === "connect" ? "连接" : "断开") +
                    "隔离 WARP 隧道。"
                  : "将应用所选隧道类型和端点：" +
                    warpProtocolLabel(confirm.protocol || protocol) +
                    " · " +
                    text(confirm.endpoint || "自动端点") +
                    "。"}
              </p>
              {(confirm.operation === "activate" || confirm.operation === "verify-best") && confirm.official_ok !== true && (
                <p className="fair">{confirm.official_ok === false ? "上次官方验证失败。" : "目前仅通过独立探测。"}正式客户端可能无法连接，切换会暂时中断 WARP 流量。</p>
              )}
              {!!(confirm.endpoint || confirm.candidate) && <p>先在独立隧道复测建连、丢包和 3 次 HTTPS 请求。预检未通过时，当前连接保持不变。</p>}
              {confirm.operation === "verify-best" && !current.override && <p>回退时恢复自动选点，实际地址或端口可能变化。若对比基线改变，将停止后续切换。</p>}
              <p>切换只影响隔离 WARP；失败恢复原设置，Xray 与 VPN 路由不回退。</p>
            </>
          }
          onClose={() => setConfirm(null)}
          onConfirm={() => {
            const c = confirm;
            setConfirm(null);
            setFailure("");
            if (c.service_action) {
              void runAction("/api/services/action", {
                service: "warp",
                action: c.service_action,
                allow_outage: true,
              });
              return;
            }
            void runAction("/api/warp/scout", { ...c, protocol: String(c.protocol || protocol), port: undefined });
          }}
        />
      )}
      {tab === "settings" && <WarpSettings act={act} />}
    </div>
  );
}
export function WarpSettings({ act }: { act: Act }) {
  const services = useResource<{ services: Record<string, Dict> }>(
    "/api/services",
    15000,
  );
  const scout = useResource<Dict>("/api/warp/scout", 15000);
  return (
    <div className="module-service-settings warp-service-settings">
    <SettingsSaveProvider expected={3}>
      <ServicePanel
        service="warp"
        data={services.data?.services.warp}
        error={services.error}
        act={act}
      />
      <Panel className="panel-action-bar">
        <PageHeader
          title="代理设置"
          description="代理、接管排除、DNS 和分流统一在一级菜单「代理」中配置。"
          actions={<Button onClick={openProxyRouting}>前往代理</Button>}
        />
      </Panel>
      <NodeDetectionSettings module="warp" act={act} serviceView />
      <WarpMonitorSettings act={act} />
      <ErrorLine error={scout.error} />
      <WarpPolicy data={scout.data} act={act} refresh={scout.refresh} />
    </SettingsSaveProvider>
    </div>
  );
}
const coloCities: Record<string,string> = {
  LAX:"洛杉矶",SJC:"圣何塞",SFO:"旧金山",SEA:"西雅图",PDX:"波特兰",DFW:"达拉斯",ORD:"芝加哥",EWR:"纽瓦克",IAD:"华盛顿",ATL:"亚特兰大",MIA:"迈阿密",PHX:"菲尼克斯",DEN:"丹佛",YVR:"温哥华",YYZ:"多伦多",
  HKG:"香港",TPE:"台北",KHH:"高雄",NRT:"东京",KIX:"大阪",FUK:"福冈",ICN:"首尔",SIN:"新加坡",MNL:"马尼拉",BKK:"曼谷",KUL:"吉隆坡",CGK:"雅加达",BOM:"孟买",DEL:"新德里",SGN:"胡志明市",HAN:"河内",
  SYD:"悉尼",MEL:"墨尔本",AKL:"奥克兰",FRA:"法兰克福",AMS:"阿姆斯特丹",LHR:"伦敦",CDG:"巴黎",MAD:"马德里",WAW:"华沙",ARN:"斯德哥尔摩",ZRH:"苏黎世",DXB:"迪拜",GRU:"圣保罗",JNB:"约翰内斯堡"
};
function displayColo(c:string){return coloCities[c] ? c+" · "+coloCities[c] : c}
function WarpPolicy({
  data,
  act,
  refresh,
}: {
  data: Dict | null;
  act: Act;
  refresh: () => Promise<void>;
}) {
  const original = record(data?.policy),
    [policy, setPolicy] = useState<Dict | null>(null);
  const draft = policy || original;
  const centers = [...new Set([...Object.keys(coloCities),String(draft.preferred_colo||""),...Object.values(record(data?.collections)).flatMap(rows=>list(rows).map(r=>String(r.colo)))])].filter(c=>/^[A-Z]{3}$/.test(c)).sort();
  return (
    <Panel>
      <PageHeader
        title="端点优选策略"
        description="手动模式保持当前端点。自动模式需选择「完整监控」或「仅健康检测」，并满足保持时间和改善阈值。"
        titleExtra={draft.auto && data?.latency_enabled === false ? <small className="muted">真连接检测已关闭，自动优选已暂停</small> : undefined}
      />
      <div className="form-grid">
        <Field label="优选策略" hint="带宽权重：均衡 3%，稳定 0%，速度 12%。速度优先需有效带宽。每日预算仅用于发现及官方优选，设为 0 暂停这两项的下载测速。">
          <select value={String(draft.quality_mode || "balanced")} onChange={e=>setPolicy({...draft,quality_mode:e.target.value})}>
            <option value="balanced">均衡优选</option><option value="stable">稳定优先</option><option value="speed">速度优先</option>
          </select>
        </Field>
        <Field label="数据中心偏好" info="质量分相差不超过 3 分时优先选择此中心，后续名额优先分散线路。无合格匹配时按质量选择，不限制地区或放宽切换门槛。">
          <select value={String(draft.preferred_colo||"")} onChange={e=>setPolicy({...draft,preferred_colo:e.target.value})}>
            <option value="">不限地区</option>
            {centers.map(c=><option key={c} value={c}>{displayColo(c)}</option>)}
          </select>
        </Field>
        <Field label="选择模式" hint="自动模式每 6 小时发现新端点，间隔复测已有候选。达到相对改善阈值才会尝试切换，期间可能短暂中断。">
          <select
            value={draft.auto ? "auto" : "manual"}
            onChange={(e) =>
              setPolicy({ ...draft, auto: e.target.value === "auto" })
            }
          >
            <option value="manual">手动模式</option>
            <option value="auto">基于策略自动选择</option>
          </select>
        </Field>
        {[
          ["daily_mib", "每日优选测速预算（MiB）", 120],
          ["interval", "优选评估间隔（秒）", 600],
          ["hold", "最短保持时间（秒）", 600],
          ["improvement", "改善阈值（%）", 10],
          ["confirmations", "连续确认次数", 2],
        ].map(([key, label, fallback]) => (
          <Field label={String(label)} key={key}>
            <NumberInput
              type="number"
              value={Number(draft[String(key)] ?? fallback)}
              onChange={(e) =>
                setPolicy({ ...draft, [String(key)]: Number(e.target.value) })
              }
            />
          </Field>
        ))}
      </div>
      <SaveCard
        dirty={hasChanges(policy, original)}
        title="端点优选策略"
        disabled={!data}
        defaults={() =>
          setPolicy({
            auto: false,
            interval: 600,
            quality_mode: "balanced", preferred_colo:"",
            daily_mib: 120,
            confirmations: 2,
            improvement: 10,
            hold: 600,
            metrics: ["latency", "loss"],
          })
        }
        discard={() => setPolicy(null)}
        save={async () => {
          const ok = await act("/api/warp/policy", {
            ...draft,
            auto: !!draft.auto,
            quality_mode: String(draft.quality_mode || "balanced"),
            daily_mib: Number(draft.daily_mib ?? 120),
            interval: Number(draft.interval ?? 600),
            hold: Number(draft.hold ?? 600),
            improvement: Number(draft.improvement ?? 10),
            confirmations: Number(draft.confirmations ?? 2),
          });
          if (ok) {
            await refresh();
            setPolicy(null);
          }
          return ok;
        }}
      />
    </Panel>
  );
}
export function Komari({ url, hasQuery }: { url: string; hasQuery: boolean }) {
  const [height, setHeight] = useState(1100);
  const [connection, setConnection] = useState<{ base: string; url?: string; embedURL?: string; error?: string }>();
  useEffect(() => {
    if (!hasQuery && !(location.protocol === "https:" && url.startsWith("http:"))) return;
    let cancelled = false;
    void api<Dict>("/api/management/komari-address", {}).then(result => {
      if (!cancelled) setConnection({ base: url, url: text(result.url), embedURL: text(result.embed_url) });
    }).catch(error => {
      if (!cancelled) setConnection({ base: url, error: errorMessage(error) });
    });
    return () => { cancelled = true; };
  }, [url, hasQuery]);
  const src = hasQuery ? (connection?.base === url ? connection.url : undefined) : url || `${window.location.protocol}//${window.location.hostname}:25774/`;
  const frameURL = connection?.base === url && connection.embedURL ? connection.embedURL : src;
  const target = frameURL ? new URL(frameURL) : null;
  const origin = target?.origin || "";
  const embed = target && !(location.protocol === "https:" && target.protocol === "http:");
  const manage = target && !hasQuery ? new URL("admin", target).href : frameURL;
  useEffect(() => {
    const onMessage = (e: MessageEvent) => {
      if (!origin || e.origin !== origin || e.data?.type !== "foxray:komari-height")
        return;
      const value = Number(e.data.height);
      if (Number.isInteger(value) && value >= 200 && value < 50000)
        setHeight(Math.max(440, value));
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, [origin]);
  return (
    <Panel>
      <PageHeader
        title="Komari监控"
        description="完整嵌入服务器监控页面，管理与设置可在新标签页打开"
        actions={manage && (
          <a
            className="button secondary"
            href={manage}
            target="_blank"
            rel="noopener noreferrer"
          >
            {hasQuery || !embed ? "打开 Komari ↗" : "Komari 管理 ↗"}
          </a>
        )}
      />
      {hasQuery && !src && (connection?.base === url && connection.error
        ? <ErrorLine error={connection.error} /> : <Empty>正在读取 Komari 地址…</Empty>)}
      {src && !embed && <Empty>HTTPS 管理页无法内嵌仅提供 HTTP 的 Komari。请在功能模块中填写可访问的 HTTPS Komari 地址。</Empty>}
      {embed && <iframe
        title="Komari监控主页" referrerPolicy="no-referrer"
        src={frameURL}
        className="komari-frame"
        style={{ height }}
        scrolling="no"
        onLoad={(e) =>
          e.currentTarget.contentWindow?.postMessage(
            { type: "foxray:komari-measure" },
            origin,
          )
        }
        sandbox="allow-scripts allow-same-origin allow-forms allow-popups allow-popups-to-escape-sandbox"
      />}
    </Panel>
  );
}
void Modal;

function WarpMonitorSettings({ act }: { act: Act }) {
  const r = useResource<Dict>("/api/warp/monitor-policy", 15000);
  const [draft, setDraft] = useState<Dict | null>(null);
  const defaults: Dict = {
    speed_enabled: true,
    speed_url: "https://speed.cloudflare.com/__down?bytes=10000000",
    speed_timeout: 15,
    speed_size_mb: 50,
  };
  const saved = Object.fromEntries(Object.entries(defaults).map(([key, value]) => [key, r.data?.[key] ?? value]));
  const p = {...saved,...draft};
  const set = (key: string, value: unknown) => setDraft({ ...draft, [key]: value });
  const numeric = (
    key: string,
    label: string,
    min: number,
    max: number,
    disabled: boolean,
  ) => (
    <Field key={key} label={label}>
      <NumberInput
        type="number"
        min={min}
        max={max}
        disabled={disabled}
        value={Number(p[key])}
        onChange={(e) => set(key, Number(e.target.value))}
      />
    </Field>
  );
  return (
    <Panel className="warp-detection-settings">
      <PageHeader
        title="速度检测"
        description="按需执行测速；关闭后不执行当前隧道及候选端点的下载测速。"
      />
      <SettingsSection
        className="detection-section"
      >
        <label className="check">
          <input
            type="checkbox"
            checked={!!p.speed_enabled}
            onChange={(e) => set("speed_enabled", e.target.checked)}
          />
          启用速度检测
        </label>
        <Field label="测速文件地址">
          <AddressInput
            kind="speed"
            value={String(p.speed_url)}
            onChange={(v) => set("speed_url", v)}
          />
        </Field>
        <div className="form-grid">
          {numeric("speed_timeout", "测速时长（秒）", 1, 120, !p.speed_enabled)}
          {numeric(
            "speed_size_mb",
            "最大下载量（MiB）",
            1,
            500,
            !p.speed_enabled,
          )}
        </div>
      </SettingsSection>
      <ErrorLine error={r.error} />
      <SaveCard
        dirty={hasChanges(draft, saved)}
        title="速度检测"
        disabled={!r.data}
        defaults={() => setDraft(defaults)}
        discard={() => setDraft(null)}
        save={async () => {
          const ok = await act("/api/warp/monitor-policy", Object.fromEntries(Object.entries(p).filter(([k,v])=>saved[k]!==v)));
          if (ok) {
            await r.refresh();
            setDraft(null);
          }
          return ok;
        }}
      />
    </Panel>
  );
}

function WarpQualityHistory({row,onClose}:{row:Dict;onClose:()=>void}) {
  const [days,setDays] = useState(1);
  const path="/api/warp/quality?"+new URLSearchParams({protocol:String(row.protocol),endpoint:String(row.endpoint)});
  const history=useResource<Dict>(path,60000);
  const cutoff=Math.floor((Date.now()/1000-days*86400)/3600)*3600;
  const hours=list(history.data?.rows).filter(r=>Number(r.time)>=cutoff).reverse();
  const ms=(v:unknown)=>v==null?"—":text(v)+" ms";
  return <Modal title="端点质量历史" description={text(row.transport)+" · "+text(row.endpoint)} onClose={onClose} wide>
    <div className="management-toolbar">
      <select aria-label="历史时间范围" value={days} onChange={e=>setDays(Number(e.target.value))}>
        <option value={1}>近 24 小时</option><option value={7}>近 7 天</option><option value={30}>近 30 天</option>
      </select>
      <SettingInfo label="端点质量统计" text="按小时显示。旧记录单独展示，不参与评分。成功率按三次 HTTPS 均成功的轮次计算；新记录的延迟、P95 和抖动只统计确认复用的请求。整轮全部失败不计入历史。"/>
    </div>
    <ErrorLine error={history.error}/>
    {hours.length>0 ? <Table rows={hours} rowKey={r=>String(r.time)+":"+String(r.profile ?? r.legacy)} columns={[
      {key:"time",label:"小时",render:r=>timestamp(r.time)+(r.legacy ? (String(r.profile).endsWith("direct-v2") ? "（旧混合）" : "（旧记录）") : "")},
      {key:"count",label:"轮次",render:r=>text(r.count)},
      {key:"success",label:"成功率",render:r=>text(r.success)+"%"},
      {key:"latency",label:"延迟",render:r=>ms(r.latency)},
      {key:"tail",label:"P95 峰值",render:r=>ms(r.tail)},
      {key:"jitter",label:"抖动",render:r=>ms(r.jitter)},
      {key:"speed",label:"平均带宽",render:r=>bandwidth(r.speed)}
    ]}/> : <Empty>{history.loading?"正在读取…":"所选时段暂无有效检测记录"}</Empty>}
  </Modal>
}
