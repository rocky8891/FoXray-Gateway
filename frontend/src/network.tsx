import { WireGuardProtectionDialog } from "./wireguard_protection_dialog";
import { observeConfigurationPlans } from "./config_sync";
import { MultiSelect } from "./multi_select";
import { remainingPlanSeconds } from "./network_display";
import { AdaptiveSearch } from "./adaptive_search";
import { ResetFilters } from "./list_controls";
import { ExportButton, useRowSelection } from "./resource_controls";
import { FilterInput, ListFilter, SortHeading } from "./list_controls";
import { SelectionActions } from "./selection_actions";
import { NetworkBatchDialog } from "./network_batch_dialog";
import { SettingInfo } from "./ui";
import { NumberInput } from "./ui";
import { ActionMenu } from "./action_menu";
import { formatCapacity } from "./host";
import { useEffect, useMemo, useState, useRef } from "react";
import {
  AlertTriangle,
  ArrowRight,
  Eye,
  EyeOff,
  ShieldCheck,
  Plus,
  RefreshCw,
  Search,
} from "lucide-react";
import {
  api,
  errorMessage,
  list,
  record,
  text,
  timestamp,
  type Dict,
  type NetSnapshot,
  type Plan,
} from "./api";
import {
  Button,
  ErrorLine,
  Field,
  JsonDetails,
  Modal,
  PageHeader,
  Panel,
  Table,
  useResource,
  type Column,
} from "./ui";
import type { Act } from "./nodes";
export type NetworkKind = "wireguard" | "routes" | "rules" | "firewall";
const names: Record<NetworkKind, string> = {
  wireguard: "接口管理",
  routes: "路由",
  rules: "策略路由",
  firewall: "防火墙管理",
};
const descriptions: Record<NetworkKind, string> = {
  wireguard: "独立管理多个 VPN 接口",
  routes: "查看 IPv4 / IPv6 路由 · 管理 FoXray 创建的持久路由",
  rules: "按优先级查看策略路由 · 保护代理和 VPN 专用规则",
  firewall: "识别 firewalld 与 nftables 规则来源 · 变更采用预览与自动回退",
};
function peerStatus(peer: Dict) {
  if (peer.disabled) return "已停用";
  return String(record(peer.health).status || (Number(peer.handshake) > 0 ? "握手成功" : "未握手"));
}
function peerTone(status: string) {
  switch (status) {
    case "已启用": case "握手成功": case "已握手": case "隧道正常": case "目标可达":
      return "accent";
    case "未握手": case "无法探测":
      return "metric-orange";
    case "隧道不可达": case "目标不可达":
      return "poor";
    default:
      return "muted";
  }
}

export function NetworkPage({
  kind,
  act,
}: {
  kind: NetworkKind;
  act: Act;
}) {
  const { data, error, refresh } = useResource<NetSnapshot>(
    "/api/network/" + kind,
    10000,
  );
  const [form, setForm] = useState<Dict | null>(null),
    [operation, setOperation] = useState("add"),
    [allowProtected, setAllowProtected] = useState(false),
    [plan, setPlan] = useState<Plan | null>(null),
    [failure, setFailure] = useState(""),
    [details, setDetails] = useState<unknown>(null),
    [protectionRows, setProtectionRows] = useState<Dict[] | null>(null),
    [peerDetails, setPeerDetails] = useState<{ name: string; key: string; label: string } | null>(null),
    [query, setQuery] = useState(""),
    [family, setFamily] = useState("4"),
    [section, setSection] = useState("managed");
  const originalWireGuardForm = useRef<Dict | null>(null);
  const peerEditDraft = useRef<{ form: Dict; original: Dict; allowProtected: boolean } | null>(null);
  const resumePeerEditor = () => {
    const draft = peerEditDraft.current;
    peerEditDraft.current = null;
    setPlan(null);
    setFailure("");
    setForm(draft?.form ?? null);
    if (draft) {
      originalWireGuardForm.current = draft.original;
      setOperation("replace");
      setAllowProtected(draft.allowProtected);
    }
  };
  const onlyWireGuardRemarkChanged = (() => {
    const original = originalWireGuardForm.current;
    if (kind !== "wireguard" || operation !== "replace" || !form || !original) return false;
    const { remark, ...config } = form;
    const { remark: originalRemark, ...originalConfig } = original;
    return String(remark ?? "").trim() !== String(originalRemark ?? "").trim()
      && JSON.stringify(config) === JSON.stringify(originalConfig);
  })();
  useEffect(() => {
    peerEditDraft.current = null;
    setForm(null);
    setPlan(null);
    setDetails(null);
    setProtectionRows(null);
    setFailure("");
    setQuery("");
    setColumnFilters({});
    setFilterState("all");
  }, [kind]);
  const begin = (op: string, item: Dict) => {
    originalWireGuardForm.current = kind === "wireguard" && op === "replace" ? item : null;
    setOperation(op);
    setForm(item);
    setAllowProtected(false);
    setFailure("");
  };
  const preview = async (op: string, item: Dict, allow = false) => {
    try {
      const result = await api<Plan>("/api/network/plan", {
        kind,
        operation: op,
        item,
        allow_protected: allow,
      });
      setPlan(result);
      setForm(null);
      setFailure("");
    } catch (e) {
      setFailure(errorMessage(e));
    }
  };
  const [columnFilters, setColumnFilters] = useState<Record<string,string>>({});
  const setColumnFilter = (key:string,value:string) => setColumnFilters(previous=>({...previous,[key]:value}));
  const roleLabel = (row:Dict) => record(row.network).role === "server" ? "服务端" : record(row.network).role === "client" ? "客户端" : "未设置角色";
  const interfaceAddresses = (row:Dict):string[] => {
    const current=list(row.addresses).flatMap(address=>list(address.addr_info).map(ip=>String(ip.local||"")+"/"+String(ip.prefixlen??"")));
    return current.length?current:Array.isArray(row.configured_addresses)?row.configured_addresses.map(String):[];
  };
  const filterText = (row:Dict,key:string):string => {
    const peers=list(row.peers);
    switch(key){
      case "name":return [row.name,row.remark].filter(Boolean).join(" ");
      case "addresses":return interfaceAddresses(row).join(" ");
      case "port":return String(row.listen_port??"");
      case "endpoint":return peers.map(peer=>peer.endpoint&&peer.endpoint!=="(none)"?String(peer.endpoint):"未配置／等待对端").join(" ");
      case "peer_addresses":return peers.map(peer=>Array.isArray(peer.allowed_ips)?peer.allowed_ips.join(" "):String(peer.allowed_ips||"")).join(" ");
      case "peers":return peers.map(peer=>[record(peer.health).tunnel,peerStatus(peer)].filter(Boolean).join(" ")).join(" ");
      default:return "";
    }
  };
  const matchesColumnFilters = (row:Dict) => Object.entries(columnFilters).every(([key,value])=>{
    if(!value||kind!=="wireguard")return true;
    if(key==="role")return (String(record(row.network).role||"unset"))===value;
    if(key==="protection")return Boolean(row.protected)===(value==="on");
    if(key==="autostart")return Boolean(record(row.service).autostart)===(value==="on");
    if(key==="peerPresence")return (list(row.peers).length>0)===(value==="present");
    return filterText(row,key).toLowerCase().includes(value.trim().toLowerCase());
  });
  const hasColumnFilters=kind==="wireguard"&&Object.values(columnFilters).some(Boolean);
  const [filterState, setFilterState] = useState("all"),
    [sort, setSort] = useState({ key: "name", direction: 1 }),
    [bulk, setBulk] = useState<{ operation: string; rows: Dict[] } | null>(
      null,
    );
  const sourceRows =
    kind === "wireguard"
      ? data?.items || []
      : section === "managed"
        ? data?.managed || []
        : family === "4"
          ? data?.ipv4 || []
          : data?.ipv6 || [];
  const rows = sourceRows
    .filter(
      (row) =>
        JSON.stringify(row).toLowerCase().includes(query.toLowerCase()) &&
        (filterState === "all" || !!row.active === (filterState === "active")) && matchesColumnFilters(row),
    )
    .sort(
      (a, b) =>
        String(
          (sort.key === "state"
            ? a.active
            : sort.key === "autostart"
              ? record(a.service).autostart
              : sort.key === "port"
                ? a.listen_port
                : sort.key === "peers"
                  ? list(a.peers).length
                  : a[sort.key]) ?? "",
        ).localeCompare(
          String(
            (sort.key === "state"
              ? b.active
              : sort.key === "autostart"
                ? record(b.service).autostart
                : sort.key === "port"
                  ? b.listen_port
                  : sort.key === "peers"
                    ? list(b.peers).length
                    : b[sort.key]) ?? "",
          ),
          undefined,
          { numeric: true },
        ) * sort.direction,
    );
  const selection = useRowSelection(rows, (r) =>
    String(r.id || r.name || JSON.stringify(r)),
  );
  const editInterface = async (row: Dict) => {
    try {
      const profile = await api<Dict>(
        "/api/network/wireguard/profile?name=" +
          encodeURIComponent(String(row.name)),
      );
      begin("replace", {
        ...profile,
        addresses: Array.isArray(profile.addresses)
          ? profile.addresses.join(", ")
          : "",
        dns: Array.isArray(profile.dns) ? profile.dns.join(", ") : "",
      });
    } catch (e) {
      setFailure(errorMessage(e));
    }
  };

  const add = () =>
    begin(
      "add",
      kind === "wireguard"
        ? {
            name: "",
            remark: "",
            addresses: "",
            dns: "",
            listen_port: 0,
            mtu: 1420,
            table: "auto",
            network: {
              role: "client",
              route_mode: "auto",
              snat: false,
              lan_interface: "",
              lan_sources: [],
              routes: [],
              advertised_routes: [],
            },
            peers: [],
          }
        : kind === "routes"
          ? {
              family: Number(family),
              dst: "",
              gateway: "",
              dev: "",
              table: 254,
              metric: 0,
            }
          : kind === "rules"
            ? {
                family: Number(family),
                priority: 2000,
                from: "",
                to: "",
                fwmark: "",
                table: 2000,
              }
            : { zone: "public", protocol: "tcp", port: 8080 },
    );
  const interfaceStateControl = (
    <Field label="状态">
      <select
        value={filterState}
        onChange={(e) => setFilterState(e.target.value)}
      >
        <option value="all">全部状态</option>
        <option value="active">已启动</option>
        <option value="inactive">已停止</option>
      </select>
    </Field>
  );
  const baseColumns: Column<Dict>[] = [
    { key: "serial", label: "序号", render: (_, i) => i + 1 },
  ];
  let columns: Column<Dict>[] = baseColumns;
  if (kind === "wireguard")
    columns = [
      ...baseColumns,
      {
        key: "name",
        label: "接口",
        render: (r) => (
          <>
            <button
              type="button"
              className="resource-name"
              onClick={() => void editInterface(r)}
            >
              {text(r.name)}
            </button>
            {!!r.remark && <small className="wg-interface-remark" title={String(r.remark)}>{String(r.remark)}</small>}
            {r.protected && <small className="accent wg-protection-label">受保护</small>}
          </>
        ),
      },
      {
        key: "state",
        fitContent: true,
        label: "状态",
        render: (r) => (
          <>
            <strong>{text(record(r.service).name || `wg-quick@${r.name}`)}</strong>
            <small>{r.configured ? "wg-quick 配置已就绪" : "未配置 wg-quick"}</small>
            <small className={r.active ? "accent" : "muted"}>
              {roleLabel(r)} · {r.active ? "已启动" : "已停止"}
            </small>
          </>
        ),
      },
      {
        key: "autostart",
        fitContent: true,
        label: "开机自启",
        render: (r) => (
          <span
            className={record(r.service).autostart ? "accent" : "metric-orange"}
          >
            {record(r.service).autostart ? "已开启" : "已关闭"}
          </span>
        ),
      },
      { key: "addresses", label: "接口 IP", fitContent: true, render: (r) => {
        const addresses = interfaceAddresses(r);
        return addresses.length ? addresses.map(ip=><div key={ip}>{ip}</div>) : "—";
      } },
      { key: "port", label: "监听端口", fitContent: true, render: (r) => text(r.listen_port) },
      { key: "endpoint", label: "Endpoint", render: r => list(r.peers).map((p,i)=><div key={i}><small>Peer {i+1}</small>{p.endpoint && p.endpoint!=="(none)" ? String(p.endpoint) : "未配置／等待对端"}</div>) },
      { key: "peer_addresses", label: "AllowedIPs", render: r => list(r.peers).map((p,i)=><div key={i}><small>Peer {i+1}{p.disabled ? " · 已停用" : ""}</small>{(Array.isArray(p.allowed_ips) ? p.allowed_ips.map(String) : String(p.allowed_ips||"").split(/[\s,]+/)).filter(Boolean).map(ip=><div key={ip}>{ip}</div>)}</div>) },
      {
        key: "peers",
        label: "Peer / 隧道状态",
        render: (r) => {
          const peers = list(r.peers);
          const healthy = peers.filter(peer => ["隧道正常", "目标可达"].includes(peerStatus(peer))).length;
          const disconnected = peers.filter(peer => ["隧道不可达", "目标不可达"].includes(peerStatus(peer))).length;
          return <>
            <small>{peers.length} 个 Peer{healthy > 0 && ` · ${healthy} 正常`}{disconnected > 0 && ` · ${disconnected} 不可达`}</small>
            {peers.map((peer, index) => {
              const health = record(peer.health);
              const status = peerStatus(peer);
              const label = [`Peer ${index + 1}`, health.tunnel, status].filter(Boolean).join(" · ");
              return <div className="wg-peer-status-entry" key={String(peer.public_key || index)}>
                <button type="button" className={`wg-peer-status-line ${peerTone(status)}`}
                  onClick={() => setPeerDetails({ name: String(r.name), key: String(peer.public_key), label })}>
                  {label}
                </button>
                <div className="wg-peer-status-times">
                  {record(peer.probe).enabled === true
                    ? <span>最近探测 {timestamp(health.last_probe)}</span>
                    : <span>最近握手 {timestamp(peer.handshake)}</span>}
                </div>
              </div>;
            })}
          </>;
        },
      },
      {
        key: "transfer",
        label: "累计接收 / 发送",
        render: (r) =>
          list(r.peers).map((p, i) => {
            const values = Array.isArray(p.transfer)
              ? p.transfer
              : String(p.transfer ?? "")
                  .trim()
                  .split(/\s+/);
            const receive =
              values[0] !== "" &&
              values[0] != null &&
              Number.isFinite(Number(values[0]))
                ? Number(values[0])
                : null;
            const send =
              values[1] !== "" &&
              values[1] != null &&
              Number.isFinite(Number(values[1]))
                ? Number(values[1])
                : null;
            return (
              <div key={i} className="wireguard-transfer">
                <span>
                  接收 {receive == null ? "—" : formatCapacity(receive)}
                </span>
                <span>发送 {send == null ? "—" : formatCapacity(send)}</span>
              </div>
            );
          }),
      },
      {
        key: "actions",
        label: "操作",
        render: (r) => (
          <ActionMenu
            label={String(r.name)}
            items={[
              { label: "详情", onClick: () => setDetails(r) },
              { label: "编辑", disabled: !r.configured, onClick: () => void editInterface(r) },
              {
                label: r.active ? "停止" : "启动",
                title: "只操作此接口",
                onClick: () =>
                  begin(r.active ? "stop" : "start", { name: r.name }),
              },
              {
                label: record(r.service).autostart ? "关闭自启" : "开启自启",
                onClick: () =>
                  begin(record(r.service).autostart ? "disable" : "enable", {
                    name: r.name,
                  }),
              },
              { label: "接口保护", onClick: () => setProtectionRows([r]) },
              { label: "管理 Peer", disabled: !r.configured, onClick: () => begin("peers", r) },
              {
                label: "删除",
                disabled: !!r.active,
                onClick: () => begin("delete", { name: r.name }),
              },
            ]}
          />
        ),
      },
    ];
  if (kind === "routes")
    columns = [
      ...baseColumns,
      {
        key: "family",
        label: "地址族",
        render: (r) => "IPv" + text(r.family || family),
      },
      {
        key: "dst",
        label: "目标网段",
        render: (r) => <strong>{text(r.dst || "default")}</strong>,
      },
      { key: "via", label: "下一跳", render: (r) => text(r.gateway) },
      { key: "dev", label: "出口接口", render: (r) => text(r.dev) },
      { key: "table", label: "路由表", render: (r) => text(r.table || "main") },
      { key: "metric", label: "Metric", render: (r) => text(r.metric || 0) },
      {
        key: "owner",
        label: "来源",
        render: (r) =>
          section === "managed"
            ? "FoXray"
            : text(r.protocol || "内核 / 外部服务"),
      },
      {
        key: "actions",
        label: "操作",
        render: (r) =>
          section === "managed" ? (
            <div className="actions">
              <Button onClick={() => begin("replace", r)}>编辑</Button>
              <Button variant="danger" onClick={() => preview("delete", r)}>
                删除
              </Button>
            </div>
          ) : (
            <Button onClick={() => setDetails(r)}>查看详情</Button>
          ),
      },
    ];
  if (kind === "rules")
    columns = [
      ...baseColumns,
      {
        key: "priority",
        label: "优先级",
        render: (r) => <strong>{text(r.priority)}</strong>,
      },
      {
        key: "from",
        label: "来源",
        render: (r) => text(r.from || r.src || "all"),
      },
      { key: "to", label: "目标", render: (r) => text(r.to || r.dst || "all") },
      { key: "mark", label: "fwmark", render: (r) => text(r.fwmark) },
      { key: "table", label: "路由表", render: (r) => text(r.table) },
      {
        key: "owner",
        label: "来源",
        render: (r) =>
          section === "managed"
            ? "FoXray"
            : Number(r.priority) >= 16060 && Number(r.priority) <= 16100
              ? "代理 / VPN 保留"
              : "内核 / 外部服务",
      },
      {
        key: "actions",
        label: "操作",
        render: (r) =>
          section === "managed" ? (
            <div className="actions">
              <Button onClick={() => begin("replace", r)}>编辑</Button>
              <Button variant="danger" onClick={() => preview("delete", r)}>
                删除
              </Button>
            </div>
          ) : (
            <Button onClick={() => setDetails(r)}>查看详情</Button>
          ),
      },
    ];
  if (kind === "firewall")
    columns = [
      ...baseColumns,
      { key: "zone", label: "区域", render: (r) => text(r.zone) },
      { key: "protocol", label: "协议", render: (r) => text(r.protocol) },
      { key: "port", label: "放行端口", render: (r) => text(r.port) },
      { key: "owner", label: "归属", render: () => "FoXray · firewalld" },
      {
        key: "actions",
        label: "操作",
        render: (r) => (
          <Button variant="danger" onClick={() => preview("delete", r)}>
            删除
          </Button>
        ),
      },
    ];
  columns = [
    selection.column,
    ...columns.map((c) =>
      c.label === "操作" || c.label === "序号"
        ? c
        : {
            ...c,
            heading: (
              <span className="table-heading-tools">
                <SortHeading
                  label={c.label}
                  direction={sort.key === c.key ? sort.direction : undefined}
                  onClick={() =>
                    setSort({
                      key: c.key,
                      direction: sort.key === c.key ? -sort.direction : 1,
                    })
                  }
                />

                {(c.key === "state" || (kind === "wireguard" && ["name","autostart","addresses","port","endpoint","peer_addresses","peers"].includes(c.key))) && (()=>{
                  const keys=c.key==="name"?["name","protection"]:c.key==="state"?["role"]:c.key==="peers"?["peers","peerPresence"]:[c.key];
                  const selectFilter=(key:string,label:string,choices:[string,string][]) => <Field key={key} label={label}><select aria-label={label} value={columnFilters[key]||""} onChange={event=>setColumnFilter(key,event.target.value)}><option value="">全部</option>{choices.map(([value,text])=><option key={value} value={value}>{text}</option>)}</select></Field>;
                  return <ListFilter label={c.key==="state"?"接口状态筛选":c.label+"筛选"} column active={(c.key==="state"&&filterState!=="all")||keys.some(key=>!!columnFilters[key])}>
                    {c.key==="state"&&interfaceStateControl}
                    {kind==="wireguard"&&c.key==="state"&&selectFilter("role","接口角色",[["server","服务端"],["client","客户端"],["unset","未设置角色"]])}
                    {c.key==="autostart"?selectFilter("autostart","开机自启",[["on","已开启"],["off","已关闭"]]):c.key!=="state"&&<Field label={c.label}><FilterInput aria-label={c.label+"筛选内容"} placeholder={c.key==="peers"?"输入对端地址或状态文字":"输入关键词（回车或点完成）"} value={columnFilters[c.key]||""} onCommit={v=>setColumnFilter(c.key,v)}/></Field>}
                    {c.key==="name"&&selectFilter("protection","接口保护",[["on","受保护"],["off","未保护"]])}
                    {c.key==="peers"&&selectFilter("peerPresence","Peer 配置",[["present","有 Peer"],["empty","无 Peer"]])}
                    <Button onClick={()=>{if(c.key==="state")setFilterState("all");setColumnFilters(previous=>{const next={...previous};keys.forEach(key=>delete next[key]);return next;});}}>重置</Button>
                  </ListFilter>;
                })()}
              </span>
            ),
          },
    ),
  ];
  return (
    <>
      <Panel className="network-management management-panel">
        <PageHeader
          title={names[kind]}
          description={
            <>
              {descriptions[kind]}
              {kind === "wireguard" && <ul>
                <li><strong>接口服务：</strong>每个接口对应 <code>wg-quick@接口名</code>，可分别启动、停止和设置开机自启。</li>
                <li><strong>操作方式：</strong><ul>
                  <li>启动、停止立即改变选中接口的运行状态。</li>
                  <li>开启、关闭自启只修改开机启动设置。</li>
                  <li>批量启停、自启和删除逐项生成预览；核对后才执行。</li>
                </ul></li>
                <li><strong>接口保护：</strong>标为「受保护」的接口，修改或启停时需要额外确认。可在「操作 → 接口保护」中独立开启或关闭，保存保护状态不会启停接口。</li>
                <li><strong>用途备注：</strong>在「操作 → 编辑」中修改。</li>
                <li><strong>接口角色：</strong>在「操作 → 编辑 → 角色、路由与 LAN 转发」中设置。修改角色不会取消接口保护。</li>
                <li><strong>编辑与删除：</strong>在行操作菜单中处理。备注修改不重启接口；运行中修改地址、路由等配置可能重启该接口，影响范围以变更预览为准。</li>
              </ul>}
              {kind !== "wireguard" && (
                <p>
                  系统和其他组件的现有规则保留原归属；新增规则只由 FoXray
                  管理，不清空其他表或全局 reload。
                </p>
              )}
            </>
          }
        />
        <ErrorLine error={error || failure} />
        {kind !== "wireguard" && kind !== "firewall" && (
          <div className="toolbar">
            <div className="subtabs">
              {[
                ["managed", "FoXray 管理"],
                ["all", "全部系统规则（只读）"],
              ].map(([id, label]) => (
                <button
                  key={id}
                  aria-selected={section === id}
                  onClick={() => setSection(id)}
                >
                  {label}
                </button>
              ))}
            </div>
            <Field label="地址族">
              <select
                value={family}
                onChange={(e) => setFamily(e.target.value)}
              >
                <option value="4">IPv4</option>
                <option value="6">IPv6</option>
              </select>
            </Field>
          </div>
        )}
        <div className="management-toolbar">
          <Button onClick={() => void refresh()}>
            <RefreshCw size={15} /> 刷新
          </Button>
          <Button onClick={add}><Plus size={15} /> 添加</Button>

          {kind === "wireguard" ? (
            <>
              <Button
                disabled={
                  !selection.chosen.length || selection.chosen.length > 50
                }
                onClick={() =>
                  setBulk({ operation: "start", rows: selection.chosen })
                }
              >
                启动
              </Button>
              <Button
                disabled={
                  !selection.chosen.length || selection.chosen.length > 50
                }
                onClick={() =>
                  setBulk({ operation: "stop", rows: selection.chosen })
                }
              >
                停止
              </Button>
              <ActionMenu
                label="所选接口"
                triggerLabel="批量操作"
                items={[
                  {label:"接口保护",disabled:!selection.chosen.length||selection.chosen.length>50,onClick:()=>setProtectionRows(selection.chosen)},
                  ...[
                    ["enable", "开启自启"],
                    ["disable", "关闭自启"],
                    ["delete", "删除"],
                  ].map(([operation, label]) => ({
                    label,
                    disabled:!selection.chosen.length || selection.chosen.length > 50,
                    onClick: () => setBulk({ operation, rows: selection.chosen }),
                  })),
                ]}
              />
            </>
          ) : (
            <SelectionActions
              count={selection.chosen.length}
              content={
                selection.chosen.length === 1
                  ? columns
                      .find((c) => c.label === "操作")
                      ?.render(selection.chosen[0], 0)
                  : null
              }
            />
          )}

          <div className="management-query-tools">
            <AdaptiveSearch tableWidthKey={"network-" + kind}>
              <Search size={16} />
              <input
                placeholder={kind === "wireguard" ? "查询接口或服务单元" : "查询接口、网段、路由表或规则"}
                value={query}
                onChange={(e) => setQuery(e.target.value)}
              />{" "}
            </AdaptiveSearch>
          </div>
          <ResetFilters
            active={query !== "" || filterState !== "all" || hasColumnFilters}
            selectedCount={selection.chosen.length}
            summary={[
              query && `搜索：${query}`,
              filterState !== "all" && `状态：${filterState === "active" ? "已启动" : "已停止"}`,
              hasColumnFilters && "已应用列筛选",
              `${rows.length} 项`,
            ]
              .filter(Boolean)
              .join(" · ")}
            onClick={() => {
              selection.setSelected(new Set());
              setQuery("");
              setFilterState("all");
              setColumnFilters({});
            }}
          />
          <ExportButton
            name={names[kind]}
            rows={selection.chosen.length ? selection.chosen : rows}
          />
        </div>

        {bulk && (
          <NetworkBatchDialog
            kind={kind}
            operation={bulk.operation}
            rows={bulk.rows}
            act={act}
            onClose={() => setBulk(null)}
          />
        )}

        {kind === "firewall" && (
          <div className="firewall-summary">
            <p>
              <ShieldCheck size={16} /> firewalld：
              {text(record(data?.firewalld).state)}
            </p>
            <pre>{text(data?.zones)}</pre>
            <Button onClick={() => setDetails(data?.ruleset)}>
              查看全部 nftables 表与规则（只读）
            </Button>
          </div>
        )}
        <Table
          keepHeaders
          columnSizingKey={"network-" + kind}
          paginationResetKey={JSON.stringify([kind, section, family, filterState, query, columnFilters, sort])}
          rows={rows}
          total={sourceRows.length}
          selectedCount={selection.chosen.length}
          columns={columns}
          rowKey={(r) => String(r.id || r.name || JSON.stringify(r))}
        />
      </Panel>
      {protectionRows && <WireGuardProtectionDialog rows={protectionRows} act={act} onClose={()=>setProtectionRows(null)} onSaved={async()=>{await refresh();}}/>}
      {peerDetails && <WireGuardPeerStatusDetail
        name={peerDetails.name}
        label={peerDetails.label}
        peer={list(list(data?.items).find(row => row.name === peerDetails.name)?.peers).find(candidate => candidate.public_key === peerDetails.key)}
        onClose={() => setPeerDetails(null)}
      />}
      {form && operation === "peers" && (
        <WireGuardPeerManager
          name={String(form.name)}
          peers={list(form.peers)}
          onClose={() => setForm(null)}
          onToggle={peer => begin(peer.disabled ? "peer-enable" : "peer-disable", { name: form.name, public_key: peer.public_key })}
        />
      )}
      {form && operation !== "peers" && (
        <Modal
          description={
            kind === "wireguard" ? (
              <ul>
                <li><strong>密钥保护：</strong>私钥仅保存在服务器，不通过查询接口返回，也不写入操作日志。</li>
                <li><strong>接口配置：</strong>修改运行中接口的地址、路由等配置可能重启该接口；先检查变更预览。</li>
                <li><strong>独立操作：</strong>单独启停 Peer 不重启整个接口；只修改备注也不重启接口。</li>
              </ul>
            ) : undefined
          }
          title={
            names[kind] +
            " · " +
            ({
              add: "新增",
              remark: "编辑备注",
              replace: "编辑",
              delete: "删除",
              start: "启动",
              stop: "停止",
              restart: "重启",
              enable: "开启自启",
              disable: "关闭自启",
              "peer-enable": "启用 Peer",
              "peer-disable": "停用 Peer",
            }[operation] || operation)
          }
          onClose={resumePeerEditor}
          wide
        >
          <NetworkForm
            kind={kind}
            operation={operation}
            value={form}
            onChange={setForm}
            onTogglePeer={kind === "wireguard" && operation === "replace" ? peer => {
              const original = originalWireGuardForm.current;
              const saved = list(original?.peers).find(item => item.public_key === peer.public_key);
              if (!original || !saved) return;
              peerEditDraft.current = { form, original, allowProtected };
              begin(saved.disabled ? "peer-enable" : "peer-disable", { name: original.name, public_key: saved.public_key });
            } : undefined}
            savedPeers={list(originalWireGuardForm.current?.peers)}
          />
          {operation !== "remark" && !onlyWireGuardRemarkChanged && ((kind === "wireguard" && (list(data?.items).some(row=>row.name===form.name&&row.protected===true) || form.new_name === "wg-home" || ["add","replace"].includes(operation))) ||
            operation === "delete" ||
            (kind === "routes" && form.dst === "default") ||
            (kind === "rules" && Number(form.priority) < 16070)) && (
            <label className="check risk">
              <input
                type="checkbox"
                checked={allowProtected}
                onChange={(e) => setAllowProtected(e.target.checked)}
              />
              {kind === "wireguard" && !list(data?.items).some(row=>row.name===form.name&&row.protected===true)
                ? "我了解本次配置变更可能影响该接口承载的连接，确认继续"
                : "我了解本次操作可能影响该接口或路由承载的连接；允许本次修改受保护对象"}
            </label>
          )}
          <ErrorLine error={failure} />
          <div className="modal-actions">
            <Button onClick={resumePeerEditor}>取消</Button>
            <Button
              variant="primary"
              disabled={
                kind === "wireguard" && operation === "add" && !form.key_id
              }
              onClick={() => {
                if (onlyWireGuardRemarkChanged) {
                  void preview("remark", { name: form.name, remark: form.remark });
                  return;
                }
                let item = { ...form };
                if (
                  kind === "wireguard" &&
                  (operation === "add" || operation === "replace")
                )
                  item = {
                    ...item,
                    addresses: String(item.addresses || "")
                      .split(/[\n,]+/)
                      .map((s) => s.trim())
                      .filter(Boolean),
                    dns: String(item.dns || "")
                      .split(/[\n,]+/)
                      .map((s) => s.trim())
                      .filter(Boolean),
                  };
                void preview(operation, item, allowProtected);
              }}
            >
              生成变更预览 <ArrowRight size={15} />
            </Button>
          </div>
        </Modal>
      )}
      {plan && (
        <Modal title="网络变更预览" onClose={resumePeerEditor} wide>
          <h3>{plan.summary}</h3>
          {plan.warnings.map((v, i) => (
            <p className="hint" key={i}>
              <AlertTriangle size={15} />
              {v}
            </p>
          ))}
          <pre className="command-preview">{plan.preview.join("\n")}</pre>
          <p>应用后需要在 120 秒内确认网络正常，否则自动恢复本次修改。</p>
          {peerEditDraft.current && <p className="hint">应用只处理此 Peer 并关闭编辑器，其他未保存修改会丢弃。取消可返回原草稿。</p>}
          <div className="modal-actions">
            <Button onClick={resumePeerEditor}>取消</Button>
            <Button
              variant="primary"
              disabled={plan.preview_only === true}
              onClick={() => {
                const id = plan.id;
                setPlan(null);
                void act("/api/network/apply", { id }).then(ok => {
                  if (!ok && peerEditDraft.current) resumePeerEditor();
                  else peerEditDraft.current = null;
                  return refresh();
                });
              }}
            >
              应用本次变更
            </Button>
          </div>
        </Modal>
      )}
      {details != null && (
        <Modal
          title="规则与状态详情"
          copyText={JSON.stringify(details, null, 2)}
          onClose={() => setDetails(null)}
          wide
        >
          <JsonDetails data={details} />
        </Modal>
      )}
    </>
  );
}
function WireGuardPeerManager({ name, peers, onClose, onToggle }: {
  name: string;
  peers: Dict[];
  onClose: () => void;
  onToggle: (peer: Dict) => void;
}) {
  return (
    <Modal title={name + " · Peer 管理"} onClose={onClose} wide>
      <p className="hint">单独启停 Peer，保留配置；不停止接口或其他 Peer。已停止的接口仅保存状态，下次启动时生效。</p>
      {!peers.length && <p className="muted">此接口尚未配置 Peer。</p>}
      {peers.map((peer, i) => (
        <section className="peer-card" key={String(peer.public_key)}>
          <strong>Peer {i + 1} · <span className={peer.disabled ? "muted" : "accent"}>{peer.disabled ? "已停用" : "已启用"}</span></strong>
          <p>AllowedIPs：{Array.isArray(peer.allowed_ips) ? peer.allowed_ips.join(", ") : String(peer.allowed_ips || "—")}</p>
          <p>Endpoint：{String(peer.endpoint || "未配置／等待对端")}</p>
          {peer.configured === false && <p className="hint">仅运行时存在，尚未写入此接口配置，暂不支持保存启停状态。</p>}
          <Button size="regular" variant={peer.disabled ? "primary" : "danger"} disabled={peer.configured === false} onClick={() => onToggle(peer)}>
            {peer.disabled ? "启用此 Peer" : "停用此 Peer"}
          </Button>
        </section>
      ))}
    </Modal>
  );
}

function WireGuardPublicKey({ value, onChange }: { value: string; onChange?: (value: string) => void }) {
  const [visible, setVisible] = useState(false);
  return <div className="inline-visibility-control">
    <input type={visible ? "text" : "password"} autoComplete="off" value={value}
      readOnly={!onChange} onChange={event => onChange?.(event.target.value)} />
    <Button type="button" variant="ghost" size="compact" iconOnly aria-pressed={visible}
      ariaLabel={visible ? "隐藏公钥" : "显示公钥"} title={visible ? "隐藏公钥" : "显示公钥"}
      onClick={() => setVisible(!visible)}>
      {visible ? <EyeOff size={16} /> : <Eye size={16} />}
    </Button>
  </div>;
}

function WireGuardRemarkField({value,onChange}:{value:string;onChange:(value:string)=>void}) {
  return <Field label="备注" hint="可选，最多200字；用于说明接口用途，不影响接口名称、角色或路由。"><input aria-label="WireGuard接口备注" value={value} maxLength={200} placeholder="例如：回家 VPN、办公网络" onChange={e=>onChange(e.target.value)}/></Field>;
}
function NetworkForm({
  kind,
  operation,
  value,
  onChange,
  onTogglePeer,
  savedPeers,
}: {
  kind: NetworkKind;
  operation: string;
  value: Dict;
  onChange: (v: Dict) => void;
  onTogglePeer?: (peer: Dict) => void;
  savedPeers: Dict[];
}) {
  const latest = useRef(value);
  latest.current = value;
  const [keyError, setKeyError] = useState(""),
    [keyBusy, setKeyBusy] = useState(false);
  const set = (k: string, v: unknown) =>
    onChange(
      k === "name"
        ? { ...value, name: v, key_id: undefined, public_key: undefined }
        : { ...value, [k]: v },
    );
  if (kind === "wireguard" && ["peer-enable","peer-disable"].includes(operation)) return <p>{operation === "peer-disable" ? "停用" : "启用"}接口 <strong>{String(value.name)}</strong> 中选定的 Peer；保留配置，接口和其他 Peer 保持运行。</p>;
  if (kind === "wireguard" && operation === "peers") return <p>请在接口表格的 Peer 管理中操作。</p>;
  if (kind === "wireguard" && operation === "remark") return <><p>接口：<strong>{String(value.name)}</strong></p><WireGuardRemarkField value={String(value.remark||"")} onChange={v=>set("remark",v)}/><p className="hint">仅修改用途备注，无需停止或重启接口，不改变受保护状态。</p></>;
  if (!["add", "replace"].includes(operation))
    return (
      <p>
        仅对{" "}
        <strong>
          {text(value.name || value.dst || value.priority || value.port)}
        </strong>{" "}
        执行本次操作。
      </p>
    );
  if (kind === "wireguard")
    return (
      <>
        <div className="form-grid">
          <Field label="接口名称" hint="例如 wg-home、wg-work、wg-work2">
            <input
              value={String(value.new_name ?? value.name ?? "")}
              onChange={(e) => set(operation === "replace" ? "new_name" : "name", e.target.value)}
              maxLength={15}
            />
          </Field>
          <WireGuardRemarkField value={String(value.remark||"")} onChange={v=>set("remark",v)}/>
          <Field label="监听端口" hint="0 为自动">
            <NumberInput
              type="number"
              min={0}
              max={65535}
              value={Number(value.listen_port || 0)}
              onChange={(e) => set("listen_port", Number(e.target.value))}
            />
          </Field>
          <Field label="接口地址" hint="多个 CIDR 用逗号分隔">
            <input
              value={String(value.addresses || "")}
              placeholder="10.24.255.1/24"
              onChange={(e) => set("addresses", e.target.value)}
            />
          </Field>
          <Field label="DNS" hint="多个地址用逗号分隔。留空保持原解析">
            <input
              value={String(value.dns || "")}
              onChange={(e) => set("dns", e.target.value)}
            />
          </Field>
          <Field label="MTU" hint="0 为自动">
            <NumberInput
              type="number"
              value={Number(value.mtu ?? 1420)}
              onChange={(e) => set("mtu", Number(e.target.value))}
            />
          </Field>
          {operation === "add" ? (
            <div className="key-generation">
              <Field
                label="独立密钥对"
                hint="每个接口单独生成；私钥不会返回浏览器"
              >
                <Button
                  disabled={!value.name || keyBusy}
                  onClick={() => {
                    const name = String(value.name);
                    setKeyBusy(true);
                    setKeyError("");
                    void api<Dict>("/api/network/wireguard/keys", { name })
                      .then((keys) => {
                        if (latest.current.name !== name)
                          throw Error("接口名已改变，请重新生成");
                        onChange({
                          ...latest.current,
                          key_id: keys.key_id,
                          public_key: keys.public_key,
                          key_expires: keys.expires,
                        });
                      })
                      .catch((e) => setKeyError(errorMessage(e)))
                      .finally(() => setKeyBusy(false));
                  }}
                >
                  {keyBusy
                    ? "正在生成…"
                    : value.key_id
                      ? "重新生成密钥对"
                      : "生成独立公私钥"}
                </Button>
              </Field>
              {!!value.public_key && (
                <Field label="本接口公钥" hint="可复制给对端">
                  <WireGuardPublicKey value={String(value.public_key)} />
                </Field>
              )}
              <ErrorLine error={keyError} />
            </div>
          ) : (
            <Field label="本接口公钥" hint="私钥保留在服务器，不通过接口回显">
              <WireGuardPublicKey value={String(value.public_key || "")} />
            </Field>
          )}
        </div>
        <WGNetworkEditor
          value={record(value.network)}
          routeTable={<Field label="路由表">
                      <input
                        value={String(value.table || "auto")}
                        onChange={(e) => set("table", e.target.value)}
                      />
                    </Field>}
          onChange={(network) => set("network", network)}
        />
        <PeerEditor
          name={String(value.name || "")}
          routing={record(value.network)}
          table={String(value.table || "auto")}
          peers={list(value.peers)}
          onTogglePeer={onTogglePeer}
          savedPeers={savedPeers}
          onChange={(peers) => set("peers", peers)}
        />
        {operation === "replace" && record(value.network).role === "server" && (
          <WGClientTemplates
            name={String(value.name)}
            peers={list(value.peers)}
          />
        )}
      </>
    );
  return (
    <div className="form-grid">
      {kind !== "firewall" && (
        <Field label="地址族">
          <select
            value={Number(value.family || 4)}
            onChange={(e) => set("family", Number(e.target.value))}
          >
            <option value={4}>IPv4</option>
            <option value={6}>IPv6</option>
          </select>
        </Field>
      )}
      {kind === "routes" ? (
        <>
          <Field label="目标网段">
            <input
              value={String(value.dst || "")}
              onChange={(e) => set("dst", e.target.value)}
              placeholder="10.20.0.0/16 或 default"
            />
          </Field>
          <Field label="下一跳" hint="可留空">
            <input
              value={String(value.gateway || "")}
              onChange={(e) => set("gateway", e.target.value)}
            />
          </Field>
          <Field label="出口接口">
            <input
              value={String(value.dev || "")}
              onChange={(e) => set("dev", e.target.value)}
              placeholder="wg-work"
            />
          </Field>
          <Field label="路由表">
            <NumberInput
              type="number"
              value={Number(value.table || 254)}
              onChange={(e) => set("table", Number(e.target.value))}
            />
          </Field>
          <Field label="Metric">
            <NumberInput
              type="number"
              value={Number(value.metric || 0)}
              onChange={(e) => set("metric", Number(e.target.value))}
            />
          </Field>
        </>
      ) : kind === "rules" ? (
        <>
          <Field label="优先级">
            <NumberInput
              type="number"
              value={Number(value.priority || 2000)}
              onChange={(e) => set("priority", Number(e.target.value))}
            />
          </Field>
          <Field label="来源 IP / CIDR">
            <input
              value={String(value.from || "")}
              onChange={(e) => set("from", e.target.value)}
              placeholder="all"
            />
          </Field>
          <Field label="目标 IP / CIDR">
            <input
              value={String(value.to || "")}
              onChange={(e) => set("to", e.target.value)}
              placeholder="all"
            />
          </Field>
          <Field label="fwmark" hint="可留空">
            <input
              value={String(value.fwmark || "")}
              onChange={(e) => set("fwmark", e.target.value)}
              placeholder="0x200"
            />
          </Field>
          <Field label="查询路由表">
            <NumberInput
              type="number"
              value={Number(value.table || 2000)}
              onChange={(e) => set("table", Number(e.target.value))}
            />
          </Field>
        </>
      ) : (
        <>
          <Field label="firewalld 区域">
            <input
              value={String(value.zone || "public")}
              onChange={(e) => set("zone", e.target.value)}
            />
          </Field>
          <Field label="协议">
            <select
              value={String(value.protocol || "tcp")}
              onChange={(e) => set("protocol", e.target.value)}
            >
              <option>tcp</option>
              <option>udp</option>
            </select>
          </Field>
          <Field label="端口">
            <NumberInput
              type="number"
              min={1}
              max={65535}
              value={Number(value.port || 0)}
              onChange={(e) => set("port", Number(e.target.value))}
            />
          </Field>
        </>
      )}
    </div>
  );
}
function WGPrefixesInput({value,onChange}:{value:unknown;onChange:(prefixes:string[])=>void}){
 const canonical=Array.isArray(value)?value.map(String).join("\n"):"";
 const [draft,setDraft]=useState(canonical);const emitted=useRef(canonical);
 useEffect(()=>{if(canonical!==emitted.current){emitted.current=canonical;setDraft(canonical);}},[canonical]);
 return <textarea rows={2} value={draft} onChange={event=>{const text=event.target.value;setDraft(text);const prefixes=text.split(/[,，\n]+/).map(item=>item.trim()).filter(Boolean);emitted.current=prefixes.join("\n");onChange(prefixes);}}/>;
}
function WGNetworkEditor({
  value,
  onChange,
  routeTable,
}: {
  value: Dict;
  routeTable: React.ReactNode;
  onChange: (v: Dict) => void;
}) {
  const role = String(value.role || "client"),
    mode = String(value.route_mode || "auto");
  const legacyForward=value.lan_forward==null?!!value.snat:value.lan_forward===true;
  const explicit=value.lan_to_vpn!=null||value.vpn_to_lan!=null;
  const directions:Dict={
    lan_to_vpn:explicit?record(value.lan_to_vpn):{forward:role==="client"&&legacyForward,snat:role==="client"&&!!value.snat,sources:role==="client"?value.lan_sources||[]:[],targets:[]},
    vpn_to_lan:explicit?record(value.vpn_to_lan):{forward:role==="server"&&legacyForward,snat:role==="server"&&!!value.snat,sources:role==="server"?value.lan_sources||[]:[],targets:role==="server"?value.advertised_routes||[]:[]},
  };
  const change = (key: string, v: unknown) => onChange({ ...value, ...(key==="role"?directions:{}), [key]: v });
  const directionChange=(key:string,patch:Dict)=>onChange({...value,...directions,[key]:{...record(directions[key]),...patch}});
  const prefixes = (key: string, label: string, hint: string) => (
    <Field label={label} hint={hint}>
      <textarea
        rows={3}
        value={
          Array.isArray(value[key]) ? (value[key] as string[]).join("\n") : ""
        }
        onChange={(e) =>
          change(
            key,
            e.target.value
              .split(/[\n,]+/)
              .map((v) => v.trim())
              .filter(Boolean),
          )
        }
      />
    </Field>
  );
  return (
    <section className="peer-editor wg-network-editor">
      <h3>
        <span>角色、路由与 LAN 转发</span>
        <SettingInfo
          label="角色、路由与 LAN 转发"
          text={<ul>
            <li><strong>接入角色：</strong>服务端提供接入地址和对端配置模板；客户端使用对端接入配置。这是管理预设，WireGuard 的 Peer 可以双向通信，角色不决定业务访问方向。</li>
            <li><strong>路由：</strong>自动模式按本端 Peer AllowedIPs 生成路由；本端 LAN 访问远端时，远端网段必须在对应 Peer AllowedIPs 中。</li>
            <li><strong>本地 LAN → VPN：</strong>允许本地来源网段经 WireGuard 访问远端目标；服务端角色同样可以开启。</li>
            <li><strong>VPN → 本地 LAN：</strong>允许远端实际来源网段经 WireGuard 访问本地目标。两个方向独立，返回流量由连接跟踪及现有策略处理。</li>
            <li><strong>SNAT：</strong>每个方向单独开启，使用该方向出接口地址；不开时需正确回程路由和对端 AllowedIPs。目标网段与来源网段不能混填。</li>
            <li><strong>导出配置：</strong>「对端配置中的目标网段」只写入导出 AllowedIPs，不替代本端转发或路由配置。</li>
            <li><strong>兼容与生效：</strong>旧设置按原角色映射，修改角色不改变已有方向。保存前核对预览；升级本身不改规则。IPv4 forwarding、路由和防火墙转发策略仍需满足，关闭本模块开关不清理外部放行规则。</li>
          </ul>}
        />
      </h3>
      <div className="form-grid">
        <Field label="接入角色" hint="管理预设；不限制哪侧主动访问，也不决定转发方向">
          <select value={role} onChange={(e) => change("role", e.target.value)}>
            <option value="client">客户端 · 使用对端接入配置</option>
            <option value="server">服务端 · 提供接入与配置模板</option>
          </select>
        </Field>
        <Field
          label="接口路由模式"
          hint="自动使用 Peer AllowedIPs；WireGuard 不从对端动态协商路由"
        >
          <select
            value={mode}
            onChange={(e) => change("route_mode", e.target.value)}
          >
            <option value="auto">自动：从 Peer AllowedIPs 生成</option>
            <option value="manual">手动：仅安装填写的路由</option>
            <option value="off">不安装路由：由策略路由单独控制</option>
          </select>
        </Field>
        {routeTable}
        {mode === "manual" && (
          <>
            {prefixes(
              "routes",
              "手动路由（每行一个 CIDR）",
              "必须被 Peer AllowedIPs 覆盖；默认路由必须使用独立路由表",
            )}
            <Field label="手动路由使用的表">
              <input
                value={String(value.route_table || "254")}
                onChange={(e) => change("route_table", e.target.value)}
              />
            </Field>
          </>
        )}
        {role === "server" && (
          <>
            <Field
              label="本端接入地址（供对端配置）"
              hint="域名或 IP:端口，可为内网地址；用于生成对端配置"
            >
              <input
                value={String(value.server_endpoint || "")}
                onChange={(e) => change("server_endpoint", e.target.value)}
              />
            </Field>
            {prefixes(
              "advertised_routes",
              "对端配置中的目标网段（导出 AllowedIPs）",
              "例如LAN 网段；修改后需要更新客户端配置，不能动态推送",
            )}
          </>
        )}
      </div>
      <Field label="本地 LAN 接口" hint="填写实际 LAN 接口，两个方向共用；不因接入角色变化而改变">
        <input value={String(value.lan_interface||"")} onChange={event=>change("lan_interface",event.target.value)}/>
      </Field>
      {([["lan_to_vpn","本地 LAN → VPN","本地 LAN 来源网段","远端目标网段（留空使用启用 Peer 的 AllowedIPs）"],["vpn_to_lan","VPN → 本地 LAN","VPN 实际来源网段","本地 LAN 目标网段（留空使用导出目标网段）"]] as string[][]).map(([key,title,sourceLabel,targetLabel])=>{
        const direction=record(directions[key]);
        const enabled=direction.forward===true||direction.snat===true;
        return <section className="wg-direction" key={key} aria-label={title}>
          <h4>{title}</h4>
          <div className="wg-forward-controls">
            <label className="check"><input aria-label={title+"允许转发"} type="checkbox" checked={direction.forward===true} onChange={event=>directionChange(key,{forward:event.target.checked})}/>允许此方向转发</label>
            <label className="check"><input aria-label={title+"启用 SNAT"} type="checkbox" checked={direction.snat===true} onChange={event=>directionChange(key,{snat:event.target.checked})}/>启用此方向 SNAT（使用出接口地址）</label>
          </div>
          {enabled&&<div className="form-grid">
            <Field label={sourceLabel} hint="填写实际 IPv4 来源 CIDR；多个网段用换行或逗号分隔">
              <WGPrefixesInput value={direction.sources} onChange={prefixes=>directionChange(key,{sources:prefixes})}/>
            </Field>
            <Field label={targetLabel} hint="可填写明确的 IPv4 目标 CIDR；不会自动修改 Peer AllowedIPs">
              <WGPrefixesInput value={direction.targets} onChange={prefixes=>directionChange(key,{targets:prefixes})}/>
            </Field>
          </div>}
        </section>;
      })}

    </section>
  );
}
function WGClientTemplates({ name, peers }: { name: string; peers: Dict[] }) {
  const [template, setTemplate] = useState(""),
    [error, setError] = useState("");
  return (
    <section className="peer-editor wg-client-templates">
      <h3>
        客户端配置模板
        <SettingInfo
          label="客户端配置模板"
          text={
            <>
              读取服务器上已保存的配置；客户端私钥在客户端生成，此处仅包含公钥与路由。
            </>
          }
        />
      </h3>

      <div className="actions">
        {peers.map((_, index) => (
          <Button
            key={index}
            onClick={() =>
              void api<Dict>(
                "/api/network/wireguard/client-template?name=" +
                  encodeURIComponent(name) +
                  "&peer=" +
                  index,
              )
                .then((d) => {
                  setTemplate(String(d.template));
                  setError("");
                })
                .catch((e) => setError(errorMessage(e)))
            }
          >
            Peer {index + 1} 配置模板
          </Button>
        ))}
      </div>
      <ErrorLine error={error} />
      {template && (
        <textarea
          className="client-template"
          readOnly
          rows={12}
          value={template}
          onFocus={(e) => e.target.select()}
        />
      )}
    </section>
  );
}
function wireGuardPrefixes(value: unknown): string[] {
  return Array.isArray(value) ? value.map(String) : String(value || "").split(/[\s,，;；]+/).filter(Boolean);
}

function WireGuardPeerProbeEditor({ name, peer, routing, table, saved, onChange }: {
  name: string;
  peer: Dict;
  routing: Dict;
  table: string;
  saved: boolean;
  onChange: (value: Dict) => void;
}) {
  const probe = record(peer.probe);
  const [result, setResult] = useState<{ target: string; key: string; ok: boolean; message: string } | null>(null);
  const [testing, setTesting] = useState(false);
  const target = String(probe.target || "");
  const autoTarget = probe.auto_target === true;
  const key = String(peer.public_key || "");
  const applicable = result?.target === target && result?.key === key ? result : null;
  const selected = wireGuardPrefixes(probe.routes);
  const manual = routing.route_mode === "manual";
  const candidates = (manual ? wireGuardPrefixes(routing.routes) : wireGuardPrefixes(peer.allowed_ips))
    .filter(prefix => !prefix.endsWith("/0") && prefix !== target && prefix !== `${target}/32` && prefix !== `${target}/128`);
  const supported = manual ? ["254", "auto", "main"].includes(String(routing.route_table || "254")) : routing.route_mode !== "off" && ["254", "auto", ""].includes(table);
  async function test() {
    setTesting(true);
    try {
      const r = await api<Dict>("/api/network/wireguard/test-peer-probe", { name, public_key: key, target });
      const latency = Number(r.latency);
      setResult({ target, key, ok: r.ok === true, message: r.ok === true ? (latency >= 0 ? `目标可达 · ${latency.toFixed(1)} ms` : "目标可达") : "未收到 ICMP 回复" });
    } catch (error) {
      setResult({ target, key, ok: false, message: errorMessage(error) });
    } finally {
      setTesting(false);
    }
  }
  return <details className="wg-peer-probe-editor disclosure-stack">
    <summary>状态探测{probe.enabled === true ? " · 已启用" : ""}</summary>
    <label className="check"><input type="checkbox" checked={probe.enabled === true}
      onChange={event => onChange({ ...probe, enabled: event.target.checked, auto_withdraw: event.target.checked && probe.auto_withdraw === true })}/>
      启用主动探测
    </label>
    <div className="wg-peer-probe-controls">
      <Field label="目标识别方式">
        <select value={autoTarget ? "auto" : "manual"} onChange={event => onChange({
          ...probe, auto_target: event.target.value === "auto", target: "", auto_withdraw: false,
        })}>
          <option value="auto">自动识别</option>
          <option value="manual">手动指定</option>
        </select>
      </Field>
      <Field label="探测目标 IP" hint={autoTarget ? "保存时从此 Peer 的 AllowedIPs 中识别唯一的主机地址。有多个候选时请手动指定。" : undefined}>
        <input value={target} readOnly={autoTarget} onChange={event => onChange({ ...probe, target: event.target.value.trim(), auto_withdraw: false })}/>
      </Field>
      <Button size="regular" disabled={!saved || !target || testing} onClick={() => void test()}>{testing ? "测试中…" : "测试"}</Button>
    </div>
    {!saved && <p className="hint">保存并启用 Peer 后可测试当前路径。</p>}
    {applicable && <p role="status">{applicable.message}</p>}
    <label className="check"><input type="checkbox" checked={probe.auto_withdraw === true}
      disabled={probe.auto_withdraw !== true && (probe.enabled !== true || applicable?.ok !== true || !supported)}
      onChange={event => onChange({ ...probe, auto_withdraw: event.target.checked })}/>
      失联时自动撤销路由
    </label>
    {probe.auto_withdraw === true && <>
      <p className="hint">连续超时 10 次后阻断选定的业务前缀，连续成功 3 次后恢复。探测目标落在撤销网段内时，会先保留经此接口的主机路由。</p>
      <MultiSelect label="待撤销的托管路由" itemName="路由" options={[...new Set([...candidates, ...selected])]} value={selected}
        onChange={routes => onChange({ ...probe, routes })} />
    </>}
  </details>;
}

function WireGuardPeerStatusDetail({ name, label, peer, onClose }: {
  name: string;
  label: string;
  peer?: Dict;
  onClose: () => void;
}) {
  const health = record(peer?.health);
  const probe = record(peer?.probe);
  const transfer = String(peer?.transfer || "").trim().split(/\s+/).filter(Boolean);
  return <Modal title={`${name} · ${label}`} onClose={onClose} wide>
    {!peer ? <p>此 Peer 当前不可用。</p> : <>
      <dl>
        <dt>状态</dt><dd><span className={peerTone(peerStatus(peer))}>{peerStatus(peer)}</span>{health.reason ? ` · ${text(health.reason)}` : ""}</dd>
        <dt>最近握手</dt><dd>{timestamp(peer.handshake)}</dd>
        <dt>累计接收／发送</dt><dd>{transfer.length === 2 ? `${formatCapacity(Number(transfer[0]))} / ${formatCapacity(Number(transfer[1]))}` : "—"}</dd>
        {probe.enabled ? <>
          <dt>探测目标 IP</dt><dd>{text(health.target)}</dd>
          <dt>最近探测</dt><dd>{timestamp(health.last_probe)}</dd>
          <dt>最近成功</dt><dd>{timestamp(health.last_success)}</dd>
          <dt>最近成功延迟</dt><dd>{health.latency == null ? "—" : `${Number(health.latency).toFixed(1)} ms`}</dd>
          <dt>连续超时</dt><dd>{Number(health.failures || 0)}/10</dd>
          <dt>连续成功</dt><dd>{Number(health.recoveries || 0)}/3</dd>
        </> : <><dt>探测模式</dt><dd>主动探测未开启</dd></>}
      </dl>
      <h3>路由状态</h3>
      {health.auto_withdraw !== true && <p>自动撤销未开启</p>}
      {list(health.routes).length ? <ul>{list(health.routes).map(route => <li key={String(route.prefix)}>
        {text(route.prefix)} · {text(route.status)}{route.covering_prefix ? `（${text(route.covering_prefix)}）` : ""}{route.changed_at ? ` · ${timestamp(route.changed_at)}` : ""}{route.error ? ` · ${text(route.error)}` : ""}
      </li>)}</ul> : <p>暂无已核实的业务路由。</p>}
    </>}
  </Modal>;
}

function PeerEditor({
  name,
  routing,
  table,
  peers,
  onChange,
  onTogglePeer,
  savedPeers,
}: {
  name: string;
  routing: Dict;
  table: string;
  peers: Dict[];
  onTogglePeer?: (peer: Dict) => void;
  savedPeers: Dict[];
  onChange: (peers: Dict[]) => void;
}) {
  const change = (index: number, key: string, value: unknown) =>
    onChange(peers.map((p, i) => (i === index ? { ...p, [key]: value } : p)));
  return (
    <div className="peer-editor">
      <div className="page-heading">
        <h3>Peer 对端 · {peers.length}</h3>
        <Button size="regular"
          onClick={() =>
            onChange([
              ...peers,
              { public_key: "", allowed_ips: [], endpoint: "", keepalive: 25 },
            ])
          }
        >
          新增 Peer
        </Button>
      </div>
      {peers.map((peer, i) => (
        <section className="peer-card" key={i}>
          <p className="hint">Peer {i+1} · <span className={peer.disabled ? "muted" : "accent"}>{peer.disabled ? "已停用（保留配置）" : "已启用"}</span></p>
          <div className="form-grid">
            <Field label={"Peer " + (i + 1) + " 公钥"}>
              <WireGuardPublicKey value={String(peer.public_key || "")} onChange={key => change(i, "public_key", key)} />
            </Field>
            <Field label="AllowedIPs" hint="支持多个 IP/CIDR，用逗号、空格或换行分隔">
              <textarea rows={1} className="wg-resizable-text"
                value={
                  typeof peer.allowed_ips === "string" ? peer.allowed_ips : Array.isArray(peer.allowed_ips) ? peer.allowed_ips.join(", ") : ""
                }
                onChange={(e) =>
                  change(
                    i,
                    "allowed_ips",
                    e.target.value,
                  )
                }
              />
            </Field>
            <Field label="Endpoint" hint="可留空">
              <input
                value={String(peer.endpoint || "")}
                onChange={(e) => change(i, "endpoint", e.target.value)}
              />
            </Field>
            <Field label="PersistentKeepalive（秒）">
              <NumberInput
                type="number"
                min={0}
                max={65535}
                value={Number(peer.keepalive || 0)}
                onChange={(e) => change(i, "keepalive", Number(e.target.value))}
              />
            </Field>
            <Field
              label={
                peer.has_preshared_key
                  ? "预共享密钥（留空保留）"
                  : "预共享密钥（可选）"
              }
            >
              <input
                type="password"
                autoComplete="new-password"
                value={String(peer.preshared_key || "")}
                onChange={(e) => change(i, "preshared_key", e.target.value)}
              />
            </Field>
          </div>
          <WireGuardPeerProbeEditor
            name={name}
            peer={peer}
            routing={routing}
            table={table}
            saved={savedPeers.some(saved => saved.public_key === peer.public_key && !saved.disabled)}
            onChange={probe => change(i, "probe", probe)}
          />
          <div className="actions wg-peer-actions">
            {onTogglePeer && <Button size="regular"
              disabled={!savedPeers.some(saved => saved.public_key === peer.public_key)}
              onClick={() => onTogglePeer(peer)}
            >{peer.disabled ? "启用此 Peer" : "停用此 Peer"}</Button>}
            <Button size="regular" variant="danger"
              onClick={() => onChange(peers.filter((_, index) => index !== i))}>
              删除此 Peer
            </Button>
          </div>
        </section>
      ))}
    </div>
  );
}
export function NetworkPending({ act, readOnly = false }: { act: Act; readOnly?: boolean }) {
  const { data, error: resourceError, refresh } = useResource<{ plans: Plan[]; server_time?: number }>("/api/network/plans", 2000);
  const [dismissed, setDismissed] = useState<Set<string>>(() => new Set());
  const [busy, setBusy] = useState(""), [failure, setFailure] = useState("");
  const [, tick] = useState(0);
  const pending = useMemo(() => data?.plans.filter(p => p.status === "awaiting_confirmation") || [], [data]);
  const offset = useMemo(() => typeof data?.server_time === "number" && Number.isFinite(data.server_time)
    ? Date.now() / 1000 - data.server_time : 0, [data]);
  useEffect(() => {
    if (!data) return;
    observeConfigurationPlans(data.plans);
    setDismissed(old => {
      const keep = pending.filter(p => old.has(p.id));
      return old.size === keep.length ? old : new Set(keep.map(p => p.id));
    });
    if (!pending.length) setFailure("");
  }, [data, pending]);
  useEffect(() => {
    if (!pending.length) return;
    const timer = setInterval(() => tick(n => n + 1), 1000);
    return () => clearInterval(timer);
  }, [pending.length]);
  const notice = pending.find(p => !dismissed.has(p.id));
  const remaining = (p: Plan) => remainingPlanSeconds(p.expires, Date.now() / 1000 - offset);
  const run = async (p: Plan, operation: "confirm" | "rollback") => {
    if (readOnly || busy || (operation === "confirm" && (!remaining(p) || resourceError))) return;
    setBusy(p.id + operation);
    setFailure("");
    try {
      const ok = await act("/api/network/" + operation, { id: p.id });
      if (!ok) setFailure("操作未完成，请核对状态后重试。变更仍按服务端期限自动回退。");
      await refresh();
    } catch (e) {
      setFailure(errorMessage(e));
    } finally {
      setBusy("");
    }
  };
  if (!pending.length) return null;
  const countdown = (p: Plan) => {
    const seconds = remaining(p);
    return seconds ? seconds + " 秒后自动回退" : "确认期限已到，正在核对自动回退状态";
  };
  const confirm = (p: Plan) => <Button variant="primary" disabled={readOnly || !!busy || !remaining(p) || !!resourceError} onClick={() => void run(p, "confirm")}>{busy === p.id + "confirm" ? "正在确认…" : "确认保留"}</Button>;
  const rollback = (p: Plan) => <Button variant="danger" disabled={readOnly || !!busy} onClick={() => void run(p, "rollback")}>{busy === p.id + "rollback" ? "正在回退…" : "立即回退"}</Button>;
  if (notice) return (
    <Modal key={notice.id} title="网络变更待确认" onClose={() => setDismissed(old => new Set(old).add(notice.id))}>
      <div className="network-confirm-content">
        <p>{notice.summary}</p>
        <p className="network-confirm-countdown" role="timer">{countdown(notice)}</p>
        <p>{readOnly ? "只读预览，请在正式服务确认或回退。" : "请确认管理连接、VPN 和业务访问正常，再保留本次变更。"}</p>
        <ErrorLine error={failure || resourceError} />
        <div className="modal-actions">{rollback(notice)}{confirm(notice)}</div>
      </div>
    </Modal>
  );
  return (
    <section className="network-pending-banner" aria-label="网络变更待确认" role="region">
      {pending.map(p => (
        <div className="network-pending-item" key={p.id}>
          <div className="network-pending-description">
            <strong><AlertTriangle size={17} />有 {pending.length} 项网络变更待确认</strong>
            <p>{p.summary}</p>
            <small role="timer" aria-live="off">{countdown(p)}</small>
            {readOnly && <small>只读预览，请在正式服务确认或回退。</small>}
          </div>
          <div className="actions">{confirm(p)}{rollback(p)}</div>
        </div>
      ))}
      <ErrorLine error={failure || resourceError} />
    </section>
  );
}
