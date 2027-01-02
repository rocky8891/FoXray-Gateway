import { useEffect, useMemo, useState } from "react";
import { createPortal } from "react-dom";
import { CartesianGrid, Line, LineChart, ResponsiveContainer, XAxis, YAxis, useChartHeight, usePlotArea, useXAxisScale, useYAxisScale } from "recharts";
import { record, timestamp, type Dict } from "./api";
import { AlignedAxisTick, CHART_AXIS_WIDTH, TREND_MARGIN, TimeAxisTick, formatAxisTime, timeTicks } from "./chart_layout";
import { latencySeries, latencySummary, latencyText } from "./latency_phases";
import { validMonitorLatency } from "./monitor_latency_order";
import { Empty } from "./ui";

const colors = ["#00c99a", "#8b87ff", "#f6b65a", "#62b9ff", "#f082a9"];
const limit = colors.length;
export function nodeSeries(node: { id: string; name: string }, rows: Dict[], metric: string) {
  const values = new Map<number, { row: Dict; value: number | null }>();
  let valid = false;
  for (const row of rows) {
    const raw = metric === "compare" ? row.latency : record(row[metric]).latency;
    const value = validMonitorLatency(raw) ? raw : null;
    if (value != null) valid = true;
    values.set(Number(row.time), {row, value});
  }
  return { ...node, valid, values, summary: latencySummary(latencySeries([rows])) };
}
type Series = ReturnType<typeof nodeSeries>;
type Focus = { id: string; time: number; pinned: boolean };
type Point = { time: number; values: (number | null)[] };

// A shared grid draws real gaps, even when every node missed the same window.
// Never multiply the number of time slots by the number of unselected nodes.
function plotPoints(nodes: Series[], step: number, start: number, end: number): Point[] {
  const times = new Set<number>();
  for (const node of nodes) for (const t of node.values.keys()) times.add(t);
  // Mirror the API's 600-interval budget and clipped first bucket. Include
  // leading and trailing gaps, so hovering an outage never selects a stale value.
  if (times.size && step >= 1 && (end-start)/step <= 601) {
    for (let t = Math.floor(start/step)*step; t < end; t += step) times.add(Math.max(start,t));
  }
  return [...times].sort((a,b) => a-b).map(time=>({
    time, values: nodes.map(n => n.values.get(time)?.value ?? null),
  }));
}

function PointerLayer({points, nodes, focus, onFocus, readout, children}: {
  points: Point[]; nodes: Series[]; focus: Focus | null; onFocus: (p: Focus | null) => void;
  readout: HTMLDivElement | null; children: React.ReactNode;
}) {
  const area = usePlotArea(), x = useXAxisScale(), y = useYAxisScale();
  const chartHeight = useChartHeight();
  if (!area || !x || !y || !chartHeight) return null;
  const { x: left, y: top, width, height } = area;
  const active = nodes.findIndex(n => n.id === focus?.id);
  const value = focus && nodes[active]?.values.get(focus.time)?.value;
  const cx = focus && x(focus.time), cy = value != null ? y(value) : undefined;
  // The HTML readout starts at the bottom of the SVG. Clamp against the plot,
  // using the tip's own height so missing rows and wrapped text stay aligned.
  const tipWidth = 300, gap = 12;
  const anchorY = cy ?? top + height / 2;
  function pick(e: React.MouseEvent<SVGRectElement>, pinned: boolean) {
    if (focus?.pinned) {
      if (pinned) onFocus(null);
      return;
    }
    const rect = e.currentTarget.getBoundingClientRect();
    const px = left + (e.clientX-rect.left)*width/rect.width;
    const py = top + (e.clientY-rect.top)*height/rect.height;
    // Binary search in chart coordinates, then compare just the selected lines.
    let lo = 0, hi = points.length - 1;
    while (lo < hi) {
      const mid = (lo + hi) >> 1;
      const boundary = (Number(x!(points[mid].time)) + Number(x!(points[mid+1].time))) / 2;
      if (px < boundary) hi = mid; else lo = mid + 1;
    }
    const point = points[lo];
    let index = Math.max(0, active), nearest = Infinity;
    point.values.forEach((v,i) => {
      if (v == null) return;
      const d = Math.abs(Number(y!(v)) - py);
      if (d < nearest) { nearest = d; index = i; }
    });
    const id = nodes[index].id;
    if (focus?.time !== point.time || focus.id !== id || pinned) onFocus({id,time:point.time,pinned});
  }
  return <g>
    {readout && cx != null && createPortal(
      <div className="node-tip-anchor" style={{
        left: cx + gap + tipWidth <= left + width ? cx + gap : cx - gap - tipWidth,
        top: anchorY - chartHeight,
        "--tip-width": tipWidth+"px",
        "--tip-shift": `clamp(${top-anchorY}px, -50%, calc(${top+height-anchorY}px - 100%))`,
      } as React.CSSProperties}>{children}</div>, readout)}
    {cx != null && <line x1={cx} x2={cx} y1={top} y2={top+height} stroke="var(--muted)" />}
    {cx != null && cy != null && <circle cx={cx} cy={cy} r={5} stroke="var(--card)" strokeWidth={2} fill={colors[active]}/>}
    <rect {...area} className="node-plot-hit" fill="transparent"
      onPointerMove={e => { if (e.pointerType === "mouse") pick(e,false); }}
      onPointerLeave={() => { if (!focus?.pinned) onFocus(null); }}
      onClick={e => pick(e,true)}/>
  </g>;
}

function NodeTip({node, color, focus, metric, label, step, end}: {
  node: Series; color: string; focus: Focus; metric: string; label: string; step: number; end: number;
}) {
  const entry = node.values.get(focus.time);
  const row = entry?.row;
  const phase = record(row?.[metric]);
  const s = node.summary;
  const title = metric === "compare" ? "全部请求" : metric === "first" ? "首访" : "复用";
  const missing = !row ? "缺测" : !row.first && metric !== "compare" ? "未区分首访与复用"
    : Number(metric === "compare" ? row.attempts : phase.attempts) ? "全部失败"
    : metric === "reuse" ? "无复用样本" : "未检测";
  const until = step > 0 ? Math.min(end, (Math.floor(focus.time/step)+1)*step) : focus.time;
  return <div className="flow-chart-tooltip node-tip">
    <b style={{color}}>{node.name}</b>
    <small>{timestamp(focus.time)}{until > focus.time && " – "+timestamp(until).split(" ").at(-1)}{focus.pinned && " · 已固定"}</small>
    <div>{title}均值<strong>{entry?.value != null ? latencyText(entry.value) : missing}</strong></div>
    {Number(phase.attempts)>0 && <div>{title}成功<strong>{Number(phase.successes)} / {Number(phase.attempts)}</strong></div>}
    {Number(row?.attempts)>0 && <div>请求成功<strong>{Number(row?.successes)} / {Number(row?.attempts)}</strong></div>}
    {Number(row?.last_probe_at)>0 && <div>最后检测<strong>{timestamp(row?.last_probe_at)}</strong></div>}
    <small>所选范围 · {label}</small>
    <div>复用均值<strong>{s.mean}</strong></div>
    <div>复用 P95<strong>{s.p95}</strong></div>
    <div>请求成功率<strong>{s.rate}</strong></div>
  </div>;
}

export function NodeLatencyChart({all, metric, domain, step, label, selection, onSelect}: {
  all: Series[]; metric: string; domain: [number,number]; step: number; label: string;
  selection: string[] | null; onSelect: (ids: string[]) => void;
}) {
  const [cursor, setCursor] = useState<Focus | null>(null);
  const [readout, setReadout] = useState<HTMLDivElement | null>(null);
  const [open,setOpen] = useState(false);
  const [query,setQuery] = useState("");
  const nodes = useMemo(() => {
    const ids = new Map(all.map(n=>[n.id,n]));
    const selected = selection?.map(id=>ids.get(id)).filter((n): n is Series=>!!n);
    if (selected?.length) return selected;
    return all.length <= limit ? all : [...all.filter(n => n.valid), ...all.filter(n => !n.valid)].slice(0,limit);
  }, [all,selection]);
  const [start,end] = domain;
  const points = useMemo(() => plotPoints(nodes,step,start,end),[nodes,step,start,end]);
  const at = (id: string) => nodes.findIndex(n => n.id === id);
  const focus = cursor && at(cursor.id)>=0 && points.some(p=>p.time===cursor.time) ? cursor : null;
  const current = focus ? nodes[at(focus.id)] : null;
  const canPlot = nodes.some(n=>n.valid);
  const tip = focus && current && <NodeTip node={current} color={colors[at(current.id)]}
    focus={focus} metric={metric} label={label} step={step} end={end}/>;
  useEffect(() => {
    if (!cursor?.pinned) return;
    const dismiss = (e: KeyboardEvent) => { if(e.key === "Escape") setCursor(null); };
    document.addEventListener("keydown", dismiss);
    return () => document.removeEventListener("keydown", dismiss);
  }, [cursor?.pinned]);

  function choose(item: Series) {
    const selected = nodes.map(n=>n.id);
    const i = selected.indexOf(item.id);
    if (i >= 0) selected.splice(i,1);
    else selected.push(item.id);
    if (!selected.length || selected.length > limit) return;
    onSelect(selected);
    setCursor(null);
  }
  function keyboard(e: React.KeyboardEvent) {
    if (!points.length) return;
    let index = focus ? points.findIndex(p=>p.time===focus.time) : points.length-1;
    let line = focus ? at(focus.id) : 0;
    switch (e.key) {
      case "ArrowLeft": index = Math.max(index-1,0); break;
      case "ArrowRight": index = Math.min(index+1,points.length-1); break;
      case "ArrowUp": line = (line+nodes.length-1)%nodes.length; break;
      case "ArrowDown": line = (line+1)%nodes.length; break;
      case "Escape": setCursor(null); return;
      case "Enter": if (focus?.pinned) {setCursor(null); return;} break;
      default: return;
    }
    e.preventDefault();
    setCursor({time:points[index].time,id:nodes[line].id,pinned:true});
  }
  const visibleRows = useMemo(()=>open ? all.filter(n=>n.name.toLowerCase().includes(query.trim().toLowerCase())) : [],[all,open,query]);
  return <>
    <div className="host-chart node-plot" tabIndex={canPlot?0:undefined}
      aria-label="延迟曲线，左右切换时段，上下切换节点，Esc 关闭提示" onKeyDown={keyboard}>
      {canPlot ? <ResponsiveContainer width="100%" height="100%">
        <LineChart data={points} margin={TREND_MARGIN} accessibilityLayer={false}>
          <CartesianGrid stroke="var(--line)" vertical={false}/>
          <XAxis dataKey="time" type="number" domain={domain} allowDataOverflow ticks={timeTicks(domain)}
            interval={0} tickFormatter={formatAxisTime} tick={<TimeAxisTick/>} tickMargin={6} height={28}/>
          <YAxis tick={<AlignedAxisTick format={v=>v+" ms"}/>} width={CHART_AXIS_WIDTH} domain={[0,"auto"]} stroke="var(--muted)"/>
          {nodes.map((n,i)=><Line key={n.id} name={n.name} dataKey={"values."+i} stroke={colors[i]}
            strokeWidth={1.8} connectNulls={false} isAnimationActive={false} activeDot={false}
            dot={({cx,cy,index}) => {
              if (cx==null || cy==null || points[index]?.values[i]==null ||
                (points.length>=60 && (points[index-1]?.values[i]!=null || points[index+1]?.values[i]!=null))) return null;
              return <circle key={index} cx={cx} cy={cy} r={2} fill={colors[i]}/>;
            }}/>)}
          <PointerLayer points={points} nodes={nodes} focus={focus} onFocus={setCursor} readout={readout}>
            {tip}
          </PointerLayer>
        </LineChart>
      </ResponsiveContainer> : <Empty>{points.length && metric!=="compare"
        ? "所选节点没有有效的"+(metric==="reuse"?"连接复用":"首次访问")+"样本，可切换至「全部请求」查看整体延迟。"
        : "所选时间范围暂无检测记录"}</Empty>}
    </div>
    <div className="node-readout" ref={setReadout} role="status">{!canPlot && tip}</div>
    {!!all.length && <>
      <div className="node-legend">
        {nodes.map((node,i)=><button type="button" key={node.id} title={node.name+" · 点击固定或取消"} disabled={!points.length}
          aria-pressed={!!focus?.pinned && focus.id===node.id}
          onClick={()=>{
            if(focus?.pinned && focus.id===node.id) setCursor(null);
            else setCursor({id:node.id, time:focus?.time ?? [...node.values.keys()].at(-1) ?? points[points.length-1].time, pinned:true});
          }}>
          <i style={{background:colors[i]}}/><span>{node.name}</span>
        </button>)}
      </div>
      <details className="node-compare" onToggle={e=>setOpen(e.currentTarget.open)}>
        <summary>全部节点统计（已选 {nodes.length} / {all.length}）</summary>
        {open && <>
          <div className="node-compare-tools">
            {all.length>limit && <input type="search" placeholder="搜索节点" aria-label="搜索对比节点"
              value={query} onChange={e=>setQuery(e.target.value)}/>}
            <small>勾选 1 至 {limit} 个节点对比{nodes.length===limit?"，先取消一个再替换":""}</small>
          </div>
          <div className="node-compare-scroll">
            <table aria-label="所选范围内的节点统计">
              <thead><tr><th>节点</th><th>复用均值</th><th>复用 P95</th><th>请求成功率</th></tr></thead>
              <tbody>{visibleRows.map(n=>{
                const i = at(n.id), s = n.summary;
                return <tr key={n.id}><td>
                  <label title={n.name}><input type="checkbox" checked={i>=0}
                    disabled={i<0?nodes.length>=limit:nodes.length===1} onChange={()=>choose(n)}/>
                    <span>{n.name}</span></label>
                </td><td>{s.mean}</td><td title={"有效时间桶 "+s.count}>{s.p95}</td>
                  <td title={"成功 "+s.successes+" / "+s.attempts+" 次"}>{s.rate}</td></tr>;
              })}</tbody>
            </table>
            {!visibleRows.length && <Empty>没有匹配的节点</Empty>}
          </div>
        </>}
      </details>
    </>}
  </>;
}
