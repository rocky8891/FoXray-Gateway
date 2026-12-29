import { TableSelectionHeading, type TableSelection } from "./table_selection";
import "./info_spacing.css";
import { InfoContent } from "./info_content";
import { ActionMenu, type MenuAction } from "./action_menu";
import { useTableColumnSizing } from "./table_column_sizing";
import { fixedTableColumnWidth } from "./table_column_policy";
import { CopyButton, Pagination, usePagination } from "./resource_controls";
import { labelIcon } from "./ui_icons";
import {
  Children,
  Fragment,
  cloneElement,
  isValidElement,
  type ReactElement,
} from "react";
import { createPortal } from "react-dom";
import {
  useEffect,
  useLayoutEffect,
  useId,
  useState,
  useCallback,
  useRef,
  createContext,
  useContext,
  type ReactNode,
  type RefObject,
  type FormEvent,
  type InputHTMLAttributes,
  type HTMLAttributes,
} from "react";
import { X, AlertCircle, CircleDot, Info as InfoIcon } from "lucide-react";
import { api, errorMessage, type Dict } from "./api";
import { registerConfigReader } from "./config_sync";
export const ChartRefreshContext = createContext(10000);
export const LiveRefreshContext = createContext(2000);
export function useChartRefresh() {
  return useContext(ChartRefreshContext);
}
function recordPolicyPaused(v: Dict) {
  const p = v?.policy as Dict | undefined;
  return p?.enabled === false;
}
const health = new Map<
  string,
  {
    at: number;
    fetchedAt?: number;
    error: string;
    interval: number;
    paused: boolean;
  }
>();
export function DataFreshness({
  statusRefresh = 5000,
}: {
  statusRefresh?: number;
}) {
  const [, tick] = useState(0);
  useEffect(() => {
    const timer = setInterval(() => tick((v) => v + 1), 1000);
    return () => clearInterval(timer);
  }, []);
  const chartRefresh = useChartRefresh();
  const liveRefresh = useContext(LiveRefreshContext);
  const rows = [...health.entries()]
    .filter(([p]) =>
      /^\/api\/(state|system(?:$|\/history)|traffic(?:$|\/history)|latency-history)/.test(
        p,
      ),
    )
    .map(([, v]) => v);
  const failed = rows.some((r) => !!r.error),
    stale = rows.some(
      (r) => r.at > 0 && Date.now() - r.at > Math.max(r.interval * 3, 15000),
    ),
    paused = rows.some((r) => r.paused),
    ready = rows.length > 0 && rows.every((r) => r.at > 0);
  const time = rows.length
    ? Math.min(
        ...rows
          .filter((r) => Number(r.fetchedAt) > 0)
          .map((r) => Number(r.fetchedAt)),
      )
    : 0;
  const label = failed
    ? "数据获取失败"
    : stale
      ? "部分采样数据已过期"
      : paused
        ? "部分采集已暂停"
        : ready
          ? "数据获取正常"
          : "正在获取数据";
  return (
    <div
      className="data-freshness"
      title="后台采集产生数据，页面更新负责读取数据。最近获取表示请求成功时间；检测结果和采样时间仍以各自记录为准。"
    >
      页面更新：状态 {statusRefresh / 1000} 秒 · 实时指标 {liveRefresh / 1000}{" "}
      秒 · 历史更新检查 {chartRefresh / 1000} 秒{" ｜ 最近获取："}
      {time && Number.isFinite(time)
        ? new Date(time).toLocaleTimeString("zh-CN", { hour12: false })
        : "—"}{" "}
      ｜{" "}
      <span className={failed || stale ? "poor" : paused ? "fair" : "accent"}>
        ● {label}
      </span>
    </div>
  );
}
// Read-only live snapshots are shared by cards mounted at the same time.
// Each caller still owns its subscription and ignores results after unmount.
const liveSnapshots = new Map<
  string,
  { at: number; promise: Promise<unknown> }
>();
const hostSnapshotChanged = "foxray:host-snapshot-changed";
export function refreshHostSnapshot() {
  liveSnapshots.delete("/api/system");
  window.dispatchEvent(new Event(hostSnapshotChanged));
}
function liveSnapshot<T>(path: string, interval: number): Promise<T> {
  const cached = liveSnapshots.get(path);
  const ttl = path === "/api/system" ? Math.max(750, interval - 100) : 750;
  if (cached && Date.now() - cached.at < ttl)
    return cached.promise as Promise<T>;
  const entry = {
    at: Number.POSITIVE_INFINITY,
    promise: Promise.resolve<unknown>(null),
  };
  entry.promise = api<T>(path).then(
    (value) => {
      entry.at = Date.now();
      return value;
    },
    (error) => {
      if (liveSnapshots.get(path) === entry) liveSnapshots.delete(path);
      throw error;
    },
  );
  liveSnapshots.set(path, entry);
  return entry.promise as Promise<T>;
}
async function fetchTrafficHistory<T>(path: string, signal: AbortSignal, previous?: Dict, force = false): Promise<T> {
  const query = new URLSearchParams(path.split("?")[1]);
  const rolling = !query.has("end");
  if (force) query.set("fresh", "1");
  if (rolling && previous) {
    query.set("reuse_start", String(previous.start));
    query.set("reuse_end", String(previous.end));
    query.set("reuse_width", String(previous.bucket_seconds));
  }
  const next = await api<Dict>(`/api/traffic/history?${query}`, undefined, signal);
  const start = Number(next.reuse_start), end = Number(next.reuse_end);
  if (previous && end > start && Array.isArray(previous.items) && Array.isArray(next.items)) {
    const retained = (previous.items as Dict[]).filter((row) => {
      const bucket = Number(row.bucket_time);
      return bucket >= start && bucket < end;
    });
    next.items = [...retained, ...(next.items as Dict[])].sort((a,b) => String(a.id).localeCompare(String(b.id)) || Number(a.bucket_time) - Number(b.bucket_time));
  }
  return next as T;
}

function historyKind(path: string) {
  switch (path.split("?")[0]) {
    case "/api/system/history": return "host";
    case "/api/traffic/history": return "traffic";
    case "/api/connections/history":
    case "/api/connections/business-history": return "connections";
    case "/api/latency-history": return "latency";
    default: return "";
  }
}
export function useResource<T>(path: string, interval = 10000, enabled = true, keepPreviousData = false,
  firstPollDelay?: (value:T, interval:number) => number | undefined) {
  const chartRefresh = useChartRefresh();
  const liveRefresh = useContext(LiveRefreshContext);
  if (
    ["/api/traffic", "/api/system"].includes(path) ||
    (/^\/api\/connections(?:\?|$)/.test(path) && !/[?&]scope=(history|business)(?:&|$)/.test(path))
  )
    interval = liveRefresh;
  if (historyKind(path)) interval = chartRefresh;
  const [data, setData] = useState<T | null>(null),
    [error, setError] = useState(""),
    [loading, setLoading] = useState(true);
  const [dataPath, setDataPath] = useState("");
  const [errorPath, setErrorPath] = useState("");
  const alignPoll = useRef<((value:T)=>void) | null>(null);
  const previousScope = useRef("");
  const lastRevision = useRef({ path: "", revision: "", at: 0 });
  const previousTraffic = useRef<{ path: string; result: Dict; refreshed: number } | null>(null);
  const seq = useRef(0),
    pending = useRef<AbortController | null>(null);
  const refresh = useCallback(
    async (force = false) => {
      if (!enabled) return;
      if (pending.current && force !== true) return;
      pending.current?.abort();
      const controller = new AbortController();
      pending.current = controller;
      const current = ++seq.current;
      try {
        const kind = historyKind(path);
        let revision = "";
        if (kind) {
          const prior = lastRevision.current;
          const fixed = new URLSearchParams(path.split("?")[1]).has("end");
          if (!force && fixed && path === prior.path && Date.now() - prior.at < 300000) {
            const previous = health.get(path);
            if (previous) health.set(path, { ...previous, at: Date.now() });
            return true;
          }
          const versions = await liveSnapshot<Dict>("/api/monitoring/revisions", interval);
          if (controller.signal.aborted || current !== seq.current) return false;
          revision = String(versions.epoch) + "/" + String(versions[kind] ?? 0);
          if (!force && prior.path === path && revision === prior.revision && Date.now() - prior.at < 300000) {
            const previous = health.get(path);
            if (previous) health.set(path, { ...previous, at: Date.now(), fetchedAt: Date.now() });
            return true;
          }
        }
        const trafficHistory = path.startsWith("/api/traffic/history?") && new URLSearchParams(path.split("?")[1]).get("live") === "0";
        const prior = previousTraffic.current;
        const reuse = !force && prior?.path === path && Date.now() - prior.refreshed < 60000;
        if (force) liveSnapshots.delete(path);
        const next = await (["/api/traffic", "/api/system"].includes(path)
          ? liveSnapshot<T>(path, interval)
          : trafficHistory
            ? fetchTrafficHistory<T>(path, controller.signal, reuse ? prior.result : undefined, force)
            : api<T>(path, undefined, controller.signal));
        if (current === seq.current) {
          if (kind && (next as Dict).complete === false) {
            throw new Error(String((next as Dict).error || "历史查询未完成，请重试"));
          }
          if (kind) lastRevision.current = { path, revision, at: Date.now() };
          alignPoll.current?.(next);
          setData(next);
          setDataPath(path);
          setErrorPath("");
          setError("");
          const value = next as unknown as Dict;
          if (trafficHistory && value.complete === true) {
            previousTraffic.current = { path, result: value, refreshed: reuse ? prior.refreshed : Date.now() };
          }
          const current = (value.current || {}) as Dict;
          const sourceError =
            current.supported === false
              ? String(current.status || "采样不可用")
              : String(value.error || "");
          health.set(path, {
            at:
              current.time && !recordPolicyPaused(value)
                ? Math.min(Date.now(), Number(current.time) * 1000)
                : Date.now(),
            fetchedAt: Date.now(),
            error: sourceError,
            interval,
            paused: recordPolicyPaused(value),
          });
          return true;
        }
      } catch (e) {
        if (current === seq.current && !controller.signal.aborted) {
          lastRevision.current = { path: "", revision: "", at: 0 };
          setErrorPath(path);
          setError(errorMessage(e));
          const old = health.get(path);
          health.set(path, {
            at: old?.at || 0,
            error: errorMessage(e),
            interval,
            paused: false,
          });
          return false;
        }
      } finally {
        if (pending.current === controller) pending.current = null;
        if (current === seq.current) setLoading(false);
      }
    },
    [path, interval, enabled],
  );
  useEffect(() => registerConfigReader(path, () => refresh(true)), [path, refresh]);
  useEffect(() => {
    if (!enabled) { setLoading(false); return; }
    const scope = path.replace(/([?&])(start|end)=[^&]*/g, "");
    if (previousScope.current !== scope) {
      if (!keepPreviousData) setData(null);
      health.set(path, { at: 0, error: "", interval, paused: false });
    }
    previousScope.current = scope;
    setLoading(true);
    const topology = path.startsWith("/api/proxy/observations?") || path.startsWith("/api/network/dns/observations?");
    let timer:ReturnType<typeof setInterval> | undefined;
    let first:ReturnType<typeof setTimeout> | undefined;
    const tick = () => { if (!document.hidden) void refresh(); };
    const start = () => {
      clearInterval(timer);
      clearTimeout(first);
      if (interval > 0) timer = setInterval(tick, interval);
      if (firstPollDelay && interval > 0) {
        alignPoll.current = value => {
          alignPoll.current = null;
          const delay = firstPollDelay(value, interval);
          if (!delay || delay >= interval) return;
          clearInterval(timer);
          first = setTimeout(() => {
            tick();
            timer = setInterval(tick, interval);
          }, delay);
        };
      }
      if (!topology || !document.hidden) void refresh();
    };
    start();
    const onHostChanged = () => void refresh(true);
    const onVisible = () => { if (!document.hidden) topology ? start() : tick(); };
    if (interval > 0 && (historyKind(path) || topology))
      document.addEventListener("visibilitychange", onVisible);
    if (path === "/api/system") window.addEventListener(hostSnapshotChanged, onHostChanged);
    return () => {
      clearInterval(timer);
      clearTimeout(first);
      alignPoll.current = null;
      document.removeEventListener("visibilitychange", onVisible);
      if (path === "/api/system") window.removeEventListener(hostSnapshotChanged, onHostChanged);
      health.delete(path);
      seq.current++;
      pending.current?.abort();
      pending.current = null;
    };
  }, [refresh, interval, enabled, keepPreviousData, path, firstPollDelay]);
  return {
    data,
    dataPath,
    errorPath,
    error,
    loading,
    refresh: useCallback(async () => { await refresh(true); }, [refresh]),
    refreshLatest: useCallback(async () => { await refresh(true); }, [refresh]),
  };
}
export function SecondaryNav({
  label,
  children,
}: {
  label: string;
  children: ReactNode;
}) {
  const [target, setTarget] = useState<HTMLElement | null>(null);
  useEffect(
    () => setTarget(document.getElementById("secondary-navigation")),
    [],
  );
  const nav=useRef<HTMLElement>(null);
  const [overflow,setOverflow]=useState(false);
  useLayoutEffect(()=>{
    const tabs=nav.current?.querySelector<HTMLElement>(".module-tabs");
    if(!tabs)return;
    const reveal=()=>{
      const active=tabs.querySelector<HTMLElement>('[aria-selected=true],.module-tab-dropdown[data-active=true]');
      if(!active)return;
      const scroller=nav.current;
      if (!scroller) return;
      setOverflow(tabs.scrollWidth>(scroller.parentElement?.clientWidth||scroller.clientWidth)+2);
      const a=active.getBoundingClientRect(),b=scroller.getBoundingClientRect();
      if(a.left<b.left||a.right>b.right)scroller.scrollLeft+=a.left-b.left-(b.width-a.width)/2;
    };
    const observer=new ResizeObserver(reveal);observer.observe(tabs);observer.observe(nav.current!);
    const mutation=new MutationObserver(reveal);
    mutation.observe(tabs,{subtree:true,childList:true,attributes:true,attributeFilter:["aria-selected","data-active"]});
    reveal();
    return ()=>{observer.disconnect();mutation.disconnect()};
  },[target]);
  return target
    ? createPortal(
        <><nav ref={nav} className="secondary-nav" aria-label={label}>
          {children}
        </nav>
        {overflow && <select aria-label={label+"更多标签"} className="more-tabs" value="" onChange={event=>{
          const el=nav.current?.querySelectorAll<HTMLElement>(".module-tabs > button, .module-tab-dropdown button")[Number(event.target.value)];
          el?.click();el?.focus();
        }}>
          <option value="" disabled>更多</option>
          {[...nav.current?.querySelectorAll<HTMLElement>(".module-tabs > button, .module-tab-dropdown button")||[]].map((el,i)=><option key={i} value={i}>{el.textContent}</option>)}
        </select>}</>,
        target,
      )
    : null;
}
export function Button({
  children,
  onClick,
  variant = "secondary",
  disabled = false,
  type = "button",
  title,
  size,
  iconOnly,
  ariaLabel,
  highlighted = false,
  ariaExpanded,
  ariaControls,
}: {
  children: ReactNode;
  onClick?: () => void;
  variant?: "primary" | "secondary" | "danger" | "ghost";
  disabled?: boolean;
  type?: "button" | "submit";
  title?: string;
  size?: "regular" | "compact";
  iconOnly?: boolean;
  ariaLabel?: string;
  highlighted?: boolean;
  ariaExpanded?: boolean;
  ariaControls?: string;
}) {
  const hasIcon = (value: ReactNode): boolean =>
    Children.toArray(value).some(
      (child) =>
        isValidElement<{ children?: ReactNode }>(child) &&
        (child.type === "svg" ||
          (typeof child.type !== "string" && child.type !== Fragment) ||
          hasIcon(child.props.children)),
    );
  const caption = (value: ReactNode): string =>
    Children.toArray(value)
      .map((child) =>
        typeof child === "string" || typeof child === "number"
          ? String(child)
          : isValidElement<{ children?: ReactNode }>(child)
            ? caption(child.props.children)
            : "",
      )
      .join("");
  const actionCaption = caption(children) || title || ariaLabel || "";
  const normalizedAction =
    /检测/.test(actionCaption) && !/取消/.test(actionCaption)
      ? "检测"
      : /编辑/.test(actionCaption)
        ? "编辑"
        : /^(开启.+|启用)/.test(actionCaption)
          ? "启用"
          : /^(关闭.+|停用)/.test(actionCaption)
            ? "停用"
            : "";
  const normalizeActionIcon = !!normalizedAction;
  return (
    <button
      className={
        "button " +
        (variant === "primary" && !highlighted ? "secondary" : variant)
      }
      data-action={actionCaption}
      data-highlighted={highlighted || undefined}
      data-control-size={size}
      data-control-icon={
        (iconOnly ?? !caption(children).trim()) ? "true" : undefined
      }
      type={type}
      disabled={disabled}
      onClick={onClick}
      title={title}
      aria-label={ariaLabel}
      aria-expanded={ariaExpanded}
      aria-controls={ariaControls}
    >
      {normalizeActionIcon && labelIcon(normalizedAction, 14)}
      {!normalizeActionIcon &&
        !hasIcon(children) &&
        (labelIcon(caption(children), 14) || (
          <CircleDot size={14} aria-hidden="true" />
        ))}
      {normalizeActionIcon
        ? Children.toArray(children).filter(
            (child) =>
              !(
                isValidElement(child) &&
                child.type !== Fragment &&
                (child.type === "svg" || typeof child.type !== "string")
              ),
          )
        : children}
    </button>
  );
}
export function PageHeader({
  title,
  description,
  actions,
  titleExtra,
  titleControl,
  icon,
  tone,
}: {
  title: string;
  description?: ReactNode;
  actions?: ReactNode;
  titleExtra?: ReactNode;
  titleControl?: ReactNode;
  icon?: ReactNode;
  tone?: string;
}) {
  icon = icon || labelIcon(title, 20);
  const help = description ? (
    <SettingInfo label={title} text={description} />
  ) : null;
  const heading = titleControl ? (
    <div className="page-title-control">
      {titleControl}
      {help}
    </div>
  ) : (
    <h2
      aria-label={title}
      className={icon ? "metric-heading tone-" + (tone || "green") : undefined}
    >
      {icon}
      {title}
      {help}
    </h2>
  );
  return (
    <div className="page-heading">
      <div>
        {titleExtra ? (
          <div className="page-title-row">
            {heading}
            {titleExtra}
          </div>
        ) : (
          heading
        )}
      </div>
      {actions && <div className="actions">{actions}</div>}
    </div>
  );
}
export function SettingsSection({
  title,
  info,
  children,
  className = "",
}: {
  title?: string;
  info?: ReactNode;
  children: ReactNode;
  className?: string;
}) {
  return (
    <section className={"settings-section " + className} aria-label={title}>
      {title && (
        <h3 aria-label={title} className="settings-section-title">
          {title}
          {info && <SettingInfo label={title} text={info} />}
        </h3>
      )}
      {children}
    </section>
  );
}

export function Panel({
  children,
  className = "",
  ...attributes
}: { children: ReactNode } & HTMLAttributes<HTMLElement>) {
  return <section className={"panel " + className} {...attributes}>{children}</section>;
}
export function Empty({ children = "暂无记录" }: { children?: ReactNode }) {
  return <div className="empty">{children}</div>;
}
const DetailsCopyContext = createContext(false);
const ModalTableContext = createContext(false);
let modalOrder = 0;

export function ModalNote({ children, id }: { children: ReactNode; id?: string }) {
  return <p className="modal-note feedback-message" id={id}>{children}</p>;
}

export function Modal({
  title,
  description,
  intro,
  children,
  onClose,
  wide = false,
  titleControl,
  className = "",
  copyText,
  inlineCopy = false,
  feedback,
}: {
  className?: string;
  copyText?: string;
  inlineCopy?: boolean;
  feedback?: ReactNode;
  title: string;
  description?: ReactNode;
  intro?: ReactNode;
  children: ReactNode;
  onClose: () => void;
  wide?: boolean;
  titleControl?: ReactNode;
}) {
  const introId = useId();
  const ref = useRef<HTMLDialogElement>(null),
    close = useRef(onClose);
  close.current = onClose;
  useEffect(() => {
    const d = ref.current;
    const trigger=document.activeElement instanceof HTMLElement?document.activeElement:null;
    const row=trigger?.closest("tr");
    const adjacent=[row?.nextElementSibling,row?.previousElementSibling];
    const owner=trigger?.closest("dialog,main") || document.querySelector("main");
    d?.querySelector<HTMLButtonElement>(
      ".modal-heading > button",
    )?.setAttribute("autofocus", "");
    if (d) {
      d.showModal();
      d.dataset.foxrayModalOrder = String(++modalOrder);
    }
    const body = d?.querySelector<HTMLElement>(":scope > .modal-body");
    const syncGutter = () => {
      if (body) body.style.setProperty("--modal-scrollbar-width", `${body.offsetWidth - body.clientWidth}px`);
    };
    const observer = new ResizeObserver(syncGutter);
    if (body) { syncGutter(); observer.observe(body); }
    const handler = (e: Event) => {
      e.preventDefault();
      close.current();
    };
    d?.addEventListener("cancel", handler);
    return () => {
      observer.disconnect();
      d?.removeEventListener("cancel", handler);
      d?.close();
      requestAnimationFrame(()=>{
        if(document.querySelector("dialog[open]") && !owner?.closest("dialog[open]"))return;
        const selector="button:not(:disabled),a[href],input:not(:disabled)";
        const next=[trigger,...adjacent.map(el=>el?.querySelector<HTMLElement>(selector)),owner?.querySelector<HTMLElement>(selector)]
          .find(el=>el?.isConnected && el.getClientRects().length && !el.matches(":disabled"));
        if(document.activeElement===document.body||!document.activeElement?.isConnected||document.activeElement===trigger)next?.focus({preventScroll:true});
      });
    };
  }, []);
  return (
    <dialog
      ref={ref}
      aria-label={title}
      aria-describedby={intro ? introId : undefined}
      className={"modal " + (wide ? "wide " : "") + className}
    >
      <div className="modal-heading">
        <h2 aria-label={title}>
          {titleControl || title}
          {description && <SettingInfo label={title} text={description} />}
        </h2>
        <Button variant="ghost" size="compact" onClick={onClose} title="关闭">
          <X size={20} />
        </Button>
      </div>
      {feedback}
      <div className="modal-body">
        {intro && <ModalNote id={introId}>{intro}</ModalNote>}
        {copyText !== undefined && !inlineCopy && (
          <div className="modal-detail-tools">
            <CopyButton text={copyText} />
          </div>
        )}
        <DetailsCopyContext.Provider value={copyText !== undefined}>
          <ModalTableContext.Provider value>{children}</ModalTableContext.Provider>
        </DetailsCopyContext.Provider>
      </div>
    </dialog>
  );
}
export function Confirm({
  title,
  message,
  onConfirm,
  onClose,
  danger = false,
  confirmLabel = "确认执行",
  ack,
}: {
  title: string;
  message: ReactNode;
  onConfirm: () => void;
  onClose: () => void;
  danger?: boolean;
  confirmLabel?: string;
  ack?: string;
}) {
  const [checked, setChecked] = useState(false);
  return (
    <Modal title={title} onClose={onClose}>
      <div className="confirm-message">{message}</div>
      {ack && (
        <label className="check">
          <input
            type="checkbox"
            checked={checked}
            onChange={(e) => setChecked(e.target.checked)}
          />
          {ack}
        </label>
      )}
      <div className="modal-actions">
        <Button onClick={onClose}>取消</Button>
        <Button
          variant={danger ? "danger" : "primary"}
          disabled={!!ack && !checked}
          onClick={onConfirm}
        >
          {confirmLabel}
        </Button>
      </div>
    </Modal>
  );
}
export function SettingInfo({
  label,
  text,
  children,
}: {
  label: string;
  text: ReactNode;
  children?: ReactNode;
}) {
  const content = <InfoContent>{text}</InfoContent>;
  const customTrigger = children != null;
  const trigger = useRef<HTMLSpanElement>(null),
    tooltip = useRef<HTMLDivElement>(null),
    hide = useRef<ReturnType<typeof setTimeout> | null>(null);
  const [open, setOpen] = useState(false),
    [position, setPosition] = useState({ top: 0, left: 0 });
  const id = useId();
  useLayoutEffect(()=>{
    const element=trigger.current,parent=element?.parentElement;
    if(customTrigger||!element||!parent)return;
    let frame=0,disposed=false;
    const align=()=>{
      element.style.setProperty("--info-leading-gap","0px");
      element.style.setProperty("--info-top-offset","0px");
      let previous:ChildNode|null=element.previousSibling;
      while(previous&&previous.nodeType===Node.TEXT_NODE&&!previous.textContent?.trim())previous=previous.previousSibling;
      if(!previous){element.style.setProperty("--info-leading-gap","0px");return;}
      let bounds:DOMRect|undefined;
      if(previous.nodeType===Node.TEXT_NODE){
        const text=previous.textContent||"",end=text.trimEnd().length,start=text.length-text.trimStart().length;
        if(end>start){const range=document.createRange();range.setStart(previous,start);range.setEnd(previous,end);const rects=Array.from(range.getClientRects());bounds=rects[rects.length-1];}
      }else if(previous instanceof Element)bounds=previous.getBoundingClientRect();
      const rect=element.getBoundingClientRect(),scale=element.offsetWidth?rect.width/element.offsetWidth:1;
      // A block above the icon can touch its line while spanning the full cell.
      // Only compensate for a real horizontal gap, never a preceding line.
      const sameLine=bounds && rect.left >= bounds.right - 1 &&
        rect.top < bounds.bottom && rect.bottom > bounds.top;
      const existing=sameLine?(rect.left-bounds!.right)/Math.max(scale,.01):0;
      element.style.setProperty("--info-leading-gap",(sameLine?8-existing:8)+"px");
      if(sameLine)element.style.setProperty("--info-top-offset",(bounds!.top-rect.top)/Math.max(scale,.01)+"px");
    };
    const schedule=()=>{cancelAnimationFrame(frame);frame=requestAnimationFrame(align);};
    align();const observer=new ResizeObserver(schedule);observer.observe(parent);window.addEventListener("resize",schedule);
    void document.fonts.ready.then(()=>{if(!disposed&&element.isConnected)schedule();});
    return ()=>{disposed=true;cancelAnimationFrame(frame);observer.disconnect();window.removeEventListener("resize",schedule);};
  },[label,text,customTrigger]);
  const cancelHide = () => {
    if (hide.current) clearTimeout(hide.current);
    hide.current = null;
  };
  const show = () => {
    cancelHide();
    setOpen(true);
  };
  const scheduleHide = () => {
    cancelHide();
    hide.current = setTimeout(() => {
      if (
        !trigger.current?.contains(document.activeElement) &&
        !tooltip.current?.contains(document.activeElement)
      )
        setOpen(false);
    }, 140);
  };
  useEffect(() => () => cancelHide(), []);
  useLayoutEffect(() => {
    if (!open) return;
    const align = () => {
      const r = trigger.current?.getBoundingClientRect(),
        t = tooltip.current;
      if (!r || !t) return;
      if (r.bottom < 0 || r.top > innerHeight) {
        setOpen(false);
        return;
      }
      const right = document.documentElement.getBoundingClientRect().right,
        w = t.getBoundingClientRect().width,
        h = t.getBoundingClientRect().height;
      let top = r.bottom + 8;
      if (top + h > innerHeight - 12 && r.top > h + 12) top = r.top - h - 8;
      setPosition({
        left: Math.max(12, Math.min(r.left, right - w - 12)),
        top: Math.max(12, Math.min(top, innerHeight - h - 12)),
      });
    };
    const outside = (e: PointerEvent) => {
      if (
        !trigger.current?.contains(e.target as Node) &&
        !tooltip.current?.contains(e.target as Node)
      )
        setOpen(false);
    };
    align();
    const observer = new ResizeObserver(align);
    if (tooltip.current) observer.observe(tooltip.current);
    addEventListener("resize", align);
    addEventListener("scroll", align, true);
    document.addEventListener("pointerdown", outside);
    return () => {
      observer.disconnect();
      removeEventListener("resize", align);
      removeEventListener("scroll", align, true);
      document.removeEventListener("pointerdown", outside);
    };
  }, [open, text]);
  return (
    <span
      className={customTrigger ? "info-trigger" : "setting-info"}
      data-info-gap={customTrigger ? undefined : "8"}
      ref={trigger}
      tabIndex={0}
      role="button"
      aria-label={customTrigger ? label : label + "说明"}
      aria-expanded={open}
      aria-describedby={open ? id : undefined}
      onMouseEnter={show}
      onMouseLeave={scheduleHide}
      onFocus={show}
      onBlur={scheduleHide}
      onClick={(e) => {
        e.preventDefault();
        e.stopPropagation();
        show();
        e.currentTarget.focus();
      }}
      onKeyDown={(e) => {
        if (e.key === "Escape") {
          e.preventDefault();
          e.stopPropagation();
          setOpen(false);
          e.currentTarget.blur();
        }
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          show();
        }
      }}
    >
      {children ?? <InfoIcon size={14} />}
      {open &&
        createPortal(
          <div
            ref={tooltip}
            id={id}
            role="tooltip"
            className="setting-tooltip"
            style={position}
            onMouseEnter={cancelHide}
            onMouseLeave={scheduleHide}
          >
            {content}
          </div>,
          trigger.current?.closest("dialog[open]") || document.body,
        )}
    </span>
  );
}

export function Field({
  label,
  icon,
  titleExtra,
  children,
  hint,
  info,
  error,
  validateNumber = false,
  checkboxGroup = false,
}: {
  label: string;
  icon?: ReactNode;
  titleExtra?: ReactNode;
  children: ReactNode;
  hint?: string;
  info?: ReactNode;
  error?: string;
  validateNumber?: boolean;
  checkboxGroup?: boolean;
}) {
  const errorId = useId();
  const titleId = useId();
  const field = useRef<HTMLElement>(null);
  const Container = checkboxGroup ? "div" : "label";
  useLayoutEffect(() => {
    const root = field.current;
    const title = root?.querySelector<HTMLElement>(":scope > .field-title");
    if (!root || !title) return;
    const control = root.querySelector<HTMLElement>(
      ".icon-select-trigger,.geo-preview-status,input:not([type=checkbox]):not([type=radio]):not([type=hidden]),select,textarea",
    );
    const align = () => {
      const scale = Number(
        root.closest<HTMLElement>("[data-preview-scale]")?.dataset
          .previewScale || 1,
      );
      const caption = control?.matches(".icon-select-trigger")
        ? control.querySelector<HTMLElement>(
            ":scope > span:not(.icon-select-symbol)",
          )
        : null;
      const style = control && getComputedStyle(control);
      const left = caption
        ? caption.getBoundingClientRect().left
        : control
          ? control.getBoundingClientRect().left +
            (parseFloat(style!.borderLeftWidth) +
              parseFloat(style!.paddingLeft)) *
              scale
          : title.getBoundingClientRect().left + 13 * scale;
      root.style.setProperty(
        "--field-title-inset",
        Math.max(0, (left - title.getBoundingClientRect().left) / scale) + "px",
      );
    };
    align();
    const observer = new ResizeObserver(align);
    observer.observe(root);
    if (control) observer.observe(control);
    return () => observer.disconnect();
  }, [children]);
  const [editing, setEditing] = useState(false);
  const input = Children.toArray(children).find((child) =>
    isValidElement(child),
  ) as
    | ReactElement<{
        value?: unknown;
        min?: number;
        max?: number;
        step?: number | string;
        "aria-describedby"?: string;
      }>
    | undefined;
  let message = error || "";
  if (validateNumber && input) {
    const { value, min, max, step } = input.props;
    const n = Number(value);
    if (
      value !== undefined &&
      (!Number.isFinite(n) ||
        (min !== undefined && n < min) ||
        (max !== undefined && n > max) ||
        ((step === undefined || step === 1) && !Number.isInteger(n)))
    )
      message = `须为${min}～${max}的${step === undefined || step === 1 ? "整数" : "数值"}`;
  }
  const visibleMessage = editing && !error ? "" : message;
  const controls = Children.map(children, (child) =>
    isValidElement(child)
      ? cloneElement(child as ReactElement<Record<string, unknown>>, {
          "aria-invalid": visibleMessage
            ? true
            : (child.props as Record<string, unknown>)["aria-invalid"],
          "aria-describedby": [
            (child.props as Record<string, unknown>)["aria-describedby"],
            visibleMessage ? errorId : undefined,
          ]
            .filter(Boolean)
            .join(" "),
        })
      : child,
  );
  return (
    <Container
      className="field"
      role={checkboxGroup ? "group" : undefined}
      aria-labelledby={checkboxGroup ? titleId : undefined}
      ref={(element: HTMLElement | null) => { field.current = element; }}
      onFocusCapture={(event) => {
        if (
          event.target instanceof HTMLInputElement ||
          event.target instanceof HTMLTextAreaElement
        )
          setEditing(true);
      }}
      onBlurCapture={(event) => {
        if (
          event.target instanceof HTMLInputElement ||
          event.target instanceof HTMLTextAreaElement
        )
          setEditing(false);
      }}
    >
      <span className="field-title" id={checkboxGroup ? titleId : undefined}>
        {icon}
        {label}
        {(info || hint) && (
          <SettingInfo
            label={label}
            text={
              <>
                {info}
                {info && hint && <br />}
                {hint}
              </>
            }
          />
        )}
        {titleExtra}
        {visibleMessage && (
          <span className="field-error" id={errorId} role="alert">
            <AlertCircle size={12} />
            {visibleMessage}
          </span>
        )}
      </span>
      {controls}
    </Container>
  );
}
export function Metric({
  value,
  label,
  caption,
  icon,
  tone,
}: {
  value: ReactNode;
  label: string;
  caption?: string;
  icon?: ReactNode;
  tone?: string;
}) {
  return (
    <div className={"metric" + (tone ? " tone-" + tone : "")}>
      <strong>{value}</strong>
      <span className="metric-label">
        {icon}
        {label}
      </span>
      {caption && <small>{caption}</small>}
    </div>
  );
}
export function ErrorLine({ error }: { error?: string }) {
  return error ? (
    <p className="error-line" role="alert">
      <AlertCircle size={15} />
      {error}
    </p>
  ) : null;
}
// Preserve row handlers and disabled states while collapsing multi-action cells.
function rowActions(content: ReactNode, label: string): ReactNode {
  type Props = Parameters<typeof Button>[0];
  const buttons: ReactElement<Props>[] = [];
  let compatible = true;
  const collect = (value: ReactNode) =>
    Children.forEach(value, (child) => {
      if (child == null || typeof child === "boolean") return;
      if (typeof child === "string" && !child.trim()) return;
      if (!isValidElement<{ children?: ReactNode }>(child)) {
        compatible = false;
        return;
      }
      if (child.type === Button) {
        const button = child as ReactElement<Props>;
        if (!button.props.onClick || button.props.type === "submit")
          compatible = false;
        buttons.push(button);
      } else if (
        child.type === Fragment ||
        child.type === "div" ||
        child.type === "span"
      )
        collect(child.props.children);
      else compatible = false;
    });
  const caption = (value: ReactNode): string =>
    Children.toArray(value)
      .map((child) => {
        if (typeof child === "string" || typeof child === "number")
          return String(child);
        if (
          isValidElement<{ children?: ReactNode }>(child) &&
          (typeof child.type === "string" || child.type === Fragment)
        )
          return caption(child.props.children);
        return "";
      })
      .join("")
      .trim();
  collect(content);
  if (!compatible || buttons.length < 1) return content;
  const items: MenuAction[] = buttons.map((button) => ({
    label: caption(button.props.children) || button.props.title || "操作",
    onClick: button.props.onClick!,
    disabled: button.props.disabled,
    title: button.props.title,
    icon: Children.toArray(button.props.children).find(
      (child) =>
        isValidElement(child) &&
        (child.type === "svg" ||
          (typeof child.type !== "string" && child.type !== Fragment)),
    ),
  }));
  return <ActionMenu label={label} items={items} />;
}
export function RowActions({
  children,
  label,
}: {
  children: ReactNode;
  label: string;
}) {
  return <>{rowActions(children, label)}</>;
}
export type Column<T> = {
  selection?: TableSelection<T>;
  width?: string;
  fixedWidth?: number;
  inlineAction?: boolean;
  maxWidth?: number;
  fitContent?: boolean;
  key: string;
  label: string;
  heading?: ReactNode;
  sortDirection?: "ascending" | "descending" | "none";
  render: (row: T, index: number) => ReactNode;
  className?: string;
};
export function Table<T>({
  rows,
  columns,
  rowKey,
  total,
  selectedCount,
  paginate = true,
  keepHeaders = false,
  footerActions,
  pageSizeLimit,
  autoPageSize,
  paginationResetKey,
  pagination: controlledPagination,
  columnSizingKey,
  toolbar,
  showAutoWidth = true,
  resizeInModal = false,
  reservePageHeight = true,
}: {
  rows: T[];
  columns: Column<T>[];
  rowKey: (row: T) => string;
  total?: number;
  selectedCount?: number;
  paginate?: boolean;
  keepHeaders?: boolean;
  footerActions?: ReactNode;
  pageSizeLimit?: number;
  autoPageSize?: number;
  paginationResetKey?: string;
  pagination?: ReturnType<typeof usePagination<T>>;
  columnSizingKey?: string;
  toolbar?: ReactNode;
  showAutoWidth?: boolean;
  resizeInModal?: boolean;
  reservePageHeight?: boolean;
}) {
  const edgeWidth = (c: Column<T>) => fixedTableColumnWidth(c, columns.indexOf(c), columns.length);
  const minTableWidth = columns.reduce(
    (sum, c) => sum + (edgeWidth(c) || (c.width && /^\d+px$/.test(c.width) ? Number.parseFloat(c.width) : 140)),
    0,
  );
  const pageScope = paginationResetKey ?? rows.map(rowKey).join("\u001f");
  const localPagination = usePagination(controlledPagination ? [] : rows, pageScope, pageSizeLimit, autoPageSize);
  const pagination = controlledPagination ?? localPagination;
  const shown = paginate ? pagination.items : rows;
  const offset = paginate ? pagination.start : 0;
  const selection = columns.find(c => c.selection)?.selection;
  const multiple = paginate && pagination.pageCount > 1;
  const previous = useRef({ pageScope, page: pagination.page, size: pagination.pageSize });
  useLayoutEffect(() => {
    const last = previous.current;
    previous.current = { pageScope, page: pagination.page, size: pagination.pageSize };
    if (!selection?.count) return;
    if (last.pageScope !== pageScope || last.size !== pagination.pageSize ||
        (!selection.across && (last.page !== pagination.page ||
          shown.flatMap(selection.members).filter(selection.selected).length !== selection.count))) {
      selection.clear();
    }
  });
  const header = (c: Column<T>) => c.selection
    ? <TableSelectionHeading selection={c.selection} shown={shown} multiple={multiple} />
    : c.heading ?? c.label;
  const selectedPages = selection?.summary && selection.across && multiple
    ? new Set(rows.flatMap((row, index) => selection.members(row).some(selection.selected) ? [Math.floor(index / pagination.pageSize)] : [])).size : 0;
  const tableRef = useRef<HTMLTableElement>(null);
  const [fullPage, setFullPage] = useState<{ scope: string; size: number; height: number }>();
  useLayoutEffect(() => {
    const table = tableRef.current;
    const wrap = table?.parentElement;
    if (!reservePageHeight || !paginate || pagination.pageCount < 2 || shown.length !== pagination.pageSize || !table || !wrap) return;
    const measure = () => {
      const border = wrap.offsetHeight - wrap.clientHeight;
      const height = table.offsetHeight + Math.max(0, border);
      if (height > 0) setFullPage(previous =>
        previous?.scope === pageScope && previous.size === pagination.pageSize && previous.height === height
          ? previous : { scope: pageScope, size: pagination.pageSize, height });
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(table);
    return () => observer.disconnect();
  }, [paginate, pageScope, pagination.page, pagination.pageCount, pagination.pageSize, shown.length, reservePageHeight]);
  const reservedPageHeight = reservePageHeight && paginate && pagination.pageCount > 1 && shown.length < pagination.pageSize &&
    fullPage?.scope === pageScope && fullPage.size === pagination.pageSize ? fullPage.height : undefined;
  const widthKey = columnSizingKey ?? columns.map(column => column.key + "=" + column.label).join("|");
  const modalTable = useContext(ModalTableContext);
  // External pagers provide a query key without the page number.
  const widthScope = paginate
    ? pagination.pageCount > 1 ? pagination.pageSize + ":" + pageScope : undefined
    : paginationResetKey;
  const sizing = useTableColumnSizing(tableRef, columns, widthKey, !modalTable || resizeInModal, widthScope);
  const [widthSlot, setWidthSlot] = useState<HTMLElement | null>(null);
  useLayoutEffect(() => {
    const scope = tableRef.current?.closest("dialog, main");
    setWidthSlot(scope && columnSizingKey ? scope.querySelector<HTMLElement>(`[data-table-width-slot="${CSS.escape(columnSizingKey)}"]`) : null);
  }, [columnSizingKey, toolbar, rows.length]);
  const widthControl = (
    <div className="adaptive-table-width-control">
          <Button onClick={sizing.reset}><svg viewBox="0 0 1024 1024" width="18" height="18" fill="currentColor" aria-hidden="true"><path d="M422.4 486.4H288l57.6-57.6c12.8-12.8 12.8-25.6 0-38.4-12.8-6.4-25.6-6.4-38.4 0L224 480V128h-64v768h64V544l83.2 89.6c12.8 6.4 25.6 6.4 38.4 0 12.8-12.8 12.8-25.6 0-38.4l-57.6-57.6h134.4c12.8 0 25.6-12.8 25.6-25.6s-12.8-25.6-25.6-25.6zM480 192h64v640h-64zM800 128v352l-83.2-89.6c-12.8-6.4-25.6-6.4-38.4 0-12.8 12.8-12.8 25.6 0 38.4l57.6 57.6H601.6c-12.8 0-25.6 12.8-25.6 25.6s12.8 25.6 25.6 25.6h134.4l-57.6 57.6c-12.8 12.8-12.8 25.6 0 38.4 6.4 12.8 25.6 12.8 32 0l83.2-89.6V896h64V128h-57.6z" /></svg>自动列宽</Button>

        </div>
  );
  return rows.length || keepHeaders || sizing.enabled ? (
    <>
      {showAutoWidth && (!modalTable || resizeInModal) && (widthSlot ? createPortal(widthControl, widthSlot) : !toolbar && <div className="adaptive-table-tools">{widthControl}</div>)}
      {toolbar && <div className="adaptive-table-tools">{showAutoWidth && !widthSlot && widthControl}<div className="adaptive-table-actions">{toolbar}</div></div>}
      {selection?.summary && multiple && <div className="selection-info small" role="group" aria-label="批量选择范围">
        <span className="selection-count">
          <span aria-hidden="true">已选 {selection.eligible} 项，跨 {pagination.pageCount} 页</span>
          <span aria-live="polite">已选 {selection.count} 项{selectedPages > 1 ? "，跨 " + selectedPages + " 页" : ""}</span>
        </span>
        <span className="selection-links">
          <button className="link-button" type="button" onClick={() => selection.selectPage(shown.flatMap(selection.members))}>只选本页</button>
          <button className="link-button" type="button" onClick={selection.selectAll}>全选所有页</button>
          <button className="link-button" type="button" disabled={!selection.count} onClick={selection.clear}>清空选择</button>
        </span>
      </div>}
      <div className="table-wrap" style={{ minHeight: reservedPageHeight }}>
        <table
          className={
            columns.some((c) => c.label === "节点" || c.label === "节点 / 订阅")
              ? "content-width-table balanced-columns has-node-column" + (sizing.enabled ? " adaptive-columns" : "")
              : "content-width-table balanced-columns" + (sizing.enabled ? " adaptive-columns" : "")
          }
          ref={tableRef}
          data-fixed-layout="true"
          style={
            {
              "--first-column-width": (columns.length ? sizing.width(columns[0]) : 0) + "px",
              "--table-min-width": (sizing.enabled ? sizing.total : minTableWidth) + "px",
              minWidth: sizing.enabled ? sizing.total : minTableWidth,
              ...(sizing.enabled ? { "--adaptive-table-width": sizing.total + "px" } : {}),
            } as React.CSSProperties
          }
        >
          <colgroup>
            {columns.map((c, columnIndex) => (
              <Fragment key={c.key}>
              {sizing.enabled && sizing.gap > 0 && columnIndex === columns.length - 1 && <col style={{width:sizing.gap}} />}
              <col
                key={c.key}
                data-column={c.key}
                style={sizing.enabled ? {width:sizing.width(c)} : c.width ? { width: c.width } : edgeWidth(c) ? { width: edgeWidth(c) } : undefined}
              />
              </Fragment>
            ))}
          </colgroup>
          <thead>
            <tr>
              {columns.map((c, columnIndex) => (
                <Fragment key={c.key}>
                {sizing.enabled && sizing.gap > 0 && columnIndex === columns.length - 1 && <th className="table-column-gap" aria-hidden="true" />}
                <th
                  key={c.key}
                  className={c.className}
                  data-column={c.key}
                  data-label={c.label}
                  data-fixed-column={sizing.fixed(c) || undefined}
                  style={sizing.fixed(c) ? { "--fixed-column-width": sizing.width(c) + "px" } as React.CSSProperties : undefined}
                  aria-sort={c.sortDirection}
                >
                  {sizing.enabled ? <><span className="adaptive-column-heading">{header(c)}</span>{sizing.handle(c)}</> : <>
                  {columnIndex === 0 ? (
                    <span className="first-cell-content">
                      {header(c)}
                    </span>
                  ) : (
                    header(c)
                  )}
                  </>}
                </th>
                </Fragment>
              ))}
            </tr>
          </thead>
          <tbody>
            {!shown.length && (
              <tr className="table-empty-row">
                <td colSpan={columns.length + (sizing.enabled && sizing.gap > 0 ? 1 : 0)}>
                  <Empty>当前筛选无结果</Empty>
                </td>
              </tr>
            )}
            {shown.map((row, localIndex) => {
              const index = localIndex + offset;
              return (
                <tr key={rowKey(row)}>
                  {columns.map((c, columnIndex) => (
                    <Fragment key={c.key}>
                    {sizing.enabled && sizing.gap > 0 && columnIndex === columns.length - 1 && <td className="table-column-gap" aria-hidden="true" />}
                    <td
                      key={c.key}
                      className={c.className}
                      data-column={c.key}
                      data-label={c.label}
                      data-fixed-column={sizing.fixed(c) || undefined}
                      style={sizing.fixed(c) ? { "--fixed-column-width": sizing.width(c) + "px" } as React.CSSProperties : undefined}
                    >
                      {sizing.enabled ? <div className="adaptive-cell-content" ref={element => { if (element) element.title = element.textContent?.trim() || ""; }} title={typeof row === "object" && row !== null ? undefined : String(row)}>
                        {!c.inlineAction && (c.label === "操作" || c.key === "actions") ? rowActions(c.render(row,index),"第"+(index+1)+"行") : c.render(row,index)}
                      </div> : <>
                      {columnIndex === 0 ? (
                        <span className="first-cell-content">
                          {!c.inlineAction && (c.label === "操作" || c.key === "actions")
                            ? rowActions(
                                c.render(row, index),
                                "第" + (index + 1) + "行",
                              )
                            : c.render(row, index)}
                        </span>
                      ) : !c.inlineAction && (c.label === "操作" || c.key === "actions") ? (
                        rowActions(
                          c.render(row, index),
                          "第" + (index + 1) + "行",
                        )
                      ) : (
                        c.render(row, index)
                      )}
                      </>}
                    </td>
                    </Fragment>
                  ))}
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {paginate && (
        <Pagination
          value={pagination}
          total={total}
          selected={selectedCount}
          actions={footerActions}
        />
      )}
    </>
  ) : (
    <>
      <Empty />
      {paginate && (
        <Pagination
          value={pagination}
          total={total}
          selected={selectedCount}
          actions={footerActions}
        />
      )}
    </>
  );
}
export function JsonDetails({
  data,
  copyData,
}: {
  data: unknown;
  copyData?: unknown;
}) {
  const copyingInModal = useContext(DetailsCopyContext);
  const content = JSON.stringify(data, null, 2) || "";
  return (
    <div className="details-with-copy">
      {!copyingInModal && (
        <CopyButton
          text={
            copyData === undefined ? content : JSON.stringify(copyData, null, 2)
          }
        />
      )}
      <pre className="json-details">{content}</pre>
    </div>
  );
}
export function KeyValue({ data }: { data: Dict }) {
  return (
    <dl className="key-values">
      {Object.entries(data).map(([key, value]) => (
        <div key={key}>
          <dt>{key}</dt>
          <dd>
            {typeof value === "object" ? (
              <JsonDetails data={value} />
            ) : (
              String(value ?? "—")
            )}
          </dd>
        </div>
      ))}
    </dl>
  );
}
export function Form({
  children,
  onSubmit,
}: {
  children: ReactNode;
  onSubmit: (e: FormEvent<HTMLFormElement>) => void;
}) {
  return (
    <form autoComplete="off" onSubmit={onSubmit}>
      {children}
    </form>
  );
}

// Preset URL facts follow v2rayN ServiceLib/Global.cs; editor supports arbitrary HTTP(S) URLs.
export const LATENCY_URLS = [
  "https://www.google.com/generate_204",
  "https://www.youtube.com/generate_204",
  "https://www.googlevideo.com/generate_204",
  "https://www.gstatic.com/generate_204",
  "https://www.apple.com/library/test/success.html",
  "http://www.msftconnecttest.com/connecttest.txt",
  "https://cp.cloudflare.com/generate_204",
  "https://captive.apple.com/hotspot-detect.html",
];
export const SPEED_URLS = [
  "https://speed.cloudflare.com/__down?bytes=10000000",
  "https://speed.cloudflare.com/__down?bytes=50000000",
  "https://speed.cloudflare.com/__down?bytes=99999999",
  "https://proof.ovh.net/files/10Mb.dat",
  "https://cachefly.cachefly.net/50mb.test",
  "https://cachefly.cachefly.net/100mb.test",
  "https://cachefly.cachefly.net/1mb.test",
  "https://cachefly.cachefly.net/10mb.test",
];
export function AddressInput({
  value,
  onChange,
  kind,
  disabled = false,
}: {
  value: string;
  onChange: (s: string) => void;
  kind: "latency" | "speed";
  disabled?: boolean;
}) {
  const choices = kind === "latency" ? LATENCY_URLS : SPEED_URLS;
  return (
    <div className="address-input">
      <select
        aria-label={kind === "latency" ? "常用真连接检测地址" : "常用测速地址"}
        disabled={disabled}
        value={choices.includes(value) ? value : ""}
        onChange={(e) => {
          if (e.target.value) onChange(e.target.value);
        }}
      >
        <option value="">手动输入</option>
        {choices.map((url, index) => (
          <option key={url} value={url}>
            {new URL(url).hostname} · {index + 1}
          </option>
        ))}
      </select>
      <input
        aria-label={kind === "latency" ? "真连接检测地址" : "测速文件地址"}
        type="url"
        disabled={disabled}
        value={value}
        onChange={(e) => onChange(e.target.value)}
      />
    </div>
  );
}

// Keep the editable text separate from the parsed numeric form value, so
// clearing zero does not immediately write a new visible zero into the field.
export function NumberInput({
  value,
  onChange,
  onFocus,
  onBlur,
  ...props
}: InputHTMLAttributes<HTMLInputElement>) {
  const [draft, setDraft] = useState(String(value ?? ""));
  const editing = useRef(false);
  useEffect(() => {
    if (!editing.current) setDraft(String(value ?? ""));
  }, [value]);
  return (
    <input
      {...props}
      type="number"
      value={draft}
      onFocus={(e) => {
        editing.current = true;
        onFocus?.(e);
      }}
      onChange={(e) => {
        setDraft(e.target.value);
        onChange?.(e);
      }}
      onBlur={(e) => {
        editing.current = false;
        const n = Number(e.target.value);
        setDraft(
          e.target.value === ""
            ? String(value ?? "")
            : Number.isFinite(n)
              ? String(n)
              : String(value ?? ""),
        );
        onBlur?.(e);
      }}
    />
  );
}

export function useStickyState(
  ref: RefObject<HTMLElement | null>,
  key?: unknown,
): boolean {
  const [stuck, setStuck] = useState(false);
  useEffect(() => {
    const el = ref.current;
    const scroller =
      el?.closest<HTMLElement>(".page-scroll[data-scroll-page]") ||
      document.querySelector<HTMLElement>(".page-scroll[data-scroll-page]");
    const target: EventTarget = scroller || window;
    let raf = 0;
    const sync = () => {
      raf = 0;
      const node = ref.current;
      if (!node) {
        setStuck((old) => (old ? false : old));
        return;
      }
      const rect = node.getBoundingClientRect();
      if (!rect.height && !rect.width) {
        setStuck((old) => (old ? false : old));
        return;
      }
      const baseTop = scroller ? scroller.getBoundingClientRect().top : 0;
      const scrollTop = scroller ? scroller.scrollTop : window.scrollY;
      const isStuck = scrollTop > 1 && rect.top <= baseTop + 1;
      setStuck((old) => (old === isStuck ? old : isStuck));
    };
    const onScroll = () => {
      if (!raf) raf = requestAnimationFrame(sync);
    };
    sync();
    target.addEventListener("scroll", onScroll, { passive: true });
    window.addEventListener("resize", onScroll, { passive: true });
    return () => {
      target.removeEventListener("scroll", onScroll);
      window.removeEventListener("resize", onScroll);
      if (raf) cancelAnimationFrame(raf);
    };
  }, [ref, key]);
  return stuck;
}
