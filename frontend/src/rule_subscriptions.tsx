import {ResourceManager} from "./rule_resources";
import { useState } from "react";
import { list, record, timestamp, type Dict } from "./api";
import { Button, ErrorLine, Modal, Table, useResource } from "./ui";
import { ActionMenu } from "./action_menu";
import { GeoLibraryDialog } from "./geo_library";
import { ruleDisplayName } from "./rule_names";

type Geo = "geoip" | "geosite";
type Entry = {
  key: string; name: string; refs: string[]; count: number; hours: number;
  updated: number; geo?: Geo; set?: Dict; slot: string; rollback?: boolean; source: boolean;
};
export function groupLabel(r: Dict) {
  if (r.system || r.layer === "fallback") return "系统规则";
  if (r.layer === "public_list" || r.layer === "direct_exception" || r.feed_url ||
      r.type === "subscription" || r.type === "geoip" || r.type === "geosite") return "订阅规则";
  return r.layer === "builtin" ? "预置规则" : "自定义规则";
}
function count(row: Dict) {
  return Number(row.targets_count ?? (Array.isArray(row.targets) ? row.targets.length : 0));
}
export function RuleSubscriptions({ sets, readOnly, pending, error, message, configure, update, onClose }: {
  sets: Dict[]; readOnly: boolean; pending: boolean; error: string; message: string;
  configure: (set: Dict, slot: string) => void;
  update: (id: string, slot: string, rollback: boolean) => void;
  onClose: () => void;
}) {
  const [geo, setGeo] = useState<Geo>();
  const library = useResource<Dict>("/api/rulesets/geo", 0);
  const status = useResource<Dict>("/api/rulesets/subscriptions", 15000);
  const lib = record(library.data?.library);
  const rows: Entry[] = (["geoip","geosite"] as const).map(kind => {
    const entry = record(lib[kind]);
    const refs = sets.flatMap(s => list(s.rules).filter(r => r.type === kind)
      .map(r => String(s.name) + " · " + String(r.name || r.targets_preview || kind)));
    return {key:"geo:"+kind, name:kind === "geoip" ? "GeoIP" : "GeoSite", geo:kind,
      refs, count:Number(entry.tags || 0), hours:Number(lib[kind+"_hours"] || 0),
      updated:Number(entry.updated || 0), source:!!entry.sha256, slot:kind};
  });
  for (const set of sets) {
    const rules = list(set.rules);
    const add = (slot:string, name:string, matched:Dict[], source:unknown, hours:unknown, updated:unknown) =>
      rows.push({key:set.id+":"+slot, name, set, slot, refs:[String(set.name), ...new Set(matched.map(ruleDisplayName))],
        hours:Number(hours || 0), updated:Number(updated || 0), source:!!source,
        count:matched.reduce((n,r)=>n+count(r),0), rollback:!!record(set.feed_previous)[slot]});
    const name = set.source_format === "ip-list" ? "IP 列表" : set.source_format === "json" ? "JSON 规则集" :
      set.profile === "bypass_cn" ? "直连域名列表" : "代理域名列表";
    add("main",set.source ? name : "配置规则源", rules.filter(r=>r.layer==="public_list"),set.source,set.auto_update && set.interval_hours,set.updated);
    if (set.profile === "gfwlist") add("exceptions","直连例外",rules.filter(r=>r.layer==="direct_exception"),true,set.exception_hours,set.direct_exceptions_updated);
    for (const rule of rules) if (rule.feed_url)
      add("row-"+rule.feed_id,String(rule.name || "独立列表"),[rule],rule.feed_url,rule.feed_hours,rule.feed_updated);
  }

  return <Modal className="rule-subscriptions" title="规则订阅管理" wide onClose={onClose}
    description="共享列表和 Geo 库独立保存，应用后所有引用同步生效。规则集订阅的手动更新和回退先写入草稿，保存分流配置后生效。回退后暂停该来源自动更新。">
    <ErrorLine error={error || library.error || status.error} />
    {(pending || message) && <p className="feedback-message" role="status">{pending ? "正在校验订阅数据…" : message}</p>}
    <ResourceManager readOnly={readOnly} sets={sets}/>
    <div className="management-toolbar"><strong>共享规则库与规则集订阅</strong></div>
    <Table rows={rows} rowKey={r=>r.key} columnSizingKey="rule-subscriptions" columns={[
      {key:"name",label:"订阅",fixedWidth:132,render:r=>r.name},
      {key:"refs",label:"引用规则",render:r=>r.refs.length===1 ? r.refs[0] : r.refs.length ?
        <details><summary>{r.refs[0]}{r.refs.length>1 ? " · "+(r.set?r.refs.length-1:r.refs.length)+" 项":""}</summary>
          {r.refs.slice(1).map((ref,i)=><div key={i}>{ref}</div>)}</details>:"暂无引用"},
      {key:"count",label:"数据量",render:r=>r.count.toLocaleString()+(r.geo?" 个标签":" 条")},
      {key:"period",label:"更新方式",render:r=>r.hours ? r.hours+" 小时" : "手动"},
      {key:"updated",label:"上次更新",render:r=>r.updated ? timestamp(r.updated) : "—"},
      {key:"status",label:"更新结果",render:r=>{
        const last=record(status.data?.[r.key]);
        if(r.set && status.data && r.updated>Number(last.applied||0))return "待应用";
        return Number(last.at)>r.updated ? <span title={timestamp(last.at)}>{String(last.status)}</span> :
          r.updated?"已更新":r.count?"已有数据":r.source?"待更新":"未配置";
      }},
      {key:"actions",label:"操作",render:r=>r.geo ?
        <Button disabled={pending} onClick={()=>{sessionStorage.setItem("foxray:geo-kind",r.slot);setGeo(r.geo);}}>管理</Button> :
        <ActionMenu label={r.name+" · "+r.refs[0]} items={[
          {label:"配置订阅",disabled:pending||readOnly,onClick:()=>configure(r.set!,r.slot)},
          {label:"立即更新",disabled:!r.source||pending||readOnly,onClick:()=>update(String(r.set!.id),r.slot,false)},
          {label:"回退上一版",disabled:!r.rollback||pending||readOnly,onClick:()=>update(String(r.set!.id),r.slot,true)},
        ]}/>},
    ]} />
    {geo && <GeoLibraryDialog readOnly={readOnly} onClose={()=>{setGeo(undefined);void library.refreshLatest();}} />}
  </Modal>;
}
