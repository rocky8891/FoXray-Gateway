import { useState } from "react";
import { RefreshCw, Search } from "lucide-react";
import { ActionMenu } from "./action_menu";
import { AdaptiveSearch } from "./adaptive_search";
import { CompactFilters, ListFilter, ResetFilters, SortHeading } from "./list_controls";
import { ExportButton, useRowSelection } from "./resource_controls";
import { ErrorLine, Field, JsonDetails, Modal, PageHeader, Panel, Table, type Column } from "./ui";
import type { Dict } from "./api";

const widthKey = "dnsmasq-forwarding-rules-v1";
export function DNSMasqRules({rows:sourceRows,issues,readOnly,refresh,onEdit,title="dnsmasq 转发规则"}:{title?:string;rows:Dict[];issues:string[];readOnly:boolean;refresh:()=>Promise<unknown>;onEdit:(row:Dict)=>void}) {
 const [query,setQuery]=useState(""),[filters,setFilters]=useState<Record<string,string>>({}),[sort,setSort]=useState({key:"source",direction:1}),[details,setDetails]=useState<Dict>();
 const editable=(row:Dict)=>row.editable&&!readOnly?"可编辑":"只读";
 const columnValue=(row:Dict,key:string):string|number=>key==="domain_count"?Number(row.domain_count||0):key==="editable"?editable(row):String(row[key]||"");
 const rows=sourceRows.filter(row=>[row.source,row.upstream,...(row.samples as string[]||[]),editable(row)].join(" ").toLowerCase().includes(query.toLowerCase())&&Object.entries(filters).every(([key,value])=>!value||String(columnValue(row,key))===value)).sort((a,b)=>{
  const x=columnValue(a,sort.key),y=columnValue(b,sort.key);return (typeof x==="number"&&typeof y==="number"?x-y:String(x).localeCompare(String(y),undefined,{numeric:true}))*sort.direction;
 });
 const selection=useRowSelection(rows,row=>String(row.id));
 const setFilter=(key:string,value:string)=>{setFilters(old=>({...old,[key]:value}));selection.setSelected(new Set())};
 const heading=(key:string,label:string,filter=false)=><span className="table-heading-tools"><SortHeading label={label} direction={sort.key===key?sort.direction:undefined} onClick={()=>setSort({key,direction:sort.key===key?-sort.direction:1})}/>{filter&&<ListFilter label={label+"筛选"} column active={!!filters[key]}><Field label={label}><select aria-label={label+"筛选值"} value={filters[key]||""} onChange={e=>setFilter(key,e.target.value)}><option value="">全部</option>{[...new Set(sourceRows.map(row=>String(columnValue(row,key))))].sort().map(v=><option key={v} value={v}>{key==="source"?v.split("/").pop():v}</option>)}</select></Field><button type="button" className="button secondary" onClick={()=>setFilter(key,"")}>重置</button></ListFilter>}</span>;
 const columns:Column<Dict>[]=[
  selection.column,
  {key:"serial",label:"序号",render:(_,i)=>i+1},
  {key:"source",label:"配置来源",heading:heading("source","配置来源",true),render:row=><span title={String(row.source)}>{String(row.source).split("/").pop()}</span>},
  {key:"upstream",label:"上游",heading:heading("upstream","上游"),render:row=>String(row.upstream||"本地域名")},
  {key:"domain_count",label:"匹配范围",heading:heading("domain_count","匹配范围"),className:"dnsmasq-match-column",render:row=><>{[Number(row.default_count)>0?"默认转发":"",Number(row.domain_count)>0?`${row.domain_count} 个域名条件`:""].filter(Boolean).join(" · ")}<small title={(row.samples as string[]||[]).join(", ")}>{(row.samples as string[]||[]).join(", ")}</small></>},
  {key:"editable",label:"管理状态",heading:heading("editable","管理状态",true),render:row=><span className={editable(row)==="可编辑"?"accent":"muted"}>{editable(row)}</span>},
  {key:"actions",label:"操作",render:row=><ActionMenu label={"dnsmasq "+String(row.upstream)} items={[{label:"详情",onClick:()=>setDetails(row)},{label:"编辑上游",disabled:readOnly||!row.editable,title:row.editable?undefined:"此条目由统一 DNS 策略管理或包含未支持的选择器",onClick:()=>onEdit(row)}]}/>},
 ];
 return <Panel className="dns-panel dnsmasq-rules-panel management-panel">
  <PageHeader title={title} description="按配置来源和上游汇总已读取的转发项。支持搜索、列排序、筛选和导出；编辑上游仍保留全部域名条件，先预览再应用。"/>
  <CompactFilters label="dnsmasq 转发规则筛选" active={Object.values(filters).some(Boolean)} before={<button type="button" className="button secondary" onClick={()=>void refresh()}><RefreshCw size={16}/>刷新</button>} actions={<ExportButton name="dnsmasq转发规则" rows={selection.chosen.length?selection.chosen:rows} columns={[["配置来源",row=>row.source],["上游",row=>row.upstream],["域名条件数",row=>row.domain_count],["默认转发数",row=>row.default_count],["管理状态",editable]]}/>} reset={<ResetFilters active={!!query||Object.values(filters).some(Boolean)} selectedCount={selection.chosen.length} summary={`${rows.length} 项`} onClick={()=>{setQuery("");setFilters({});selection.setSelected(new Set())}}/>}>
   <AdaptiveSearch tableWidthKey={widthKey}><Search size={18}/><input aria-label="搜索 dnsmasq 转发规则" placeholder="查询配置来源、上游或域名" value={query} onChange={e=>{setQuery(e.target.value);selection.setSelected(new Set())}}/></AdaptiveSearch>
   <Field label="配置来源"><select aria-label="dnsmasq 配置来源筛选" value={filters.source||""} onChange={e=>setFilter("source",e.target.value)}><option value="">全部来源</option>{[...new Set(sourceRows.map(row=>String(row.source)))].sort().map(v=><option key={v} value={v}>{v.split("/").pop()}</option>)}</select></Field>
   <Field label="管理状态"><select aria-label="dnsmasq 管理状态筛选" value={filters.editable||""} onChange={e=>setFilter("editable",e.target.value)}><option value="">全部状态</option><option value="可编辑">可编辑</option><option value="只读">只读</option></select></Field>
  </CompactFilters>
  {issues.map((issue,i)=><ErrorLine key={i} error={issue}/>)}
  <Table columnSizingKey={widthKey}
          paginationResetKey={JSON.stringify([query, filters, sort])} keepHeaders rows={rows} total={sourceRows.length} selectedCount={selection.chosen.length} rowKey={row=>String(row.id)} columns={columns}/>
  {details&&<Modal title="dnsmasq 转发规则详情" onClose={()=>setDetails(undefined)} wide><JsonDetails data={details}/></Modal>}
 </Panel>;
}
