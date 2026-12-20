import { ManagementDDNSSettings } from "./management_ddns";
import { ManagementUserSettings, ManagementHTTPSSettings } from "./management_security";
import { ConfigBackupSettings } from "./config_backup";
import { hasChanges } from "./settings_save";
import type { OverviewView } from "./overview_policy";
import { useProbeIntervals } from "./probe_interval_settings";
import { daily, IntervalPreset, type MonitorPreset } from "./monitor_intervals";
import { PresentationSettings } from "./presentation_settings";
import { DataPolicyCard } from "./data_policy";
import { MonitorItemsSettings } from "./monitor_items";
import { allowLeave } from "./drafts";
import { ToolbarDrafts } from "./toolbar_drafts";
import { labelIcon } from "./ui_icons";
import { NumberInput, useStickyState } from "./ui";
import { SaveCard, SettingsSaveProvider } from "./settings_save";
import { useEffect, useRef, useState } from "react";
import { record, type Dict, type State } from "./api";
import { HostSettings } from "./host";
import { ErrorLine, Field, PageHeader, Panel, useResource } from "./ui";
import type { Act } from "./nodes";

function TrafficSettings({
  act,
  module = "xray",
}: {
  act: Act;
  module?: string;
}) {
  const display = useResource<Dict>("/api/monitoring/display", 15000);
  const [windowDraft, setWindowDraft] = useState<string>();
  const globalWindow = Number(display.data?.traffic_chart_window_seconds ?? daily.window);
  const savedWindow = String(record(display.data?.traffic_chart_window_overrides)[module] ?? "");
  const chartWindow = windowDraft ?? savedWindow;
  return (
    <DataPolicyCard
      module={module}
      kind={module === "host" ? "metrics" : "traffic"}
      title={module === "host" ? "监控数据" : "流量"}
      act={act}
      chart={{ value: chartWindow, inherited: globalWindow, set: setWindowDraft }}
      fields={
        <>
          <TrafficWindowField value={chartWindow} onChange={setWindowDraft} inherited={globalWindow} disabled={!display.data} />
          <ErrorLine error={display.error} />
        </>
      }
      ready={Boolean(display.data)}
      extraDirty={chartWindow !== savedWindow}
      extraDefaults={() => setWindowDraft(globalWindow === daily.window ? "" : String(daily.window))}
      extraDiscard={() => setWindowDraft(undefined)}
      validate={() => {
        const seconds = Number(chartWindow);
        return chartWindow === "" || (/^\d+$/.test(chartWindow) && seconds >= 1 && seconds <= 3600)
          ? ""
          : "流量曲线汇总间隔须为 1～3600 秒的整数";
      }}
      extraSave={async () => {
        if (chartWindow === savedWindow) return true;
        const value = chartWindow === "" ? null : Number(chartWindow);
        if (!(await act(`/api/monitoring/display?module=${encodeURIComponent(module)}`, { traffic_chart_window_seconds: value }))) return false;
        await display.refreshLatest();
        setWindowDraft(undefined);
        return true;
      }}
    />
  );
}

function TrafficWindowField({ value, onChange, disabled, inherited }: {
  value: string;
  onChange: (value: string) => void;
  disabled?: boolean;
  inherited?: number;
}) {
  return (
    <Field
      label="流量曲线汇总间隔（秒）"
      info={inherited === undefined
        ? "默认应用于服务器网卡、Xray、WARP 和 WireGuard。服务如有独立值则优先采用。范围为 1～3600 秒，默认 60 秒。"
        : `填入 1～3600 秒可单独设置本服务，留空跟随全局（${inherited} 秒）。长时间范围可能进一步合并数据。`}
    >
      <NumberInput
        aria-label="流量曲线汇总间隔（秒）"
        min={1}
        max={3600}
        value={value}
        placeholder={inherited === undefined ? undefined : `跟随全局（${inherited} 秒）`}
        disabled={disabled}
        onChange={e => onChange(e.target.value)}
      />
    </Field>
  );
}

export function NodeDetectionSettings({
  act,
  module = "xray", serviceView = false,
}: {
  act: Act;
  module?: string;
  serviceView?: boolean;
}) {
  const probe = useProbeIntervals(module, act, serviceView);
  return (
    <>
      {!serviceView && probe.latencySwitch && (
        <MonitorItemsSettings module={module} act={act} latencySwitch={probe.latencySwitch} />
      )}
      <DataPolicyCard
        module={module}
        kind="latency"
        probe={probe}
        ready={probe.ready}
        extraDirty={probe.dirty}
        extraDiscard={probe.discard}
        extraSave={probe.save}
        validate={probe.validate}
        serviceView={serviceView}
        title={module === "wireguard" ? "延迟" : "真连接延迟检测"}
        act={act}
      />
    </>
  );
}

function refreshIntervals(preset: MonitorPreset) {
  return {
    status_refresh_seconds: preset.status,
    live_refresh_seconds: preset.live,
    chart_refresh_seconds: preset.chart,
  };
}

export function DisplaySettings({ act }: { act: Act }) {
  const r = useResource<Dict>("/api/monitoring/display", 15000),
    [draft, setDraft] = useState<Dict | null>(null);
  const p = {
    ...refreshIntervals(daily),
    traffic_chart_window_seconds: daily.window,
    ...r.data,
    ...draft,
  };
  return (
    <Panel className="compact-settings-card">
      <PageHeader
        title="页面读取与刷新"
        description="只控制浏览器读取已采集数据的频率，不改变后台采集、主动探测或历史写入。"
      />
      <div className="form-grid">
        <IntervalPreset
          info="同时设置页面状态、实时指标和历史图的刷新频率。流量曲线汇总间隔单独设置。"
          disabled={!r.data}
          matches={preset => p.status_refresh_seconds === preset.status && p.live_refresh_seconds === preset.live && p.chart_refresh_seconds === preset.chart}
          onSelect={preset => setDraft(old => ({ ...old, ...refreshIntervals(preset) }))}
        />
        <Field
          label="页面状态刷新（秒）"
          info="每 1～3600 秒获取节点、服务和配置状态，默认 5 秒。"
        >
          <NumberInput
            type="number"
            min={1}
            max={3600}
            value={Number(p.status_refresh_seconds)}
            onChange={(e) =>
              setDraft(old => ({ ...old, status_refresh_seconds: Number(e.target.value) }))
            }
          />
        </Field>
        <Field
          label="页面实时指标刷新（秒）"
          info="每 1～3600 秒更新流量速率及主机实时数值，默认 5 秒。DNS 与代理实时拓扑分别在代理的高级设置中配置刷新间隔。"
        >
          <NumberInput
            type="number"
            min={1}
            max={3600}
            value={Number(p.live_refresh_seconds)}
            onChange={(e) =>
              setDraft(old => ({ ...old, live_refresh_seconds: Number(e.target.value) }))
            }
          />
        </Field>
        <Field
          label="页面历史图刷新（秒）"
          info={<ul><li><strong>取值范围：</strong>1～3600 秒，默认 15 秒。</li><li><strong>作用：</strong>控制浏览器重新获取图表数据的间隔。</li><li><strong>独立设置：</strong>后台采集、主动探测和历史写入继续使用各自间隔。</li></ul>}
        >
          <NumberInput
            type="number"
            min={1}
            max={3600}
            value={Number(p.chart_refresh_seconds)}
            onChange={(e) =>
              setDraft(old => ({ ...old, chart_refresh_seconds: Number(e.target.value) }))
            }
          />
        </Field>
        <TrafficWindowField
          value={String(p.traffic_chart_window_seconds)}
          onChange={value => setDraft(old => ({ ...old, traffic_chart_window_seconds: Number(value) }))}
        />
      </div>
      {p.chart_refresh_seconds < p.live_refresh_seconds && (
        <p className="feedback-message fair" role="status">历史图刷新比实时指标更频繁。若无需频繁回看，可调长历史图刷新间隔，减少页面请求。</p>
      )}
      <ErrorLine error={r.error} />
      <SaveCard
        dirty={hasChanges(draft, r.data)}
        disabled={!r.data}
        title="显示与刷新"
        defaults={() =>
          setDraft({
            ...refreshIntervals(daily),
            traffic_chart_window_seconds: daily.window,
          })
        }
        discard={() => setDraft(null)}
        save={async () => {
          const changes = Object.fromEntries(Object.entries(draft || {}).filter(([key, value]) => value !== r.data?.[key]));
          if (!Object.keys(changes).length) return true;
          const ok = await act("/api/monitoring/display", changes);
          if (ok) {
            await r.refreshLatest();
            setDraft(null);
          }
          return ok;
        }}
      />
    </Panel>
  );
}

export function monitoringSettingsTabs(state: State) {
  return [
    ["overview", "主页"],
    ["server", "服务器"],
    ...(state.components.xray ? [["xray", "Xray"]] : []),
    ...(state.components.warp ? [["warp", "WARP"]] : []),
    ...(state.components.wireguard ? [["wireguard", "WireGuard"]] : []),
  ];
}

export function MonitoringSettings({
  state,
  act,
  initialOverviewView,
  module = "overview",
  onModuleChange,
}: {
  state: State;
  act: Act;
  initialOverviewView?: OverviewView;
  module?: string;
  onModuleChange?: (value: string) => void;
}) {
  const [overviewView, setOverviewView] = useState<OverviewView | undefined>(() => {
    const saved = localStorage.getItem("foxray.monitor.settings.overview-view");
    return initialOverviewView ||
      (saved === "nodes" ? "dashboard" : saved === "services" || saved === "dashboard" ? saved : undefined);
  });
  useEffect(() => {
    if (overviewView) localStorage.setItem("foxray.monitor.settings.overview-view", overviewView);
  }, [overviewView]);
  const tabs = monitoringSettingsTabs(state);
  const active = tabs.some(([id]) => id === module) ? module : "overview";
  const navRef = useRef<HTMLElement | null>(null);
  const stuck = useStickyState(navRef, active);
  return (
    <>
      <nav
        ref={navRef}
        className={"section-shortcuts" + (stuck ? " is-stuck" : "")}
        aria-label="监控设置目录"
      >
        <div className="section-shortcuts-list" role="tablist" aria-label="监控设置">
          {tabs.map(([id, label]) => {
            const isActive = active === id;
            return (
              <button
                key={id}
                type="button"
                role="tab"
                data-tab={id}
                aria-selected={isActive}
                className={"section-shortcut-pill" + (isActive ? " is-active" : "")}
                onClick={async () => {
                  if (id === active) return;
                  if (!(await allowLeave())) return;
                  onModuleChange?.(id);
                }}
              >
                {labelIcon(label, 18)}
                <span>{label}</span>
              </button>
            );
          })}
        </div>
        <ToolbarDrafts />
      </nav>
      <SettingsSaveProvider
        key={active}
        expected={active === "overview" ? 2 : 4}
      >
        {active === "overview" ? (
          <>
            <PresentationSettings
              overview
              act={act}
              state={state}
              configureDefault
              usePageSave
              editorView={overviewView}
              onEditorViewChange={setOverviewView}
            />
            <DisplaySettings act={act} />
          </>
        ) : (
          <>
            {active === "server" ? (
              <SettingsSaveProvider inline expected={2}>
                {footer => (
                  <MonitorItemsSettings module="host" act={act} grouped footer={footer}>
                    <HostSettings act={act} embedded />
                  </MonitorItemsSettings>
                )}
              </SettingsSaveProvider>
            ) : active === "wireguard" ? <MonitorItemsSettings module={active} act={act} />
              : <NodeDetectionSettings act={act} module={active} />}
            {active === "server" ? (
              <>
                <TrafficSettings module="host" act={act} />
                <DataPolicyCard
                  module={active === "server" ? "host" : active}
                  kind="connections"
                  title="活动连接"
                  act={act}
                />
              </>
            ) : (
              <>
                <TrafficSettings act={act} module={active} />
                <DataPolicyCard
                  module={active === "server" ? "host" : active}
                  kind="connections"
                  title="活动连接"
                  act={act}
                />
                {active === "wireguard" && <NodeDetectionSettings act={act} module={active} />}
              </>
            )}
          </>
        )}
      </SettingsSaveProvider>
    </>
  );
}

export function GlobalPreferencesCards({ act }: { act: Act }) {
  return (
    <>
      <PresentationSettings act={act} />
      <DisplaySettings act={act} />
      <DataPolicyCard module="all" kind="" title="监控数据默认设置" act={act} />
      <ManagementUserSettings />
      <ManagementDDNSSettings />
      <ManagementHTTPSSettings />
      <ConfigBackupSettings />
    </>
  );
}
