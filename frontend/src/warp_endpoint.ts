import type { Dict } from "./api";

export function warpEndpoint(current: Dict | null) {
  const reported = current?.connected && current.endpoint_address;
  const observed = current?.connected && current.observed_endpoint_address;
  const ip = current?.connected && current.endpoint;
  if (reported) return { label: "当前隧道端点", value: String(reported), hint: "WARP 客户端报告的远端地址和端口" };
  if (observed) return { label: "当前隧道端点", value: String(observed), hint: "端口来自 WARP 进程的双向连接，应用推荐前会再次核对" };
  if (ip) return { label: "当前隧道 IP（端口未知）", value: String(ip), hint: "尚未确认唯一的远端端口" };
  if (current?.override) return { label: "配置端点", value: String(current.override), hint: "配置值，尚未确认当前隧道端点", configured: true };
  return { label: "当前隧道端点", value: "", hint: "" };
}
