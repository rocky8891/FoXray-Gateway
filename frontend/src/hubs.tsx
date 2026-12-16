import { rememberTab } from "./navigation";
import { allowLeave } from "./drafts";
import { SettingsIcon } from "./requirement_icons";
import type { OverviewView } from "./overview_policy";
import { ConnectionIcon } from "./monitor_icons";
import { monitorEnabled } from "./monitor_items";
import { IconSelect } from "./icon_select";
import { Activity, ChartNoAxesCombined } from "lucide-react";
import { ConnectionsPage } from "./connections";
import { UpdateBadge } from "./version_panel";
import { labelIcon } from "./ui_icons";
import { useTimeRange } from "./time_range";
import { WireGuardMonitor, WireGuardSettings } from "./wg_monitor";
import { WarpSettings } from "./warp";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import {
  History,
  DiagnosticLog,
  Operations,
  Switches,
  XrayPage,
  Settings,
  LogSettings,
  NodeBackups,
} from "./views";
import { Nodes, Subscriptions, type Act } from "./nodes";
import { TrafficPage } from "./traffic";
import { HostHistoryPage } from "./host";
import {
  MonitoringSettings,
  monitoringSettingsTabs,
} from "./monitoring_settings";
import { SecondaryNav, Panel, Empty, useStickyState } from "./ui";
import { scopedState, record, type State } from "./api";
function useTab(key: string, initial: string, override?: string) {
  const [tab, setTab] = useState(
    () => override || localStorage.getItem(key) || initial,
  );
  useEffect(() => {
    if (override) localStorage.setItem(key, override);
  }, [key, override]);
  return [
    tab,
    (value: string) => {
      setTab(value);
      localStorage.setItem(key, value);
    },
  ] as const;
}
export function ModuleHeading({
  title,
  tabs,
  value,
  onChange,
  dropdown,
}: {
  title: string;
  description: string;
  tabs: string[][];
  value: string;
  onChange: (v: string) => void;
  dropdown?: {
    id: string;
    value: string;
    options: string[][];
    onChange: (value: string) => void;
  };
}) {
  useLayoutEffect(()=>{
    rememberTab(value,dropdown?.id===value?dropdown.value:undefined);
  },[value,dropdown?.id,dropdown?.value]);
  return (
    <SecondaryNav label={title}>
      <div className="module-tabs" role="tablist">
        {tabs.map(([id, label]) => dropdown?.id === id ? (
          <div className="module-tab-dropdown" data-active={value === id} key={id}>
            <IconSelect
              label={title + " · " + label + "切换"}
              value={dropdown.value}
              triggerIcon={labelIcon(label, 14)}
              triggerText={value === id
                ? label + " · " + (dropdown.options.find(([key]) => key === dropdown.value)?.[1] || "主页")
                : label}
              options={dropdown.options.map(([key, caption]) => ({
                value: key,
                label: caption,
                icon: labelIcon(caption, 14),
                tone: "green",
              }))}
              onChange={(next) => {
                if ((next !== dropdown.value || id !== value) && !allowLeave()) return;
                dropdown.onChange(next);
                onChange(id);
              }}
            />
          </div>
        ) : (
          <button
            key={id}
            role="tab" data-tab={id}
            aria-selected={value === id}
            onClick={() => { if (value === id || title === "代理" || allowLeave()) onChange(id); }}
          >
            {id === "global" && title === "设置" ? <SettingsIcon size={14} /> : labelIcon(label, 14)}
            {label}
            {["global", "xray", "warp", "wireguard"].includes(id) && (
              <UpdateBadge service={id === "global" ? "foxray" : id} />
            )}
          </button>
        ))}
      </div>
    </SecondaryNav>
  );
}
export function MonitoringHub({
  state,
  act,
  initialOverviewView,
}: {
  state: State;
  act: Act;
  initialOverviewView?: OverviewView;
}) {
  const [tab, setTab] = useTab(
      "foxray.monitor.module.v322",
      "host",
      initialOverviewView ? "settings" : undefined,
    ),
    [requestedView, setView] = useTab("foxray.monitor.view", "traffic");
  const [settingsModule, setSettingsModule] = useTab(
    "foxray.monitor.settings.module", "overview", initialOverviewView ? "overview" : undefined,
  );
  const settingsOptions = monitoringSettingsTabs(state);
  const settingsTarget = settingsOptions.some(([id]) => id === settingsModule) ? settingsModule : "overview";
  const xrayRange = useTimeRange();
  const warpRange = useTimeRange();
  const wireGuardRange = useTimeRange();
  const tabs = [
    ["host", "服务器"],
    ...(state.components.xray ? [["xray", "Xray"]] : []),
    ...(state.components.warp ? [["warp", "WARP"]] : []),
    ...(state.components.wireguard ? [["wireguard", "WireGuard"]] : []),
    ["settings", "设置"],
  ];
  const active = tabs.some(([id]) => id === tab) ? tab : "host";
  const range = active === "wireguard" ? wireGuardRange : active === "warp" ? warpRange : xrayRange;
  const view = monitorEnabled(state, active, requestedView)
    ? requestedView
    : ["traffic", "latency", "connections"].find((key) =>
        monitorEnabled(state, active, key),
      ) || "";
  const viewTabs = [
    {
      value: "traffic",
      label: "流量监控",
      icon: <ChartNoAxesCombined size={18} />,
      enabled: monitorEnabled(state, active, "traffic"),
    },
    {
      value: "latency",
      label: "延迟监控",
      icon: <Activity size={18} />,
      enabled: monitorEnabled(state, active, "latency"),
    },
    {
      value: "connections",
      label: "活动连接",
      icon: <ConnectionIcon size={18} />,
      enabled: monitorEnabled(state, active, "connections"),
    },
  ];
  const viewNavRef = useRef<HTMLElement | null>(null);
  const viewNavStuck = useStickyState(viewNavRef, `${active}:${view}`);
  const viewNav = (
    <nav ref={viewNavRef} className={"section-shortcuts" + (viewNavStuck ? " is-stuck" : "")} aria-label="监控视图目录">
      <div className="section-shortcuts-list" role="tablist" aria-label="监控视图">
        {viewTabs.map((item) => {
          const isActive = view === item.value;
          return (
            <button
              key={item.value}
              type="button"
              role="tab"
              aria-selected={isActive}
              disabled={!item.enabled}
              title={!item.enabled ? "该监控项已在监控设置中关闭" : undefined}
              className={"section-shortcut-pill" + (isActive ? " is-active" : "")}
              onClick={() => setView(item.value)}
            >
              {item.icon}
              <span>{item.label}</span>
            </button>
          );
        })}
      </div>
    </nav>
  );
  return (
    <div className="module-page monitoring-module-page">
      <ModuleHeading
        title="监控"
        description="服务器、Xray、WARP 和 WireGuard 独立监控"
        tabs={tabs}
        value={active}
        onChange={setTab}
        dropdown={{id: "settings", value: settingsTarget, options: settingsOptions, onChange: setSettingsModule}}
      />
      {active === "xray" || active === "warp" || active === "wireguard" ? (
        <>
          {viewNav}
          {!view ? (
            <Panel>
              <Empty>本模块监控项均已关闭，可在监控设置中开启。</Empty>
            </Panel>
          ) : view === "connections" ? (
            <ConnectionsPage
              saveDetails={monitorEnabled(state, active, "connection_details")}
              act={act}
              module={active}
              range={range}
            />
          ) : active === "wireguard" ? (
            <WireGuardMonitor
              state={state}
              act={act}
              view={view}
              range={range}
            />
          ) : view === "traffic" ? (
            <TrafficPage
              key={active}
              state={scopedState(state, active)}
              act={act}
              range={range}
              module={active}
            />
          ) : (
            <History
              act={act}
              key={active}
              state={scopedState(state, active)}
              range={range}
              module={active}
            />
          )}
        </>
      ) : active === "settings" ? (
        <MonitoringSettings
          state={state}
          act={act}
          initialOverviewView={initialOverviewView}
          module={settingsTarget}
        />
      ) : record(record(state.monitoring_items)._modules).host === false ? (
        <Panel>
          <Empty>服务器监控已关闭，可在全局监控总开关中开启。</Empty>
        </Panel>
      ) : (
        <HostHistoryPage
          presentation={record(state.manager_settings.presentation)}
          act={act}
          items={record(record(state.monitoring_items).host)}
        />
      )}
    </div>
  );
}
export function XrayHub({
  state: fullState,
  act,
  refresh,
}: {
  state: State;
  act: Act;
  refresh: () => Promise<void>;
}) {
  const state = scopedState(fullState, "xray");
  const [tab, setTab] = useTab("foxray.xray.tab", "nodes", fullState.components.xray ? undefined : "proxy");
  return (
    <div className="module-page">
      <ModuleHeading
        title="Xray 管理"
        description="节点、订阅、核心服务与检测管理"
        tabs={[
          ...(fullState.components.xray ? [["nodes", "节点管理"], ["subscriptions", "订阅管理"], ["backups", "备份"]] : []),
          ["proxy", "设置"],
        ]}
        value={tab === "dns" ? "proxy" : tab}
        onChange={setTab}
      />
      {tab === "nodes" ? (
        <Nodes state={state} act={act} refresh={refresh} />
      ) : tab === "subscriptions" ? (
        <Subscriptions state={state} act={act} refresh={refresh} />
      ) : tab === "backups" ? (
        <NodeBackups act={act} />
      ) : (
        <XrayPage state={scopedState(state, "xray")} act={act} />
      )}
    </div>
  );
}
export function LogsHub({ state, act }: { state: State; act: Act }) {
  const [tab, setTab] = useTab("foxray.logs.tab.v301", "events");
  return (
    <div className="module-page">
      <ModuleHeading
        title="日志"
        description="检测任务、出口切换与管理操作统一归档，支持查看详情"
        tabs={[
          ["events", "操作日志"],
          ["probes", "检测日志"],
          ["switches", "切换日志"],
          ["diagnostics", "诊断日志"],
          ["settings", "设置"],
        ]}
        value={tab}
        onChange={setTab}
      />
      {tab === "diagnostics" ? (
        <DiagnosticLog act={act} />
      ) : tab === "settings" ? (
        <LogSettings state={state} act={act} />
      ) : tab === "probes" ? (
        <Operations key="probes" kind="probe" title="检测日志" />
      ) : tab === "events" ? (
        <Operations key="events" />
      ) : (
        <Switches />
      )}
    </div>
  );
}

export function GlobalSettingsHub({ state, act }: { state: State; act: Act }) {
  const [tab, setTab] = useTab("foxray.global-settings.tab", "global");
  const [settingsModule, setSettingsModule] = useTab("foxray.monitor.settings.module", "overview");
  const settingsOptions = monitoringSettingsTabs(state);
  const settingsTarget = settingsOptions.some(([id]) => id === settingsModule) ? settingsModule : "overview";
  const tabs = [
    ["monitoring", "监控"],
    ["logs", "日志"],
    ...(state.components.xray ? [["xray", "Xray"]] : []),
    ...(state.components.warp ? [["warp", "WARP"]] : []),
    ...(state.components.wireguard ? [["wireguard", "WireGuard"]] : []),
    ["global", "全局设置"],
  ];
  const active = tabs.some(([id]) => id === tab) ? tab : "global";
  return (
    <div className="module-page">
      <ModuleHeading
        title="设置"
        description="各模块设置的统一入口"
        tabs={tabs}
        value={active}
        onChange={setTab}
        dropdown={{id: "monitoring", value: settingsTarget, options: settingsOptions, onChange: setSettingsModule}}
      />
      {active === "wireguard" ? (
        <WireGuardSettings act={act} />
      ) : active === "xray" ? (
        <XrayPage state={scopedState(state, "xray")} act={act} />
      ) : active === "warp" ? (
        <WarpSettings act={act} />
      ) : active === "monitoring" ? (
        <MonitoringSettings state={state} act={act} module={settingsTarget} />
      ) : active === "logs" ? (
        <LogSettings state={state} act={act} />
      ) : (
        <Settings state={state} act={act} />
      )}
    </div>
  );
}
