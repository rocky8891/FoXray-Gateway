import { useDraftGuard, useDrafts, locate } from "./drafts";
import { batchConfiguration } from "./config_sync";
import { SettingInfo } from "./ui";
import { createPortal } from "react-dom";
import { SlidersHorizontal } from "lucide-react";
import {
  createContext,
  useContext,
  useEffect,
  useRef,
  useState,
  useCallback,
  useId,
  type ReactNode,
} from "react";
import { Button } from "./ui";
type Entry = {
  title: string;
  save: () => Promise<boolean>;
  node: HTMLElement | null;
  discard?: () => void;
  defaults?: () => void;
  disabled?: boolean;
  dirty?: boolean;
};
const Registry = createContext<
  ((key: string, entry: Entry | null) => void) | null
>(null);
export function SettingsSavePanel({
  children, hint, feedback, className = "", label = "配置与同步",
}: {
  children: ReactNode;
  hint?: string;
  feedback?: ReactNode;
  className?: string;
  label?: string;
}) {
  return <div className={"save-all-footer " + className} role="region" aria-label={label}>
    <div className="save-panel-heading">
      <h2 className="metric-heading tone-green">
        <SlidersHorizontal size={20} />
        配置与同步
        <SettingInfo label="配置与同步" text={"卡片上的「保存并应用」只提交该卡片。「全部保存并应用」提交本页修改，独立保存的设置除外。恢复默认和放弃保存只修改草稿。" + (hint ?? "")} />
      </h2>
    </div>
    {hint && <span className="save-panel-hint" role="status" title={hint}>{hint}</span>}
    <div className="actions">{children}</div>
    {feedback && <div className="save-panel-feedback">{feedback}</div>}
  </div>;
}
export function SettingsSaveProvider({
  children,
  expected = 0,
  inline = false,
}: {
  children: ReactNode | ((footer: ReactNode) => ReactNode);
  expected?: number;
  inline?: boolean;
}) {
  const parentRegister = useContext(Registry);
  const entries = useRef(new Map<string, Entry>()),
    [count, setCount] = useState(0),
    [blockedCount, setBlockedCount] = useState(0),
    [dirtyCount, setDirtyCount] = useState(0),
    [busy, setBusy] = useState(false),
    [message, setMessage] = useState("");
  const register = useCallback((key: string, entry: Entry | null) => {
    parentRegister?.(key, entry);
    if (entry) entries.current.set(key, entry);
    else entries.current.delete(key);
    setCount(entries.current.size);
    setDirtyCount(
      [...entries.current.values()].filter((item) => item.dirty).length,
    );
    setBlockedCount(
      [...entries.current.values()].filter((item) => item.dirty && item.disabled).length,
    );
  }, [parentRegister]);
  const drafts = useDrafts();
  const independent = drafts.filter(item => item.separate);
  const changed = [...entries.current.values()].filter(item => item.dirty);
  const [failed, setFailed] = useState<Entry>();
  const pending = useRef(false);
  useEffect(()=>{
    if (!dirtyCount && !busy) setFailed(undefined);
  },[dirtyCount,busy]);
  const controls = (
    <>
          <Button
            disabled={busy}
            onClick={() => {
              for (const item of entries.current.values()) item.defaults?.();
              setMessage("已恢复本页默认草稿；保存并应用后生效");
            }}
          >
            {inline ? "恢复默认" : "全部恢复默认"}
          </Button>
          <Button
            disabled={busy}
            onClick={() => {
              for (const item of entries.current.values()) item.dirty && item.discard?.();
              setMessage("已放弃本页待保存的修改");
            }}
          >
            放弃保存
          </Button>
          <Button
            variant="primary"
            highlighted={dirtyCount > 0}
            disabled={busy || !dirtyCount || count < expected || blockedCount > 0}
            onClick={() => {
              if(pending.current)return;
              pending.current=true;
              setBusy(true);
              setFailed(undefined);
              void (async () => {
                const queue = changed.slice().sort((a,b) => a.node && b.node && (a.node.compareDocumentPosition(b.node) & Node.DOCUMENT_POSITION_PRECEDING) ? 1 : -1);
                let done = 0;
                try {
                  await batchConfiguration(async () => {
                    for (const item of queue) {
                      setMessage("正在提交 " + item.title);
                      if (!await item.save()) throw new Error();
                      done++;
                    }
                  });
                  setMessage("已提交 " + done + " 项，异步应用结果见任务中心");
                } catch {
                  setFailed(queue[done]);
                  setMessage("已提交 " + done + " 项、失败 1 项、未提交 " + (queue.length-done-1) + " 项。修正后可重试");
                } finally {
                  pending.current=false;
                  setBusy(false);
                }
              })();
            }}
          >
            {failed && dirtyCount ? "重试未保存项" : inline ? "保存并应用" : "全部保存并应用"}
          </Button>
    </>
  );
  const feedback = <>
    {!inline && dirtyCount > 0 && <span className="small">待保存 {dirtyCount} 项 · {changed.map(item=>item.title).join("、")}</span>}
    {!inline && independent.length > 0 && <span className="small"> 独立保存，批量操作不处理 · {independent.map(item=>item.title).join("、")}</span>}
    {message && <span role="status" className="small muted"> {message}</span>}
    {failed && changed.some(item=>item.title===failed.title) && <button className="link-button" type="button" onClick={()=>locate(failed.node)}>定位失败项 · {failed.title}</button>}
  </>;
  const footer = count > 1 && (inline || !parentRegister) && (
    inline ? <div className="save-card-footer save-group-footer">{feedback}{controls}</div>
      : <SettingsSavePanel feedback={feedback}>{controls}</SettingsSavePanel>
  );
  return (
    <Registry.Provider value={register}>
      {typeof children === "function" ? children(footer) : <>{children}{footer}</>}
    </Registry.Provider>
  );
}
export function SaveCard({
  title,
  save,
  disabled = false,
  dirty = false,
  defaults,
  discard,
  duplicateTarget,
  localActionsEnabled = false,
  saveLabel = "保存并应用",
  defaultsLabel = "恢复默认",
  showActions = true,
}: {
  title: string;
  duplicateTarget?: HTMLElement | null;
  localActionsEnabled?: boolean;
  saveLabel?: string;
  defaultsLabel?: string;
  showActions?: boolean;
  save: () => Promise<boolean>;
  disabled?: boolean;
  dirty?: boolean;
  defaults?: () => void;
  discard?: () => void;
}) {
  const element = useRef<HTMLDivElement>(null);
  const register = useContext(Registry),
    id = useId(),
    latest = useRef(save),
    blocked = useRef(disabled),
    [busy, setBusy] = useState(false);
  useDraftGuard(title, dirty, !register, element);
  const reset = useRef(discard);
  const defaultRef = useRef(defaults);
  defaultRef.current = defaults;
  reset.current = discard;
  latest.current = save;
  blocked.current = disabled;
  const inFlight = useRef(false);
  const perform = useCallback(async () => {
    if (blocked.current || inFlight.current) return false;
    inFlight.current = true;
    setBusy(true);
    try {
      return await latest.current();
    } finally {
      inFlight.current = false;
      setBusy(false);
    }
  }, []);
  useEffect(() => {
    register?.(id, {
      title,
      save: perform,
      node: element.current,
      discard: () => reset.current?.(),
      defaults: () => defaultRef.current?.(),
      disabled: disabled || busy,
      dirty,
    });
    return () => register?.(id, null);
  }, [register, id, title, perform, disabled, busy, dirty]);
  const controls = (duplicate = false) => (
    <div className="save-card-footer" ref={duplicate ? undefined : element}>
      {!register && <span className="small muted scope-label">独立保存</span>}
      <Button
        disabled={(disabled && !localActionsEnabled) || busy || !defaults}
        onClick={() => defaults?.()}
      >
        {defaultsLabel}
      </Button>
      <Button
        disabled={(disabled && !localActionsEnabled) || busy || !discard}
        onClick={() => discard?.()}
      >
        放弃保存
      </Button>
      <Button
        variant="primary"
        highlighted={dirty}
        disabled={disabled || busy || !dirty}
        onClick={() => void perform()}
      >
        {saveLabel}
      </Button>
    </div>
  );
  return (
    <>
      {showActions ? controls() : <div ref={element} hidden />}
      {showActions && duplicateTarget && createPortal(controls(true), duplicateTarget)}
    </>
  );
}

export function hasChanges(draft: unknown, saved: unknown): boolean {
  if (draft == null) return false;
  if (Array.isArray(draft))
    return (
      !Array.isArray(saved) ||
      draft.length !== saved.length ||
      draft.some(
        (v, i) => hasChanges(v, saved[i]) || (v == null && saved[i] != null),
      )
    );
  if (typeof draft === "object")
    return Object.entries(draft).some(
      ([k, v]) =>
        hasChanges(v, (saved as Record<string, unknown> | null)?.[k]) ||
        (v == null && (saved as Record<string, unknown> | null)?.[k] != null),
    );
  return draft !== saved;
}
