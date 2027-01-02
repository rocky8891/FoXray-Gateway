import { useEffect, useState } from "react";
import { Search } from "lucide-react";
import { api, list, type Dict } from "./api";
import { ActionMenu } from "./action_menu";
import { AdaptiveSearch } from "./adaptive_search";
import { CompactFilters, ResetFilters, SortHeading } from "./list_controls";
import { useRowSelection } from "./resource_controls";
import { RouteSimulation, type OpenDNS } from "./route_simulation";
import { Button, Confirm, Field, Modal, ModalNote, PageHeader, Panel, Table, type Column } from "./ui";
import "./dns_rewrites.css";

type Rewrite = { domain: string; domains?: string[]; ipv4: string; ipv6: string; remark: string; enabled: boolean };
type PrivateUpstream = { suffix: string; suffixes?: string[]; servers: string[]; remark?: string; enabled?: boolean };
type RuleKind = "rewrite" | "upstream";
type UnifiedRule = {
  key: string;
  kind: RuleKind;
  domain: string;
  domains: string[];
  ipv4: string;
  ipv6: string;
  servers: string[];
  remark: string;
  enabled: boolean;
};
type SourceCheck = { conflicts: Record<string, string[]>; incomplete: boolean };

const emptyRule: UnifiedRule = { key: "", kind: "rewrite", domain: "", domains: [], ipv4: "", ipv6: "", servers: [], remark: "", enabled: true };
const widthKey = "dns-rules-v2";
const canonical = (s: string) => s.trim().toLowerCase().replace(/\.$/, "");
const validV4 = (ip: string) => ip.split(".").length === 4 &&
  ip.split(".").every(part => /^(0|[1-9]\d{0,2})$/.test(part) && Number(part) < 256);

function validLabels(name: string) {
  return name.length > 0 && name.length <= 253 &&
    name.split(".").every(label => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label));
}

function validExactName(name: string) {
  return validLabels(name) && !/^\d+(?:\.\d+){3}$/.test(name);
}

function validRewriteName(name: string) {
  if (name.startsWith("*.")) {
    const suffix = name.slice(2);
    return name.length <= 253 && suffix.includes(".") && validExactName(suffix);
  }
  return validExactName(name);
}

function validV6(ip: string) {
  if (!ip.includes(":") || !/^[a-fA-F0-9:.]+$/.test(ip)) return false;
  try {
    return !/^\[::ffff:[a-f0-9]{1,4}:[a-f0-9]{1,4}\]$/.test(new URL("http://[" + ip + "]/").hostname);
  } catch { return false; }
}

function validIP(ip: string) {
  return validV4(ip) || validV6(ip);
}

function parseList(text: string): string[] {
  return text.split(/[\s,]+/).map(v => v.trim()).filter(Boolean);
}

function rewriteOverlapsSuffix(domain: string, suffix: string): boolean {
  if (!domain || !suffix) return false;
  if (domain.startsWith("*.")) {
    const base = domain.slice(2);
    return base === suffix || base.endsWith("." + suffix) || suffix.endsWith("." + base);
  }
  return domain === suffix || domain.endsWith("." + suffix);
}

function sampleTestDomain(row: UnifiedRule): string {
  const first = row.domains[0] || row.domain;
  if (row.kind === "rewrite" && first.startsWith("*.")) {
    return "test." + first.slice(2);
  }
  return first;
}

function domainHint(kind: RuleKind, name: string): string {
  if (kind === "upstream") return `${name}（后缀匹配，含所有子域名）`;
  if (name.startsWith("*.")) return `${name}（通配符，匹配多级子域名，不含裸域）`;
  return `${name}（精确域名）`;
}

function sourcesFor(check: SourceCheck | null | undefined, domain: string): string[] {
  const found = check?.conflicts?.[domain];
  return Array.isArray(found) ? found : [];
}

function useSourceCheck(domains: string[]) {
  const names = JSON.stringify(domains);
  const [result, setResult] = useState<{ names: string; data?: SourceCheck }>();
  useEffect(() => {
    if (names === "[]") return;
    const abort = new AbortController();
    const timer = setTimeout(() => {
      void api<SourceCheck>("/api/network/dns/rewrite-check", { domains: JSON.parse(names) }, abort.signal)
        .then(data => { if (!abort.signal.aborted) setResult({ names, data }); })
        .catch(() => { if (!abort.signal.aborted) setResult({ names }); });
    }, 250);
    return () => { clearTimeout(timer); abort.abort(); };
  }, [names]);
  return names === "[]" ? null : result?.names === names ? result.data ?? null : undefined;
}

function extractDomains(raw: Dict, listKey: string, singleKey: string): string[] {
  if (Array.isArray(raw[listKey]) && raw[listKey].length > 0) {
    return raw[listKey].map(v => String(v || "")).filter(Boolean);
  }
  const single = String(raw[singleKey] || "");
  return single ? [single] : [];
}

function normalizeRows(value: Dict): { rewrites: Rewrite[]; upstreams: PrivateUpstream[]; unified: UnifiedRule[] } {
  const rewrites: Rewrite[] = list(value.dns_rewrites).map(r => {
    const domains = extractDomains(r, "domains", "domain");
    const entry: Rewrite = {
      domain: domains[0] || "",
      ipv4: String(r.ipv4 || ""),
      ipv6: String(r.ipv6 || ""),
      remark: String(r.remark || ""),
      enabled: r.enabled !== false,
    };
    if (domains.length > 1) entry.domains = domains;
    return entry;
  });
  const upstreams: PrivateUpstream[] = list(value.dns_private_upstreams).map(r => {
    const suffixes = extractDomains(r, "suffixes", "suffix");
    const entry: PrivateUpstream = {
      suffix: suffixes[0] || "",
      servers: Array.isArray(r.servers) ? r.servers.map(String) : [],
      remark: String(r.remark || ""),
      enabled: r.enabled !== false,
    };
    if (suffixes.length > 1) entry.suffixes = suffixes;
    return entry;
  });
  const unified: UnifiedRule[] = [
    ...rewrites.map(r => {
      const domains = r.domains && r.domains.length ? r.domains : (r.domain ? [r.domain] : []);
      return {
        key: `rewrite:${r.domain}`,
        kind: "rewrite" as const,
        domain: r.domain,
        domains,
        ipv4: r.ipv4,
        ipv6: r.ipv6,
        servers: [],
        remark: r.remark,
        enabled: r.enabled,
      };
    }),
    ...upstreams.map(u => {
      const domains = u.suffixes && u.suffixes.length ? u.suffixes : (u.suffix ? [u.suffix] : []);
      return {
        key: `upstream:${u.suffix}`,
        kind: "upstream" as const,
        domain: u.suffix,
        domains,
        ipv4: "",
        ipv6: "",
        servers: u.servers,
        remark: u.remark || "",
        enabled: u.enabled !== false,
      };
    }),
  ];
  return { rewrites, upstreams, unified };
}

function serializeRewrite(r: Rewrite): Dict {
  const domains = r.domains && r.domains.length ? r.domains : [r.domain];
  const out: Dict = { domain: domains[0], ipv4: r.ipv4, ipv6: r.ipv6, enabled: r.enabled, remark: r.remark };
  if (domains.length > 1) out.domains = domains;
  return out;
}

function serializeUpstream(u: PrivateUpstream): Dict {
  const suffixes = u.suffixes && u.suffixes.length ? u.suffixes : [u.suffix];
  const out: Dict = { suffix: suffixes[0], servers: u.servers, enabled: u.enabled !== false };
  if (suffixes.length > 1) out.suffixes = suffixes;
  if (u.remark) out.remark = u.remark;
  return out;
}

function targetSummary(row: UnifiedRule): string {
  if (row.kind === "upstream") return row.servers.join(", ");
  return [row.ipv4, row.ipv6].filter(Boolean).join(" / ");
}

export function DNSRewrites({ value, onChange, readOnly, warp, onDiagnose }: {
  value: Dict; onChange: (key: string, next: unknown) => void; readOnly: boolean; warp: boolean; onDiagnose?: OpenDNS;
}) {
  const { rewrites, upstreams, unified } = normalizeRows(value);
  const [query, setQuery] = useState("");
  const [kindFilter, setKindFilter] = useState("");
  const [status, setStatus] = useState("");
  const [direction, setDirection] = useState(1);
  const [edit, setEdit] = useState<{ original?: { kind: RuleKind; domain: string; domains: string[] }; row: UnifiedRule }>();
  const [remove, setRemove] = useState<UnifiedRule[]>([]);
  const [test, setTest] = useState<UnifiedRule>();

  const rows = unified.filter(row =>
    (!kindFilter || row.kind === kindFilter) &&
    (!status || String(row.enabled) === status) &&
    [row.domains.join(" "), row.ipv4, row.ipv6, row.servers.join(" "), row.remark, row.kind === "rewrite" ? "本地应答 改写" : "指定上游"]
      .join(" ").toLowerCase().includes(query.trim().toLowerCase())
  ).sort((a, b) => direction * (a.domain.localeCompare(b.domain, "en", { numeric: true }) || a.kind.localeCompare(b.kind)));

  const selection = useRowSelection(rows, r => r.key, { label: "DNS 规则" });
  const selectedRows = selection.chosen;

  const rewriteDomains = rewrites.flatMap(r => r.domains && r.domains.length ? r.domains : (r.domain ? [r.domain] : []));
  const upstreamSuffixes = upstreams.flatMap(u => u.suffixes && u.suffixes.length ? u.suffixes : (u.suffix ? [u.suffix] : [])).map(canonical).filter(Boolean);
  const enabledUpstreamSuffixes = upstreams
    .filter(u => u.enabled !== false)
    .flatMap(u => u.suffixes && u.suffixes.length ? u.suffixes : (u.suffix ? [u.suffix] : []))
    .map(canonical).filter(Boolean);
  const enabledRewriteDomains = rewrites
    .filter(r => r.enabled)
    .flatMap(r => r.domains && r.domains.length ? r.domains : (r.domain ? [r.domain] : []))
    .map(canonical).filter(Boolean);

  const check = useSourceCheck(rewriteDomains);
  const overlapsUpstream = (domain: string) => enabledUpstreamSuffixes.some(s => rewriteOverlapsSuffix(domain, s));
  const overlapsRewrite = (suffix: string) => enabledRewriteDomains.some(d => rewriteOverlapsSuffix(d, suffix));
  const source = (domain: string) => sourcesFor(check, domain);

  const warningEntries = enabledRewriteDomains
    .map(domain => ({ domain, overlap: overlapsUpstream(domain), sources: source(domain) }))
    .filter(item => item.overlap || item.sources.length > 0);

  const commit = (nextRewrites: Rewrite[], nextUpstreams: PrivateUpstream[]) => {
    if (readOnly) return;
    selection.setSelected(new Set());
    const nextRewritePayloads = nextRewrites.map(serializeRewrite);
    const prevRewritePayloads = rewrites.map(serializeRewrite);
    if (JSON.stringify(nextRewritePayloads) !== JSON.stringify(prevRewritePayloads)) {
      onChange("dns_rewrites", nextRewritePayloads);
    }
    const nextUpstreamPayloads = nextUpstreams.map(serializeUpstream);
    const prevUpstreamPayloads = upstreams.map(serializeUpstream);
    if (JSON.stringify(nextUpstreamPayloads) !== JSON.stringify(prevUpstreamPayloads)) {
      onChange("dns_private_upstreams", nextUpstreamPayloads);
    }
  };

  const toggle = (items: UnifiedRule[], enabled: boolean) => {
    const keys = new Set(items.map(r => r.key));
    commit(
      rewrites.map(r => keys.has(`rewrite:${r.domain}`) ? { ...r, enabled } : r),
      upstreams.map(u => keys.has(`upstream:${u.suffix}`) ? { ...u, enabled } : u),
    );
  };

  const saveRule = (row: UnifiedRule, original?: { kind: RuleKind; domain: string; domains: string[] }) => {
    let nextRewrites = [...rewrites];
    let nextUpstreams = [...upstreams];
    if (original) {
      if (original.kind === "rewrite") {
        nextRewrites = nextRewrites.filter(r => r.domain !== original.domain);
      } else {
        nextUpstreams = nextUpstreams.filter(u => u.suffix !== original.domain);
      }
    }
    if (row.kind === "rewrite") {
      const entry: Rewrite = { domain: row.domains[0], ipv4: row.ipv4, ipv6: row.ipv6, remark: row.remark, enabled: row.enabled };
      if (row.domains.length > 1) entry.domains = row.domains;
      nextRewrites.push(entry);
    } else {
      const entry: PrivateUpstream = { suffix: row.domains[0], servers: row.servers, remark: row.remark, enabled: row.enabled };
      if (row.domains.length > 1) entry.suffixes = row.domains;
      nextUpstreams.push(entry);
    }
    commit(nextRewrites, nextUpstreams);
  };

  const removeRules = (items: UnifiedRule[]) => {
    const keys = new Set(items.map(r => r.key));
    commit(
      rewrites.filter(r => !keys.has(`rewrite:${r.domain}`)),
      upstreams.filter(u => !keys.has(`upstream:${u.suffix}`)),
    );
  };

  const columns: Column<UnifiedRule>[] = [
    selection.column,
    { key: "enabled", label: "状态", render: r => <span className={r.enabled ? "good" : "muted"}>{r.enabled ? "已启用" : "已停用"}</span> },
    {
      key: "domain",
      label: "域名 / 规则",
      heading: <SortHeading label="域名 / 规则" direction={direction} onClick={() => setDirection(-direction)} />,
      render: r => {
        if (r.domains.length <= 1) {
          return <span className="dns-rewrite-cell" title={domainHint(r.kind, r.domain)}>{r.domain}</span>;
        }
        const tooltip = r.domains.map(name => domainHint(r.kind, name)).join("\n");
        return (
          <div className="dns-rewrite-domain-list" title={tooltip}>
            {r.domains.slice(0, 3).map(name => (
              <span key={name} className="dns-rewrite-cell">{name}</span>
            ))}
            {r.domains.length > 3 && <small className="muted">共 {r.domains.length} 个域名</small>}
          </div>
        );
      },
    },
    {
      key: "kind",
      label: "动作",
      render: r => (
        <span className={r.kind === "rewrite" ? "flow-decision-status flow-proxy" : "flow-decision-status flow-direct"}>
          {r.kind === "rewrite" ? "本地应答" : "指定上游"}
        </span>
      ),
    },
    {
      key: "target",
      label: "解析目标",
      render: r => {
        const text = targetSummary(r);
        const title = r.kind === "rewrite"
          ? [r.ipv4 ? `IPv4: ${r.ipv4}` : "", r.ipv6 ? `IPv6: ${r.ipv6}` : ""].filter(Boolean).join(" / ")
          : `上游 DNS: ${r.servers.join(", ")}`;
        return <span className="dns-rewrite-cell" title={title}>{text || "—"}</span>;
      },
    },
    { key: "remark", label: "备注", render: r => <span className="dns-rewrite-cell" title={r.remark}>{r.remark || "—"}</span> },
    {
      key: "actions",
      label: "操作",
      render: r => <ActionMenu label={r.domain} items={[
        { label: "编辑", disabled: readOnly, onClick: () => setEdit({ original: { kind: r.kind, domain: r.domain, domains: r.domains }, row: { ...r } }) },
        { label: r.enabled ? "停用" : "启用", disabled: readOnly, onClick: () => toggle([r], !r.enabled) },
        { label: "解析测试", disabled: !onDiagnose, onClick: () => setTest(r) },
        { label: "删除", danger: true, disabled: readOnly, onClick: () => setRemove([r]) },
      ]} />,
    },
  ];

  const activeFilters = !!kindFilter || !!status;
  const description = (
    <>
      <p>优先级：精确本地应答 &gt; 通配符本地应答（*.example.com，多级子域名不含裸域，最长后缀优先）&gt; 域名指定上游（最长后缀优先，走系统路由不回退公网）。单条规则可填写多个域名共用同一目标；命中本地应答时 TTL 为 60 秒，未配置类型返回空应答。</p>
      {rewriteDomains.length > 0 && check === undefined && <p>正在检查本机解析配置…</p>}
      {rewriteDomains.length > 0 && (check === null || check?.incomplete || (check && !check.conflicts)) && (
        <p>本机配置未能完整核对，请检查 hosts 和 dnsmasq 的本地解析规则。</p>
      )}
      {warningEntries.length > 0 && (
        <ul>
          {warningEntries.slice(0, 5).map(item => (
            <li key={item.domain}>
              {item.domain}：{item.overlap && "本地应答优先于指定上游。"}
              {item.sources.length > 0 && item.sources.join("、") + " 可能先行应答，原配置保持不变。"}
            </li>
          ))}
          {warningEntries.length > 5 && <li>共 {warningEntries.length} 条可能重叠，可在编辑时查看详情。</li>}
        </ul>
      )}
    </>
  );

  return (
    <Panel className="dns-rewrites-panel management-panel" aria-label="DNS 改写">
      <PageHeader
        title="DNS 改写"
        description={description}
      />
      <div className="dns-rewrites">
        <CompactFilters
          label="DNS 规则筛选"
          active={activeFilters}
          before={
            <Button
              variant="primary"
              disabled={readOnly || (rewriteDomains.length >= 4096 && upstreamSuffixes.length >= 128)}
              ariaLabel="新增 DNS 规则"
              onClick={() => setEdit({ row: { ...emptyRule } })}
            >
              新增
            </Button>
          }
          actions={
            <ActionMenu
              label="DNS 规则"
              triggerLabel="批量操作"
              items={[
                { label: "启用", disabled: readOnly || !selectedRows.length, onClick: () => toggle(selectedRows, true) },
                { label: "停用", disabled: readOnly || !selectedRows.length, onClick: () => toggle(selectedRows, false) },
                { label: "删除", danger: true, disabled: readOnly || !selectedRows.length, onClick: () => setRemove(selectedRows) },
              ]}
            />
          }
          reset={
            <ResetFilters
              active={!!query || activeFilters}
              selectedCount={selectedRows.length}
              summary={rows.length + " 项"}
              onClick={() => { setQuery(""); setKindFilter(""); setStatus(""); selection.setSelected(new Set()); }}
            />
          }
        >
          <AdaptiveSearch tableWidthKey={widthKey}>
            <Search size={18} />
            <input
              aria-label="搜索 DNS 规则"
              placeholder="搜索域名、IP、上游或备注"
              value={query}
              onChange={e => setQuery(e.target.value)}
            />
          </AdaptiveSearch>
          <Field label="动作">
            <select aria-label="规则动作筛选" value={kindFilter} onChange={e => setKindFilter(e.target.value)}>
              <option value="">全部</option>
              <option value="rewrite">本地应答</option>
              <option value="upstream">指定上游</option>
            </select>
          </Field>
          <Field label="状态">
            <select aria-label="规则状态筛选" value={status} onChange={e => setStatus(e.target.value)}>
              <option value="">全部</option>
              <option value="true">已启用</option>
              <option value="false">已停用</option>
            </select>
          </Field>
        </CompactFilters>
        <Table
          columnSizingKey={widthKey}
          paginationResetKey={JSON.stringify([query, kindFilter, status, direction])}
          keepHeaders
          columns={columns}
          rows={rows}
          total={unified.length}
          selectedCount={selectedRows.length}
          rowKey={r => r.key}
        />
      </div>
      {edit && !readOnly && <RuleEditor
        row={edit.row}
        original={edit.original}
        rewriteDomains={rewriteDomains}
        upstreamSuffixes={upstreamSuffixes}
        overlapsUpstream={overlapsUpstream}
        overlapsRewrite={overlapsRewrite}
        close={() => setEdit(undefined)}
        save={row => {
          saveRule(row, edit.original);
          setEdit(undefined);
          setQuery("");
          setKindFilter("");
          setStatus("");
        }}
      />}
      {!!remove.length && !readOnly && <Confirm
        title="删除 DNS 规则"
        danger
        confirmLabel="删除"
        message={"将从草稿中移除 " + (remove.length === 1
          ? (remove[0].domains.length > 1 ? `${remove[0].domain} 等 ${remove[0].domains.length} 个域名` : remove[0].domain)
          : remove.length + " 条规则") + "。保存后，这些域名将重新按已有 DNS 规则解析。"}
        onClose={() => setRemove([])}
        onConfirm={() => { removeRules(remove); setRemove([]); }}
      />}
      {test && onDiagnose && <RouteSimulation
        value={value}
        warp={warp}
        initial={{ domain: sampleTestDomain(test) }}
        onDiagnose={onDiagnose}
        onDismiss={() => setTest(undefined)}
      />}
    </Panel>
  );
}

function RuleEditor({
  row,
  original,
  rewriteDomains,
  upstreamSuffixes,
  overlapsUpstream,
  overlapsRewrite,
  close,
  save,
}: {
  row: UnifiedRule;
  original?: { kind: RuleKind; domain: string; domains: string[] };
  rewriteDomains: string[];
  upstreamSuffixes: string[];
  overlapsUpstream: (name: string) => boolean;
  overlapsRewrite: (suffix: string) => boolean;
  close: () => void;
  save: (row: UnifiedRule) => void;
}) {
  const [draft, setDraft] = useState(row);
  const [domainsText, setDomainsText] = useState(row.domains.join("\n"));
  const [serversText, setServersText] = useState(row.servers.join(", "));
  const isRewrite = draft.kind === "rewrite";
  const parsedDomains = parseList(domainsText).map(canonical);
  const ipv4 = draft.ipv4.trim();
  const ipv6 = draft.ipv6.trim();
  const servers = parseList(serversText);

  const originalSet = new Set(original && original.kind === draft.kind ? original.domains.map(canonical) : []);
  const existingSet = new Set((isRewrite ? rewriteDomains : upstreamSuffixes).map(canonical).filter(d => !originalSet.has(d)));

  let nameError = "";
  if (parsedDomains.length === 0) {
    nameError = isRewrite ? "请输入至少一个域名或通配符" : "请输入至少一个域名后缀";
  } else {
    const seen = new Set<string>();
    for (const d of parsedDomains) {
      if (isRewrite ? !validRewriteName(d) : !validLabels(d)) {
        nameError = isRewrite
          ? `「${d}」无效：请输入精确域名或 *.example.com 形式的通配符域名（不含裸域、IP 或端口）`
          : `「${d}」无效：请输入有效域名后缀（不含通配符、空格或端口）`;
        break;
      }
      if (seen.has(d)) {
        nameError = `输入中存在重复域名：${d}`;
        break;
      }
      seen.add(d);
      if (existingSet.has(d)) {
        nameError = isRewrite ? `此域名已有本地应答记录：${d}` : `此后缀已有指定上游记录：${d}`;
        break;
      }
    }
  }

  const nextTotal = existingSet.size + parsedDomains.length;
  const capacityError = isRewrite
    ? (nextTotal > 4096 ? "本地应答规则最多共支持 4096 个域名" : "")
    : (nextTotal > 128 ? "域名指定上游最多共支持 128 个域名后缀" : "");

  const check = useSourceCheck(isRewrite && !nameError && !capacityError ? parsedDomains : []);
  const overlapMatches = parsedDomains.filter(d => isRewrite ? overlapsUpstream(d) : overlapsRewrite(d));
  const conflictDetails = isRewrite
    ? parsedDomains.map(d => ({ domain: d, sources: sourcesFor(check, d) })).filter(item => item.sources.length > 0)
    : [];

  const bad4 = isRewrite && !!ipv4 && !validV4(ipv4);
  const bad6 = isRewrite && !!ipv6 && !validV6(ipv6);
  const badServers = !isRewrite && (
    servers.length === 0
      ? "请填写至少一个上游 DNS IP"
      : servers.length > 32
        ? "最多填写 32 个上游 DNS IP"
        : servers.some(ip => !validIP(ip))
          ? "上游 DNS 须为有效 IPv4 或 IPv6 地址（可用逗号或换行分隔）"
          : ""
  );

  const disabledSubmit = Boolean(
    capacityError ||
    nameError ||
    (isRewrite ? (bad4 || bad6 || (!ipv4 && !ipv6) || check === undefined) : badServers)
  );

  return (
    <Modal
      title={original ? "编辑 DNS 规则" : "新增 DNS 规则"}
      onClose={close}
      intro={isRewrite
        ? "支持在一条规则中填写多个域名（每行或逗号分隔）共用同一组 IP；支持精确域名与前缀通配符（*.example.com，匹配多级子域名但不含裸域）。至少填一个 IP，未配置类型返回空应答。"
        : "支持在一条规则中填写多个域名后缀共用同一组上游 DNS；按最长后缀匹配（含子域名），通过系统路由发往指定 DNS，失败不回退公网。"}
    >
      <Field label="动作类型">
        <select
          aria-label="规则动作类型"
          value={draft.kind}
          onChange={e => setDraft({ ...draft, kind: e.target.value as RuleKind })}
        >
          <option value="rewrite">本地应答（DNS 改写）</option>
          <option value="upstream">指定上游（域名指定 DNS）</option>
        </select>
      </Field>
      <Field
        label={isRewrite ? "域名 / 通配符（可每行一个，共同一 IP）" : "域名后缀（可每行一个，共同一上游）"}
        error={domainsText.trim() ? (nameError || capacityError) : capacityError}
      >
        <textarea
          rows={3}
          aria-label={isRewrite ? "改写域名" : "指定上游域名后缀"}
          placeholder={isRewrite ? "kettu.example.com\nnas.example.com\n*.example.com" : "corp.example\nlab.internal"}
          value={domainsText}
          autoCapitalize="none"
          spellCheck={false}
          onChange={e => setDomainsText(e.target.value)}
        />
      </Field>
      {isRewrite ? (
        <div className="form-grid dns-rewrite-addresses">
          <Field label="IPv4 地址" error={bad4 ? "IPv4 地址无效" : ""}>
            <input
              aria-label="改写IPv4 地址"
              placeholder="192.168.1.10"
              value={draft.ipv4}
              autoCapitalize="none"
              spellCheck={false}
              maxLength={64}
              onChange={e => setDraft({ ...draft, ipv4: e.target.value })}
            />
          </Field>
          <Field label="IPv6 地址" error={bad6 ? "IPv6 地址无效" : ""}>
            <input
              aria-label="改写IPv6 地址"
              placeholder="fd00::10"
              value={draft.ipv6}
              autoCapitalize="none"
              spellCheck={false}
              maxLength={64}
              onChange={e => setDraft({ ...draft, ipv6: e.target.value })}
            />
          </Field>
        </div>
      ) : (
        <Field label="上游 DNS 服务器" error={serversText ? String(badServers || "") : ""}>
          <input
            aria-label="指定上游 DNS 服务器"
            placeholder="10.0.0.53, 10.0.0.54"
            value={serversText}
            autoCapitalize="none"
            spellCheck={false}
            onChange={e => setServersText(e.target.value)}
          />
        </Field>
      )}
      <Field label="备注">
        <input
          aria-label="规则备注"
          placeholder="可选"
          value={draft.remark}
          autoCapitalize="none"
          spellCheck={false}
          maxLength={200}
          onChange={e => setDraft({ ...draft, remark: e.target.value })}
        />
      </Field>
      <label className="check">
        <input type="checkbox" checked={draft.enabled} onChange={e => setDraft({ ...draft, enabled: e.target.checked })} />
        启用规则
      </label>
      {!nameError && !capacityError && (
        <div role="status" className="dns-rewrite-check">
          {overlapMatches.length > 0 && (
            <ModalNote>
              {isRewrite
                ? `${overlapMatches.slice(0, 3).join("、")}${overlapMatches.length > 3 ? ` 等 ${overlapMatches.length} 项` : ""} 与指定上游存在交集，启用后本地应答优先。`
                : `${overlapMatches.slice(0, 3).join("、")}${overlapMatches.length > 3 ? ` 等 ${overlapMatches.length} 项` : ""} 下已有启用的本地应答规则，命中改写的域名将优先返回本地地址。`}
            </ModalNote>
          )}
          {conflictDetails.slice(0, 3).map(item => (
            <ModalNote key={item.domain}>{item.domain}：{item.sources.join("、")} 可能先行应答，保存不会修改这些配置。</ModalNote>
          ))}
          {conflictDetails.length > 3 && <ModalNote>共 {conflictDetails.length} 个域名与本机 hosts 或 dnsmasq 存在潜在重叠。</ModalNote>}
          {isRewrite && check === undefined && <span className="hint">正在检查本机配置…</span>}
          {isRewrite && (check === null || check?.incomplete || (check && !check.conflicts)) && (
            <span className="hint">本机配置未能完整核对，请另行检查原规则。</span>
          )}
        </div>
      )}
      <div className="modal-actions">
        <Button onClick={close}>取消</Button>
        <Button
          variant="primary"
          disabled={disabledSubmit}
          onClick={() => save({
            ...draft,
            key: `${draft.kind}:${parsedDomains[0]}`,
            domain: parsedDomains[0],
            domains: parsedDomains,
            ipv4: isRewrite ? ipv4 : "",
            ipv6: isRewrite ? ipv6 : "",
            servers: isRewrite ? [] : servers,
            remark: draft.remark.trim(),
          })}
        >
          加入草稿
        </Button>
      </div>
    </Modal>
  );
}
