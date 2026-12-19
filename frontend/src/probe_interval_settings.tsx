import { useState } from "react";
import { type Dict } from "./api";
import { AddressInput, Field, NumberInput, useResource } from "./ui";
import type { Act } from "./nodes";

type Edit = { value: string; original: unknown };

// Both entry points edit the same saved fields. Polls can rebase untouched
// fields without silently rebasing the original value of an active edit.
export function useProbeIntervals(module: string, act: Act) {
  const path = "/api/monitoring/probe-intervals?module=" + module;
  const r = useResource<Dict>(path, 15000);
  const xray = module === "xray";
  const http = xray || module === "warp";
  const min = xray ? 1 : 10;
  const [draft, setDraft] = useState<Record<string, Edit>>({});
  const value = (k: string) => draft[k]?.value ?? String(r.data?.[k] ?? "");
  const edit = (fields: Record<string,string>) => setDraft(old => {
    const next = {...old};
    for (const [key, v] of Object.entries(fields)) {
      if (v === String(r.data?.[key])) delete next[key];
      else next[key] = { value: v, original: old[key]?.original ?? r.data?.[key] };
    }
    return next;
  });
  const interval = value("interval"), mode = value("mode"), target = value("latency_url");
  const paused = http && (mode === "off" || r.data?.module_enabled === false);
  const changes: Dict = {}, expected: Dict = {};
  for (const [key, field] of Object.entries(draft)) {
    const v = key === "mode" || key === "latency_url" ? field.value.trim() : Number(field.value);
    if (v !== r.data?.[key] || field.value === "") {
      changes[key] = v;
      expected[key] = field.original;
    }
  }
  const valid = (key:string,lo:number,hi:number) =>
    /^\d+$/.test(value(key)) && Number(value(key)) >= lo && Number(value(key)) <= hi;
  const action = xray ? "自动选路和故障切换" : "自动优选";
  const label = http ? "检测间隔（秒）" : "主动检测间隔（秒）";
  const numeric = (key:string, title:string, lo:number, hi:number, info:string) =>
    <Field label={title} info={info}>
      <NumberInput aria-label={title} min={lo} max={hi} disabled={!r.data}
        value={value(key)} onChange={e => edit({[key]:e.target.value})}/>
    </Field>;
  return {
    ready: !!r.data, error: r.error, dirty: Object.keys(changes).length > 0,
    modeField: http && <Field label="检测模式" info={<ul>
      <li>完整监控：更新健康状态并记录真连接历史。</li>
      <li>仅健康检测：继续检测及{action}，不新增真连接历史。</li>
      <li>关闭：暂停周期检测、记录和{action}，保留手动检测和已有历史。</li>
      <li>{action}仍需满足对应策略。{xray && "ICMP 检测独立设置。"}</li>
    </ul>} titleExtra={r.data?.module_enabled === false && <span className="probe-interval-state">总开关已关闭</span>}>
      <select aria-label="检测模式" disabled={!r.data} value={mode} onChange={e=>edit({
        mode:e.target.value, ...(interval==="0" && e.target.value!=="off" ? {interval:"60"} : {})
      })}>
        <option value="full">完整监控</option>
        <option value="health">仅健康检测</option>
        <option value="off">关闭</option>
      </select>
    </Field>,
    fields: <Field label={label} titleExtra={!http && r.data?.enabled === false && <span className="probe-interval-state">已关闭</span>}
      info={"范围 "+min+"～3600 秒。修改参数不会自动开启检测。"}>
      <NumberInput aria-label={label} min={xray && mode==="off" && interval==="0" ? 0 : min} max={3600}
        disabled={!r.data} value={interval} onChange={e=>edit({interval:e.target.value})}/>
    </Field>,
    timeoutField: http && numeric("timeout","单次超时（秒）",1,60,"每次 HTTP 请求的最长等待时间，范围 1～60 秒。"),
    concurrencyField: xray && numeric("latency_concurrency","检测并发数",1,10,"同时检测的节点数，范围 1～10。"),
    targetField: http && <Field label="真连接检测地址" info={"周期和手动检测共用此地址。"+(xray?"":"端点优选也使用此地址。")+"更换目标会影响历史对比。"}>
      <AddressInput kind="latency" value={target} disabled={!r.data} onChange={latency_url=>edit({latency_url})}/>
    </Field>,
    matches: (seconds:number) => Number(interval)===seconds,
    apply: (seconds:number, restore=false) => {
      if (!r.data) return;
      const fields: Record<string,string> = {interval:String(seconds)};
      if (restore && http) {
        fields.timeout="10";
        fields.latency_url="https://www.google.com/generate_204";
        if (xray) fields.latency_concurrency="4";
      }
      edit(fields);
    },
    issue: (history:number) => {
      if (paused || (http ? mode!=="full" : !r.data?.enabled) || Number(interval)<=0) return;
      if (Number(interval)>history) return "历史间隔短于检测间隔，不会增加检测次数。";
      if (history%Number(interval)) return "建议将历史间隔设为检测间隔的整数倍。";
    },
    validate: () => {
      if (!valid("interval",min,3600) && !(xray && mode==="off" && interval==="0" && !draft.interval))
        return "检测间隔须为 "+min+"～3600 秒的整数";
      if (http) {
        if (!valid("timeout",1,60)) return "单次超时须为 1～60 秒的整数";
        if (xray && !valid("latency_concurrency",1,10)) return "检测并发数须为 1～10 的整数";
        try {
          const url=new URL(target);
          if (!/^https?:$/.test(url.protocol)||url.username||url.password) return "请使用不含认证信息的 HTTP(S) 地址";
        } catch {return "请输入有效的 HTTP(S) 检测地址";}
      }
      return "";
    },
    discard: () => setDraft({}),
    save: async () => {
      if (!Object.keys(changes).length) return true;
      const ok = await act(path, http ? {changes,expected} : changes);
      await r.refreshLatest();
      if (ok) setDraft({});
      return ok;
    },
  };
}
