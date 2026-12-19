import { record, timestamp, type Dict } from "./api";
import { validMonitorLatency } from "./monitor_latency_order";

const formatter = new Intl.NumberFormat("en-US", { maximumFractionDigits: 2, useGrouping: false });

export function latencyText(value: unknown) {
  if (!validMonitorLatency(value)) return "—";
  if (value > 0 && value < 0.01) return "<0.01 ms";
  return value >= 1000 ? formatter.format(value / 1000) + " s" : formatter.format(value) + " ms";
}

export const phases = {
  first: { name: "首次访问", color: "#528ef4" },
  reuse: { name: "连接复用", color: "#00b58c" },
  legacy: { name: "旧口径", color: "var(--muted)" },
};
export type Phase = keyof typeof phases;
const stats = () => ({ attempts: 0, successes: 0, total: 0, low: Infinity, high: -Infinity });
type Stats = ReturnType<typeof stats>;
const windowStats = () => ({
  first: stats(), reuse: stats(), legacy: stats(),
  attempts: 0, successes: 0, missing: 0, modern: false, old: false,
});
type WindowStats = ReturnType<typeof windowStats>;

function add(stat: Stats, sample: Dict) {
  stat.attempts += Number(sample.attempts || 0);
  if (!validMonitorLatency(sample.latency)) return;
  const n = Number(sample.successes || 0);
  stat.successes += n;
  stat.total += sample.latency * n;
  stat.low = Math.min(stat.low, Number(sample.min_ms ?? sample.latency));
  stat.high = Math.max(stat.high, Number(sample.max_ms ?? sample.latency));
}

function accumulate(out: WindowStats, row: Dict) {
  if (!row.first) {
    out.old = true;
    add(out.legacy, {latency: row.latency, successes: row.latency_samples ?? 1});
    return;
  }
  const first = record(row.first);
  out.modern = true;
  add(out.first, first);
  add(out.reuse, record(row.reuse));
  out.attempts += Number(row.attempts || 0);
  out.successes += Number(row.successes || 0);
  out.missing += Number(first.rounds || 0) - Number(first.attempts || 0);
}

const average = (s: Stats) => s.successes ? s.total / s.successes : null;

export function latencySeries(rows: Dict[][]) {
  const buckets = new Map<number, WindowStats>();
  const summary = windowStats();
  for (const series of rows) for (const row of series) {
    const t = Number(row.time);
    const bucket = buckets.get(t) ?? windowStats();
    buckets.set(t, bucket);
    accumulate(bucket, row);
    accumulate(summary, row);
  }
  const points = Array.from(buckets, ([time, stats]) => ({
    time, stats, first: average(stats.first), reuse: average(stats.reuse), legacy: average(stats.legacy),
  })).sort((a,b) => a.time - b.time);
  const keys: Phase[] = summary.modern ? ["reuse", "first"] : [];
  if (summary.old) keys.push("legacy");
  return { points, summary, keys };
}

// Only bucket aggregates exist in the history API; never label this as
// the percentile of individual requests or infer reuse from a legacy mean.
export function reuseStats(points: ReturnType<typeof latencySeries>["points"]) {
  const values = points.map(p=>p.reuse).filter(validMonitorLatency).sort((a,b)=>a-b);
  return { count: values.length, p95: values.length >= 5 ? values[Math.ceil(values.length*.95)-1] : null };
}

export const phaseHelp = "复用均值按确认复用的成功请求数加权。观察稳定性时，可对比均值和复用 P95，并查看最近检测中的失败分布。P95 按所选时段内各时间桶的复用均值计算，少于 5 个有效桶时显示 —。请求成功率统计含分项的时间桶内实际请求，包括首访、复用和重连，未检测不计入。旧记录不推算复用。";

function successRate(successes: number, attempts: number) {
  if (!attempts) return "—";
  const pct = formatter.format(100 * successes / attempts);
  if (successes < attempts && pct === "100") return ">99.99%";
  if (successes > 0 && pct === "0") return "<0.01%";
  return pct + "%";
}

export function LatencyStats({ data }: { data: ReturnType<typeof latencySeries> }) {
  const s=data.summary;
  const {count,p95}=reuseStats(data.points);
  return <div className="inline-metrics chart-inline-stats latency-stats">
    <span>复用均值 <strong>{latencyText(average(s.reuse))}</strong></span>
    <span title={"有效时间桶 "+count}>复用 P95 <strong>{latencyText(p95)}</strong></span>
    <span title={"成功 "+s.successes+" / "+s.attempts+" 次"}>请求成功率 <strong>{successRate(s.successes,s.attempts)}</strong></span>
  </div>;
}

export function NodeLatencyTip({time,entries}:{
  time:number;
  entries: {name:string;color:string;row:Dict}[];
}) {
  if(!entries.length) return null;
  return <div className="flow-chart-tooltip latency-tooltip node-latency-tip">
    <strong>{timestamp(time)}</strong>
    {entries.slice(0,8).map(({name,color,row},i)=>{
      const reuse=record(row.reuse), first=record(row.first);
      return <div key={i}>
        <b style={{color}}>{name}</b>
        {row.first ? <>
          <div>复用 {latencyText(reuse.latency)} · 首访 {latencyText(first.latency)}</div>
          <div>{reuse.attempts ? "复用成功 "+reuse.successes+" / "+reuse.attempts : "无复用样本"} · 请求成功 {Number(row.successes)} / {Number(row.attempts)}</div>
        </> : <div>旧口径 {latencyText(row.latency)}</div>}
      </div>;
    })}
    {entries.length>8&&<div>另有 {entries.length-8} 个节点，可筛选查看</div>}
  </div>;
}

export function LatencyTip({point, visible}: {
  point?: ReturnType<typeof latencySeries>["points"][number];
  visible: Phase[];
}) {
  if (!point) return null;
  const s = point.stats;
  const other = s.attempts - s.first.attempts - s.reuse.attempts;
  return <div className="flow-chart-tooltip latency-tooltip">
    <strong>{timestamp(point.time)}</strong>
    {([...visible, ...(["reuse","first"] as Phase[]).filter(k=>!visible.includes(k))]).map(key => {
      if (key === "legacy") return s.old && <div key={key}>旧口径 · 真连接 {latencyText(point.legacy)}</div>;
      if (!s.modern) return null;
      const stat = s[key];
      const empty = stat.attempts ? "全部失败" : key === "first" ? "未检测" : "无复用样本";
      return <div key={key}>
        <div><b style={{color: phases[key].color}}>{phases[key].name}</b> {stat.successes ? "均值 "+latencyText(point[key]) : empty}</div>
        {stat.successes > 0 && <div>最小 {latencyText(stat.low)} · 最大 {latencyText(stat.high)}</div>}
        {stat.attempts > 0 && <div>成功 {stat.successes} / {stat.attempts}</div>}
      </div>;
    })}
    {s.attempts > 0 && <div>请求成功 {s.successes} / {s.attempts}</div>}
    {other > 0 && <div>另有 {other} 次重连或未确认复用</div>}
    {s.missing > 0 && <div>未检测 {s.missing} 轮</div>}
  </div>;
}
