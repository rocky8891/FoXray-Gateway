import {useState} from "react";
import {api,errorMessage,type Dict} from "./api";
import {Button,Confirm,ErrorLine,Field,Modal,NumberInput,PageHeader,Panel,Table,useResource} from "./ui";
import "./dns_cache.css";

const base={enabled:true,capacity:2048,min_ttl:0,max_ttl:0,negative:true,negative_ttl:0,stale_seconds:0,stale_ttl:30};
export const cacheDefaults={direct:base,proxy:{...base,negative:false,stale_seconds:300}};
const names={direct:"直连",proxy:"代理"};
type Lane=keyof typeof names;
type Options=typeof base;
type Stats={entries:number;hits:number;lookups:number;stale_hits:number;capacity:number;enabled:boolean};
type Row={id:string;domain:string;type:string;answer:string;state:string;ttl:number};
type View={ready:boolean;direct:Stats;proxy:Stats;items?:Row[];page?:number;total?:number};
const endpoint="/api/network/dns/cache";
const lanes:Lane[]=["direct","proxy"];
function options(value:unknown){
 const v=value as Partial<typeof cacheDefaults>|undefined;
 return {direct:{...base,...v?.direct},proxy:{...cacheDefaults.proxy,...v?.proxy}};
}
function problem(o:Options){
 if(!Number.isInteger(o.capacity)||o.capacity<1||o.capacity>16384)return "缓存容量应为 1 至 16384 条";
 if([o.min_ttl,o.max_ttl,o.negative_ttl,o.stale_seconds].some(v=>!Number.isInteger(v)||v<0||v>86400))return "时长应为 0 至 86400 的整数秒";
 if(o.max_ttl&&o.min_ttl>o.max_ttl)return "最小 TTL 不能超过最大 TTL";
 if(!Number.isInteger(o.stale_ttl)||o.stale_ttl<1||o.stale_ttl>300)return "兜底返回 TTL 应为 1 至 300 秒";
 return "";
}
export function invalidCache(raw:unknown){
 const cfg=options(raw);
 return lanes.some(k=>!!problem(cfg[k]));
}

function CacheDetails({scope,readOnly,close,changed}:{scope:Lane;readOnly:boolean;close:()=>void;changed:()=>void}){
 const [text,setText]=useState(""),[query,setQuery]=useState(""),[page,setPage]=useState(1);
 const [pending,setPending]=useState<Row|"clear"|null>(null);
 const [busy,setBusy]=useState(false),[error,setError]=useState(""),[notice,setNotice]=useState("");
 const path=endpoint+"?"+new URLSearchParams({scope,q:query,page:String(page)});
 const r=useResource<View>(path,10000);
 const data=r.dataPath===path?r.data:null;
 const current=data?.page??1,total=data?.total??0;
 const search=()=>{setQuery(text.trim());setPage(1)};
 const mutate=async()=>{
  if(!pending||readOnly||busy)return;
  setBusy(true);setPending(null);setNotice("");setError("");
  try{
   const result=await api<{removed:number}>(endpoint,pending==="clear"?{scope,action:"clear"}:{scope,action:"delete",id:pending.id});
   setNotice("已移除 "+result.removed+" 条缓存");
   changed();
  }catch(e){setError(errorMessage(e))}
  finally{await r.refresh();setBusy(false)}
 };
 return <Modal title={names[scope]+" DNS 缓存明细"} wide onClose={close}>
  <div className="cache-toolbar">
   <input aria-label="搜索缓存域名" placeholder="搜索域名" value={text} maxLength={253} onChange={e=>setText(e.target.value)} onKeyDown={e=>{if(e.key==="Enter")search()}}/>
   <Button onClick={search}>搜索</Button>
   <Button onClick={()=>{setText("");setQuery("");setPage(1);void r.refresh()}}>重置</Button>
   <Button onClick={()=>void r.refresh()}>刷新</Button>
   <Button variant="danger" disabled={readOnly||busy||!data?.[scope]?.entries} onClick={()=>setPending("clear")}>清空{names[scope]}缓存</Button>
  </div>
  <ErrorLine error={error||r.error}/>
  {notice&&<p role="status" className="feedback-message">{notice}</p>}
  <Table<Row> rows={data?.items??[]} rowKey={row=>row.id} paginate={false} keepHeaders columns={[
   {key:"domain",label:"域名",fixedWidth:210,render:r=><span title={r.domain}>{r.domain}</span>},
   {key:"type",label:"类型",render:r=>r.type},
   {key:"answer",label:"解析结果",render:r=><span title={r.answer}>{r.answer}</span>},
   {key:"ttl",label:"剩余 TTL",render:r=>r.ttl+" 秒"},
   {key:"state",label:"状态",render:r=>r.state},
   {key:"action",label:"操作",fixedWidth:84,render:r=><Button size="compact" disabled={readOnly||busy} onClick={()=>setPending(r)}>删除</Button>}
  ]}/>
  <div className="cache-toolbar">
   <span className="small muted">{data?"共 "+total+" 条 · 第 "+current+" / "+Math.max(1,Math.ceil(total/20))+" 页":r.error?"状态不可用":"读取中…"}</span>
   <Button size="compact" disabled={current<=1} onClick={()=>setPage(current-1)}>上一页</Button>
   <Button size="compact" disabled={current*20>=total} onClick={()=>setPage(current+1)}>下一页</Button>
  </div>
  {pending&&<Confirm danger title={pending==="clear"?"清空"+names[scope]+"缓存":"删除缓存记录"} message={pending==="clear"?"将立即清空该组全部缓存，包括当前搜索范围外的记录。后续请求会重新查询上游。":"将立即删除 "+pending.domain+" 的这条 "+pending.type+" 缓存。"} onClose={()=>setPending(null)} onConfirm={()=>void mutate()}/>}
 </Modal>
}

export function DNSCachePanel({value,readOnly,onChange}:{value:Dict;readOnly:boolean;onChange:(key:string,v:unknown)=>void}){
 const [scope,setScope]=useState<Lane|null>(null);
 const r=useResource<View>(endpoint,5000);
 const cfg=options(value.dns_cache);
 return <Panel className="dns-cache-panel" aria-label="DNS 缓存">
  <PageHeader title="DNS 缓存" actions={<Button onClick={()=>void r.refresh()}>刷新统计</Button>} description={<>
    <p>设置随页面底部「全部保存并应用」生效。TTL 上下限为 0 时沿用上游，最小 TTL 可能延长旧地址的使用时间。零 TTL 记录不缓存。</p>
    <p>否定缓存仅接受有效 SOA，时长只可缩短。过期保留为 0 时关闭兜底。直连仅在传输失败或熔断时兜底，代理可在临时失败时兜底。</p>
    <p>统计每 5 秒刷新。占用包含尚未替换的过期条目。命中率为本进程有效命中次数除以参与缓存查找的请求数，过期兜底单独计数。</p>
  </>}/>
  <ErrorLine error={r.error}/>
  {r.data?.ready===false&&<p className="small muted">智能 DNS 未监听，设置将在启用后生效。</p>}
  <div className="cache-lanes">{lanes.map(k=>{
   const o=cfg[k],name=names[k],stats=r.error?undefined:r.data?.[k];
   const change=(key:keyof Options,v:number|boolean)=>onChange("dns_cache",{...cfg,[k]:{...o,[key]:v}});
   const number=(key:Exclude<keyof Options,"negative"|"enabled">,label:string,min=0,max=86400,disabled=false)=>
    <Field label={label}><NumberInput aria-label={name+label} min={min} max={max} step={1} value={o[key]} disabled={readOnly||!o.enabled||disabled} onChange={e=>{if(e.target.value!=="")change(key,e.target.valueAsNumber)}}/></Field>;
   return <div key={k} className="cache-lane">
    <div className="cache-toolbar"><label className="check"><input type="checkbox" checked={o.enabled} disabled={readOnly} onChange={e=>change("enabled",e.target.checked)}/>{name}缓存</label>
     <Button ariaLabel={name+"缓存明细"} disabled={!stats} onClick={()=>setScope(k)}>查看明细</Button>
    </div>
    <div className="cache-stats">
     <span>当前状态 <b>{stats?stats.enabled?"已开启":"已关闭":"—"}</b></span>
     <span>占用 <b>{stats?stats.entries+" / "+stats.capacity+" ("+(100*stats.entries/stats.capacity).toFixed(1)+"%)":"—"}</b></span>
     <span>命中 <b>{stats?stats.hits+" 次":"—"}</b></span>
     <span>命中率 <b>{stats?.lookups?(100*stats.hits/stats.lookups).toFixed(1)+"%":"—"}</b></span>
     <span>过期兜底 <b>{stats?stats.stale_hits+" 次":"—"}</b></span>
    </div>
    <div className="cache-fields">
     {number("capacity","缓存容量（条）",1,16384)}
     <label className="check"><input type="checkbox" aria-label={name+"否定缓存"} checked={o.negative} disabled={readOnly||!o.enabled} onChange={e=>change("negative",e.target.checked)}/>否定缓存</label>
     {number("min_ttl","最小 TTL（秒）")}
     {number("max_ttl","最大 TTL（秒）")}
     {number("negative_ttl","否定 TTL 上限（秒）",0,86400,!o.negative)}
     {number("stale_seconds","过期保留（秒）")}
     {number("stale_ttl","兜底返回 TTL（秒）",1,300,!o.stale_seconds)}
    </div>
    <ErrorLine error={problem(o)}/>
   </div>
  })}</div>
  {scope&&<CacheDetails scope={scope} readOnly={readOnly} close={()=>setScope(null)} changed={()=>void r.refresh()}/>}
 </Panel>
}
