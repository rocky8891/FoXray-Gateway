import {
  Children,
  cloneElement,
  createContext,
  isValidElement,
  type InputHTMLAttributes,
  type MouseEvent,
  type ReactElement,
  useContext,
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { createPortal } from "react-dom";
import { Funnel } from "lucide-react";
import { DoneIcon } from "./action_icons";
import { Button } from "./ui";
import { SortIcon } from "./resource_controls";

export function SortDirection({ direction, toggle }: { direction: number; toggle: () => void }) {
  const label = direction < 0 ? "降序" : "升序";
  return (
    <Button onClick={toggle} title={"排序：" + label}>
      <SortIcon size={15} />
      {label}
    </Button>
  );
}

export function MonitorSearchRow({ refresh, children, reset, sort, range }: {
  refresh: ReactNode;
  children: ReactNode;
  reset: ReactNode;
  sort: ReactNode;
  range: ReactNode;
}) {
  return (
    <div className="monitor-search-row">
      <span className="monitor-refresh-control">{refresh}</span>
      {children}
      <div className="actions">
        {reset}
        {sort}
        {range}
      </div>
    </div>
  );
}

export function ResetFilters({
  onClick,
  summary = "",
  active = false,
  selectedCount = 0,
}: {
  onClick: () => void;
  summary?: string;
  active?: boolean;
  selectedCount?: number;
}) {
  const display = [
    selectedCount > 0 && `已选 ${selectedCount} 项`,
    active && summary,
  ]
    .filter(Boolean)
    .join(" · ")
    .replace(
      /(^| · )(状态|归属|分组|协议|接口)：(all|enabled|disabled|active|inactive|managed|external|standalone|subscription)(?= ·|$)/g,
      (_: string, prefix: string, label: string, value: string) =>
        prefix +
        label +
        "：" +
        ({
          all: "全部",
          enabled: "已启用",
          disabled: "已停用",
          active: "活动",
          inactive: "非活动",
          managed: "受管理",
          external: "外部",
          standalone: "独立节点",
          subscription: "订阅节点",
        }[value] || value),
    );
  return (
    <span className="filter-reset">
      <Button
        iconOnly
        ariaLabel="重置所有筛选"
        title={display ? `重置所有筛选\n${display}` : "重置所有筛选"}
        variant="primary"
        highlighted={!!display}
        onClick={onClick}
      >
        <svg
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          strokeWidth="2"
          strokeLinecap="round"
          strokeLinejoin="round"
          width="18"
          height="18"
          aria-hidden="true"
        >
          <path d="M3 11a9 9 0 1 1 2.4 7.2M3 4v7h7" />
        </svg>
      </Button>
    </span>
  );
}

export function SortHeading({
  label,
  direction,
  onClick,
}: {
  label: string;
  direction?: number;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      className="sort-heading"
      aria-label={"按" + label + "排序"}
      onClick={onClick}
    >
      <span>{label}</span>
      <span className="sort-caret" aria-hidden="true">
        <svg viewBox="0 0 12 7" className={direction === 1 ? "active" : ""}>
          <path d="M6 0 12 7H0Z" />
        </svg>
        <svg viewBox="0 0 12 7" className={direction === -1 ? "active" : ""}>
          <path d="M0 0H12L6 7Z" />
        </svg>
      </span>
    </button>
  );
}
type ListFilterContextValue = {
  register: (commit: () => void, reset: () => void) => () => void;
  commitAndClose: (focus?: boolean) => void;
};
const ListFilterContext = createContext<ListFilterContextValue | null>(null);

export function FilterInput({
  value,
  onCommit,
  onKeyDown,
  ...rest
}: Omit<InputHTMLAttributes<HTMLInputElement>, "value" | "onChange"> & {
  value: string;
  onCommit: (next: string) => void;
}) {
  const ctx = useContext(ListFilterContext);
  const [draft, setDraft] = useState(value);
  const draftRef = useRef(draft);
  draftRef.current = draft;
  const valueRef = useRef(value);
  valueRef.current = value;
  const onCommitRef = useRef(onCommit);
  onCommitRef.current = onCommit;
  useEffect(() => {
    setDraft(value);
  }, [value]);
  useEffect(() => {
    if (!ctx) return;
    return ctx.register(
      () => {
        if (draftRef.current !== valueRef.current) {
          onCommitRef.current(draftRef.current);
        }
      },
      () => {
        draftRef.current = "";
        setDraft("");
      },
    );
  }, [ctx]);
  return (
    <input
      {...rest}
      value={draft}
      onChange={(e) => setDraft(e.target.value)}
      onKeyDown={(e) => {
        onKeyDown?.(e);
        if (e.defaultPrevented) return;
        if (e.key === "Enter" && !e.nativeEvent.isComposing) {
          e.preventDefault();
          e.stopPropagation();
          if (ctx) {
            ctx.commitAndClose(true);
          } else if (draftRef.current !== valueRef.current) {
            onCommitRef.current(draftRef.current);
          }
        }
      }}
    />
  );
}

export function ListFilter({
  label,
  children,
  active = false,
  icon,
  column = false,
}: {
  label: string;
  children: ReactNode;
  active?: boolean;
  icon?: ReactNode;
  column?: boolean;
}) {
  const [open, setOpen] = useState(false),
    [position, setPosition] = useState({ top: 0, left: 0 });
  const anchor = useRef<HTMLButtonElement>(null),
    popup = useRef<HTMLDivElement>(null),
    committers = useRef(new Set<() => void>()),
    resetters = useRef(new Set<() => void>()),
    id = useId();
  const parts = Children.toArray(children);
  const isAction = (child: ReactNode) =>
    isValidElement(child) &&
    typeof (child as ReactElement<{ onClick?: unknown }>).props.onClick ===
      "function";
  const close = (focus = false, commit = true) => {
    if (commit) {
      for (const fn of committers.current) fn();
    }
    setOpen(false);
    if (focus) anchor.current?.focus();
  };
  const closeRef = useRef(close);
  closeRef.current = close;
  const filterCtx = useMemo<ListFilterContextValue>(
    () => ({
      register: (commit, reset) => {
        committers.current.add(commit);
        resetters.current.add(reset);
        return () => {
          committers.current.delete(commit);
          resetters.current.delete(reset);
        };
      },
      commitAndClose: (focus = true) => closeRef.current(focus, true),
    }),
    [],
  );
  useLayoutEffect(() => {
    if (!open) return;
    const place = () => {
      const a = anchor.current?.getBoundingClientRect(),
        p = popup.current;
      if (!a || !p) return;
        if (a.bottom < 0 || a.top > innerHeight) {
          closeRef.current(false, true);
          return;
        }
      setPosition({
        left: Math.max(
          8,
          Math.min(a.right - p.offsetWidth, innerWidth - p.offsetWidth - 8),
        ),
        top: Math.max(
          8,
          Math.min(a.bottom + 6, innerHeight - p.offsetHeight - 8),
        ),
      });
    };
    place();
    const resizeObserver = new ResizeObserver(place);
    if (popup.current) resizeObserver.observe(popup.current);
    const control = popup.current?.querySelector<HTMLElement>(".filter-fields input:not(:disabled), .filter-fields select:not(:disabled), .filter-fields button:not(:disabled)");
    control?.focus({ preventScroll: true });
    if (control instanceof HTMLSelectElement && !control.multiple && control.size <= 1) {
      control.dispatchEvent(new Event("foxray:open-select", { bubbles: true }));
    }
    const outside = (e: PointerEvent) => {
      if (
        !popup.current?.contains(e.target as Node) &&
        !anchor.current?.contains(e.target as Node)
      )
        closeRef.current(false, true);
    };
    addEventListener("resize", place);
    addEventListener("scroll", place, true);
    document.addEventListener("pointerdown", outside);
    return () => {
      resizeObserver.disconnect();
      removeEventListener("resize", place);
      removeEventListener("scroll", place, true);
      document.removeEventListener("pointerdown", outside);
    };
  }, [open]);
  useLayoutEffect(() => {
    if (!open) return;
    // Controlled selects can change through Reset without emitting a DOM change event.
    popup.current?.querySelectorAll(".filter-fields select").forEach(select => {
      select.dispatchEvent(new Event("foxray:refresh-filter-select", { bubbles: true }));
    });
  });
  return (
    <span className={"list-filter-control" + (column ? " column-filter" : "")}>
      <button
        ref={anchor}
        type="button"
        className={"button ghost list-tool-button" + (active ? " active" : "")}
        aria-label={label}
        title={label}
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-controls={open ? id : undefined}
        onClick={() => (open ? close(false, true) : setOpen(true))}
      >
        {icon || <Funnel size={column ? 13 : 16} />}
      </button>
      {open &&
        createPortal(
          <ListFilterContext.Provider value={filterCtx}>
            <div
              ref={popup}
              id={id}
              role="dialog"
              aria-label={label}
              className="list-filter-popup"
              style={position}
              onBlur={(e) => {
                if (
                  e.relatedTarget &&
                  !e.currentTarget.contains(e.relatedTarget as Node) &&
                  e.relatedTarget !== anchor.current
                )
                  close(false, true);
              }}
              onKeyDown={(e) => {
                if (e.key === "Escape") {
                  e.preventDefault();
                  e.stopPropagation();
                  close(true, false);
                }
              }}
            >
              <div className="filter-fields">
                {parts.filter((child) => !isAction(child))}
              </div>
              <div className="filter-actions">
                {parts.filter(isAction).map((child) => {
                  const el = child as ReactElement<{
                    onClick?: (e: MouseEvent) => void;
                  }>;
                  const orig = el.props.onClick;
                  return cloneElement(el, {
                    onClick: (e: MouseEvent) => {
                      for (const fn of resetters.current) fn();
                      orig?.(e);
                    },
                  });
                })}
                <button
                  type="button"
                  className="button secondary filter-done"
                  onClick={() => close(true, true)}
                >
                  <DoneIcon size={18} /> 完成
                </button>
              </div>
            </div>
          </ListFilterContext.Provider>,
          anchor.current?.closest("dialog") || document.body,
        )}
    </span>
  );
}

export function CompactFilters({
  children,
  label,
  active = false,
  actions,
  before,
  reset,
}: {
  children: ReactNode;
  label: string;
  active?: boolean;
  actions?: ReactNode;
  before?: ReactNode;
  reset?: ReactNode;
}) {
  const parts = Children.toArray(children).filter(
    (child) => typeof child !== "string" || child.trim(),
  );
  return (
    <div className="management-toolbar">
      {before}
      <div className="management-query-tools">
        {parts[0]}
        {parts.length > 1 && (
          <ListFilter label={label} active={active}>
            {parts.slice(1)}
          </ListFilter>
        )}
        {reset}
      </div>
      {actions && <div className="actions">{actions}</div>}
    </div>
  );
}
