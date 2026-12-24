import {useState} from "react";
import {api, errorMessage, list, timestamp, type Dict} from "./api";
import {Button, ErrorLine, Field, Modal, Table, useResource} from "./ui";
import {NumberInput} from "./ui";
import {ActionMenu} from "./action_menu";

type Resource=Dict & {id:string; name:string; kind:string; source:string; hours:number; updated?:number; count?:number; intent?:string};
type Diff=Dict & {count:number;added:number;removed:number;abnormal:boolean};
const endpoint="/api/rulesets/resources";
const catalog: Record<string,string> = {
 "apple-cn":"Apple 中国区","google-cn":"Google 中国区","gfw":"GFW 域名","greatfire":"GreatFire",
 "direct-list":"直连域名","proxy-list":"代理域名","reject-list":"广告域名","china-list":"中国大陆域名",
 "win-update":"Windows 更新","win-spy":"Windows 隐私跟踪","win-extra":"Windows 其他服务"
};
const presetURL=(key:string)=>"https://raw.githubusercontent.com/Loyalsoldier/v2ray-rules-dat/release/"+key+".txt";
const asStrings=(v:unknown):string[]=>Array.isArray(v)?v.map(String):[];
const kindLabel=(r:Resource)=>r.kind==="domain"?"域名":"IP / CIDR";

export function ResourcePicker({value,onChange}:{value:string;onChange:(s:string)=>void}){
 const lib=useResource<Dict>(endpoint,0);
 const all=list(lib.data?.items) as Resource[];
 const ids=value.split(/\s+/).filter(Boolean);
 const selected=all.find(r=>ids.includes(String(r.id)));
 return <>
  <ErrorLine error={lib.error}/>
  <select value="" data-search-options aria-label="添加共享列表" onChange={e=>onChange([...ids,e.target.value].join("\n"))}>
   <option value="">{all.length?"选择同类型共享列表":"请先在规则订阅管理新增订阅"}</option>
   {all.filter(r=>!ids.includes(String(r.id))&&(!selected||r.kind===selected.kind)).map(r=><option key={r.id} value={r.id}>{r.name} · {kindLabel(r)} · {r.count} 条</option>)}
  </select>
  {ids.map(k=><button key={k} type="button" className="rule-set-name" title="移除此引用" onClick={()=>onChange(ids.filter(s=>s!==k).join("\n"))}>{all.find(r=>r.id===k)?.name||k} ×</button>)}
 </>
}

export function ResourceManager({sets,readOnly}:{sets:Dict[];readOnly:boolean}){
 const lib=useResource<Dict>(endpoint,0);
 const status=useResource<Record<string,{at:number;status:string}>>("/api/rulesets/subscriptions",15000);
 const [draft,setDraft]=useState<Resource>(),[preview,setPreview]=useState<Diff>(),[error,setError]=useState(""),[busy,setBusy]=useState(false);
 const [inspect,setInspect]=useState<Resource>(),[search,setSearch]=useState(""),[query,setQuery]=useState("");
 const detail=useResource<{matches:number;items:string[];error?:string}>(endpoint+"?id="+encodeURIComponent(String(inspect?.id))+"&q="+encodeURIComponent(query),0,!!inspect);
 const [confirm,setConfirm]=useState(false);
 const rows=list(lib.data?.items) as Resource[];
 const refs=(r:Resource)=>[...new Set([...asStrings(r.refs),...sets.flatMap(s=>list(s.rules).filter(rule=>rule.type==="subscription" && (asStrings(rule.targets).includes(r.id)||rule.targets_preview===r.id)).map(rule=>s.name+" · "+rule.name))])];
 function edit(d?:Resource){setDraft(d);setError("");setPreview(undefined);setConfirm(false)}
 async function run(operation:string){
  if(!draft||busy||readOnly)return;
  setBusy(true);setError("");
  try{
   const result=await api<Diff>(endpoint,{id:draft.id,revision:draft.revision,name:draft.name,kind:draft.kind,source:draft.source,hours:draft.hours,operation,token:preview?.token,confirm});
   if(operation==="preview"){setPreview(result);setConfirm(false)}
   else {edit();await lib.refreshLatest()}
  }catch(e){setError(errorMessage(e));setPreview(undefined)}finally{setBusy(false)}
 }
 const operation=draft?.intent||"edit";
 return <>
  <div className="management-toolbar"><strong>共享列表</strong>
   <Button disabled={readOnly||busy} onClick={()=>edit({id:"list_"+Array.from(crypto.getRandomValues(new Uint8Array(12)),n=>n.toString(16).padStart(2,"0")).join(""),kind:"domain",name:"",source:"",hours:0})}>新增订阅</Button>
  </div>
  <ErrorLine error={lib.error}/>
  {!!rows.length&&<Table rows={rows} rowKey={r=>r.id} columnSizingKey="shared-resources" columns={[
   {key:"name",label:"订阅",render:r=><button type="button" className="rule-set-name" onClick={()=>{setSearch("");setQuery("");setInspect(r)}}>{r.name}</button>},
   {key:"kind",label:"类型",render:kindLabel},
   {key:"refs",label:"引用规则",render:r=>refs(r).length?<details><summary>{refs(r).length} 项</summary>{refs(r).map(k=><div key={k}>{k}</div>)}</details>:"暂无引用"},
   {key:"count",label:"数据量",render:r=>Number(r.count).toLocaleString()+" 条"},
   {key:"hours",label:"更新方式",render:r=>r.hours?r.hours+" 小时":"手动"},
   {key:"updated",label:"上次更新",render:r=>timestamp(r.updated||0)},
   {key:"status",label:"更新结果",render:r=>Number(status.data?.["@resource:"+r.id]?.at)>Number(r.updated)?status.data?.["@resource:"+r.id]?.status:"已更新"},
   {key:"actions",label:"操作",render:r=><ActionMenu label={r.name+" 操作"} items={[
    {label:"配置与更新",disabled:readOnly,onClick:()=>edit(r)},
    {label:"回退上一版",disabled:readOnly||!r.previous,onClick:()=>edit({...r,intent:"rollback"})},
    {label:"删除订阅",disabled:readOnly||!!refs(r).length,onClick:()=>edit({...r,intent:"delete"})}
   ]}/>}
  ]}/>}

  {inspect&&<Modal title={inspect.name} onClose={()=>setInspect(undefined)}>
   <form className="management-toolbar" onSubmit={e=>{e.preventDefault();setQuery(search)}}>
    <input value={search} placeholder="搜索匹配项" onChange={e=>setSearch(e.target.value)}/>
    <Button onClick={()=>setQuery(search)}>搜索</Button>
   </form>
   <ErrorLine error={detail.error||detail.data?.error}/>
   <p>匹配 {detail.data?.matches||0} 条，显示前 100 条</p>
   <pre className="rule-target-full">{asStrings(detail.data?.items).join("\n")}</pre>
  </Modal>}
  {draft&&<Modal title={operation==="delete"?"删除订阅":operation==="rollback"?"回退上一版":draft.revision?"配置与更新":"新增订阅"} onClose={()=>{if(!busy)edit()}}>
   {operation==="edit"?<div className="form-grid">
    {(!draft.revision||draft.kind==="domain")&&<Field label="社区目录"><select value={Object.keys(catalog).find(k=>presetURL(k)===draft.source)||""} onChange={e=>{const k=e.target.value;edit({...draft,kind:"domain",name:catalog[k]||"",source:k?presetURL(k):""})}}>
     <option value="">自定义</option>{Object.entries(catalog).map(([k,label])=><option key={k} value={k}>Loyalsoldier · {label}</option>)}</select></Field>}
    <Field label="订阅名称"><input maxLength={64} value={draft.name} onChange={e=>edit({...draft,name:e.target.value})}/></Field>
    <Field label="类型"><select disabled={!!draft.revision} value={draft.kind} onChange={e=>edit({...draft,kind:e.target.value})}><option value="domain">域名列表</option><option value="ip">IP / CIDR 列表</option></select></Field>
    <Field label="更新间隔（小时）" info="0 为手动，自动更新范围 1～168 小时。移除超过 30% 或新增超过原数量时暂停本次替换。"><NumberInput min={0} max={168} value={draft.hours} onChange={e=>edit({...draft,hours:Number(e.target.value)})}/></Field>
    <Field label="订阅地址" info="公开 HTTPS 文本，每行一个目标，最多 8 MiB、25 万项。共享列表独立保存，生效后所有引用规则同步使用。"><input type="url" value={draft.source} onChange={e=>edit({...draft,source:e.target.value.trim()})}/></Field>
   </div>:<p>{operation==="delete"?"确认移除共享列表":"将回退共享列表并暂停自动更新"}「{draft.name}」？</p>}
   {preview&&<><p>共 {preview.count} 条 · 新增 {preview.added} · 移除 {preview.removed}</p>
    <pre className="rule-target-full">{asStrings(preview.sample).join("\n")}</pre>
    {preview.abnormal&&<label><input type="checkbox" checked={confirm} onChange={e=>setConfirm(e.target.checked)}/>变化较大，已核对并确认替换</label>}
   </>}
   <ErrorLine error={error}/>
   <div className="modal-actions"><Button disabled={busy} onClick={()=>edit()}>取消</Button>
    {operation==="edit"&&!!draft.revision&&!preview&&rows.some(r=>r.id===draft.id&&r.hours!==draft.hours&&r.source===draft.source&&r.name===draft.name)&&
      <Button disabled={busy||readOnly} onClick={()=>void run("schedule")}>仅保存周期</Button>}
    <Button variant="primary" disabled={busy||readOnly||(operation==="edit"&&(!draft.name||!draft.source||!!preview?.abnormal&&!confirm))} onClick={()=>void run(operation==="edit"?preview?"apply":"preview":operation)}>{busy?"正在校验…":operation==="edit"?preview?"保存并应用":"下载并预览":"确认"}</Button>
   </div>
  </Modal>}
 </>
}
