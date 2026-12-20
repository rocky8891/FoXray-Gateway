import { Field } from "./ui";

// Presets are shortcuts for the visible fields. Only the numbers are persisted.
export const daily = {
  name: "日常运行", sample: 10, history: 60, window: 60,
  probe: 60, latency: 300, status: 5, live: 5, chart: 15,
};
export type MonitorPreset = typeof daily;

const presets = [
  { name: "高精度排查", sample: 5, history: 15, window: 15, probe: 15, latency: 60, status: 2, live: 2, chart: 5 },
  daily,
  { name: "低资源占用", sample: 30, history: 300, window: 300, probe: 300, latency: 900, status: 15, live: 15, chart: 60 },
  { name: "长期趋势分析", sample: 60, history: 600, window: 600, probe: 600, latency: 3600, status: 30, live: 60, chart: 300 },
];

export function IntervalPreset({ matches, onSelect, info, disabled, loading = disabled, inherited }: {
  matches: (preset: MonitorPreset) => boolean;
  onSelect: (preset: MonitorPreset) => void;
  info: string;
  disabled?: boolean;
  loading?: boolean;
  inherited?: boolean;
}) {
  const current = presets.find(matches);
  // A matching inherited value can still be selected to make it an explicit override.
  return (
    <Field label="参数组合" info={info + " 选择后仍可逐项修改，保存并应用后生效。"}>
      <select
        aria-label="参数组合"
        disabled={disabled}
        value={inherited ? "" : current?.name ?? ""}
        onChange={e => {
          const preset = presets.find(p => p.name === e.target.value);
          if (preset) onSelect(preset);
        }}
      >
        <option hidden value="">{loading ? "正在读取…" : current ? current.name + "（沿用）" : "自定义"}</option>
        {presets.map(p => <option value={p.name} key={p.name}>{p.name}{p === daily ? "（推荐）" : ""}</option>)}
      </select>
    </Field>
  );
}

export function intervalIssue(sample: number, history: number, window?: number) {
  if (sample < 1 || sample > 300 || history < 1 || history > 3600) return;
  if (history < sample) return `每 ${sample} 秒采集一次，历史设为 ${history} 秒也不会增加采样点。建议将写入间隔调至 ${sample} 秒或更长。`;
  if (window !== undefined && window > 0 && window < history) {
    return `曲线汇总设为 ${window} 秒，历史每 ${history} 秒写入一次，曲线最细为 ${history} 秒。建议将汇总间隔调至 ${history} 秒或更长。`;
  }
  if (history % sample) return "建议将历史写入间隔设为采集间隔的整数倍，减少各时段采样次数的差异。";
  if (window && window % history) return "建议将曲线汇总间隔设为历史写入间隔的整数倍，让每个完整时段包含相同数量的历史点。";
}
