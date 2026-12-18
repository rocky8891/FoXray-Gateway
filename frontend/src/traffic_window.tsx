import { IconSelect } from "./icon_select";
import { Clock3 } from "lucide-react";
import { choices, flowActions, MonitorActions } from "./monitor_actions";
import { SettingInfo, Button, Field, Modal } from "./ui";
import type { TimeRange } from "./time_range";
import { createContext, useContext, useState } from "react";
export const TrafficWindowContext = createContext({ global: 60, overrides: {} as Record<string, unknown> });
export function useTrafficWindow(module?: string) {
  const { global, overrides } = useContext(TrafficWindowContext);
  const value = Number(module ? overrides[module] : 0);
  return Number.isInteger(value) && value >= 1 && value <= 3600 ? value : global;
}
export function trafficWindow(_range: TimeRange, value = "auto", minimum = 60) {
  if (value !== "auto") return Math.min(3600, Math.max(1, Number(value) || 60));
  return Math.min(3600, Math.max(1, Number(minimum) || 60));
}
const presets = ["auto", "1", "5", "15", "30", "60", "300"];
function windowLabels(seconds: number) {
  const labels: Record<string, string> = {
    auto: `默认（${seconds}秒）`,
    "1": "精细（1秒）",
    "5": "5秒",
    "15": "15秒",
    "30": "30秒",
    "60": "1分钟",
    "300": "5分钟",
    custom: "自定义",
  };
  return labels;
}

export function TrafficActions({ seconds, value, onChange, peak, setPeak, reset }: {
  seconds: number;
  value: string;
  onChange: (v: string) => void;
  peak: boolean;
  setPeak: (v: boolean) => void;
  reset?: () => void;
}) {
  const [draft, setDraft] = useState<string | null>(null);
  const labels = windowLabels(seconds);
  const selected = presets.includes(value) ? value : "custom";
  const windowLabel = (selected === "auto" ? seconds : value) + " 秒";
  const summary = [windowLabel, peak ? "采样峰值" : "区间均速", reset && "已缩放"].filter(Boolean).join(" · ");
  return <>
    <MonitorActions label="流量趋势" summary={summary} items={[
      { label: "图表汇总窗口", icon: <Clock3 size={15} />, detail: selected === "auto" ? "默认 " + windowLabel : windowLabel, items: choices(
        [...presets, "custom"].map(key => [key, labels[key]]), selected,
        key => key === "custom" ? setDraft(selected === "custom" ? value : "120") : onChange(key),
      ) },
      ...flowActions(peak, setPeak, reset),
    ]} />
    {draft !== null && <Modal title="自定义图表汇总窗口" onClose={() => setDraft(null)}
      intro="仅调整本页曲线。时间范围较长时，实际汇总窗口可能更大。">
      <form className="monitor-window-form" onSubmit={event => {
        event.preventDefault();
        onChange(String(Number(draft)));
        setDraft(null);
      }}>
        <Field label="汇总窗口（秒）">
          <input type="number" aria-label="自定义图表汇总秒数" required min={1} max={3600} step={1}
            value={draft} onChange={e => setDraft(e.target.value)} />
        </Field>
        <div className="modal-actions">
          <Button onClick={() => setDraft(null)}>取消</Button>
          <Button type="submit">应用</Button>
        </div>
      </form>
    </Modal>}
  </>;
}

export function TrafficWindowControl({
  value,
  onChange,
  compact = false,
  module,
}: {
  value: string;
  compact?: boolean;
  module?: string;
  onChange: (value: string) => void;
}) {
  const seconds = useTrafficWindow(module),
    custom = !presets.includes(value);
  const labels = windowLabels(seconds);
  return (
    <div
      className={
        "traffic-window-control chart-inline-control" +
        (compact ? " compact" : "")
      }
    >
      <IconSelect
        label="图表汇总窗口"
        showIcon={false}
        triggerText={(value === "auto" ? seconds : value) + "秒"}
        value={custom ? "custom" : value}
        options={[...presets, "custom"].map((v) => ({
          value: v,
          label: labels[v],
          icon: <Clock3 size={16} />,
          tone: v === "auto" ? "green" : "blue",
        }))}
        onChange={(v) => onChange(v === "custom" ? "120" : v)}
      />
      <SettingInfo
        label="图表汇总窗口"
        text={`当前${custom ? value + "秒" : labels[value]}。数值为最近一次真实采样速率；曲线按真实字节和采样时长计算区间均速，只影响曲线。服务独立设置优先，未设置时使用全局值（默认30秒），可设1～3600秒；页面内选择为临时覆盖，采集、历史写入与累计量不变。长范围可能进一步合并，缺测保持断点。`}
      />
      {custom && (
        <input
          aria-label="自定义图表汇总秒数"
          type="number"
          min={1}
          max={3600}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          onBlur={() =>
            onChange(
              String(
                Math.min(3600, Math.max(1, Math.round(Number(value) || 60))),
              ),
            )
          }
        />
      )}
    </div>
  );
}
