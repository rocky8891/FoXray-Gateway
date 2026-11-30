import { hasChanges } from "./settings_save";
import { NumberInput } from "./ui";
import { WireGuardServicePanel } from "./version_panel";
import type { TimeRange } from "./time_range";
import { TrafficPage } from "./traffic";
import { History } from "./views";
import { useState } from "react";
import { NetworkPage } from "./network";
import { ModuleHeading } from "./hubs";
import { SaveCard, SettingsSaveProvider } from "./settings_save";
import {
  Panel,
  PageHeader,
  Field,
  ErrorLine,
  SettingsSection,
  Table,
  useResource,
} from "./ui";
import { list, record, type Dict, type State, type Node } from "./api";
import type { Act } from "./nodes";
const defaults = {
  enabled: false,
  interval: 60,
  count: 3,
  size: 56,
  timeout: 2,
  peer_targets: {},
};
function PeerICMPTargets({ interfaces, policy, onChange }: {
  interfaces: Dict[];
  policy: Dict;
  onChange: (targets: Dict) => void;
}) {
  const targets = record(policy.peer_targets);
  const rows = interfaces.flatMap(iface => list(iface.peers).flatMap((peer, index) => {
    if (!peer.public_key) return [];
    return [{ id: `${iface.name}|${peer.public_key}`, name: `${iface.name} · Peer ${index + 1}` }];
  }));
  const settings = (id: string) => ({ enabled: false, mode: "auto", target: "", ...record(targets[id]) });
  const update = (id: string, field: Dict) => onChange({ ...targets, [id]: { ...settings(id), ...field } });
  return <Table
    columnSizingKey="wg-peer-icmp-targets"
    rows={rows}
    rowKey={row => row.id}
    columns={[
      { key: "name", label: "接口 / Peer", render: row => row.name },
      { key: "enabled", label: "ICMP 延迟检测", render: row =>
        <input type="checkbox" aria-label={`${row.name} ICMP 延迟检测`} checked={settings(row.id).enabled === true}
          onChange={e => update(row.id, { enabled: e.target.checked })} /> },
      { key: "mode", label: "识别方式", render: row =>
        <select aria-label={`${row.name} 识别方式`} value={String(settings(row.id).mode)}
          onChange={e => update(row.id, { mode: e.target.value, target: "" })}>
          <option value="auto">自动识别</option>
          <option value="manual">手动指定</option>
        </select> },
      { key: "target", label: "对端隧道 IP", render: row => {
        const cfg = settings(row.id);
        return <input aria-label={`${row.name} 对端隧道 IP`} value={String(cfg.target)}
          placeholder={cfg.mode === "auto" ? "保存后显示识别结果" : "IPv4 或 IPv6"}
          readOnly={cfg.mode === "auto"}
          onChange={e => update(row.id, { target: e.target.value })} />;
      } },
    ]}
  />;
}
export function WireGuardSettings({ act }: { act: Act }) {
  const r = useResource<Dict>("/api/wireguard/monitor-policy", 10000),
    wg = useResource<Dict>("/api/network/wireguard", 10000);
  const [draft, setDraft] = useState<Dict | null>(null);
  const p: Dict = draft || r.data || defaults;
  const set = (k: string, v: unknown) => setDraft({ ...p, [k]: v });
  return (
    <div className="module-service-settings wireguard-service-settings">
    <SettingsSaveProvider expected={1}>
      <WireGuardServicePanel act={act} />
      <Panel className="compact-settings-card">
        <PageHeader
          title="ICMP 探测"
          description="每个 Peer 可单独开启延迟检测，目标为其对端隧道 IP。自动识别需要唯一候选。Peer 状态探测在接口编辑中独立配置。"
        />
        <ErrorLine error={r.error || wg.error} />
        <SettingsSection>
          <label className="check">
            <input
              type="checkbox"
              checked={!!p.enabled}
              onChange={(e) => set("enabled", e.target.checked)}
            />
            启用 WireGuard ICMP 探测
          </label>
          <div className="form-grid wg-probe-intervals">
            {[
              ["interval", "探测间隔（秒）", 10, 3600],
              ["count", "每轮包数", 1, 10],
              ["size", "包大小（字节）", 0, 1400],
              ["timeout", "每包超时（秒）", 1, 5],
            ].map(([k, l, min, max]) => (
              <Field key={String(k)} label={String(l)}>
                <NumberInput
                  type="number"
                  min={Number(min)}
                  max={Number(max)}
                  value={Number(p[String(k)])}
                  onChange={(e) => set(String(k), Number(e.target.value))}
                />
              </Field>
            ))}
          </div>
          <PeerICMPTargets interfaces={list(wg.data?.items)} policy={p} onChange={targets => set("peer_targets", targets)} />
        </SettingsSection>
        <SaveCard
 dirty={hasChanges(draft,r.data || defaults)}
          title="WireGuard ICMP"
          defaults={() => setDraft(structuredClone(defaults))}
          discard={() => setDraft(null)}
          save={async () => {
            const ok = await act("/api/wireguard/monitor-policy", p);
            if (ok) {
              await r.refresh();
              setDraft(null);
            }
            return ok;
          }}
        />
      </Panel>
    </SettingsSaveProvider>
    </div>
  );
}
export function WireGuardHub({ act }: { act: Act }) {
  const [tab, setTab] = useState(() =>
    localStorage.getItem("foxray.wireguard.tab") === "settings" ? "settings" : "interfaces",
  );
  return (
    <div className="module-page">
      <ModuleHeading
        title="WireGuard"
        description="独立管理多个 VPN 接口"
        tabs={[
          ["interfaces", "接口"],
          ["settings", "设置"],
        ]}
        value={tab}
        onChange={(value) => {
          localStorage.setItem("foxray.wireguard.tab", value);
          setTab(value);
        }}
      />
      {tab === "settings" ? (
        <WireGuardSettings act={act} />
      ) : (
        <NetworkPage kind="wireguard" act={act} />
      )}
    </div>
  );
}
export function WireGuardMonitor({
  state,
  act,
  view,
  range,
  viewControl,
}: {
  state: State;
  act: Act;
  view: string;
  range: TimeRange;
  viewControl?: React.ReactNode;
}) {
  const wg = useResource<Dict>("/api/network/wireguard", 10000);
  const policy = useResource<Dict>("/api/wireguard/monitor-policy", 10000);
  const nodes: Node[] = list(wg.data?.items).map((r) => ({
    id: "wg:" + r.name,
    name: String(r.name),
    protocol: "wireguard",
    source: "WireGuard",
    native: false,
    enabled: r.active === true,
    priority: 0,
    active: false,
    status: r.active ? "运行中" : "已停止",
    metrics: {},
    score: {
      id: "wg:" + r.name,
      score: null,
      eligible: false,
      complete: false,
      basis: [],
      selected: [],
      caps: {},
      missing: [],
      reason: "",
      latency_average_ms: 0,
      latency_average_samples: 0,
    },
  }));
  const scoped = { ...state, nodes };
  return (
    <>
      <ErrorLine error={wg.error || policy.error} />
      {view === "traffic" ? (
        <TrafficPage
          state={scoped}
          act={act}
          module="wireguard"
          viewControl={viewControl}
          range={range}
        />
      ) : (
        <>
          <History
            act={act}
            state={scoped}
            module="wireguard"
            range={range}
            viewControl={viewControl}
            wireGuardPeers={Object.fromEntries(list(wg.data?.items).map(row => [`wg:${row.name}`, list(row.peers)]))}
            wireGuardICMP={policy.data || undefined}
          />
        </>
      )}
    </>
  );
}
