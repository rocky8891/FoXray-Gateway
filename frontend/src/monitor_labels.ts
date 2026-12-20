export const trueLatencyLabel = "真连接延迟";
export const icmpLatencyLabel = "ICMP延迟";

export function latencyLabel(module: string) {
  return module === "wireguard" ? icmpLatencyLabel : trueLatencyLabel;
}

// The history switch is a recording preference, not a fourth view.
export function serviceMonitorViews(module: string) {
  return [
    ["latency", latencyLabel(module)],
    ["traffic", "流量"],
    ["connections", "活动连接"],
  ];
}
