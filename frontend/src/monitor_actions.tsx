import { ActionMenu, type MenuAction } from "./action_menu";
import { ChartNoAxesCombined, RotateCcw } from "lucide-react";

export function MonitorActions({ label, items, summary }: {
  label: string;
  items: MenuAction[];
  summary?: string;
}) {
  return (
    <div className="monitor-actions">
      {summary && <span className="monitor-selection" title={summary}>{summary}</span>}
      <ActionMenu label={label} items={items} drillDown />
    </div>
  );
}

export function choices(options: string[][], value: string, setValue: (v: string) => void): MenuAction[] {
  return options.map(([key, label]) => ({
    label, checked: value === key, onClick: () => setValue(key),
  }));
}

export function flowActions(peak: boolean, setPeak: (peak: boolean) => void, reset?: () => void): MenuAction[] {
  const actions: MenuAction[] = [{
    label: "流量统计方式",
    icon: <ChartNoAxesCombined size={15} />,
    detail: peak ? "采样峰值" : "区间均速",
    items: choices([["mean", "区间均速"], ["peak", "采样峰值"]], peak ? "peak" : "mean", v => setPeak(v === "peak")),
  }];
  if (reset) actions.push({ label: "恢复时间范围", icon: <RotateCcw size={15} />, onClick: reset });
  return actions;
}
