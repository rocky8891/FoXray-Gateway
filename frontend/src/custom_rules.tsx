import { SettingInfo } from "./ui";
import { Globe } from "lucide-react";
import { NumberInput } from "./ui";
import { useEffect, useMemo, useRef, useState } from "react";
import { Pagination, usePagination } from "./resource_controls";
import {
  Button,
  Field,
  Modal,
  Confirm,
  Table,
  ErrorLine,
  useResource,
} from "./ui";
import { api, errorMessage, list, timestamp, type Dict } from "./api";
function newSetID() {
  const values = new Uint32Array(4);
  globalThis.crypto.getRandomValues(values);
  return (
    "set_" + Array.from(values, (n) => n.toString(16).padStart(8, "0")).join("")
  );
}
const emptyRules: Dict[] = [];
const freshRule = (): Dict => ({
  name: "",
  enabled: true,
  action: "direct",
  type: "domain",
  targets: [],
  port: "",
  network: "tcp,udp",
});
export function CustomRulesEditor({
  value,
  onChange,
  onSave,
  saveDisabled,
}: {
  value: Dict[];
  onChange: (v: Dict[]) => void;
  onSave: () => void;
  saveDisabled: boolean;
}) {
  const [editing, setEditing] = useState<{ index: number; row: Dict; priority: number } | null>(
      null,
    ),
    [deleting, setDeleting] = useState<number | null>(null),
    [targetsView, setTargetsView] = useState<{
      targets: string[];
      index: number;
      edit?: boolean;
      text?: string;
    } | null>(null);
  const [targetError, setTargetError] = useState("");
  const [query, setQuery] = useState("");
  const [searchStatus, setSearchStatus] = useState("");
  const [search, setSearch] = useState<{ query: string; matches: Record<string, string> }>({ query: "", matches: {} });
  const [selectedRows, setSelectedRows] = useState<Set<Dict>>(new Set());
  const [bulkDelete, setBulkDelete] = useState<Dict[] | null>(null);
  const targetCache = useRef(new Map<string, string[]>());
  const normalizedQuery = query.trim().toLowerCase();
  const targetPage = usePagination(targetsView?.targets ?? [], String(targetsView?.index ?? ""), 100, 100);
  const [position, setPosition] = useState<{
    index: number;
    value: number;
  } | null>(null);
  const loadTargets = async (row: Dict): Promise<string[]> => {
    if (!row.targets_ref)
      return Array.isArray(row.targets) ? (row.targets as string[]) : [];
    const data = await api<Dict>(
      "/api/rulesets/targets?ref=" +
        encodeURIComponent(String(row.targets_ref)),
    );
    if (data.error) throw new Error(String(data.error));
    return (data.items as string[]) || [];
  };
  const editRule = async (index: number, row: Dict) => {
    try {
      const targets = await loadTargets(row);
      const { targets_ref, targets_count, ...rest } = row;
      setEditing({ index, row: { ...rest, targets }, priority: index + 1 });
      setTargetError("");
    } catch (error) {
      setTargetError(errorMessage(error));
    }
  };
  const referenceKey = useMemo(() => [...new Set(value.flatMap(row => row.targets_ref ? [String(row.targets_ref)] : []))].sort().join(","), [value]);
  useEffect(() => {
    if (!normalizedQuery) {
      setSearch({ query: "", matches: {} });
      setSearchStatus("");
      return;
    }
    const refs = referenceKey ? referenceKey.split(",") : [];
    const controller = new AbortController();
    let cursor = 0;
    let incomplete = false;
    const matches: Record<string, string> = {};
    setSearchStatus(refs.length ? "正在搜索规则目标…" : "");
    const timer = window.setTimeout(async () => {
      const worker = async () => {
        while (!controller.signal.aborted && cursor < refs.length) {
          const ref = refs[cursor++];
          try {
            let targets = targetCache.current.get(ref);
            if (!targets) {
              const data = await api<Dict>("/api/rulesets/targets?ref=" + encodeURIComponent(ref), undefined, controller.signal);
              if (!Array.isArray(data.items)) throw new Error("无法读取规则目标");
              targets = data.items as string[];
              targetCache.current.set(ref, targets);
            }
            const match = targets.find(target => target.toLowerCase().includes(normalizedQuery));
            if (match) matches[ref] = match;
          } catch { incomplete = true; }
        }
      };
      await Promise.all(Array.from({ length: Math.min(4, refs.length) }, worker));
      if (!controller.signal.aborted) {
        setSearch({ query: normalizedQuery, matches });
        setSearchStatus(incomplete ? "部分规则目标无法读取，可重新搜索" : "");
      }
    }, 250);
    return () => { window.clearTimeout(timer); controller.abort(); };
  }, [normalizedQuery, referenceKey]);
  const findTarget = (row: Dict) => (Array.isArray(row.targets) ? row.targets as string[] : [])
    .find(target => target.toLowerCase().includes(search.query)) ?? search.matches[String(row.targets_ref ?? "")];
  const filteredRows = value.map((row, index) => ({ row, index })).filter(({ row }) =>
    !search.query || !!findTarget(row) || String(row.targets_preview ?? "").toLowerCase().includes(search.query));
  const visibleSelection = filteredRows.filter(({ row }) => selectedRows.has(row)).map(({ row }) => row);
  const allSelected = filteredRows.length > 0 && visibleSelection.length === filteredRows.length;
  const selectRows = (rows: Dict[], checked: boolean) => {
    setSelectedRows(previous => {
      const next = new Set(previous);
      for (const row of rows) checked ? next.add(row) : next.delete(row);
      return next;
    });
  };
  const applyBulkEnabled = (enabled: boolean) => {
    const selected = new Set(visibleSelection);
    onChange(value.map(row => selected.has(row) ? { ...row, enabled } : row));
    setSelectedRows(new Set());
  };
  const maxPriority = value.length + (editing?.index === -1 ? 1 : 0);
  const validPriority = editing !== null && Number.isInteger(editing.priority) &&
    editing.priority >= 1 && editing.priority <= maxPriority;
  const move = (i: number, step: number) => {
    const rows = [...value];
    [rows[i], rows[i + step]] = [rows[i + step], rows[i]];
    onChange(rows);
  };
  return (
    <div className="rules-table-editor">
      <ErrorLine error={targetError} />
      <div className="toolbar rules-search-toolbar">
        <Button onClick={() => setEditing({ index: -1, row: freshRule(), priority: value.length + 1 })}>
          新增规则
        </Button>
        <Button disabled={!visibleSelection.length} onClick={() => applyBulkEnabled(true)}>启用</Button>
        <Button disabled={!visibleSelection.length} onClick={() => applyBulkEnabled(false)}>停用</Button>
        <Button variant="danger" disabled={!visibleSelection.length} onClick={() => setBulkDelete(visibleSelection)}>删除</Button>
        <input type="search" aria-label="搜索规则目标" placeholder="搜索域名或 IP" value={query} onChange={event => setQuery(event.target.value)} />
        <Button variant="primary" disabled={saveDisabled} onClick={onSave}>保存并应用</Button>
        {searchStatus && <span role="status" className="small muted">{searchStatus}</span>}
      </div>
      <Table
        rows={filteredRows.map(({row}) => row)}
        rowKey={(row) => String(value.indexOf(row))}
        paginationResetKey={search.query}
        keepHeaders
        selectedCount={visibleSelection.length}
        columns={[
          {
            key: "selected",
            label: "选择",
            heading: <input type="checkbox" aria-label="全选当前筛选规则" checked={allSelected}
              disabled={!filteredRows.length}
              ref={input => { if (input) input.indeterminate = !allSelected && visibleSelection.length > 0; }}
              onChange={event => selectRows(filteredRows.map(({ row }) => row), event.target.checked)} />,
            render: (row, i) => <input type="checkbox" aria-label={`选择优先级 ${filteredRows[i].index + 1} 的规则`}
              checked={selectedRows.has(row)} onChange={event => selectRows([row], event.target.checked)} />,
          },
          { key: "priority", label: "优先级", fixedWidth: 88, className: "rule-priority-cell", render: (_, i) => filteredRows[i].index + 1 },
          {
            key: "enabled",
            label: "启用",
            render: (r, i) => (
              <input
                type="checkbox"
                checked={r.enabled !== false}
                onChange={(e) =>
                  onChange(
                    value.map((v, n) =>
                      n === filteredRows[i].index
                        ? { ...v, enabled: e.target.checked }
                        : v,
                    ),
                  )
                }
              />
            ),
          },
          {
            key: "name",
            label: "名称",
            render: (r) => String(r.name || "未命名规则"),
          },
          {
            key: "action",
            label: "动作",
            render: (r) =>
              ({ direct: "直连", proxy: "代理", block: "阻断", warp: "WARP" })[
                String(r.action)
              ] || "直连",
          },
          {
            key: "type",
            label: "类型",
            render: (r) => (r.type === "ip" ? "IP / CIDR" : "域名"),
          },
          {
            key: "targets",
            label: "目标",
            render: (r, i) => (
              <button
                className="rule-target-link"
                type="button"
                onClick={async () => {
                  try {
                    setTargetsView({
                      targets: await loadTargets(r),
                      index: filteredRows[i].index,
                    });
                    setTargetError("");
                  } catch (error) {
                    setTargetError(errorMessage(error));
                  }
                }}
              >
                <Globe size={14} />
                <span>
                  {String(
                    (search.query && findTarget(r)) || (Array.isArray(r.targets) && r.targets[0]) ||
                      r.targets_preview ||
                      "查看目标",
                  )}
                  {Number(
                    r.targets_count || (r.targets as unknown[])?.length || 0,
                  ) > 1
                    ? "…"
                    : ""}
                </span>
              </button>
            ),
          },
          {
            key: "port",
            label: "端口",
            render: (r) => String(r.port || "全部"),
          },
          {
            key: "network",
            label: "协议",
            render: (r) => String(r.network || "tcp,udp").toUpperCase(),
          },
          {
            key: "actions",
            label: "操作",
            render: (r, i) => (
              <div className="actions">
                <Button onClick={() => void editRule(filteredRows[i].index, r)}>
                  编辑
                </Button>
                <Button
                  disabled={filteredRows[i].index === 0}
                  onClick={() => move(filteredRows[i].index, -1)}
                >
                  上移
                </Button>
                <Button
                  disabled={filteredRows[i].index === value.length - 1}
                  onClick={() => move(filteredRows[i].index, 1)}
                >
                  下移
                </Button>
                <Button
                  onClick={() =>
                    setPosition({ index: filteredRows[i].index, value: filteredRows[i].index + 1 })
                  }
                >
                  优先级
                </Button>
                <Button onClick={() => setDeleting(filteredRows[i].index)}>删除</Button>
              </div>
            ),
          },
        ]}
      />
      {position && (
        <Modal title="设置规则优先级" onClose={() => setPosition(null)}>
          <Field label={`规则位置（1～${value.length}，数字越小优先）`}>
            <NumberInput
              min={1}
              max={value.length}
              value={position.value}
              onChange={(e) =>
                setPosition({ ...position, value: Number(e.target.value) })
              }
            />
          </Field>
          <div className="modal-actions"><Button
            variant="primary"
            disabled={
              !Number.isInteger(position.value) ||
              position.value < 1 ||
              position.value > value.length
            }
            onClick={() => {
              const rows = [...value];
              const [row] = rows.splice(position.index, 1);
              rows.splice(position.value - 1, 0, row);
              onChange(rows);
              setPosition(null);
            }}
          >
            保存到草稿
          </Button></div>
        </Modal>
      )}
      {targetsView && (
        <Modal
          title={`IP & 域名 · 共 ${targetsView.targets.length} 个`}
          onClose={() => setTargetsView(null)}
          wide
        >
          {targetsView.edit ? (
            <>
              <textarea
                className="rule-target-editor"
                aria-label="编辑IP与域名"
                rows={14}
                value={targetsView.text}
                onChange={(e) =>
                  setTargetsView({ ...targetsView, text: e.target.value })
                }
              />
              <div className="modal-actions">
                <Button
                  onClick={() =>
                    setTargetsView({
                      ...targetsView,
                      edit: false,
                      text: undefined,
                    })
                  }
                >
                  取消编辑
                </Button>
                <Button
                  variant="primary"
                  onClick={() => {
                    const targets = (targetsView.text || "")
                      .split(/\s+/)
                      .filter(Boolean);
                    if (!targets.length || targets.length > 500) {
                      setTargetError("每条规则须包含1～500个目标");
                      return;
                    }
                    const original = value[targetsView.index];
                    if (!original) {
                      setTargetError("规则已变更，请重新打开");
                      return;
                    }
                    const { targets_ref, targets_count, ...row } = original;
                    onChange(
                      value.map((r, i) =>
                        i === targetsView.index ? { ...row, targets } : r,
                      ),
                    );
                    setTargetsView({
                      ...targetsView,
                      targets,
                      edit: false,
                      text: undefined,
                    });
                    setTargetError("");
                  }}
                >
                  保存到草稿
                </Button>
              </div>
            </>
          ) : (
            <>
              <pre className="rule-target-full">{targetPage.items.join("\n")}</pre>
              <Pagination value={targetPage} />
              <div className="modal-actions">
                <Button onClick={() => setTargetsView({ ...targetsView, edit: true, text: targetsView.targets.join("\n") })}>
                  编辑 IP &amp; 域名
                </Button>
              </div>
            </>
          )}
          <ErrorLine error={targetError} />
        </Modal>
      )}
      {editing && (
        <Modal
          title={editing.index < 0 ? "新增规则" : "编辑规则"}
          onClose={() => setEditing(null)}
          wide
        >
          <div className="form-grid">
            <Field label="名称">
              <input value={String(editing.row.name || "")}
                onChange={event => setEditing({ ...editing, row: { ...editing.row, name: event.target.value } })} />
            </Field>
            <Field label="优先级" info={`可选位置 1～${maxPriority}，数字越小越先匹配。`}>
              <NumberInput min={1} max={maxPriority} value={editing.priority}
                onChange={event => setEditing({ ...editing, priority: Number(event.target.value) })} />
            </Field>
            {["action", "type", "targets", "port", "network"].map(
              (k) => {
                const labels: Record<string, string> = {
                  action: "动作",
                  type: "目标类型",
                  targets: "目标（每行一个）",
                  port: "端口（留空为全部）",
                  network: "传输协议",
                };
                const set = (v: unknown) =>
                  setEditing({ ...editing, row: { ...editing.row, [k]: v } });
                return (
                  <Field label={labels[k]} key={k}>
                    {k === "targets" ? (
                      <textarea
                        rows={5}
                        value={String(
                          editing.row.targets_text ??
                            listText(editing.row[k], "\n"),
                        )}
                        onChange={(e) =>
                          setEditing({
                            ...editing,
                            row: {
                              ...editing.row,
                              targets_text: e.target.value,
                            },
                          })
                        }
                      />
                    ) : k === "action" || k === "type" || k === "network" ? (
                      <select
                        value={String(editing.row[k])}
                        onChange={(e) => set(e.target.value)}
                      >
                        {(k === "action"
                          ? [
                              ["direct", "直连（白名单）"],
                              ["proxy", "代理"],
                              ["warp", "WARP"],
                              ["block", "阻断"],
                            ]
                          : k === "type"
                            ? [
                                ["domain", "域名及子域名"],
                                ["ip", "IP / CIDR"],
                              ]
                            : [
                                ["tcp,udp", "TCP + UDP"],
                                ["tcp", "TCP"],
                                ["udp", "UDP"],
                              ]
                        ).map(([v, l]) => (
                          <option key={v} value={v}>
                            {l}
                          </option>
                        ))}
                      </select>
                    ) : (
                      <input
                        value={String(editing.row[k] || "")}
                        onChange={(e) => set(e.target.value)}
                      />
                    )}
                  </Field>
                );
              },
            )}
          </div>
          <div className="modal-actions">
            <Button onClick={() => setEditing(null)}>取消</Button>
            <Button
              variant="primary"
              disabled={
                !validPriority || !String(
                  editing.row.targets_text ?? listText(editing.row.targets),
                ).trim()
              }
              onClick={() => {
                const { targets_text, ...draft } = editing.row;
                const row = {
                  ...draft,
                  targets: String(targets_text ?? listText(draft.targets, "\n"))
                    .split(/\s+/)
                    .filter(Boolean),
                };
                const rows = [...value];
                if (editing.index >= 0) rows.splice(editing.index, 1);
                rows.splice(editing.priority - 1, 0, row);
                onChange(rows);
                setEditing(null);
              }}
            >
              保存到草稿
            </Button>
          </div>
        </Modal>
      )}
      {bulkDelete && (
        <Confirm title="批量删除规则" danger
          message={`从草稿删除所选的 ${bulkDelete.length} 条规则？保存并应用后生效。`}
          onClose={() => setBulkDelete(null)}
          onConfirm={() => {
            const selected = new Set(bulkDelete);
            onChange(value.filter(row => !selected.has(row)));
            setSelectedRows(new Set());
            setBulkDelete(null);
          }} />
      )}
      {deleting !== null && (
        <Confirm
          title="删除规则"
          message={String(value[deleting]?.name || "未命名规则")}
          onClose={() => setDeleting(null)}
          onConfirm={() => {
            onChange(value.filter((_, i) => i !== deleting));
            setDeleting(null);
          }}
        />
      )}
    </div>
  );
}
function listText(v: unknown, separator = "、") {
  return Array.isArray(v) ? v.join(separator) : "";
}
export function ruleSetPresets(): Dict[] {
  return [
    ["bypass_cn", "大陆白名单"],
    ["gfwlist", "GFWList 分流"],
    ["global", "全局代理"],
  ].map(([id, name]) => ({
    id: "preset_" + id,
    name,
    profile: id,
    predefined: true,
    source:
      id === "global"
        ? ""
        : `https://raw.githubusercontent.com/Loyalsoldier/v2ray-rules-dat/release/${id === "bypass_cn" ? "direct" : "proxy"}-list.txt`,
    source_format: "domain-list",
    auto_update: false,
    interval_hours: 24,
    rules:
      id === "bypass_cn"
        ? [{ ...freshRule(), name: "中国域名直连", targets: ["cn"] }]
        : id === "gfwlist"
          ? [
              {
                ...freshRule(),
                name: "常用境外服务",
                action: "proxy",
                targets: ["google.com", "youtube.com", "github.com"],
              },
            ]
          : [],
  }));
}
export function RuleSetsEditor({
  value,
  active,
  onChange,
  legacy,
  profile,
  saved,
  onSave,
  readOnly,
}: {
  value: Dict[];
  active: string;
  onChange: (sets: Dict[], active: string) => void;
  legacy: Dict[];
  profile: string;
  saved: Dict[];
  onSave: () => void;
  readOnly: boolean;
}) {
  const defaults: Dict[] = [
    {
      id: "current",
      name: "当前规则",
      profile,
      rules: legacy,
      source: "",
      auto_update: false,
      interval_hours: 24,
    },
  ];
  const sets = value.length ? value : defaults,
    activeID = active || String(sets[0]?.id || "current");
  const [selected, setSelected] = useState(""),
    [edit, setEdit] = useState<Dict | null>(null),
    [remove, setRemove] = useState<string | null>(null),
    [updating, setUpdating] = useState<string | null>(null),
    [presets, setPresets] = useState(false);
  const chosen = sets.find((r) => r.id === selected);
  const templates = ruleSetPresets();
  const [updatePending, setUpdatePending] = useState(false);
  const [updateError, setUpdateError] = useState("");
  const [updateMessage, setUpdateMessage] = useState("");
  const latestRules = useRef({ sets, activeID, onChange });
  latestRules.current = { sets, activeID, onChange };
  const updateable = (set: Dict) => !readOnly && !updatePending && Boolean(set.source) && (
    templates.some(template => template.id === set.id && template.source === set.source && template.source_format === set.source_format) ||
    saved.some(existing => existing.id === set.id && existing.source === set.source)
  );
  const openDetails = (id: string) => {
    setUpdateError("");
    setUpdateMessage("");
    setSelected(id);
  };
  const previewUpdate = async (id: string) => {
    const set = sets.find(row => row.id === id);
    if (!set || !updateable(set)) return;
    setUpdatePending(true);
    setUpdateError("");
    setUpdateMessage("");
    try {
      const result = await api<Dict>("/api/rulesets/update-preview", {
        id, source: set.source, source_format: set.source_format, profile: set.profile,
      });
      if (!Array.isArray(result.rules)) throw new Error(String(result.error || "未能读取更新规则"));
      const latest = latestRules.current;
      const current = latest.sets.find(row => row.id === id);
      if (!current || stableJSON(current) !== stableJSON(set)) {
        throw new Error("下载期间规则集已修改，请重新更新。");
      }
      latest.onChange(latest.sets.map(row => row.id === id
        ? { ...row, rules: result.rules, updated: result.updated }
        : row), latest.activeID);
      setUpdateMessage(`已下载 ${result.rules.length} 条规则到草稿，请保存并应用。`);
    } catch (error) {
      setUpdateError(errorMessage(error));
    } finally {
      setUpdatePending(false);
    }
  };
  const savedChosen = saved.find(set => set.id === chosen?.id);
  const change = (id: unknown, k: string, v: unknown) =>
    onChange(
      sets.map((r) => (r.id === id ? { ...r, [k]: v } : r)),
      activeID,
    );
  return (
    <details className="custom-routing settings-section">
      <summary>
        白名单与规则集 · 活动：
        {String(sets.find((r) => r.id === activeID)?.name || "当前规则")}
        <SettingInfo
          label="分流规则使用"
          text={
            <ul>
              <li><strong>匹配顺序：</strong>规则从上到下匹配已接管的 TCP / UDP 流量。VPN、私网、DNS 与入口直连优先排除。</li>
              <li><strong>新增规则集：</strong>可创建空白规则集，也可从内置模板选择大陆白名单、GFWList 或全局代理。已存在的模板只定位查看。</li>
              <li><strong>保存与更新：</strong>
                <ol>
                  <li>修改先保存到草稿，再点击「保存并应用」。</li>
                  <li>规则源可使用公共域名列表或 JSON。预定义规则源由上游项目维护。</li>
                  <li>自动更新会替换该规则集的规则。本地专用规则适合单独保存。</li>
                </ol>
              </li>
            </ul>
          }
        />
      </summary>

      <div className="management-toolbar">
        <Button
          onClick={() =>
            setEdit({
              id: newSetID(),
              name: "自定义规则集",
              profile: "bypass_cn",
              rules: [],
              source: "",
              auto_update: false,
              interval_hours: 24,
            })
          }
        >
          新增规则集
        </Button>
        <Button onClick={() => setPresets(true)}>从内置模板添加</Button>
        <span className="table-width-slot" data-table-width-slot="xray-rule-sets" />
      </div>
      <div className="rule-set-list">
        <Table
          rows={sets}
          columnSizingKey="xray-rule-sets"
          rowKey={(r) => String(r.id)}
          columns={[
            { key: "serial", label: "序号", fixedWidth: 72, render: (_, i) => i + 1 },
            {
              key: "active",
              label: "活动",
              render: (r) => (
                <input
                  type="radio"
                  name="active-rule-set"
                  aria-label={"设为活动规则集 " + r.name}
                  checked={r.id === activeID}
                  onChange={() => onChange(sets, String(r.id))}
                />
              ),
            },
            {
              key: "name",
              label: "规则集",
              render: (r) => (
                <button
                  type="button"
                  className="rule-set-name"
                  title="查看规则明细"
                  onClick={() => setSelected(String(r.id))}
                >
                  {String(r.name)}
                </button>
              ),
            },
            {
              key: "kind",
              label: "类型",
              render: (r) => (r.predefined ? "预定义" : "自定义"),
            },
            {
              key: "count",
              label: "自定义规则数",
              render: (r) => list(r.rules).length,
            },
            {
              key: "mode",
              label: "基础模式",
              render: (r) =>
                ({
                  bypass_cn: "大陆白名单",
                  gfwlist: "GFWList",
                  global: "全局代理",
                })[String(r.profile)] || "大陆白名单",
            },
            {
              key: "auto",
              label: "更新方式",
              render: (r) =>
                r.auto_update ? `${r.interval_hours} 小时自动更新` : "手动更新",
            },
            {
              key: "updated",
              label: "上次更新",
              render: (r) => timestamp(r.updated),
            },
            {
              key: "actions",
              label: "操作",
              render: (r) => (
                <div className="actions">
                  <Button
                    onClick={() => {
                      setSelected(String(r.id));
                    }}
                  >
                    编辑
                  </Button>
                  <Button disabled={!updateable(r)} onClick={() => {
                    openDetails(String(r.id));
                    setUpdating(String(r.id));
                  }}>
                    更新
                  </Button>
                  <Button
                    disabled={r.id === activeID}
                    onClick={() => setRemove(String(r.id))}
                  >
                    删除
                  </Button>
                </div>
              ),
            },
          ]}
        />
      </div>
      {chosen && (
        <Modal
          description={
            <>
              <p>
                基础模式：
                {chosen.profile === "global"
                  ? "全局代理：已接管的公网 TCP/UDP 通过所选节点转发。"
                  : chosen.profile === "gfwlist"
                    ? "GFWList：命中代理域名走代理，直连域名及未匹配流量直连。"
                    : "大陆白名单：已标记为直连的流量优先排除，其余已接管的公网 TCP/UDP 走代理。"}
              </p>
              <p>
                VPN、私网、DNS和节点入口优先排除。下表列出可编辑的自定义优先规则；这些规则先于基础模式匹配，未匹配时使用基础模式。
              </p>
            </>
          }
          title={String(chosen.name) + " · 规则明细"}
          onClose={() => setSelected("")}
          wide
        >
          <div className="rule-set-description">
            <p className="small muted">
              {chosen.source
                ? "规则源：" + String(chosen.source)
                : "本地规则集：手动编辑，无远程规则源。"}{" "}
              ·{" "}
              {chosen.auto_update
                ? String(chosen.interval_hours) + " 小时自动更新"
                : "手动更新"}{" "}
              · 上次更新：{timestamp(chosen.updated)}
            </p>
            <div className="actions">
              <Button onClick={() => setEdit(structuredClone(chosen))}>
                配置规则集
              </Button>
              {Boolean(chosen.source) && <Button disabled={!updateable(chosen)} onClick={() => setUpdating(String(chosen.id))}>
                {updatePending ? "正在更新" : "手动更新"}
              </Button>}
            </div>
          </div>
          <ErrorLine error={updateError} />
          {updateMessage && <p className="small" role="status">{updateMessage}</p>}
          <BuiltinRuleTable
            key={String(chosen.id) + chosen.profile}
            profile={String(chosen.profile)}
          />
          <h4>自定义优先规则（可编辑）</h4>
          <CustomRulesEditor
            key={String(chosen.id)}
            value={Array.isArray(chosen.rules) ? chosen.rules as Dict[] : emptyRules}
            onChange={(v) => change(chosen.id, "rules", v)}
            onSave={onSave}
            saveDisabled={readOnly || updatePending || stableJSON(chosen) === stableJSON(savedChosen)}
          />
        </Modal>
      )}
      {presets && (
        <Modal
          description={
            <>
              <p>选择模板后可查看、编辑规则及更新地址，保存并应用后生效。</p>
            </>
          }
          title="从内置模板添加"
          className="rule-template-dialog"
          wide
          onClose={() => setPresets(false)}
        >
          <Table
            rows={templates}
            paginate={false}
            rowKey={(r) => String(r.id)}
            columns={[
              { key: "name", label: "规则集", render: (r) => String(r.name) },
              {
                key: "description",
                label: "基础行为",
                render: (r) =>
                  r.profile === "global"
                    ? "公网流量代理"
                    : r.profile === "gfwlist"
                      ? "按 GFWList 域名分流"
                      : "直连标记优先排除，其余代理",
              },
              {
                key: "status",
                label: "状态",
                render: r => sets.some(set => set.id === r.id) ? "已添加" : "可添加",
              },
              {
                key: "actions",
                label: "操作",
                width: "110px",
                inlineAction: true,
                render: (r) => {
                  const exists = sets.some(set => set.id === r.id);
                  return (
                    <Button disabled={!exists && readOnly} onClick={() => {
                      if (!exists) onChange([...sets, r], activeID);
                      openDetails(String(r.id));
                      setPresets(false);
                    }}>
                      {exists ? "查看" : "添加"}
                    </Button>
                  );
                },
              },
            ]}
          />
        </Modal>
      )}
      {edit && (
        <Modal title="规则集配置" wide onClose={() => setEdit(null)}>
          <div className="form-grid">
            <Field label="名称">
              <input
                value={String(edit.name)}
                onChange={(e) => setEdit({ ...edit, name: e.target.value })}
              />
            </Field>
            <Field label="基础分流模式">
              <select
                value={String(edit.profile)}
                onChange={(e) => setEdit({ ...edit, profile: e.target.value })}
              >
                <option value="bypass_cn">大陆白名单</option>
                <option value="gfwlist">GFWList</option>
                <option value="global">全局代理</option>
              </select>
            </Field>
            <Field label="规则源 URL" hint="可选">
              <input
                type="url"
                value={String(edit.source || "")}
                onChange={(e) => setEdit({ ...edit, source: e.target.value })}
              />
            </Field>
            <Field label="规则源格式">
              <select
                value={String(edit.source_format || "json")}
                onChange={(e) =>
                  setEdit({ ...edit, source_format: e.target.value })
                }
              >
                <option value="json">JSON规则集</option>
                <option value="domain-list">公共域名列表</option>
              </select>
            </Field>
            <Field label="更新间隔（小时，1～168）">
              <NumberInput
                type="number"
                min={1}
                max={168}
                value={Number(edit.interval_hours || 24)}
                onChange={(e) =>
                  setEdit({ ...edit, interval_hours: Number(e.target.value) })
                }
              />
            </Field>
          </div>
          <label className="check">
            <input
              type="checkbox"
              checked={!!edit.auto_update}
              onChange={(e) =>
                setEdit({ ...edit, auto_update: e.target.checked })
              }
            />
            自动更新规则
          </label>
          <div className="modal-actions">
            <Button onClick={() => setEdit(null)}>取消</Button>
            <Button
              variant="primary"
              disabled={!edit.name}
              onClick={() => {
                onChange(
                  sets.some((r) => r.id === edit.id)
                    ? sets.map((r) => (r.id === edit.id ? edit : r))
                    : [...sets, edit],
                  activeID,
                );
                setSelected(String(edit.id));
                setEdit(null);
              }}
            >
              保存到草稿
            </Button>
          </div>
        </Modal>
      )}
      {remove && (
        <Confirm
          title="删除规则集"
          message="仅删除此规则集；活动规则集不能删除。"
          onClose={() => setRemove(null)}
          onConfirm={() => {
            onChange(
              sets.filter((r) => r.id !== remove),
              activeID,
            );
            setRemove(null);
          }}
        />
      )}
      {updating && (
        <Confirm
          title="更新规则集"
          message="下载并校验规则源，成功后替换此规则集草稿中的规则。点击「保存并应用」后生效。"
          onClose={() => setUpdating(null)}
          onConfirm={() => {
            void previewUpdate(updating);
            setUpdating(null);
          }}
        />
      )}
    </details>
  );
}

function stableJSON(value: unknown): string {
  return JSON.stringify(value);
}

function BuiltinRuleTable({ profile }: { profile: string }) {
  const [open, setOpen] = useState(false),
    [query, setQuery] = useState(""),
    [page, setPage] = useState(1),
    [pageSize, setPageSize] = useState(50);
  return (
    <details
      className="builtin-rules"
      open={open}
      onToggle={(e) => setOpen(e.currentTarget.open)}
    >
      <summary>
        查看基础模式规则（系统规则，只读）
        <SettingInfo
          label="基础分流匹配"
          text={
            <>
              基础模式规则在自定义优先规则之后匹配；VPN、私网、DNS和节点入口优先排除。需要改变某个目标的动作时，在自定义优先规则中添加覆盖。
            </>
          }
        />
      </summary>
      {open && (
        <BuiltinRuleRows
          profile={profile}
          query={query}
          setQuery={(v) => {
            setQuery(v);
            setPage(1);
          }}
          page={page}
          pageSize={pageSize}
          setPage={setPage}
          setPageSize={size => { setPageSize(size ?? 50); setPage(1); }}
        />
      )}
    </details>
  );
}
function BuiltinRuleRows({
  profile,
  query,
  setQuery,
  page,
  pageSize,
  setPage,
  setPageSize,
}: {
  profile: string;
  query: string;
  setQuery: (v: string) => void;
  page: number;
  pageSize: number;
  setPage: (v: number) => void;
  setPageSize: (v: number | null) => void;
}) {
  const [request, setRequest] = useState({ query: query.trim(), page });
  useEffect(() => {
    const next = { query: query.trim(), page };
    if (next.query === request.query) {
      if (next.page !== request.page) setRequest(next);
      return;
    }
    const timer = window.setTimeout(() => setRequest(next), 250);
    return () => window.clearTimeout(timer);
  }, [query, page, request]);
  const offset = (request.page - 1) * pageSize;
  const r = useResource<Dict>(
    `/api/rulesets/builtin?profile=${encodeURIComponent(profile)}&query=${encodeURIComponent(request.query)}&offset=${offset}&limit=${pageSize}`,
    0, true, true,
  );
  const total = Number(r.data?.total || 0);
  const displayedSize = Number(r.data?.limit || pageSize);
  const displayedOffset = Number(r.data?.offset || 0);
  const pageCount = Math.max(1, Math.ceil(total / displayedSize));
  const current = Math.min(Math.floor(displayedOffset / displayedSize) + 1, pageCount);
  return (
    <>
      <div className="toolbar rules-search-toolbar">
        <span className="table-width-slot" data-table-width-slot="builtin-rules" />
        <input type="search" aria-label="搜索基础规则" placeholder="搜索基础规则目标"
          value={query} onChange={event => setQuery(event.target.value)} />
      </div>
      <ErrorLine error={r.error || String(r.data?.error || "")} />
      <div className="builtin-rules-results" data-multipage={pageCount > 1 || undefined} aria-busy={r.loading}>
      <Table columnSizingKey="builtin-rules" paginate={false} keepHeaders
        rows={list(r.data?.items)} rowKey={row => String(row.type) + row.target}
        columns={[
          { key: "type", label: "匹配类型", render: row => String(row.type) },
          { key: "target", label: "目标", render: row => <span className="rules-builtin-target" title={String(row.target)}>{String(row.target)}</span> },
          { key: "action", label: "动作", render: row => row.action === "direct" ? "直连" : "代理" },
        ]}
      />
      </div>
      <Pagination value={{ automatic: false, autoPageSize: undefined, items: [], page: current, pageSize: displayedSize,
        pageCount, start: displayedOffset, end: Math.min(total, displayedOffset + displayedSize), count: total,
        setPage, setPageSize }} />
    </>
  );
}
