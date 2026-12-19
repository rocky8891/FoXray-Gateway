import { useId, useState } from "react";
import { type Dict } from "./api";
import { AddressInput, Field, NumberInput, useResource } from "./ui";
import type { Act } from "./nodes";

// The monitor card and service settings edit the same active probes.
export function useProbeIntervals(module: string, act: Act) {
  const path = "/api/monitoring/probe-intervals?module=" + module;
  const r = useResource<Dict>(path, 15000);
  const id = useId();
  const xray = module === "xray";
  const warp = module === "warp";
  const min = xray ? 0 : 10;
  const [draft, setDraft] = useState<Record<string, string>>({});
  const keys = xray ? ["interval", "icmp_interval"] : ["interval"];
  const values = keys.map(k => draft[k] ?? String(r.data?.[k] ?? ""));
  const enabled = [r.data?.enabled, r.data?.icmp_enabled];
  const labels = xray ? ["真连接", "ICMP"] : ["主动"];
  const timeout = draft.timeout ?? String(r.data?.timeout ?? 10);
  const target = draft.latency_url ?? String(r.data?.latency_url ?? "");
  const dirty = Object.keys(draft).some(k => draft[k] !== String(r.data?.[k] ?? ""));
  const valid = values.every(v => /^\d+$/.test(v) && Number(v) >= min && Number(v) <= 3600);
  const active = values.map(Number).filter((v, i) => v > 0 && enabled[i]);
  const paused = (i: number) => xray && values[i] !== "" && Number(values[i]) === 0;
  return {
    ready: !!r.data,
    error: r.error,
    dirty,
    fields: keys.map((key, i) => {
      const label = labels[i] + "检测间隔（秒）";
      const state = enabled[i] === false ? "已关闭"
        : paused(i) ? (r.data?.[key] === 0 ? "已暂停" : "保存后暂停")
        : enabled[i] && r.data?.[key] === 0 && Number(values[i]) > 0 ? "保存后恢复" : "";
      const stateId = state ? id + "-" + key : undefined;
      return (
        <Field key={key} label={label}
          titleExtra={state && <span className="probe-interval-state" id={stateId}>{state}</span>}
          info={warp ? "范围 10～3600 秒。在上方「监控项开关」启停延迟监控。修改间隔不会开启检测。" : `与服务检测策略共用，保存后同步更新。范围 ${min}～3600 秒。${xray ? "0 表示暂停周期检测。" : ""}检测关闭时仍可预设间隔，保存不会开启检测或更改目标。`}>
          <NumberInput
            aria-label={label} aria-describedby={stateId} min={min} max={3600} disabled={!r.data}
            value={values[i]}
            onChange={e => setDraft({ ...draft, [key]: e.target.value })}
          />
        </Field>
      );
    }),
    timeoutField: warp && <Field label="单次超时（秒）" info="每次 HTTP 请求的最长等待时间，范围 1～60 秒。">
      <NumberInput min={1} max={60} disabled={!r.data} value={timeout} aria-label="单次超时（秒）" onChange={e => setDraft({...draft, timeout:e.target.value})}/>
    </Field>,
    targetField: warp && <Field label="真连接检测地址" info="周期检测、手动真连接检测和端点优选共用。变更地址会影响前后数据的可比性。">
      <AddressInput kind="latency" value={target} disabled={!r.data} onChange={v => setDraft({...draft, latency_url:v})}/>
    </Field>,
    matches: (seconds: number) => values.every(v => Number(v) === seconds),
    apply: (seconds: number, restore = false) => {
      if (!r.data) return;
      if (restore && warp) {
        setDraft({interval: String(seconds), timeout: "10", latency_url: "https://www.google.com/generate_204"});
        return;
      }
      setDraft(old => ({ ...old, ...Object.fromEntries(keys.map((key, i) =>
        [key, paused(i) || (!values[i] && r.data?.[key] === 0) ? "0" : String(seconds)])) }));
    },
    issue: (history: number) => {
      const slow = active.find(v => v > history);
      if (slow) return `探测间隔为 ${slow} 秒，历史间隔更短也不会增加探测次数。`;
      if (active.some(v => history % v)) return "建议将历史间隔设为各项探测间隔的整数倍。";
    },
    validate: () => {
      if (!valid) return `检测间隔须为 ${min}～3600 秒的整数`;
      if (warp) {
        if (!/^\d+$/.test(timeout) || Number(timeout) < 1 || Number(timeout) > 60) return "单次超时须为 1～60 秒的整数";
        try {
          const url = new URL(target);
          if (!/^https?:$/.test(url.protocol) || url.username || url.password) return "请使用不含认证信息的 HTTP(S) 地址";
        } catch { return "请输入有效的 HTTP(S) 检测地址"; }
      }
      return "";
    },
    discard: () => setDraft({}),
    save: async () => {
      if (!dirty) return true;
      const data = Object.fromEntries(keys.map((k, i) => [k, Number(values[i])]));
      if (!await act(path, warp ? { ...data, timeout: Number(timeout), latency_url: target.trim() } : data)) return false;
      await r.refreshLatest();
      setDraft({});
      return true;
    },
  };
}
