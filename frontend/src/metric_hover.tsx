import { useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { api } from "./api";
import { formatCapacity } from "./host_metrics";
import { Table } from "./ui";

type Process = { pid: number; name: string; bytes: number; percent: number };

function ProcessRanking({ metric }: { metric: "cpu" | "memory" }) {
  const [rows, setRows] = useState<Process[] | null>(null);
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    api<{ items: Process[] }>(`/api/system/processes?metric=${metric}`, undefined, controller.signal)
      .then(result => { if (!controller.signal.aborted) setRows(result.items); })
      .catch(() => { if (!controller.signal.aborted) setError("进程统计暂不可用"); });
    return () => controller.abort();
  }, [metric, attempt]);
  if (error) return <p role="status">{error} <button type="button" className="host-top-retry" onClick={() => { setError(""); setAttempt(value => value + 1); }}>重试</button></p>;
  if (!rows) return <p role="status">正在读取进程…</p>;
  if (!rows.length) return <p>本次采样暂无活跃进程</p>;
  return <Table rows={rows} rowKey={row => String(row.pid)} paginate={false} columns={[
    { key: "name", label: "进程", fixedWidth: 148, render: row => <span title={row.name}>{row.name}</span> },
    { key: "pid", label: "PID", render: row => row.pid },
    ...(metric === "memory" ? [{ key: "bytes", label: "内存", render: (row: Process) => formatCapacity(row.bytes) }] : []),
    { key: "percent", label: "占比", fixedWidth: 72, render: row => `${row.percent.toFixed(2)}%` },
  ]} />;
}

export function MetricHover({ label, details, selector, ranking, className, children }: {
  label: string;
  details: [string, string][];
  selector?: ReactNode;
  ranking?: "cpu" | "memory";
  className: string;
  children: ReactNode;
}) {
  const anchor = useRef<HTMLButtonElement>(null);
  const popover = useRef<HTMLDivElement>(null);
  const timeout = useRef<number>(0);
  const id = useId();
  const [open, setOpen] = useState(false);
  const [pinned, setPinned] = useState(false);
  const [expanded, setExpanded] = useState(false);
  const [position, setPosition] = useState({ left: 0, top: 0 });
  const cancelClose = () => window.clearTimeout(timeout.current);
  const close = () => {
    cancelClose();
    setPinned(false);
    setOpen(false);
    setExpanded(false);
  };
  const leave = () => {
    cancelClose();
    if (!pinned) timeout.current = window.setTimeout(close, 220);
  };
  useEffect(() => () => window.clearTimeout(timeout.current), []);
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
      setOpen(true);
      setPinned(true);
      if (keyboard) requestAnimationFrame(() => popover.current?.focus());
    }
  };
  return <>
    <button ref={anchor} type="button" className={className} aria-label={label}
      aria-expanded={open} aria-controls={open ? id : undefined}
      onClick={event => toggle(event.detail === 0)}
      onMouseEnter={() => { cancelClose(); setOpen(true); }} onMouseLeave={leave}>
      {children}
    </button>
    {open && createPortal(
      <div ref={popover} id={id} role="region" aria-label={label + "详情"} tabIndex={-1}
        className="metric-hover-info host-gauge-detail" style={position}
        onMouseEnter={cancelClose} onMouseLeave={leave} onFocus={cancelClose}
        onBlur={event => {
          const target = event.relatedTarget as Node | null;
          if (target && !popover.current?.contains(target) && !anchor.current?.contains(target)) close();
        }}>
        <strong>{label}</strong>
        <dl>{details.map(([name, value]) => <div key={name}><dt>{name}</dt><dd>{value}</dd></div>)}</dl>
        {ranking && <details onToggle={event => setExpanded(event.currentTarget.open)}>
          <summary>{ranking === "cpu" ? "CPU" : "内存"}占用率 Top 5 进程</summary>
          {expanded && <ProcessRanking metric={ranking} />}
        </details>}
        {selector}
      </div>, document.body)}
  </>;
}
