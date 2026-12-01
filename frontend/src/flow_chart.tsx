import { useRef, useState } from "react";
import { CartesianGrid, ComposedChart, Legend, Line, ReferenceArea, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { timestamp, type Dict } from "./api";
import { formatCapacity } from "./host_metrics";
import { AlignedAxisTick, CHART_AXIS_WIDTH, TimeAxisTick, timeTicks } from "./chart_layout";
import { Button, Empty } from "./ui";

export type FlowRange = [number, number];
type FlowSeries = { key: string; label: string; color: string; direction: "upload" | "download" | "total"; id?: string };
const rate = (value: number) => value >= 1e6 ? `${(value / 1e6).toFixed(2)} MB/s` : `${(value / 1e3).toFixed(1)} KB/s`;

export function flowBucketLabel(seconds: number) {
  const total = Math.ceil(seconds);
  return total < 60 ? `${total} 秒` : `${Math.floor(total / 60)} 分${total % 60 ? ` ${total % 60} 秒` : "钟"}`;
}

export function flowChartPoints(rows: Dict[], width: number, domain: FlowRange, series: FlowSeries[]) {
  if (width <= 0) return [];
  const buckets = new Map<number, Dict[]>();
  for (const row of rows) {
    if (row.live_tail) continue;
    const stamp = Number(row.bucket_time ?? row.time);
    if (!Number.isFinite(stamp)) continue;
    const items = buckets.get(stamp) ?? [];
    items.push(row);
    buckets.set(stamp, items);
  }
  const points: Dict[] = [];
  let previous: number | undefined;
  for (const [stamp, items] of [...buckets].sort(([a], [b]) => a - b)) {
    if (previous != null && stamp - previous > width * 1.5) points.push({ time: previous + width });
    previous = stamp;
    const start = Math.max(stamp, domain[0]);
    const end = Math.min(stamp + width, domain[1]);
    if (end <= start) continue;
    const point: Dict = { time: start, end };
    for (const { id, direction, key } of series) {
      const targets = id == null ? items : items.filter(row => row.id === id);
      const fields = direction === "total" ? ["upload", "download"] : [direction];
      const values = targets.flatMap(row => fields.map(field => row[`${field}_bps`]));
      const means = values.filter((v): v is number => typeof v === "number" && Number.isFinite(v));
      const peaks = direction === "total" ? [] : targets.map(row => row[`${direction}_peak_bps`]).filter((v): v is number => typeof v === "number" && Number.isFinite(v));
      const volumes = targets.flatMap(row => fields.map(field => row[field]));
      const coverage = targets.map(row => row.seconds);
      point[key] = means.length ? means.reduce((a, b) => a + b, 0) : null;
      point[key + "_peak"] = peaks.length ? Math.max(...peaks) : null;
      point[key + "_volume"] = volumes.length && volumes.every(v => typeof v === "number") ? volumes.reduce<number>((a, b) => a + Number(b), 0) : null;
      point[key + "_coverage"] = coverage.length && coverage.every(v => typeof v === "number") ? Math.min(100, 100 * Math.min(...coverage.map(Number)) / (end - start)) : null;
    }
    points.push(point);
  }
  return points;
}

export const uploadDownload: FlowSeries[] = [
  { key: "download", label: "下载", color: "var(--accent)", direction: "download" },
  { key: "upload", label: "上传", color: "var(--metric-orange)", direction: "upload" },
];

export function FlowChart({ points, series, domain, onZoom, onReset, loading }: {
  points: Dict[]; series: FlowSeries[]; domain: FlowRange; onZoom: (range: FlowRange) => void; onReset?: () => void; loading: boolean;
}) {
  const selection = useRef<FlowRange | null>(null);
  const [drag, setDrag] = useState<FlowRange | null>(null);
  const [showPeak, setShowPeak] = useState(true);
  const clear = () => { selection.current = null; setDrag(null); };
  if (!points.length) return <Empty>{loading ? "正在加载流量趋势…" : "所选范围暂无流量记录"}</Empty>;
  return <>
    <div className="actions">
      <Button onClick={() => setShowPeak(value => !value)}>{showPeak ? "隐藏采样峰值" : "显示采样峰值"}</Button>
      {onReset && <Button onClick={onReset}>恢复时间范围</Button>}
      <span className="small muted">拖选区间查看明细</span>
    </div>
    <div className="host-chart" style={{ userSelect: "none" }}>
      <ResponsiveContainer width="100%" height="100%">
        <ComposedChart data={points} margin={{ top: 12, right: 20, left: 0, bottom: 5 }}
          onMouseDown={event => {
            const value = Number(event.activeLabel);
            if (event.activeLabel != null && Number.isFinite(value)) {
              selection.current = [value, value]; setDrag([value, value]);
            }
          }}
          onMouseMove={event => {
            const value = Number(event.activeLabel);
            if (selection.current && event.activeLabel != null && Number.isFinite(value)) {
              selection.current = [selection.current[0], value]; setDrag(selection.current);
            }
          }}
          onMouseLeave={clear}
          onMouseUp={() => {
            const range = selection.current;
            clear();
            if (!range || range[0] === range[1]) return;
            const last = Math.max(...range);
            const end = Number(points.find(point => point.time === last)?.end ?? last);
            onZoom([Math.min(...range), end]);
          }}>
          <CartesianGrid vertical={false} stroke="var(--line)" />
          <XAxis type="number" dataKey="time" domain={domain} ticks={timeTicks(domain)} tick={<TimeAxisTick includeDate={domain[1] - domain[0] >= 86400} />} height={28} allowDataOverflow />
          <YAxis width={CHART_AXIS_WIDTH} tick={<AlignedAxisTick format={rate} />} />
          <Tooltip cursor={!drag} content={({ active, payload }) => {
            const row = payload?.[0]?.payload as Dict | undefined;
            if (!active || !row || row.end == null || drag) return null;
            return <div className="flow-chart-tooltip">
              <strong>{timestamp(row.time)} — {timestamp(row.end)}</strong>
              {series.map(({ key, label }) => row[key] != null && <div key={key}>
                {label}均速 {rate(Number(row[key]))} · 峰值 {row[key + "_peak"] == null ? "—" : rate(Number(row[key + "_peak"]))} · 流量 {formatCapacity(row[key + "_volume"])}
                {row[key + "_coverage"] != null && <> · 最低采样覆盖 {Number(row[key + "_coverage"]).toFixed(0)}%</>}
              </div>)}
            </div>;
          }} />
          <Legend />
          {series.map(({ key, label, color }) => <Line key={key} dataKey={key} name={`${label}均速`} stroke={color} dot={false} isAnimationActive={false} strokeWidth={1.8} />)}
          {showPeak && series.map(({ key, color }) => <Line key={key + "_peak"} dataKey={key + "_peak"} stroke="none" legendType="none" isAnimationActive={false} activeDot={false} dot={({ cx, cy, value, index }) => value != null && typeof cx === "number" && typeof cy === "number" && Number.isFinite(cx) && Number.isFinite(cy) ? <line key={index} x1={cx - 2} x2={cx + 2} y1={cy} y2={cy} stroke={color} strokeOpacity={0.6} /> : <g key={index} />} />)}
          {drag && <ReferenceArea x1={Math.min(...drag)} x2={Math.max(...drag)} fill="var(--metric-blue)" fillOpacity={0.2} />}
        </ComposedChart>
      </ResponsiveContainer>
    </div>
  </>;
}
