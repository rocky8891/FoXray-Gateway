import { daily, intervalIssue, IntervalPreset, type MonitorPreset } from "./monitor_intervals";
import type { useProbeIntervals } from "./probe_interval_settings";
import { useState, type ReactNode } from "react";
import {
  Database,
  Server,
  Cable,
  ChartNoAxesCombined,
  Waypoints,
} from "lucide-react";
import { record, type Dict } from "./api";
import {
  Panel,
  PageHeader,
  SettingsSection,
  Field,
  NumberInput,
  ErrorLine,
  useResource,
} from "./ui";
import { hasChanges, SaveCard } from "./settings_save";
import type { Act } from "./nodes";

export function DataPolicyCard({
  module,
  kind,
  title,
  act,
  chart,
  serviceView = false,
  probe,
  fields,
  extraSave,
  extraDirty = false,
  extraDefaults,
  extraDiscard,
  ready = true,
  validate,
}: {
  module: string;
  kind: string;
  title: string;
  act: Act;
  chart?: { value: string; inherited: number; set: (value: string) => void };
  serviceView?: boolean;
  probe?: ReturnType<typeof useProbeIntervals>;
  fields?: ReactNode;
  extraSave?: () => Promise<boolean>;
  extraDirty?: boolean;
  extraDefaults?: () => void;
  extraDiscard?: () => void;
  ready?: boolean;
  validate?: () => string;
}) {
  const resource = useResource<Dict>(
    "/api/monitoring/data-policy?module=" + module + "&kind=" + kind,
    15000,
  );
  const [draft, setDraft] = useState<Dict | null>(null);
  const [showError, setShowError] = useState(false);
  const [historyDraft, setHistory] = useState<string>();
  const [historyBase, setHistoryBase] = useState<string>();
  const setHistoryDraft = (next?: string) => {
    const changed = next !== undefined && next !== savedHistory;
    setHistory(changed ? next : undefined);
    setHistoryBase(changed ? historyBase ?? savedHistory : undefined);
  };
  const shared = !!probe && (module === "warp" || module === "xray");
  const globalHistory = module === "all";
  const savedHistory = globalHistory || resource.data?.storage_override
    ? String(resource.data?.storage_interval ?? "")
    : "";
  const history = historyDraft ?? savedHistory;
  const historyMin = kind === "metrics" ? 10 : 1;
  const inheritedHistory = resource.data?.storage_default;
  const savedPolicy = {
    interval: daily.sample,
    retention_days: 30,
    max_storage_mb: 256,
    ...record(resource.data?.policy),
    independent: globalHistory || Boolean(resource.data?.independent),
  };
  const policy = { ...savedPolicy, ...draft };
  const independent = policy.independent;
  const set = (key: string, value: unknown) =>
    setDraft({ ...policy, [key]: value });
  const retentionDirty = !serviceView && hasChanges(draft, savedPolicy);
  const policyDirty = history !== savedHistory || retentionDirty;
  const loaded = Boolean(resource.data) && ready;
  const effectiveHistory = history === "" ? Number(inheritedHistory ?? (probe ? daily.latency : daily.history)) : Number(history);
  const effectiveWindow = chart ? Number(chart.value || chart.inherited) : undefined;
  const validHistory = history === "" || (/^\d+$/.test(history) && Number(history) >= historyMin && Number(history) <= 3600);
  const error = !validHistory ? `历史写入间隔须为 ${historyMin}～3600 秒的整数`
    : !probe && (!Number.isInteger(policy.interval) || policy.interval < 1 || policy.interval > 300)
      ? "后台采集间隔须为 1～300 秒的整数"
      : validate?.() || "";
  const notice = !loaded || error ? "" : probe
    ? probe.issue(effectiveHistory)
    : intervalIssue(policy.interval, effectiveHistory, effectiveWindow);
  const applyPreset = (preset: MonitorPreset) => {
    setShowError(false);
    setHistoryDraft(String(probe ? preset.latency : preset.history));
    if (probe) probe.apply(preset.probe);
    else setDraft({ ...policy, independent: true, interval: preset.sample });
    chart?.set(String(preset.window));
  };
  const usingFallback = (!probe && !independent) || history === "" || chart?.value === "";
  const presetInfo = probe
    ? "同时设置主动检测和历史写入间隔。保留检测模式和历史保留设置。"
    : globalHistory
      ? "设置全局采集和默认历史写入间隔。服务流量、连接和延迟各有自己的历史默认值。"
      : "同步设置后台采集、历史写入" + (chart ? "和曲线汇总" : "") + "间隔。自动开启独立设置，沿用当前保留天数和容量。";
  const Icon =
    module === "all"
      ? Database
      : kind === "metrics"
        ? Server
        : kind === "connections"
          ? Cable
          : kind === "latency"
            ? Waypoints
            : ChartNoAxesCombined;
  return (
    <Panel className={"data-policy-card" + (shared ? " true-probe-card" : "")}>
      <PageHeader
        title={title}
        icon={<Icon size={20} />}
        description={shared ? "此服务的设置与监控设置共用同一份检测配置。恢复默认仅重置参数，不会开启已关闭的检测。" : module === "all" ? (
          <ul>
            <li><strong>默认值按「服务 × 监控数据类型」应用</strong>。服务器指标（CPU、负载、内存、磁盘等）共用一组，服务器连接另算一组。Xray、WARP、WireGuard 各自的流量、延迟、连接分别计算，同组的节点或接口共用上限。启用「独立设置」的项目优先使用自己的配置。</li>
            <li><strong>历史保留天数</strong>。每组清理超过保留天数的记录。如果先达到容量上限，更早的记录会提前清理。</li>
            <li><strong>历史保留上限</strong>。这是每组历史数据的估算上限。例如设为 1024 MiB 时，Xray 的流量、延迟和连接各有 1024 MiB。流量和延迟按每条 256 字节估算。清理后 SQLite 文件可能保持原大小，释放的空间可供后续写入复用。</li>
            <li><strong>后台采集间隔</strong>。跟随全局设置的服务器指标、流量和连接按此间隔采集。历史写入、页面刷新和主动延迟探测分别设置。历史写入间隔也可按项覆盖。</li>
          </ul>
        ) : undefined}
      />
      <SettingsSection>
        {serviceView && probe?.latencySwitch && <div className="monitor-items-options">{probe.latencySwitch.control}</div>}
        {!serviceView && module !== "all" && (
          <label className="check policy-inheritance">
            <input
              type="checkbox"
              checked={independent}
              onChange={(e) =>
                setDraft(
                  e.target.checked
                    ? { ...policy, independent: true }
                    : { ...record(resource.data?.global), independent: false },
                )
              }
            />
            独立设置（{probe ? "保留天数和容量" : "采集间隔、保留天数和容量"}）
          </label>
        )}
        <div className="data-policy-fields">
          {probe?.modeField}
          <IntervalPreset
            info={presetInfo}
            disabled={!loaded || probe?.paused}
            loading={!loaded}
            inherited={usingFallback}
            matches={preset => probe
              ? probe.matches(preset.probe) && effectiveHistory === preset.latency
              : policy.interval === preset.sample && effectiveHistory === preset.history &&
                (!chart || effectiveWindow === preset.window)}
            onSelect={applyPreset}
          />
          {probe ? probe.fields : (
            <Field label="后台采集间隔（秒）" info="1～300 秒。独立设置关闭时跟随全局。采集间隔不改变主动探测频率。">
              <NumberInput
                aria-label="后台采集间隔（秒）"
                min={1} max={300} value={policy.interval}
                disabled={!independent}
                onChange={e => set("interval", Number(e.target.value))}
              />
            </Field>
          )}
          <Field
            label={globalHistory ? "默认历史写入间隔（秒）" : "历史写入间隔（秒）"}
            info={globalHistory ? (
              <ul>
                <li>设置后应用于跟随全局的监控数据。留空时沿用按指标类型预设的间隔。</li>
                <li>范围为 1～3600 秒。服务器指标至少 10 秒。实际写入频率受采集或探测频率限制。</li>
              </ul>
            ) : (
              <ul>
                <li>填写 {historyMin}～3600 秒，为本项单独设置历史写入间隔。</li>
                {probe && <li>每个节点、每种探测单独计时。达到间隔后，下一次探测返回结果时才生成新的历史点，实际间距可能更长。</li>}
                <li>留空使用{module === "host" ? "全局设置" : "该类服务的默认间隔"}。采集、页面刷新和主动探测各自配置。</li>
              </ul>
            )}
          >
            <NumberInput
              aria-label={globalHistory ? "默认历史写入间隔（秒）" : "历史写入间隔（秒）"}
              disabled={probe?.paused}
              min={historyMin}
              max={3600}
              value={history}
              placeholder={globalHistory ? "按指标类型预设" : inheritedHistory == null ? "使用默认" : `${module === "host" ? "跟随全局" : "默认"} · ${inheritedHistory} 秒`}
              onChange={e => setHistoryDraft(e.target.value)}
            />
          </Field>
          {probe?.timeoutField}
          {probe?.concurrencyField}
          {fields}
          {!serviceView && (
            [
              ["retention_days", "历史保留天数（天）", 1, 365],
              ["max_storage_mb", "历史保留上限（MiB）", 1, 10240],
            ] as [string, string, number, number][]
          ).map(([key, label, min, max]) => (
            <Field
              key={key}
              label={label}
              info={
                key === "max_storage_mb"
                  ? <ul><li><strong>取值范围：</strong>1～10240 MiB。</li><li><strong>统计口径：</strong>按各服务、各监控项的有效数据分别估算。</li><li><strong>磁盘表现：</strong>清理数据后，共享数据库文件不会立即缩小。</li></ul>
                  : <ul><li><strong>取值范围：</strong>1～365 天。</li><li><strong>保留策略：</strong>独立设置优先于全局，到期清理对应监控记录。</li><li><strong>影响范围：</strong>不改变主动检测策略。</li></ul>
              }
            >
              <NumberInput
                min={min}
                max={max}
                value={Number(policy[key as keyof typeof policy])}
                disabled={!independent}
                onChange={(e) => set(key, Number(e.target.value))}
              />
            </Field>
          ))}
        </div>
        {probe?.targetField}
        {notice && <p className="feedback-message fair" role="status">{notice}</p>}
      </SettingsSection>
      <ErrorLine error={(showError && error) || resource.error || probe?.error} />
      <SaveCard
        dirty={extraDirty || policyDirty}
        disabled={!resource.data || !ready}
        title={title}
        defaults={() => {
          if (!loaded) return;
          setShowError(false);
          extraDefaults?.();
          probe?.apply(daily.probe, true);
          const defaultHistory = probe ? daily.latency : daily.history;
          setHistoryDraft(!globalHistory && inheritedHistory === defaultHistory ? "" : String(defaultHistory));
          if (serviceView) return;
          const global = record(resource.data?.global);
          const xrayTraffic = module === "xray" && kind === "traffic";
          setDraft(globalHistory
            ? { interval: daily.sample, retention_days: 30, max_storage_mb: 256 }
            : {
                ...global,
                ...(probe ? {} : { interval: daily.sample }),
                ...(xrayTraffic ? { max_storage_mb: 1024 } : {}),
                independent: xrayTraffic || (!probe && global.interval !== daily.sample),
              });
        }}
        discard={() => {
          setShowError(false);
          extraDiscard?.();
          setDraft(null);
          setHistoryDraft(undefined);
        }}
        save={async () => {
          setShowError(true);
          if (error) return false;
          if (shared && extraSave && !(await extraSave())) return false;
          if (policyDirty) {
            const ok = await act(
              "/api/monitoring/data-policy?module=" + module + "&kind=" + kind,
              {
                ...(shared && !retentionDirty ? {history_only:true} : {
                interval: Number(policy.interval),
                retention_days: Number(policy.retention_days),
                max_storage_mb: Number(policy.max_storage_mb),
                }),
                ...(shared && history !== savedHistory ? {expected_storage_interval: historyBase === "" ? null : Number(historyBase)} : {}),
                ...(module === "all" ? {} : { independent }),
                ...(history !== savedHistory ? { storage_interval: history === "" ? null : Number(history) } : {}),
              },
            );
            if (!ok) return false;
            await resource.refreshLatest();
            setDraft(null);
            setHistoryDraft(undefined);
          }
          return !shared && extraSave ? extraSave() : true;
        }}
      />
    </Panel>
  );
}
