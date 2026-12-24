import { useLayoutEffect, useRef, useState } from "react";

export type TableSelection<T> = {
  label: string;
  count: number;
  eligible: number;
  across: boolean;
  summary: boolean;
  members: (row: T) => T[];
  selected: (row: T) => boolean;
  selectPage: (items: T[]) => void;
  selectAll: () => void;
  clear: () => void;
};

// Keep a snapshot of keys, never a live "all" predicate: refreshes must not
// silently add new rows to a pending bulk operation.
export function useRowSelection<T, K>(rows: T[], key: (row: T) => K, options: {
  label?: string;
  rowLabel?: (row: T) => string;
  group?: (row: T) => T[] | undefined;
  selectable?: (row: T) => boolean;
  summary?: boolean;
} = {}) {
  const [keys, setKeys] = useState(new Set<K>());
  const [across, setAcross] = useState(false);
  const members = (row: T) => {
    const group = options.group?.(row) ?? [row];
    return options.selectable ? group.filter(options.selectable) : group;
  };
  const eligible = options.group || options.selectable ? rows.flatMap(members) : rows;
  const selected = (row: T) => keys.has(key(row));
  const chosen = eligible.filter(selected);
  useLayoutEffect(() => {
    // Table may already have cleared this snapshot on a filter or page change.
    // Never restore its surviving keys over that newer selection.
    if (chosen.length !== keys.size) {
      setKeys(current => current === keys ? new Set(chosen.map(key)) : current);
    }
    if (!chosen.length && across) setAcross(false);
  }, [chosen.length, keys.size, across]);

  const setSelected = (next: Set<K>, allPages = false) => {
    setAcross(allPages);
    setKeys(next);
  };
  const toggle = (row: T, checked: boolean) => {
    const items = members(row);
    setKeys(previous => {
      const next = new Set(previous);
      for (const item of items) checked ? next.add(key(item)) : next.delete(key(item));
      return next;
    });
  };
  const selection: TableSelection<T> = {
    label: options.label ?? "记录",
    count: chosen.length,
    eligible: eligible.length,
    across: across && chosen.length > 0,
    summary: options.summary ?? true,
    members, selected,
    selectPage: items => setSelected(new Set(items.map(key))),
    selectAll: () => setSelected(new Set(eligible.map(key)), true),
    clear: () => setSelected(new Set()),
  };
  const column = {
    key: "selected",
    label: "选择",
    selection,
    render: (row: T) => {
      const items = members(row);
      const checked = items.length > 0 && items.every(selected);
      return <input type="checkbox"
        aria-label={options.rowLabel?.(row) ?? "选择 " + String(key(row))}
        disabled={!items.length}
        checked={checked}
        ref={el => { if (el) el.indeterminate = !checked && items.some(selected); }}
        onChange={e => toggle(row, e.target.checked)} />;
    },
  };
  return { chosen, selected: keys, setSelected, toggle, column, scope: selection };
}

export function TableSelectionHeading<T>({ selection, shown, multiple }: {
  selection: TableSelection<T>;
  shown: T[];
  multiple: boolean;
}) {
  const beforeClick = useRef(false);
  const page = shown.flatMap(selection.members);
  const pageCount = page.filter(selection.selected).length;
  const full = page.length > 0 && pageCount === page.length;
  const all = selection.count > 0 && selection.count === selection.eligible;
  const across = multiple && selection.across;
  const stacked = across && all;
  const partial = selection.count > 0 && !stacked && (across || !full);
  const hint = multiple
    ? `单击全选本页（${page.length} 项），双击或 Shift + 空格全选所有页（${selection.eligible} 项），仅限当前筛选结果。再次操作取消。`
    : "全选本页，再次操作取消。";
  const description = `${across ? "跨页" : "本页"}已选 ${selection.count} 项。${hint}`;
  const toggleAll = (clear: boolean) => {
    if (clear) selection.clear();
    else if (multiple) selection.selectAll();
    else selection.selectPage(page);
  };
  return (
    <span className="table-selection-scope" data-scope={stacked ? "all" : partial ? "partial" : full ? "page" : "none"}>
      <input type="checkbox" checked={full && !partial} disabled={!selection.eligible}
        aria-label={"全选本页" + selection.label} title={description}
        aria-description={description} aria-keyshortcuts="Shift+Space"
        ref={el => { if (el) el.indeterminate = partial; }}
        onChange={e => {
          // The first click precedes dblclick. Toggle from its original scope.
          const detail = (e.nativeEvent as MouseEvent).detail;
          if (detail > 0 && detail % 2 === 0) return;
          beforeClick.current = multiple ? stacked : all;
          if (full && !across) selection.clear();
          else selection.selectPage(page);
        }}
        onDoubleClick={() => toggleAll(beforeClick.current)}
        onKeyDown={e => {
          if (e.shiftKey && e.key === " ") {
            e.preventDefault();
            if (!e.repeat) toggleAll(multiple ? stacked : all);
          }
        }}
      />
      {stacked && <span className="table-selection-pages" aria-hidden="true">
        <svg viewBox="204.8 0 819.2 819.2" fill="currentColor">
          <path d="M820.150857 172.982857a34.084571 34.084571 0 0 0-46.592 12.507429L555.227429 563.565714 433.005714 450.925714a34.230857 34.230857 0 0 0-48.274285-1.609143 34.230857 34.230857 0 0 0-1.536 48.274286l156.086857 143.945143a34.304 34.304 0 0 0 48.347428 1.536c4.169143-3.876571 245.028571-423.497143 245.028572-423.497143a34.230857 34.230857 0 0 0-12.507429-46.592z" />
        </svg>
      </span>}
    </span>
  );
}
