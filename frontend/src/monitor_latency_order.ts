type LatencyNode = {
  id: string;
  name: string;
  enabled: boolean;
  metrics: { latency_ms?: number | null };
};

export function validMonitorLatency(value: unknown): value is number {
  return typeof value === "number" && Number.isFinite(value) && value >= 0;
}

function compareName(a: LatencyNode, b: LatencyNode) {
  return a.name.localeCompare(b.name, "zh-CN", { numeric: true }) || a.id.localeCompare(b.id);
}

export function compareMonitorLatency(a: LatencyNode, b: LatencyNode, direction: number) {
  const x = a.metrics.latency_ms;
  const y = b.metrics.latency_ms;
  if (x == null || y == null) {
    return x == null && y == null ? compareName(a, b) : x == null ? 1 : -1;
  }
  const left = validMonitorLatency(x) ? x : Infinity;
  const right = validMonitorLatency(y) ? y : Infinity;
  if (left === right) return compareName(a, b);
  return (left < right ? -1 : 1) * direction;
}

export function compareRecentWireGuard(a: LatencyNode, b: LatencyNode) {
  if (a.enabled !== b.enabled) return a.enabled ? -1 : 1;
  return a.enabled ? compareMonitorLatency(a, b, 1) : compareName(a, b);
}
