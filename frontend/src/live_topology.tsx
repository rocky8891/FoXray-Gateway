import { useEffect, useState } from "react";
import { api, record, type Dict, type State } from "./api";
import { ModalNote, Button, ErrorLine, Field, Modal, NumberInput, PageHeader, Panel, SettingsSection, useResource } from "./ui";

const initial = { enabled: true, refresh_seconds: 5, retention_minutes: 10, capacity: 10000 };
const defaults = { enabled: true, dns: { ...initial }, proxy: { ...initial } };
type Settings = typeof defaults;
type Response = Settings & { revision: string };
type DiagnosticResponse = { active: boolean; started?: number; expires?: number; minutes?: number; last?: Dict };
const path = "/api/monitoring/topology";
const lanes = [["dns", "DNS"], ["proxy", "代理"]] as const;
const fields = [
  ["refresh_seconds", "自动刷新（秒）", 3600],
  ["retention_minutes", "最近时间（分钟）", 60],
  ["capacity", "最多保留（条）", 100000],
] as const;
const presets = [
  ["daily", "日常运行 · 5 秒 / 10 分钟 / 1 万条", { refresh_seconds: 5, retention_minutes: 10, capacity: 10000 }],
  ["traffic", "高流量 · 10 秒 / 15 分钟 / 3 万条", { refresh_seconds: 10, retention_minutes: 15, capacity: 30000 }],
  ["diagnostic", "深度排障 · 5 秒 / 30 分钟 / 10 万条", { refresh_seconds: 5, retention_minutes: 30, capacity: 100000 }],
] as const;

export function liveTopology(state: State): Settings {
  const saved = record(state.monitoring_items?._topology);
  const inherited = { ...initial, refresh_seconds: Number(state.manager_settings.live_refresh_seconds || 5) };
  return {
    enabled: record(state.monitoring_items?._modules).live_topology !== false,
    dns: { ...inherited, ...record(saved.dns) },
    proxy: { ...inherited, ...record(saved.proxy) },
  };
}

export function LiveTopologySettings({ state }: { state: State }) {
  const current = liveTopology(state);
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [diagnosticOpen, setDiagnosticOpen] = useState(false);
  const toggle = async () => {
    setError("");
    setBusy(true);
    try {
      await api<Response>(path, { enabled: !current.enabled });
    } catch (e) {
      setError(e instanceof Error ? e.message : "实时拓扑总开关保存失败");
    } finally {
      setBusy(false);
    }
  };
  return (
    <Panel>
      <PageHeader
        title="实时拓扑设置"
        description="此处与全局设置共用一个总开关。关闭后停止两类拓扑采集与刷新，立即清空内存记录。解析、转发、诊断及连接统计继续运行。"
        actions={<div className="actions">
          <Button disabled={busy || state.read_only} onClick={() => { setError(""); setOpen(true); }}>配置实时拓扑</Button>
          <Button disabled={busy || state.read_only} onClick={() => { setError(""); setDiagnosticOpen(true); }}>临时排障采集</Button>
          <Button variant={current.enabled ? "danger" : "secondary"} disabled={busy || state.read_only} onClick={() => void toggle()}>
            {current.enabled ? "一键关闭实时拓扑" : "开启实时拓扑总开关"}
          </Button>
        </div>}
      />
      <div className="live-topology-status-grid" role="status">
        {lanes.map(([id, label]) => {
          const lane = current[id];
          const enabled = current.enabled && lane.enabled;
          return <div className="live-topology-status-card" key={id}>
            <span className="muted">{label} 实时拓扑</span>
            <strong className={enabled ? "good" : "muted"}>{enabled ? "已开启" : current.enabled ? "已关闭" : "总开关已关闭"}</strong>
            <span className="small muted">每 {lane.refresh_seconds} 秒刷新 · 最近 {lane.retention_minutes} 分钟 · 最多 {lane.capacity} 条</span>
          </div>;
        })}
      </div>
      <ErrorLine error={error}/>
      {open && <TopologyDialog close={() => setOpen(false)} />}
      {diagnosticOpen && <DiagnosticDialog close={() => setDiagnosticOpen(false)} />}
    </Panel>
  );
}

function DiagnosticDialog({ close }: { close: () => void }) {
  const res = useResource<DiagnosticResponse>("/api/monitoring/topology/diagnostic", 0);
  const [minutes, setMinutes] = useState(15);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => { if (res.data?.active && res.data.minutes) setMinutes(res.data.minutes); }, [res.data]);
  const act = async (body: Dict) => {
    setBusy(true); setError("");
    try { await api<DiagnosticResponse>("/api/monitoring/topology/diagnostic", body); await res.refreshLatest(); }
    catch (e) { setError(e instanceof Error ? e.message : "临时排障采集操作失败"); }
    finally { setBusy(false); }
  };
  const active = Boolean(res.data?.active);
  return <Modal title="临时排障采集" onClose={() => { if (!busy) close(); }}>
    <ModalNote>临时开启 DNS 与代理实时拓扑，结束后自动恢复原设置。采集数据只保留在内存，报告仅包含统计和状态，不包含凭据。</ModalNote>
    {active ? <p role="status">正在采集 · {res.data?.minutes} 分钟窗口，预计 {res.data?.expires ? new Date(res.data.expires*1000).toLocaleString() : "—"} 自动恢复。</p> : <Field label="采集时长"><select value={minutes} disabled={busy} onChange={e=>setMinutes(Number(e.target.value))}><option value={15}>15 分钟</option><option value={30}>30 分钟</option><option value={60}>60 分钟</option></select></Field>}
    {res.data?.last && <pre className="small" style={{whiteSpace:"pre-wrap",overflowWrap:"anywhere"}}>{JSON.stringify(res.data.last,null,2)}</pre>}
    <ErrorLine error={error || res.error}/>
    <div className="modal-actions">{active ? <Button variant="danger" disabled={busy} onClick={()=>void act({action:"stop"})}>结束并恢复设置</Button> : <Button variant="primary" disabled={busy} onClick={()=>void act({minutes})}>开始采集</Button>}<Button disabled={busy} onClick={close}>关闭</Button></div>
  </Modal>;
}

function TopologyDialog({ close }: { close: () => void }) {
  const res = useResource<Response>(path, 0);
  const [draft, setDraft] = useState<Response>();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [preset, setPreset] = useState("custom");
  const value = draft || res.data;
  const invalid = value && lanes.some(([id]) => fields.some(([k, , max]) =>
    !Number.isInteger(value[id][k]) || value[id][k] < 1 || value[id][k] > max));
  const save = async () => {
    if (!draft || saving || invalid) return;
    setSaving(true);
    setError("");
    try {
      await api<Response>(path, draft);
      close();
    } catch (e) {
      setError(e instanceof Error ? e.message : "实时拓扑保存失败");
    } finally {
      setSaving(false);
    }
  };
  return (
    <Modal title="实时拓扑设置" wide className="live-topology-editor" onClose={() => { if (!saving) close(); }}>
      {value && <>
        <label className="check">
          <input type="checkbox" checked={value.enabled} disabled={saving}
            onChange={e => { setPreset("custom"); setDraft({ ...value, enabled: e.target.checked }); }} />
          DNS &amp; 代理实时拓扑总开关
        </label>
        <ModalNote>时间或条数先达到上限时淘汰最早记录。关闭任一拓扑会清空该类记录。总开关关闭时保留下方设置，重新开启后生效。</ModalNote>
        <Field label="参数组合" info="选择组合后仍可逐项修改；修改任一字段后自动标记为自定义。">
          <select value={preset} disabled={saving} onChange={e=>{
            const next=presets.find(([id])=>id===e.target.value);
            setPreset(e.target.value);
            if(next){
              const values=next[2];
              setDraft({...value, dns:{...value.dns,...values}, proxy:{...value.proxy,...values}});
            }
          }}>
            <option value="custom">自定义</option>
            {presets.map(([id,label])=><option key={id} value={id}>{label}</option>)}
          </select>
        </Field>
        {lanes.map(([id, label]) => (
          <SettingsSection key={id}>
            <label className="check">
              <input type="checkbox" checked={value[id].enabled} disabled={saving}
                onChange={e => { setPreset("custom"); setDraft({ ...value, [id]: { ...value[id], enabled: e.target.checked } }); }} />
              {label} 实时拓扑
            </label>
            <div className="form-grid">
              {fields.map(([key, title, max]) => (
                <Field key={key} label={title} validateNumber error={!Number.isInteger(value[id][key]) || value[id][key]<1 || value[id][key]>max ? label+" "+title+"需为 1～"+max+" 的整数":undefined} info={"允许范围为 1～" + max + " 的整数"}>
                  <NumberInput aria-label={label + " " + title} min={1} max={max} step={1} disabled={saving}
                    value={value[id][key]}
                    onChange={e => { setPreset("custom"); setDraft({ ...value, [id]: { ...value[id], [key]: Number(e.target.value) } }); }} />
                </Field>
              ))}
            </div>
          </SettingsSection>
        ))}
      </>}
      {res.loading && !value && <p role="status">正在读取实时拓扑配置…</p>}
      <ErrorLine error={error || res.error} />
      {invalid && <button type="button" className="link-button" onClick={e=>{
        const field=e.currentTarget.closest("dialog")?.querySelector<HTMLElement>('[aria-invalid="true"]');
        field?.closest(".field")?.scrollIntoView({block:"center"});
        field?.focus({preventScroll:true});
      }}>定位第一个错误</button>}
      <div className="modal-actions">
        <Button disabled={!value || saving} onClick={() => value && setDraft({ ...defaults, revision: value.revision })}>恢复默认</Button>
        <Button disabled={saving} onClick={() => { setDraft(undefined); setError(""); void res.refreshLatest(); }}>放弃修改</Button>
        <Button variant="primary" disabled={!draft || saving || !!invalid} onClick={() => void save()}>保存并应用</Button>
      </div>
    </Modal>
  );
}
