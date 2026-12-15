import { type Column, Button, Field } from "./ui";
import { FilterInput, ListFilter, SortHeading } from "./list_controls";
export type ObservationFilters = Record<string,{text?:string;min?:string;max?:string}>;
export type ObservationSort = {key:string;direction:number};
export function observationQuery(search:string,node:string,page:number,size:number,filters:ObservationFilters,sort:ObservationSort) {
 const q=new URLSearchParams({q:search,node,page:String(page),page_size:String(size),sort:sort.key,direction:sort.direction===1?"asc":"desc"});
 for(const [key,f] of Object.entries(filters)) {
  if(f.text)q.set("f_"+key,f.text);
  for(const bound of ["min","max"] as const)if(f[bound])q.set(bound+"_"+key,key==="time"?String(new Date(f[bound]!).getTime()/1000):f[bound]!);
 }
 return q;
}
export function observationColumns<T>(columns:Column<T>[],filters:ObservationFilters,sort:ObservationSort,setFilters:(updater:ObservationFilters|((old:ObservationFilters)=>ObservationFilters))=>void,setSort:(s:ObservationSort)=>void,options:Record<string,string[][]>) {
 return columns.map(c=>{
  if(["sequence","actions"].includes(c.key))return c;
  const f=filters[c.key]||{},set=(patch:typeof f)=>setFilters(old=>({...old,[c.key]:{...old[c.key],...patch}}));
  return {...c,sortDirection:(sort.key===c.key?(sort.direction===1?"ascending":"descending"):"none") as "ascending"|"descending"|"none",heading:<span className="table-heading-tools">
   <SortHeading label={c.label} direction={sort.key===c.key?sort.direction:undefined} onClick={()=>setSort({key:c.key,direction:sort.key===c.key?-sort.direction:c.key==="time"?-1:1})}/>
   <ListFilter label={c.label+"筛选"} column active={!!(f.text||f.min||f.max)}>
    {c.key==="time"||c.key==="duration_ms"?(["min","max"] as const).map(bound=><Field key={bound} label={bound==="min"?"从／最小值":"至／最大值"}><FilterInput aria-label={c.label+(bound==="min"?"起点":"终点")} type={c.key==="time"?"datetime-local":"number"} value={f[bound]||""} onCommit={v=>set({[bound]:v})}/></Field>):<Field label={c.label}>{options[c.key]?<select aria-label={c.label+"筛选值"} value={f.text||""} onChange={e=>set({text:e.target.value})}><option value="">全部</option>{options[c.key].map(([value,label])=><option key={value} value={value}>{label}</option>)}</select>:<FilterInput aria-label={c.label+"筛选值"} placeholder="包含关键词（回车或点完成）" value={f.text||""} onCommit={v=>set({text:v})}/>}</Field>}
    <Button onClick={()=>setFilters(old=>{const next={...old};delete next[c.key];return next})}>清除此列筛选</Button>
   </ListFilter>
  </span>};
 });
}
