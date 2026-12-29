import { useCallback, useEffect, useState } from "react";
import { api, errorMessage, type Operation, type Task } from "./api";
import { Button, Confirm, ErrorLine } from "./ui";
import { acceptReadCutoffs, loadReadCutoffs, loadReadState, markLogsRead, markResultsRead, readEventName, type LogReadScope } from "./read_store";

type Groups = Partial<Record<LogReadScope, number>>;
type ReadState = { groups: Groups };
const readPath = "/api/logs/read-state";
const migrationKey = "foxray.logs.read-migrated.v1";
let syncPromise: Promise<void> | undefined;
let migrated = false;
let failure = "";
let saving = false;
const pendingKeys = new Set<string>();
let pendingGroups: Groups = {};
const confirmed = new Set<string>();
const notify = () => window.dispatchEvent(new Event(readEventName));

function syncServerReadState() {
  if (syncPromise) return syncPromise;
  syncPromise = (async () => {
    const server = await api<ReadState>(readPath);
    acceptReadCutoffs(server.groups);
    if (!migrated) {
      let imported = false;
      try { imported = localStorage.getItem(migrationKey) === "done"; } catch { /* Retry safely next session. */ }
      if (!imported) {
        const keys = [...loadReadState()].filter(key => !key.startsWith("ui:"));
        const groups = loadReadCutoffs();
        if (keys.length || Object.keys(groups).length) {
          const result = await api<ReadState>(readPath, { keys, groups });
          keys.forEach(key => confirmed.add(key));
          acceptReadCutoffs(result.groups);
        }
        try { localStorage.setItem(migrationKey, "done"); } catch { /* Imports are idempotent. */ }
      }
      migrated = true;
    }
  })().finally(() => { syncPromise = undefined; });
  return syncPromise;
}

async function flushReadState() {
  if (saving || (!pendingKeys.size && !Object.keys(pendingGroups).length)) return;
  saving = true;
  failure = "";
  notify();
  try {
    await syncServerReadState();
    while (pendingKeys.size || Object.keys(pendingGroups).length) {
      const keys = [...pendingKeys].slice(0, 10000);
      const groups = { ...pendingGroups };
      const result = await api<ReadState>(readPath, { groups, keys: keys.filter(key => key.startsWith("log:")) });
      keys.forEach(key => { pendingKeys.delete(key); confirmed.add(key); });
      for (const scope of Object.keys(groups) as LogReadScope[]) {
        if ((pendingGroups[scope] || 0) <= (groups[scope] || 0)) delete pendingGroups[scope];
      }
      acceptReadCutoffs(result.groups);
      markLogsRead(result.groups, keys);
      notify();
    }
  } catch (error) {
    failure = "日志已读状态未保存到服务器：" + errorMessage(error);
  } finally {
    saving = false;
    notify();
  }
}

function saveReadState(keys: string[], groups: Groups = {}) {
  // Task/UI acknowledgements without a completed log remain browser-local.
  const logs = keys.filter(key => key.startsWith("log:"));
  if (!logs.length && !Object.keys(groups).length) {
    markResultsRead(keys);
    return;
  }
  if (keys.every(key => confirmed.has(key)) && !Object.keys(groups).length) return;
  keys.forEach(key => pendingKeys.add(key));
  for (const scope of Object.keys(groups) as LogReadScope[]) pendingGroups[scope] = Math.max(pendingGroups[scope] || 0, groups[scope] || 0);
  void flushReadState();
}

export function LogReadFeedback() {
  const { readError, saving } = useReadState();
  if (!readError) return null;
  return <div className="log-read-feedback"><ErrorLine error={readError} /><Button disabled={saving} onClick={() => {
    if (pendingKeys.size || Object.keys(pendingGroups).length) void flushReadState();
    else void syncServerReadState().then(() => { failure = ""; notify(); }).catch(error => { failure = "日志已读状态同步失败：" + errorMessage(error); notify(); });
  }}>重试</Button></div>;
}

export function ReadAllIcon() {
  return <svg width="18" height="18" viewBox="0 0 1024 1024" fill="currentColor" aria-hidden="true" data-icon="ReadAllIcon">
    <path d="M956.8 353.6c-11.2-12.8-25.6-22.4-40-30.4l-1.6 1.6L638.4 83.2c-35.2-32-83.2-51.2-134.4-51.2-54.4 0-100.8 17.6-137.6 51.2l-257.6 240C62.4 345.6 32 390.4 32 440v420.8c0 72 64 131.2 140.8 131.2h678.4c78.4 0 140.8-59.2 140.8-131.2V440c0-32-12.8-62.4-35.2-86.4zM675.2 624l244.8-228.8c9.6 12.8 14.4 28.8 14.4 44.8v427.2L675.2 624zM406.4 121.6c25.6-24 60.8-36.8 96-36.8s70.4 12.8 96 36.8l276.8 241.6-278.4 259.2c-51.2 48-136 48-188.8 0L137.6 369.6 406.4 121.6zM92.8 881.6c-1.6-6.4-3.2-14.4-3.2-22.4V440c0-11.2 3.2-24 8-33.6l252.8 235.2-257.6 240z m80 57.6c-17.6 0-33.6-4.8-48-14.4l265.6-248c32 22.4 70.4 33.6 110.4 33.6 49.6 0 96-17.6 132.8-49.6l275.2 256c-16 14.4-35.2 22.4-59.2 22.4H172.8z" />
  </svg>;
}

export function MarkAllReadButton({disabled,filtered,count,onMatch,canMatch,onClick,cutoff}:{
  disabled:boolean;filtered:boolean;count:number;onMatch:()=>void;canMatch:boolean;onClick:()=>void;cutoff:number;
}) {
  const [pending,setPending] = useState<{scope:string; mark:()=>void}>();
  const scope = "将该分类截至 " + new Date(cutoff*1000).toLocaleString() + " 的全部记录标为已读，包含未加载记录。同一环境共享。";
  return <>
    {filtered && <Button disabled={disabled||!canMatch} onClick={onMatch} title="只处理已加载且匹配的记录">标记筛选结果已读（{count}）</Button>}
    <Button disabled={disabled} onClick={()=>setPending({scope,mark:onClick})} title={scope}>
      <ReadAllIcon />标记该分类全部已读
    </Button>
    {pending && <Confirm title="标记该分类全部已读？" confirmLabel="全部标为已读"
      message={pending.scope} onClose={()=>setPending(undefined)}
      onConfirm={()=>{setPending(undefined);if(!disabled)pending.mark()}} />}
  </>;
}

// A UI action can create several independent records. Only the exact
// persisted log identity acknowledges a result; local notices have no log.
export const switchReadKeys = (row: { id?: unknown; time?: unknown; target?: unknown }) =>
  row.id ? ["log:" + String(row.id)] : ["switch:" + String(row.time) + ":" + String(row.target)];
export const taskReadKeys = (task: Pick<Task, "id" | "log_id">) =>
  task.log_id ? ["log:" + task.log_id] : ["task:" + task.id];
export const logReadKeys = (row: Pick<Operation, "id">) => ["log:" + row.id];
export function useReadState(enabled = true) {
  const [read, setRead] = useState(loadReadState);
  const [cutoffs, setCutoffs] = useState(loadReadCutoffs);
  const [status, setStatus] = useState({ readError: failure, saving });
  useEffect(() => {
    if (!enabled) return;
    const sync = () => {
      setRead(loadReadState());
      setCutoffs(loadReadCutoffs());
      setStatus({ readError: failure, saving });
    };
    sync();
    void syncServerReadState().catch(error => { failure = "日志已读状态同步失败：" + errorMessage(error); notify(); });
    window.addEventListener(readEventName, sync);
    window.addEventListener("storage", sync);
    return () => { window.removeEventListener(readEventName, sync); window.removeEventListener("storage", sync); };
  }, [enabled]);
  const markRead = useCallback((keys: string[]) => {
    if (!keys.length) return;
    saveReadState(keys);
  }, []);
  const markAllLogsRead = <T,>(rows: readonly T[], scopeOf: (row: T) => LogReadScope, timeOf: (row: T) => unknown, keysOf: (row: T) => string[]) => {
    const groups: Partial<Record<LogReadScope, number>> = {};
    for (const row of rows) {
      const scope = scopeOf(row);
      const time = Number(timeOf(row));
      if (Number.isFinite(time) && time > (groups[scope] || 0)) groups[scope] = time;
    }
    saveReadState(rows.flatMap(keysOf), groups);
  };
  const isRead = (keys: string[], serverRead?: boolean) =>
    serverRead === true || keys.some(key => confirmed.has(key) || (serverRead === undefined && read.has(key)));
  const isLogRead = (scope: LogReadScope, time: unknown, keys: string[], serverRead?: boolean) =>
    (Number(time) > 0 && Number(time) <= (cutoffs[scope] || 0)) || isRead(keys, serverRead);
  return { isRead, isLogRead, markRead, markAllLogsRead, ...status };
}
export function ReadBadge({ read }: { read: boolean }) {
  return <span className={"read-badge " + (read ? "is-read" : "is-unread")}>
    {!read && <span aria-hidden="true">●</span>}{read ? "已读" : "未读"}
  </span>;
}
