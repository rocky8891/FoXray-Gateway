import { useCallback, useEffect, useState } from "react";
import type { Operation, Task } from "./api";
import { Button } from "./ui";
import { loadReadCutoffs, loadReadState, markLogsRead, markResultsRead, readEventName, type LogReadScope } from "./read_store";

export function ReadAllIcon() {
  return <svg width="18" height="18" viewBox="0 0 1024 1024" fill="currentColor" aria-hidden="true" data-icon="ReadAllIcon">
    <path d="M956.8 353.6c-11.2-12.8-25.6-22.4-40-30.4l-1.6 1.6L638.4 83.2c-35.2-32-83.2-51.2-134.4-51.2-54.4 0-100.8 17.6-137.6 51.2l-257.6 240C62.4 345.6 32 390.4 32 440v420.8c0 72 64 131.2 140.8 131.2h678.4c78.4 0 140.8-59.2 140.8-131.2V440c0-32-12.8-62.4-35.2-86.4zM675.2 624l244.8-228.8c9.6 12.8 14.4 28.8 14.4 44.8v427.2L675.2 624zM406.4 121.6c25.6-24 60.8-36.8 96-36.8s70.4 12.8 96 36.8l276.8 241.6-278.4 259.2c-51.2 48-136 48-188.8 0L137.6 369.6 406.4 121.6zM92.8 881.6c-1.6-6.4-3.2-14.4-3.2-22.4V440c0-11.2 3.2-24 8-33.6l252.8 235.2-257.6 240z m80 57.6c-17.6 0-33.6-4.8-48-14.4l265.6-248c32 22.4 70.4 33.6 110.4 33.6 49.6 0 96-17.6 132.8-49.6l275.2 256c-16 14.4-35.2 22.4-59.2 22.4H172.8z" />
  </svg>;
}

export function MarkAllReadButton({ disabled, onClick }: { disabled: boolean; onClick: () => void }) {
  return <Button disabled={disabled} onClick={onClick} title="将当前日志范围内截至最新显示记录的日志标为已读">
    <ReadAllIcon />全部标为已读
  </Button>;
}

export const switchReadKeys = (row: { time?: unknown; target?: unknown; ui_action?: unknown }) =>
  ["switch:" + String(row.time) + ":" + String(row.target), ...(row.ui_action ? ["ui:" + String(row.ui_action)] : [])];

export const taskReadKeys = (task: Pick<Task, "id" | "log_id" | "ui_action">) =>
  ["task:" + task.id, ...(task.log_id ? ["log:" + task.log_id] : []), ...(task.ui_action ? ["ui:" + task.ui_action] : [])];
export const logReadKeys = (row: Pick<Operation, "id" | "details">) =>
  ["log:" + row.id, ...(row.details?.job_id ? ["task:" + String(row.details.job_id)] : []), ...(row.details?.ui_action ? ["ui:" + String(row.details.ui_action)] : [])];
export function useReadState() {
  const [read, setRead] = useState(loadReadState);
  const [cutoffs, setCutoffs] = useState(loadReadCutoffs);
  useEffect(() => {
    const sync = () => {
      setRead(loadReadState());
      setCutoffs(loadReadCutoffs());
    };
    window.addEventListener(readEventName, sync);
    window.addEventListener("storage", sync);
    return () => { window.removeEventListener(readEventName, sync); window.removeEventListener("storage", sync); };
  }, []);
  const markRead = useCallback((keys: string[]) => {
    if (!keys.length) return;
    markResultsRead(keys);
    setRead(loadReadState());
  }, []);
  const markAllLogsRead = <T,>(rows: readonly T[], scopeOf: (row: T) => LogReadScope, timeOf: (row: T) => unknown, keysOf: (row: T) => string[]) => {
    const groups: Partial<Record<LogReadScope, number>> = {};
    for (const row of rows) {
      const scope = scopeOf(row);
      const time = Number(timeOf(row));
      if (Number.isFinite(time) && time > (groups[scope] || 0)) groups[scope] = time;
    }
    markLogsRead(groups, rows.flatMap(keysOf));
  };
  const isRead = (keys: string[]) => keys.some(key => read.has(key));
  const isLogRead = (scope: LogReadScope, time: unknown, keys: string[]) =>
    (Number(time) > 0 && Number(time) <= (cutoffs[scope] || 0)) || isRead(keys);
  return { isRead, isLogRead, markRead, markAllLogsRead };
}
export function ReadBadge({ read }: { read: boolean }) {
  return <span className={"read-badge " + (read ? "is-read" : "is-unread")}>
    {!read && <span aria-hidden="true">●</span>}{read ? "已读" : "未读"}
  </span>;
}
