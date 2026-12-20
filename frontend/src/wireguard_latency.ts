import { record, type Dict, type Node } from "./api";

export const wireGuardNode = (name: string, active: boolean): Node => ({
  id: "wg:" + name,
  name,
  protocol: "wireguard",
  source: "WireGuard",
  native: false,
  enabled: active,
  priority: 0,
  active: false,
  status: active ? "运行中" : "已停止",
  metrics: {},
  score: {
    id: "wg:" + name,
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
});

// A series is identified by interface, peer and destination. An old address
// must never supply the current status, even when its peer is still running.
export function wireGuardTargets(
  interfaces: Node[], peers: Record<string, Dict[]>, policy: Dict,
  history: Record<string, Dict[]>, scope: string,
) {
  const targets = record(policy.peer_targets);
  const current = new Set<string>();
  const groups = new Map<string, string>();
  const labels = new Map<string, string>();
  const available = new Map<string, Node>();
  const nodes: Node[] = [];
  const byId = new Map(interfaces.map(iface => [iface.id, iface]));
  const peerNumbers = new Map<string, number>();
  for (const iface of interfaces) {
    (peers[iface.id] || []).forEach((peer, index) => {
      const key = String(peer.public_key || "");
      if (!key) return;
      const group = iface.id + "|" + key;
      peerNumbers.set(group, index + 1);
      const probe = record(targets[iface.name + "|" + key]);
      if (policy.enabled === true && iface.enabled && peer.disabled !== true &&
          probe.enabled === true && probe.target && !probe.recognition_error) {
        current.add(group + "|" + probe.target + "|icmp");
      }
    });
  }
  const ids = scope === "disabled" ? new Set<string>() : new Set(current);
  if (scope !== "enabled") {
    for (const id of Object.keys(history)) {
      if (!current.has(id) && history[id]?.length) ids.add(id);
    }
  }
  for (const id of ids) {
    const [ifaceId, key, address, kind, extra] = id.split("|");
    if (!ifaceId.startsWith("wg:") || !key || !address || kind !== "icmp" || extra !== undefined) continue;
    const iface = byId.get(ifaceId) ?? wireGuardNode(ifaceId.slice(3), false);
    const group = ifaceId + "|" + key;
    const index = peerNumbers.get(group);
    const label = iface.name + " · " + (index ? "Peer " + index : "历史 Peer " + key.slice(0, 8));
    const enabled = current.has(id);
    const latency = history[id]?.at(-1)?.latency;
    groups.set(id, group);
    labels.set(group, label);
    available.set(ifaceId, iface);
    nodes.push({
      ...iface, id, enabled,
      name: label + " · " + address + (!enabled && index ? "（历史）" : ""),
      metrics: {latency_ms: typeof latency === "number" && Number.isFinite(latency) ? latency : null},
    });
  }
  return { nodes, groups, labels, available };
}
