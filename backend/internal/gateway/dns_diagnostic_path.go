package gateway

import (
	"context"
	"net"
	"slices"
	"strings"
	"time"
)

type dnsDiagnosticActionKey struct{}

func dnsTraceAction(ctx context.Context, action string) context.Context {
	return context.WithValue(ctx, dnsDiagnosticActionKey{}, action)
}

func dnsProbeKey(network, source, name string) string {
	if strings.HasPrefix(network, "tcp") {
		network = "tcp"
	} else {
		network = "udp"
	}
	return network + "|" + webhookAddress(source) + "|" + strings.TrimSuffix(strings.ToLower(name), ".")
}

// Register only this diagnostic socket and question for its lifetime. Ordinary
// DNS traffic never receives a trace, even when it asks for the same domain.
func (a *App) registerDNSProbe(network, source, name string, trace *dnsDiagnosticTrace) {
	if a.dnsControl != nil {
		id := trace.identity()
		_, _ = dnsCall(a.ctx, a.base, false, dnsMessage{Action: "trace-start", TraceKey: dnsProbeKey(network, source, name), TraceID: id}, time.Second)
		return
	}
	a.dnsProbeMu.Lock()
	defer a.dnsProbeMu.Unlock()
	if a.dnsProbes == nil {
		a.dnsProbes = map[string]*dnsDiagnosticTrace{}
	}
	if len(a.dnsProbes) < 128 {
		a.dnsProbes[dnsProbeKey(network, source, name)] = trace
	}
}

func (a *App) removeDNSProbe(trace *dnsDiagnosticTrace) {
	if a.dnsControl != nil {
		a.finishRemoteTrace(trace, "trace-end")
		return
	}
	a.dnsProbeMu.Lock()
	defer a.dnsProbeMu.Unlock()
	for key, current := range a.dnsProbes {
		if current == trace {
			delete(a.dnsProbes, key)
		}
	}
}

func (a *App) dnsProbeContext(ctx context.Context, network, source string, raw []byte) context.Context {
	question, err := parseDNSQuestion(raw)
	if err != nil {
		return ctx
	}
	a.dnsProbeMu.Lock()
	trace := a.dnsProbes[dnsProbeKey(network, source, question.name)]
	a.dnsProbeMu.Unlock()
	if trace != nil {
		return context.WithValue(ctx, dnsDiagnosticTraceKey{}, trace)
	}
	return ctx
}

func dnsTraceStage(ctx context.Context, name string) {
	if trace, ok := ctx.Value(dnsDiagnosticTraceKey{}).(*dnsDiagnosticTrace); ok {
		trace.mu.Lock()
		defer trace.mu.Unlock()
		if len(trace.stages) == 0 || trace.stages[len(trace.stages)-1] != name {
			trace.stages = append(trace.stages, name)
		}
	}
}

func dnsTraceAttempt(ctx context.Context, action, server string) {
	if trace, ok := ctx.Value(dnsDiagnosticTraceKey{}).(*dnsDiagnosticTrace); ok {
		trace.mu.Lock()
		trace.attempts = append(trace.attempts, M{"action": action, "target": net.JoinHostPort(server, "53")})
		trace.mu.Unlock()
	}
}

func dnsTraceResult(result M, trace *dnsDiagnosticTrace) {
	trace.mu.Lock()
	defer trace.mu.Unlock()
	result["dns_forwarding_stages"] = append([]string{}, trace.stages...)
	result["upstream_connections"] = append([]any{}, trace.flows...)
	result["dns_upstream_attempts"] = append([]any{}, trace.attempts...)
	if trace.success >= 0 && trace.success < len(trace.flows) {
		flow := obj(trace.flows[trace.success])
		result["probe_connections"] = []any{flow}
		result["dns_actual_upstream"] = flow["target"]
		result["dns_forward_action"] = flow["action"]
		attempts := map[string]bool{}
		values := trace.attempts
		if len(values) == 0 {
			values = trace.flows[:trace.success+1]
		}
		for _, value := range values {
			item := obj(value)
			attempts[str(item["target"])+"|"+str(item["action"])] = true
		}
		result["upstream_attempts"], result["fallback_used"] = len(attempts), len(attempts) > 1
		result["dns_upstream_basis"] = "本次查询的网关解析器转发连接与有效上游应答"
	} else if len(trace.flows) > 0 {
		result["probe_connections"] = append([]any{}, trace.flows...)
	}
}

func (a *App) enrichDNSDiagnosticPath(ctx context.Context, p, result M, started time.Time) {
	mode := str(p["mode"])
	server := str(result["dns_server"])
	if server == "" {
		server = net.JoinHostPort(str(p["server"]), "53")
	}
	result["dns_path_status"] = "partial"
	result["dns_upstream_basis"] = firstNonempty(str(result["dns_upstream_basis"]), "未取得上游转发证据；请求目标和套接字地址不代表实际上游")
	result["dns_interface_basis"] = "未捕获到与本次查询元组匹配的出站包"
	stages, _ := result["dns_forwarding_stages"].([]string)
	parts := append([]string{"网关诊断进程"}, stages...)
	if slices.Contains(stages, dnsRewriteStage) {
		result["dns_path_status"] = "observed"
		result["dns_forward_action"] = "rewrite"
		result["dns_observed_path"] = strings.Join(parts, " → ")
		result["dns_upstream_basis"] = "精确命中 DNS 改写，未请求上游"
		result["dns_interface_basis"] = "网关本地处理，无上游出站接口"
		result["upstream_attempts"], result["fallback_used"] = 0, false
		result["expected"] = "FoXray DNS → 精确域名改写 → 本地应答"
		result["dns_routing_mode"] = "本次网关解析器命中已生效的精确改写，未向上游发包"
		if strings.HasPrefix(mode, "policy") {
			result["path"] = "接管规则推演 → 网关解析器本地处理"
		}
		if slices.Contains(stages, dnsRewriteNoData) {
			result["dns_rewrite_nodata"] = true
			result["error"] = "改写未配置 IPv4 地址，A 查询返回空应答（NODATA）"
		} else if slices.Contains(stages, dnsRewriteWarpFailure) {
			result["dns_rewrite_failed"] = true
			result["error"] = dnsRewriteWarpFailure
		}
		return
	}
	if p["scope"] == "lan" && result["lan_capture"] != nil {
		decision := obj(result["lan_capture"])
		prefix := "LAN PC " + str(p["source"]) + " → 入口 " + str(p["ingress"]) + " → 原 DNS " + server
		if yes(decision["captured"]) {
			result["expected"] = prefix + " → " + str(decision["rule"]) + "（规则推演）→ 网关解析器与所选上游"
		} else {
			result["expected"] = prefix + " → 不接管（规则推演）；网关经系统路由代测原 DNS"
		}
		result["dns_routing_mode"] = str(result["lan_simulation_note"])
	} else if strings.HasPrefix(mode, "policy") {
		result["expected"] = "网关诊断进程 → 所选范围的 DNS 解析规则 → 规则选定的上游与出口"
		result["dns_routing_mode"] = "接管规则模拟：从网关解析器开始真实查询，未经过客户端、dnsmasq 或内核 DNS 重定向"
	} else {
		expected, _ := a.expectedDiagnosticPath("host", "dns", str(p["domain"]), str(p["server"]))
		result["expected"] = expected
		if net.ParseIP(str(p["server"])).IsLoopback() {
			result["expected"] = "网关诊断进程 → 本机 DNS 监听器（可能命中缓存） → 该服务的转发规则；dnsmasq 内部转发未单独观测"
		} else if active, e := a.warpHostTableExists(); e == nil && active {
			result["expected"] = "网关诊断进程 → WARP DNS 接管规则 → 按域名策略选择系统路由或 WARP 上游"
		} else {
			a.mu.RLock()
			smart := a.applied && yes(a.cfg["capture_host"]) && yes(a.cfg["lan_dns_intercept"])
			a.mu.RUnlock()
			if smart && (num(p["port"]) == 0 || num(p["port"]) == 53) {
				result["expected"] = "网关诊断进程 → 本机 DNS 接管规则（含排除条件） → 智能 DNS 解析器 → 按域名策略选择上游与出口"
			}
		}
		result["dns_routing_mode"] = "从网关诊断进程向请求目标发包；仅将本次连接关联的解析器、核心事件和出站包作为路径证据"
		switch mode {
		case "direct":
			result["expected"] = "网关诊断进程 → 绑定物理出口 " + uplink() + "（绕过代理接管） → " + server
		case "vpn":
			result["expected"] = "网关诊断进程 → 带绕过标记的系统路由（可经过 VPN） → " + server
		case "warp":
			result["expected"] = "网关诊断进程 → 绑定 CloudflareWARP → " + server
		}
	}
	flows := arr(result["probe_connections"])
	if a.routes != nil {
		result["route_observer"] = a.routingWebhookStatus()
		if event, ok := a.diagnosticRouteCandidates(ctx, flows, started); ok {
			node := a.observedDiagnosticNode(event)
			result["actual_node"] = node
			parts = append(parts, "Xray 入口 "+event.Inbound+"（核心事件）", firstNonempty(str(node["name"]), str(node["display"]), event.Outbound))
			result["dns_outbound_basis"] = "本次查询源地址、源端口、协议、目标与时间窗口匹配 Xray 核心事件；出站 " + event.Outbound
			if device := str(node["interface"]); device != "" {
				result["dns_configured_interface"] = device
			}
			result["dns_path_status"] = "observed"
		}
	}
	if len(stages) == 0 && result["actual_node"] == nil && yes(result["dns_response_verified"]) {
		for _, value := range arr(result["dns_packet_observations"]) {
			row := obj(value)
			if device := str(row["interface"]); device != "lo" && device != "vpm-tun" && device != "" {
				result["dns_actual_upstream"] = row["target"]
				result["dns_upstream_basis"] = "本次查询在 " + device + " 上发往该 DNS 端点，并收到匹配的有效应答；不推断该服务器内部的递归转发"
				parts = append(parts, device+"（出站包）")
				break
			}
		}
	}
	if action := str(result["dns_forward_action"]); action != "" && result["actual_node"] == nil {
		label := map[string]string{"warp": "WARP（解析器绑定隧道）", "private": "系统路由（绕过代理接管）", "direct": "直连上游", "proxy": "Xray 代理入口"}[action]
		if label == "" {
			label = "指定 Xray 节点入口"
		}
		parts = append(parts, label)
	}
	if upstream := str(result["dns_actual_upstream"]); upstream != "" {
		parts = append(parts, upstream)
		result["dns_path_status"] = "observed"
	} else {
		parts = append(parts, "请求目标 "+server+"（实际上游未确认）")
	}
	result["dns_observed_path"] = strings.Join(parts, " → ")
	if len(stages) == 0 && result["actual_node"] == nil && result["dns_actual_upstream"] == nil {
		result["dns_path_note"] = "仅确认诊断进程的查询连接；未观测到 FoXray 解析器或 Xray 转发。查询本机 DNS 时可能由缓存应答，不能据此判定外部上游。"
	}
	if rows := arr(result["dns_packet_observations"]); len(rows) > 0 {
		names := []string{}
		for _, row := range rows {
			names = append(names, str(obj(row)["interface"]))
		}
		result["dns_actual_interface"] = strings.Join(uniq(names), "、")
		result["dns_interface_basis"] = "本次查询完整连接元组与接口出站包匹配；UDP 另核对 DNS 问题，TCP 核对建连 SYN。仅确认该接口，不代表代理节点的远端物理出口"
	}
}
