import { hasChanges } from "./settings_save";
import { SettingInfo } from "./ui";
import {
  ScaledMonitorPreview,
  MockMonitorChart,
  type MonitorPreviewSpec,
} from "./scaled_monitor_preview";
import { HostRuntimePreview } from "./host_runtime_preview";
import { TrafficSourceSetting } from "./traffic_source_setting";
import { LayoutEditor, layoutEditorHelp } from "./layout_editor";
import { Fragment, useState, type ReactNode } from "react";
import { record, type Dict, type State } from "./api";
import {
  Panel,
  PageHeader,
  ErrorLine,
  Field,
  SettingsSection,
  useResource,
} from "./ui";
import { SaveCard } from "./settings_save";
import { labelIcon } from "./ui_icons";
import { serviceMonitorViews } from "./monitor_labels";
import type { Act } from "./nodes";
import type { useProbeIntervals } from "./probe_interval_settings";

const serviceItems = (module: string) => [
  ...serviceMonitorViews(module),
  ["connection_details", "历史连接明细"],
];

export const MONITOR_ITEMS: Record<string, string[][]> = {
  host: [
    ["load", "平均负载"],
    ["cpu", "CPU"],
    ["memory", "内存"],
    ["network", "网卡流量"],
    ["disk", "磁盘 I/O"],
    ["connections", "网络连接"],
    ["root", "磁盘使用率"],
  ],
  xray: serviceItems("xray"),
  warp: serviceItems("warp"),
  wireguard: serviceItems("wireguard"),
};
export function monitorEnabled(state: State, module: string, key: string) {
  return (
    record(record(state.monitoring_items)._modules)[module] !== false &&
    (key === "connection_details"
      ? record(record(state.monitoring_items)[module])[key] === true && record(record(state.monitoring_items)[module]).connections !== false
      : key === "latency" && (module === "xray" || module === "warp") ? true
      : record(record(state.monitoring_items)[module])[key] !== false)
  );
}
export function MonitorItemsSettings({
  module,
  act,
  latencySwitch,
  layoutEditor = false,
  chartPreviews = {},
  children,
  footer,
  grouped = false,
}: {
  module: string;
  act: Act;
  latencySwitch?: ReturnType<typeof useProbeIntervals>["latencySwitch"];
  layoutEditor?: boolean;
  chartPreviews?: Record<string, MonitorPreviewSpec>;
  children?: ReactNode;
  footer?: ReactNode;
  grouped?: boolean;
}) {
  const resource = useResource<Dict>("/api/monitoring/items", 15000);
  const [draft, setDraft] = useState<Dict | null>(null);
  const shared = module === "xray" || module === "warp";
  const options = MONITOR_ITEMS[module] || [];
  const defaults: Dict = {
    ...Object.fromEntries(options.map(([key]) => [key, key !== "connection_details"])),
    ...(module === "host" && layoutEditor
      ? {
          layout: "single",
          runtime_order: ["load", "cpu", "memory", "root"],
          order: options.filter(([key]) => key !== "root").map(([key]) => key),
        }
      : {}),
  };
  const saved = {...defaults, ...record(resource.data?.[module])};
  // Only probe-intervals owns shared latency. Never replay a stale items snapshot.
  if (shared) {
    delete defaults.latency;
    delete saved.latency;
  }
  const values = { ...saved, ...draft };
  const itemsDirty = hasChanges(draft, saved);
  if (module === "host") delete values.partition;
  const order = (
    (Array.isArray(values.order)
      ? values.order
      : options.map(([key]) => key)) as string[]
  ).filter((key) => key !== "root" && options.some(([id]) => id === key));
  return (
    <>
      <Panel className="monitor-items-settings">
        <PageHeader
          title={module === "host" ? "监控指标采集与展示" : "监控项开关"}
          description={
            <>
              {(shared
                ? "「真连接延迟」控制周期检测，模式在下方同名卡片设置。关闭活动连接后停止该模块的连接采集。"
                : "关闭后隐藏对应卡片并将监控菜单置灰，保留已有历史，不修改代理、自动选路、探测策略或网络连接。关闭活动连接后停止该模块的连接采集。") +
                (module === "host"
                  ? "各指标开关控制卡片显示，隐藏卡片不会关闭服务器指标采集；下方“采集服务器指标”决定是否采集，默认指标决定首次显示内容。采集频率、保留和历史写入间隔在监控数据卡片中管理。磁盘使用率仅在服务器运行状态和服务总览显示，不生成历史图，也不参与历史卡片排序。"
                  : "历史连接明细默认关闭。开启后仅在模块监控和活动连接都启用时保存明细。单独关闭明细不会中断实时连接或历史趋势。已有明细按最后活跃时间清理，最长保留 7 天、最多 256 MiB。活动连接设置更严格时按其上限执行。")}
              <p>
                {layoutEditor &&
                  layoutEditorHelp(
                    String(values.layout || "single"),
                    false,
                    true,
                  )}
              </p>
            </>
          }
        />
        <SettingsSection className="monitor-choice-group">
          <div className="monitor-items-options">
            {options.map(([key, label]) => shared && key === "latency" ? (
              <Fragment key={key}>{latencySwitch?.control}</Fragment>
            ) : (
              <div className="monitor-item-option" key={key}>
                <label className="check">
                  <input
                    type="checkbox"
                    checked={values[key] !== false}
                    onChange={(e) =>
                      setDraft({ ...values, [key]: e.target.checked })
                    }
                  />
                  {labelIcon(label, 16)}
                  {label}
                </label>
                {key === "traffic" && (
                  <SettingInfo
                    label={`${module === "xray" ? "Xray" : module === "warp" ? "WARP" : "WireGuard"}流量监控`}
                    text={
                      <ul>
                        <li><strong>显示开关：</strong>控制流量卡片和监控入口；关闭后保留历史，也不停止已启用的流量采集。</li>
                        <li><strong>统计来源：</strong>{module === "xray" ? "Xray 核心提供各出口的上传、下载字节计数，FoXray 据此计算速率并保存历史。" : "直接读取隧道接口计数，无需额外开启核心流量统计。"}</li>
                        <li><strong>查看实时流量：</strong><ol>
                          <li>开启本项流量监控。</li>
                          {module === "xray" && <li>开启 Xray 核心流量统计，并确认统计可用。</li>}
                          <li>开启对应模块的监控总开关。</li>
                        </ol></li>
                        <li><strong>监控总开关：</strong>关闭后停止该模块采集；只开启显示不会自动开启其他统计开关。</li>
                      </ul>
                    }
                  />
                )}
              </div>
            ))}
          </div>
          {module === "xray" && <TrafficSourceSetting act={act} />}
          {module === "host" && layoutEditor && (
            <>
              <Field
                label="历史图布局"
                info="单排每行一张，双排每行两张；运行状态固定在最上方，不受布局和拖动影响。窄屏自动单列。"
              >
                <select
                  aria-label="服务器历史图布局"
                  value={String(values.layout || "single")}
                  onChange={(e) =>
                    setDraft({ ...values, layout: e.target.value })
                  }
                >
                  <option value="single">单排布局</option>
                  <option value="double">双排布局</option>
                </select>
              </Field>
            </>
          )}
        </SettingsSection>
        {module === "host" && layoutEditor && (
          <ScaledMonitorPreview>
            <SettingsSection
              title="运行状态"
              info="拖动圆形指标或聚焦后用方向键排序；预览使用模拟数据，只调整显示顺序。"
            >
              <HostRuntimePreview
                items={values}
                order={values.runtime_order as string[]}
                onChange={(next) =>
                  setDraft({ ...values, runtime_order: next })
                }
              />
            </SettingsSection>
            <LayoutEditor
              layout={String(values.layout || "single")}
              value={order.filter((id) => values[id] !== false)}
              options={options.filter(([key]) => key !== "root")}
              renderCard={(id, label) => (
                <MockMonitorChart
                  title={
                    (
                      { cpu: "CPU 使用率", memory: "内存使用率" } as Record<
                        string,
                        string
                      >
                    )[id] || label
                  }
                  kind={chartPreviews[id]?.kind || "area"}
                  series={
                    chartPreviews[id]?.series ||
                    (
                      {
                        load: ["1 分钟"],
                        cpu: ["使用率"],
                        memory: ["使用率"],
                        disk: ["写入", "读取"],
                        connections: ["连接数"],
                        network: ["下载", "上传"],
                      } as Record<string, string[]>
                    )[id]
                  }
                  colors={
                    chartPreviews[id]?.colors ||
                    (id === "disk"
                      ? ["var(--metric-orange)", "var(--accent)"]
                      : undefined)
                  }
                />
              )}
              onChange={(next) => {
                let index = 0;
                setDraft({
                  ...values,
                  order: order.map((id) =>
                    next.includes(id) ? next[index++] : id,
                  ),
                });
              }}
            />
          </ScaledMonitorPreview>
        )}
        <ErrorLine error={resource.error} />
        {children}
        <SaveCard
          showActions={!grouped}
          dirty={itemsDirty || latencySwitch?.dirty}
          disabled={!resource.data || (shared && !latencySwitch?.ready)}
          title="监控项开关"
          defaults={() => { setDraft(defaults); latencySwitch?.discard(); }}
          discard={() => { setDraft(null); latencySwitch?.discard(); }}
          save={async () => {
            if (latencySwitch?.dirty && !(await latencySwitch.save())) return false;
            if (!itemsDirty) return true;
            const ok = await act(
              "/api/monitoring/items?module=" + module,
              values,
            );
            if (ok) {
              await resource.refresh();
              setDraft(null);
            }
            return ok;
          }}
        />
        {footer}
      </Panel>
    </>
  );
}
