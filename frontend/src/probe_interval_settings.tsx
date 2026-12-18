import { useId, useState } from "react";
import { type Dict } from "./api";
import { Field, NumberInput, useResource } from "./ui";
import type { Act } from "./nodes";

// The monitor card and service settings edit the same active probes.
export function useProbeIntervals(module: string, act: Act) {
  const path = "/api/monitoring/probe-intervals?module=" + module;
  const r = useResource<Dict>(path, 15000);
  const id = useId();
  const xray = module === "xray";
  const min = xray ? 0 : 10;
  const [draft, setDraft] = useState<Record<string, string>>({});
  const keys = xray ? ["interval", "icmp_interval"] : ["interval"];
  const values = keys.map(k => draft[k] ?? String(r.data?.[k] ?? ""));
  const enabled = [r.data?.enabled, r.data?.icmp_enabled];
  const labels = xray ? ["真连接", "ICMP"] : ["主动"];
  const dirty = keys.some((k, i) => values[i] !== String(r.data?.[k] ?? ""));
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
          info={`与服务检测策略共用，保存后同步更新。范围 ${min}～3600 秒。${xray ? "0 表示暂停周期检测。" : ""}检测关闭时仍可预设间隔，保存不会开启检测或更改目标。`}>
          <NumberInput
            aria-label={label} aria-describedby={stateId} min={min} max={3600} disabled={!r.data}
            value={values[i]}
            onChange={e => setDraft({ ...draft, [key]: e.target.value })}
          />
        </Field>
      );
    }),
    matches: (seconds: number) => values.every(v => Number(v) === seconds),
    apply: (seconds: number) => {
      if (!r.data) return;
      setDraft(Object.fromEntries(keys.map((key, i) =>
        [key, paused(i) || (!values[i] && r.data?.[key] === 0) ? "0" : String(seconds)])));
    },
    issue: (history: number) => {
      const slow = active.find(v => v > history);
      if (slow) return `探测间隔为 ${slow} 秒，历史间隔更短也不会增加探测次数。`;
      if (active.some(v => history % v)) return "建议将历史间隔设为各项探测间隔的整数倍。";
    },
    validate: () => valid ? "" : `检测间隔须为 ${min}～3600 秒的整数`,
    discard: () => setDraft({}),
    save: async () => {
      if (!dirty) return true;
      if (!await act(path, Object.fromEntries(keys.map((k, i) => [k, Number(values[i])])))) return false;
      await r.refreshLatest();
      setDraft({});
      return true;
    },
  };
}
