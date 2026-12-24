import { useEffect, useRef, useState } from "react";
import { Search, X } from "lucide-react";
import { api, errorMessage, record, timestamp, type Dict } from "./api";
import { Button, ErrorLine, Field, Modal, NumberInput, useResource } from "./ui";
import { Pagination } from "./resource_controls";

type Kind = "geoip" | "geosite";
const captions = { geoip: "GeoIP", geosite: "GeoSite" };
const strings = (value: unknown) => Array.isArray(value) ? value.map(String) : [];
const geoEntryLabel = (kind: Kind) => kind === "geosite" ? "域名规则" : "IP / CIDR 网段";

function GeoTagEntries({
  kind,
  tag,
  showLibraryMeta = false,
  onOpenGeoLibrary,
}: {
  kind: Kind;
  tag: string;
  showLibraryMeta?: boolean;
  onOpenGeoLibrary?: (kind: Kind) => void;
}) {
  const [search, setSearch] = useState("");
  const [settled, setSettled] = useState("");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(100);
  const inputRef = useRef<HTMLInputElement | null>(null);
  useEffect(() => {
    setSearch("");
    setSettled("");
    setPage(1);
  }, [kind, tag]);
  useEffect(() => {
    if (search === settled) return;
    const timer = setTimeout(() => {
      setSettled(search);
      setPage(1);
    }, 220);
    return () => clearTimeout(timer);
  }, [search, settled]);
  const submitSearch = () => {
    setSettled(search);
    setPage(1);
  };
  const clearSearch = () => {
    setSearch("");
    setSettled("");
    setPage(1);
    inputRef.current?.focus();
  };
  const params = new URLSearchParams({
    kind,
    tag,
    page: String(page),
    page_size: String(pageSize),
  });
  if (settled.trim()) params.set("q", settled.trim());
  const path = `/api/rulesets/geo?${params.toString()}`;
  const r = useResource<Dict>(path, 0, Boolean(tag));
  const data = r.dataPath === path ? r.data : null;
  const current = record(record(data?.library)[kind]);
  const installed = data ? data.installed === true : Boolean(current.sha256);
  const tagFound = data ? data.tag_found === true : false;
  const items = strings(data?.items);
  const count = Number(data?.count || 0);
  const totalCount = Number(data?.total_count || 0);
  const currentPage = Number(data?.page || page);
  const currentSize = Number(data?.page_size || pageSize);
  const pageCount = Math.max(1, Math.ceil(count / currentSize));
  const start = count ? (currentPage - 1) * currentSize : 0;
  const end = Math.min(currentPage * currentSize, count);
  return (
    <div className="geo-tag-entries">
      {showLibraryMeta && data && (
        <div className="geo-tag-meta small muted" role="status">
          {installed ? (
            <>
              <span>共享 {captions[kind]} 规则库版本 {String(current.sha256 || "").slice(0, 12)}</span>
              {Boolean(current.updated) && <span> · 更新于 {timestamp(current.updated)}</span>}
              {tagFound && <span> · 当前标签共 {totalCount} 条{geoEntryLabel(kind)}</span>}
            </>
          ) : (
            <span>尚未安装共享 {captions[kind]} 规则库，无法展开实际{geoEntryLabel(kind)}。</span>
          )}
        </div>
      )}
      <ErrorLine error={r.error} />
      {data && !installed ? (
        <div className="geo-tag-empty">
          <p className="muted">请先在「共享规则库」下载或上传 {kind}.dat，安装后即可在此分页和搜索查看 {kind}:{tag} 对应的全部{geoEntryLabel(kind)}。</p>
          {onOpenGeoLibrary && (
            <Button onClick={() => onOpenGeoLibrary(kind)}>打开共享规则库</Button>
          )}
        </div>
      ) : data && !tagFound ? (
        <div className="geo-tag-empty">
          <p className="muted">当前已安装的共享 {captions[kind]} 规则库中不包含标签 <code>{kind}:{tag}</code>。</p>
          {onOpenGeoLibrary && (
            <Button onClick={() => onOpenGeoLibrary(kind)}>管理共享规则库</Button>
          )}
        </div>
      ) : (
        <>
          <div className="geo-tag-toolbar">
            <label className="adaptive-search-field search geo-tag-search">
              <Search size={16} aria-hidden="true" />
              <input
                ref={inputRef}
                type="text"
                aria-label={`搜索 ${kind}:${tag} 展开条目`}
                placeholder={kind === "geosite" ? "搜索实际域名（如 google.com、full:、regexp:）" : "搜索 IP / CIDR（如 1.1.1.0/24）"}
                value={search}
                onKeyDown={(e) => {
                  if (e.key === "Enter" && !e.nativeEvent.isComposing) {
                    e.preventDefault();
                    submitSearch();
                  } else if (e.key === "Escape" && search) {
                    e.preventDefault();
                    e.stopPropagation();
                    clearSearch();
                  }
                }}
                onChange={(e) => setSearch(e.target.value)}
              />
              {search && (
                <button
                  type="button"
                  className="geo-tag-search-clear"
                  aria-label="清空搜索"
                  title="清空搜索"
                  onClick={clearSearch}
                >
                  <X size={14} aria-hidden="true" />
                </button>
              )}
              {(!data || settled.trim() || !showLibraryMeta) && (
                <span className="proxy-search-count geo-tag-count" role="status">
                  {!data ? "正在读取…" : settled.trim() ? `匹配 ${count} / 共 ${totalCount} 条` : `共 ${totalCount} 条`}
                </span>
              )}
            </label>
            <Button onClick={submitSearch}>
              <Search size={16} aria-hidden="true" />
              <span>搜索</span>
            </Button>
          </div>
          {!data ? (
            <p className="muted">正在从共享规则库读取 {kind}:{tag}…</p>
          ) : items.length ? (
            <>
              <pre className="rule-target-full" tabIndex={0} aria-label={geoEntryLabel(kind)}>{items.join("\n")}</pre>
              <Pagination
                value={{
                  automatic: false,
                  autoPageSize: undefined,
                  items,
                  page: currentPage,
                  pageSize: currentSize,
                  pageCount,
                  start,
                  end,
                  count,
                  setPage,
                  setPageSize: (v) => {
                    setPageSize(v || 100);
                    setPage(1);
                  },
                }}
              />
            </>
          ) : (
            <p className="muted">没有匹配 “{settled.trim()}” 的{geoEntryLabel(kind)}。</p>
          )}
        </>
      )}
    </div>
  );
}

export function GeoTagTargetsModal({
  kind,
  tags,
  ruleName,
  readOnly,
  canEdit,
  onSaveTags,
  onOpenGeoLibrary,
  onClose,
}: {
  kind: Kind;
  tags: string[];
  ruleName?: string;
  readOnly: boolean;
  canEdit: boolean;
  onSaveTags: (nextTags: string[]) => void;
  onOpenGeoLibrary?: (kind: Kind) => void;
  onClose: () => void;
}) {
  const normalized = tags.map((t) => t.trim().toLowerCase()).filter(Boolean);
  const [activeTag, setActiveTag] = useState(normalized[0] || "");
  const [editing, setEditing] = useState(false);
  const [text, setText] = useState(normalized.join("\n"));
  const [error, setError] = useState("");
  useEffect(() => {
    if (!normalized.includes(activeTag)) {
      setActiveTag(normalized[0] || "");
    }
  }, [normalized.join("\n"), activeTag]);
  const title = `${captions[kind]} 标签${ruleName ? ` · ${ruleName}` : ""} · 共 ${normalized.length} 个标签`;
  return (
    <Modal title={title} onClose={onClose} wide className={editing ? "" : "rule-target-dialog"}>
      {editing ? (
        <>
          <Field label={`${captions[kind]} 标签（每行一个）`}>
            <GeoTagPicker kind={kind} value={text} onChange={setText} />
          </Field>
          <ErrorLine error={error} />
          <div className="modal-actions">
            <Button onClick={() => { setEditing(false); setError(""); }}>取消编辑</Button>
            <Button
              variant="primary"
              onClick={() => {
                const next = [...new Set(text.split(/\s+/).map((v) => v.trim().toLowerCase()).filter(Boolean))];
                if (!next.length || next.length > 500) {
                  setError("每条规则须包含 1～500 个标签");
                  return;
                }
                onSaveTags(next);
                setActiveTag(next[0]);
                setEditing(false);
                setError("");
              }}
            >
              保存到草稿
            </Button>
          </div>
        </>
      ) : (
        <>
          <div className="geo-tag-switcher" role="tablist" aria-label={`已绑定 ${captions[kind]} 标签`}>
            {normalized.map((item) => (
              <button
                key={item}
                type="button"
                role="tab"
                aria-selected={activeTag === item}
                className={"section-shortcut-pill geo-tag-pill" + (activeTag === item ? " is-active" : "")}
                onClick={() => setActiveTag(item)}
              >
                {kind}:{item}
              </button>
            ))}
          </div>
          {activeTag ? (
            <GeoTagEntries
              kind={kind}
              tag={activeTag}
              showLibraryMeta
              onOpenGeoLibrary={onOpenGeoLibrary ? (k) => { onClose(); onOpenGeoLibrary(k); } : undefined}
            />
          ) : (
            <p className="muted">当前规则未绑定 {captions[kind]} 标签。</p>
          )}
          <div className="modal-actions">
            {onOpenGeoLibrary && (
              <Button onClick={() => { onClose(); onOpenGeoLibrary(kind); }}>共享规则库</Button>
            )}
            <Button
              disabled={readOnly || !canEdit}
              onClick={() => {
                setText(normalized.join("\n"));
                setError("");
                setEditing(true);
              }}
            >
              编辑 {captions[kind]} 标签
            </Button>
          </div>
        </>
      )}
    </Modal>
  );
}
const descriptions: Record<string,string> = {
 "cn":"中国大陆","geolocation-!cn":"非中国大陆域名","category-ads-all":"广告与追踪","category-ai-!cn":"海外 AI 服务","apple-cn":"Apple 中国区","google-cn":"Google 中国区","china-list":"大陆加速域名","private":"局域网与保留地址","google":"谷歌","apple":"苹果","microsoft":"微软","youtube":"油管","telegram":"电报","netflix":"奈飞","github":"代码托管","gfw":"GFW 清单","greatfire":"GreatFire 补充","win-update":"Windows 更新","win-spy":"Windows 隐私追踪","win-extra":"Windows 其他服务","category-games":"游戏","cloudflare":"Cloudflare 网络","openai":"OpenAI 服务"
};
export function GeoTagPicker({ kind, value, onChange }: { kind: Kind; value: string; onChange: (value: string) => void }) {
  const r = useResource<Dict>(`/api/rulesets/geo?kind=${kind}`, 0);
  const tags = strings(r.data?.tags);
  const selected = value.split(/\s+/).filter(Boolean);
  const storage="foxray:favorite:"+kind;
  const [favorites,setFavorites]=useState<string[]>(()=>{try{return strings(JSON.parse(localStorage.getItem(storage)||"[]"))}catch{return []}});
  const [search,setSearch]=useState(""),[group,setGroup]=useState("");
  function toggle(tag:string){
    const next=favorites.includes(tag)?favorites.filter(t=>t!==tag):[...favorites,tag];
    setFavorites(next);localStorage.setItem(storage,JSON.stringify(next));
  }
  const label=(tag:string)=>kind+":"+tag+(descriptions[tag]?" · "+descriptions[tag]:"");
  const options=tags.filter(t=>!selected.includes(t)&&label(t).toLowerCase().includes(search.trim().toLowerCase())&&(!group||(group==="favorite"?favorites.includes(t):group==="common"?!!descriptions[t]:t.startsWith(group))));
  return <>
    <div className="form-grid">
     <input type="search" aria-label="搜索标签" placeholder="搜索标签或中文说明" value={search} onChange={e=>setSearch(e.target.value)}/>
     <select aria-label="标签分类" value={group} onChange={e=>setGroup(e.target.value)}>
      <option value="">全部标签</option><option value="favorite">我的收藏</option><option value="common">常用标签</option>
      {kind==="geosite"&&<><option value="category-">服务分类</option><option value="geolocation-">地区分类</option></>}
     </select>
    </div>
    <select data-search-options aria-label="添加共享标签" value="" disabled={!tags.length} onChange={e => onChange([...new Set([...selected, e.target.value])].join("\n"))}>
      <option value="">{r.loading ? "读取共享规则库…" : !tags.length?"请先安装共享规则库":options.length?"选择标签":"没有可添加的标签"}</option>
      {options.map(tag=><option key={tag} value={tag}>{label(tag)}</option>)}
    </select>
    {Array.from(new Set(selected)).filter(t=>tags.includes(t)).map(t=><button key={t} type="button" className="rule-set-name" aria-pressed={favorites.includes(t)} onClick={()=>toggle(t)}>{label(t)} · {favorites.includes(t)?"取消收藏":"收藏"}</button>)}
    <textarea aria-label="已选共享标签" rows={3} value={value} onChange={e => onChange(e.target.value.toLowerCase())} />
  </>;
}

export function GeoLibraryDialog({ onClose, readOnly }: { onClose: () => void; readOnly: boolean }) {
  const [kind, setKind] = useState<Kind>(() => sessionStorage.getItem("foxray:geo-kind") === "geosite" ? "geosite" : "geoip"), [source, setSource] = useState<string>(), [tag, setTag] = useState(""),
    [preview, setPreview] = useState<Dict>(), [working, setBusy] = useState(false), [error, setError] = useState("");
  const [job, setJob] = useState(() => sessionStorage.getItem(`foxray:geo-download:${kind}`) || "");
  const [progress, setProgress] = useState("");
  const fileInput = useRef<HTMLInputElement>(null);
  const busy = working || Boolean(job);
  useEffect(() => {
    if (!job) return;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    async function poll() {
      try {
        const result = await api<Dict>(`/api/rulesets/geo-download-status?kind=${kind}&id=${encodeURIComponent(job)}`, undefined, controller.signal);
        if (controller.signal.aborted) return;
        setProgress(String(result.message || "正在下载…"));
        if (["running", "queued"].includes(String(result.status))) {
          timer = setTimeout(() => void poll(), 1500);
          return;
        }
        sessionStorage.removeItem(`foxray:geo-download:${kind}`);
        setJob("");
        if (result.status === "success") setPreview(record(result.preview));
        else setError(String(result.message || "规则库下载未完成，可改用本地上传"));
      } catch (e) {
        if (!controller.signal.aborted) {
          setProgress(`下载在后台继续，状态读取失败，正在重试：${errorMessage(e)}`);
          timer = setTimeout(() => void poll(), 3000);
        }
      }
    }
    void poll();
    return () => { controller.abort(); clearTimeout(timer); };
  }, [job, kind]);
  const r = useResource<Dict>(`/api/rulesets/geo?kind=${kind}`, 0);
  const [strategyDraft, setStrategyDraft] = useState<string>();
  const [strategySaved, setStrategySaved] = useState(false);
  const strategy = String(r.data?.geo_strategy || "AsIs");
  const tags = strings(r.data?.tags);
  const matchedTag = tag.trim().toLowerCase();
  const exactMatch = tags.includes(matchedTag);
  const library = record(r.data?.library), current = record(library[kind]), previous = record(library[kind + "_previous"]),
    defaultSource = String(record(r.data?.sources)[kind] || ""), url = source ?? String(current.source === "local-upload" ? defaultSource : current.source || defaultSource);
  const [hoursDraft,setHoursDraft] = useState<number>();
  const hours=Number(library[kind+"_hours"]||0);
  const period=hoursDraft??hours;
  async function savePeriod(){
    setBusy(true);setError("");
    try{
      await api("/api/rulesets/geo-schedule",{kind,hours:period,sha256:current.sha256});
      await r.refreshLatest();setHoursDraft(undefined);
    }catch(e){setError(errorMessage(e));}finally{setBusy(false);}
  }
  async function saveStrategy() {
    setBusy(true); setError(""); setStrategySaved(false);
    try {
      await api("/api/rulesets/geo-strategy", { strategy: strategyDraft ?? strategy });
      await r.refreshLatest();
      setStrategyDraft(undefined); setStrategySaved(true);
    } catch (e) { setError(errorMessage(e)); } finally { setBusy(false); }
  }
  async function run(action: "preview" | "apply" | "rollback") {
    setBusy(true); setError("");
    try {
      if (action === "preview") {
        setPreview(undefined); setProgress("正在提交下载任务…");
        const task = await api<Dict>("/api/rulesets/geo-download-preview", { kind, source: url });
        const identity = String(task.id || "");
        if (!identity) throw new Error("未获得下载任务，请重试");
        sessionStorage.setItem(`foxray:geo-download:${kind}`, identity); setJob(identity);
      }
      else {
        await api<Dict>("/api/rulesets/geo-apply", { kind, token: preview?.token, rollback: action === "rollback" });
        setPreview(undefined); setHoursDraft(undefined); setSource(undefined); setHoursDraft(undefined); setTag(""); await r.refreshLatest();
      }
    } catch (e) { setError(errorMessage(e)); } finally { setBusy(false); }
  }
  async function upload(file: File) {
    setPreview(undefined); setError(""); setProgress("");
    if (!/\.dat$/i.test(file.name) || file.size === 0 || file.size > 64 * 1024 * 1024) {
      setError("请选择非空的 GeoIP / GeoSite .dat 文件，最大 64 MiB"); return;
    }
    setBusy(true);
    try {
      setPreview(await api<Dict>(`/api/rulesets/geo-upload-preview?kind=${kind}&filename=${encodeURIComponent(file.name)}`, file));
    } catch (e) { setError(errorMessage(e)); } finally { setBusy(false); }
  }
  return <Modal title="共享规则库" description="所有代理模式共用。规则只保存标签，动作和优先级仍在各自规则集中设置。" onClose={onClose} wide>
    <div className="form-grid">
      <Field label="规则库"><select value={kind} disabled={busy} onChange={e => { const next = e.target.value as Kind; sessionStorage.setItem("foxray:geo-kind", next); setKind(next); setHoursDraft(undefined); setJob(sessionStorage.getItem(`foxray:geo-download:${next}`) || ""); setSource(undefined); setPreview(undefined); setTag(""); setProgress(""); setError(""); }}>
        {Object.entries(captions).map(([k, name]) => <option key={k} value={k}>{name}</option>)}
      </select></Field>
      <Field label="更新来源" info={<p>在线下载总时限 300 秒，失败最多尝试 3 次，任务记录可查看下载结果。也可上传 GeoIP / GeoSite 的 .dat 文件（最大 64 MiB）；校验和预览成功后才允许保存并应用。</p>}><input type="url" disabled={readOnly || busy} value={url} onChange={e => { setSource(e.target.value); setPreview(undefined); }} /></Field>
    </div>
    {!!current.sha256 && <div className="feed-schedule">
      <Field label="自动更新间隔（小时）" info="0 为手动；1～168 小时按已应用的地址更新。切换来源或回滚时会关闭计划。"><NumberInput min={0} max={168} disabled={busy||readOnly||current.source==="local-upload"} value={period} onChange={e=>setHoursDraft(Number(e.target.value))}/></Field>
      <Button variant="primary" highlighted={period!==hours} disabled={busy||readOnly||period===hours||!Number.isInteger(period)||period<0||period>168} onClick={()=>void savePeriod()}>保存更新计划</Button>
    </div>}
    <div className="form-grid geo-library-status-grid">
    {kind === "geoip" && <>
      <Field label="GeoIP 匹配" info={<ul>
        <li><strong>使用已知目标 IP（AsIs，默认）：</strong>仅用已有 IP 匹配，不额外查询 DNS。</li>
        <li><strong>按需解析域名（IPOnDemand）：</strong>按规则顺序匹配，遇到需要 IP 的规则时才解析。</li>
        <li><strong>未命中再解析（IPIfNonMatch）：</strong>先用已有信息匹配，首轮未命中时再解析 IP 重试。大陆白名单可用它让未匹配的域名继续尝试 geoip:cn。</li>
      </ul>}>
        <select disabled={readOnly || busy || !r.data} value={strategyDraft ?? strategy} onChange={e => { setStrategyDraft(e.target.value); setStrategySaved(false); }}>
          <option value="AsIs">使用已知目标 IP</option><option value="IPOnDemand">按需解析域名</option><option value="IPIfNonMatch">未命中再解析</option>
        </select>
      </Field></>}
      <Field label="标签内容预览" checkboxGroup>
        <div className="geo-preview-status" role="status">
          <span className={current.sha256 ? "accent" : "muted"}>{current.sha256 ? `当前版本 ${String(current.sha256).slice(0, 12)} · ${current.tags} 个标签 · ${timestamp(current.updated)}` : "尚未安装"}</span>
        </div>
      </Field>
      {kind === "geoip" && r.data?.geo_strategy_shared === false && <p className="small muted geo-strategy-note">首次保存后，所有分流模式统一使用此策略。</p>}
      {strategySaved && <p className="small accent geo-strategy-note" role="status">匹配策略已保存并应用。</p>}
    </div>
    {Boolean(job) && <p className="small muted" role="status">{progress || "正在后台下载，最长 300 秒；关闭弹窗后任务继续。"}</p>}
    {preview && record(preview.entry).source === "local-upload" && <p className="small muted">上传文件：{String(record(preview.entry).filename)}</p>}
    {preview && <p className="small">待应用：{String(record(preview.entry).sha256).slice(0, 12)} · 新增 {String(preview.added)} 个标签 · 移除 {String(preview.removed)} 个标签</p>}
    {strings(preview?.affected).length > 0 && <p className="small">引用此库的规则集：{strings(preview?.affected).join("、")}</p>}
    <ErrorLine error={error || r.error || (strings(preview?.missing).length ? `新版缺少已引用标签：${strings(preview?.missing).join("、")}` : "")} />
    {Boolean(current.sha256) && <>
      <Field label="选择标签"><input aria-label="预览标签" list="geo-library-tags" placeholder="例如 private 或 cn" value={tag} onChange={e => setTag(e.target.value)} /></Field>
      <datalist id="geo-library-tags">{tags.map(t => <option key={t} value={t} />)}</datalist>
      {exactMatch && <GeoTagEntries kind={kind} tag={matchedTag} />}
    </>}
    <div className="modal-actions geo-library-actions">
      {kind === "geoip" && <div className="geo-strategy-actions"><Button disabled={readOnly || busy || !r.data || (r.data.geo_strategy_shared === true && (strategyDraft ?? strategy) === strategy)} onClick={() => void saveStrategy()}>保存匹配策略</Button></div>}
      <Button disabled={readOnly || busy || !defaultSource} onClick={() => { setSource(defaultSource); setPreview(undefined); }}>恢复默认来源</Button>
      <Button disabled={readOnly || busy} onClick={() => void run("preview")}>{job ? "下载中…" : "下载并预览"}</Button>
      <Button disabled={readOnly || busy} onClick={() => fileInput.current?.click()}>本地上传</Button>
      <input ref={fileInput} type="file" accept=".dat" aria-label="上传共享规则库" style={{ display: "none" }} disabled={readOnly || busy} onChange={event => { const file = event.target.files?.[0]; event.target.value = ""; if (file) void upload(file); }} />
      <Button variant="primary" disabled={readOnly || busy || !preview?.token || strings(preview?.missing).length > 0} onClick={() => void run("apply")}>保存并应用</Button>
      <Button disabled={readOnly || busy || !previous.sha256} onClick={() => void run("rollback")}>回滚至上一版</Button>
    </div>
  </Modal>;
}
