import { useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { api } from "./api";
import { formatCapacity } from "./host_metrics";

type Process = { pid: number; name: string; bytes: number; percent: number };

function ProcessRanking({ metric }: { metric: "cpu" | "memory" }) {
  const [rows, setRows] = useState<Process[] | null>(null);
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);
  const [selected, setSelected] = useState<Process | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    let nextRead: number | undefined;
    const read = async () => {
      try {
        const result = await api<{ items: Process[] }>(`/api/system/processes?metric=${metric}`, undefined, controller.signal);
        if (!controller.signal.aborted) {
          setRows(result.items);
          setError("");
        }
      } catch {
        if (!controller.signal.aborted) setError("进程统计暂不可用");
      } finally {
        if (!controller.signal.aborted) nextRead = window.setTimeout(read, 5000);
      }
    };
    void read();
    return () => {
      controller.abort();
      window.clearTimeout(nextRead);
    };
  }, [metric, attempt]);
  if (error) return <p role="status">{error} <button type="button" className="host-top-retry" onClick={() => { setError(""); setAttempt(value => value + 1); }}>重试</button></p>;
  if (!rows) return <p role="status">正在读取进程…</p>;
  if (!rows.length) return <p>本次采样没有可读取的进程</p>;
  return <div className="host-top-processes">
    <table aria-label={metric === "cpu" ? "CPU 进程排行" : "内存进程排行"}>
      <colgroup><col className="host-top-name" />{metric === "memory" && <col />}<col /><col className="host-top-action" /></colgroup>
      <thead><tr><th scope="col">进程</th>{metric === "memory" && <th scope="col">内存</th>}<th scope="col">占比</th><th scope="col">操作</th></tr></thead>
      <tbody>{rows.map(row => <tr key={row.pid}>
        <td title={`${row.name} · PID ${row.pid}`}>{row.name}</td>
        {metric === "memory" && <td>{formatCapacity(row.bytes)}</td>}
        <td>{row.percent.toFixed(2)}%</td>
        <td><button type="button" className="host-top-view" aria-expanded={selected?.pid === row.pid} onClick={() => setSelected(selected?.pid === row.pid ? null : row)}>查看</button></td>
      </tr>)}</tbody>
    </table>
    {selected && <p className="host-process-detail" role="status">{selected.name} · PID {selected.pid} · {selected.percent.toFixed(2)}%{metric === "memory" && ` · ${formatCapacity(selected.bytes)}`}</p>}
  </div>;
}

export function MetricHover({ label, details, ranking, className, children, title = label, extra, layout }: {
  label: string;
  title?: string;
  extra?: ReactNode;
  layout: string;
  details: [string, string][];
  ranking?: "cpu" | "memory";
  className: string;
  children: ReactNode;
}) {
  const anchor = useRef<HTMLButtonElement>(null);
  const popover = useRef<HTMLDivElement>(null);
  const timeout = useRef<number>(0);
  const exitTimeout = useRef<number>(0);
  const id = useId();
  const [open, setOpen] = useState(false);
  const [mounted, setMounted] = useState(false);
  const [pinned, setPinned] = useState(false);
  const [expanded, setExpanded] = useState(false);
  const [position, setPosition] = useState({ left: 0, top: 0 });
  const cancelClose = () => window.clearTimeout(timeout.current);
  const show = () => {
    cancelClose();
    window.clearTimeout(exitTimeout.current);
    setMounted(true);
    setOpen(true);
  };
  const close = () => {
    cancelClose();
    setPinned(false);
    setOpen(false);
    window.clearTimeout(exitTimeout.current);
    exitTimeout.current = window.setTimeout(() => {
      setMounted(false);
      setExpanded(false);
    }, 180);
  };
  const leave = () => {
    cancelClose();
    if (!pinned) timeout.current = window.setTimeout(close, 200);
  };
  useEffect(() => () => {
    window.clearTimeout(timeout.current);
    window.clearTimeout(exitTimeout.current);
  }, []);
  useLayoutEffect(() => {
    if (!open) return;
    const panel = popover.current;
    const place = () => {
      const rect = anchor.current?.getBoundingClientRect();
      if (!rect || !panel) return;
      const left = Math.max(12, Math.min(rect.left + (rect.width - panel.offsetWidth) / 2, document.documentElement.clientWidth - panel.offsetWidth - 12));
      const below = rect.bottom + 8;
      const top = Math.max(12, Math.min(below, innerHeight - panel.offsetHeight - 12));
      setPosition(previous => previous.left === left && previous.top === top ? previous : { left, top });
    };
    place();
    const observer = new ResizeObserver(place);
    if (panel) observer.observe(panel);
    const outside = (event: PointerEvent) => {
      const target = event.target as Node;
      if (!anchor.current?.contains(target) && !panel?.contains(target)) close();
    };
    const escape = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      if (panel?.contains(document.activeElement)) anchor.current?.focus();
      close();
    };
    window.addEventListener("pointerdown", outside);
    window.addEventListener("keydown", escape);
    window.addEventListener("resize", place);
    window.addEventListener("scroll", place, true);
    return () => {
      observer.disconnect();
      window.removeEventListener("pointerdown", outside);
      window.removeEventListener("keydown", escape);
      window.removeEventListener("resize", place);
      window.removeEventListener("scroll", place, true);
    };
  }, [open]);
  const toggle = (keyboard: boolean) => {
    cancelClose();
    if (pinned) close();
    else {
      show();
      setPinned(true);
      if (keyboard) requestAnimationFrame(() => popover.current?.focus());
    }
  };
  return <>
    <button ref={anchor} type="button" className={className} aria-label={label}
      aria-expanded={open} aria-controls={open ? id : undefined}
      onClick={event => toggle(event.detail === 0)}
      onMouseEnter={show} onMouseLeave={leave}>
      {children}
    </button>
    {mounted && createPortal(
      <div ref={popover} id={id} role="region" aria-label={label + "详情"} tabIndex={-1}
        className="metric-hover-info host-gauge-detail" data-open={open} data-layout={layout} inert={!open} style={position}
        onMouseEnter={cancelClose} onMouseLeave={leave} onFocus={cancelClose}
        onBlur={event => {
          const target = event.relatedTarget as Node | null;
          if (target && !popover.current?.contains(target) && !anchor.current?.contains(target)) close();
        }}>
        <strong>{title}</strong>
        <dl>{details.map(([name, value]) => <div key={name}><dt>{name}</dt><dd>{value}</dd></div>)}</dl>
        {extra}
        {ranking && <details onToggle={event => setExpanded(event.currentTarget.open)}>
          <summary>{ranking === "cpu" ? "CPU 占用率" : "内存占用率"} Top5 的进程信息</summary>
          {expanded && <ProcessRanking metric={ranking} />}
        </details>}
      </div>, document.body)}
  </>;
}
