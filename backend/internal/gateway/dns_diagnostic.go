package gateway

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

func (a *App) diagnoseDNS(ctx context.Context, j *Job, data, result M) error {
	domain := strings.TrimSpace(firstNonempty(str(data["domain"]), str(data["query"]), "www.google.com"))
	server := strings.TrimSpace(firstNonempty(str(data["server"]), str(data["target"]), "1.1.1.1"))
	mode := firstNonempty(str(data["mode"]), "system")
	port := int(num(data["port"]))
	if port == 0 {
		port = 53
	}
	scope := "host"
	if mode == "policy-lan" {
		scope = "lan"
	}
	params := M{"kind": "dns", "domain": domain, "query": domain, "server": server, "target": server, "mode": mode, "protocol": "dns", "port": port, "scope": scope}
	result["parameters"] = params
	a.stage(j, "检查 DNS 查询参数")
	a.jobDetail(j, "检查 DNS 查询域名、服务器和诊断路径")
	if !safeHostname(domain) {
		return errors.New("DNS 查询域名无效")
	}
	ip := net.ParseIP(server)
	if ip == nil || ip.IsUnspecified() || ip.IsMulticast() {
		return errors.New("DNS 服务器地址无效")
	}
	if port < 1 || port > 65535 {
		return errors.New("DNS 端口无效")
	}
	if (mode == "policy" || mode == "policy-lan") && port != 53 {
		return errors.New("接管规则诊断只支持 DNS 53 端口")
	}
	switch mode {
	case "system", "direct", "vpn", "warp", "policy", "policy-lan":
	default:
		return errors.New("DNS 诊断路径无效")
	}
	a.jobDetail(j, fmt.Sprintf("查询：%s · A；DNS 服务器：%s", domain, net.JoinHostPort(ip.String(), fmt.Sprint(port))))
	a.stage(j, "按所选路径发送 DNS 查询并验证真实应答")
	started := time.Now()
	trace := &dnsDiagnosticTrace{routes: a.routes, success: -1}
	ctx = context.WithValue(ctx, dnsDiagnosticTraceKey{}, trace)
	defer a.removeDNSProbe(trace)
	packets, stopPackets := observeDNSDiagnosticPackets(domain)
	defer stopPackets()
	measured, e := a.testDNSUpstream(ctx, params)
	if measured != nil {
		for key, value := range measured {
			result[key] = value
		}
	}
	if e != nil {
		return e
	}
	if mode != "policy" && mode != "policy-lan" {
		result["dns_request_connections"] = result["probe_connections"]
		dnsTraceResult(result, trace)
	}
	result["dns_packet_observations"] = packets(arr(result["probe_connections"]))
	a.stage(j, "关联本次 DNS 查询的解析器转发、核心事件与接口证据")
	a.enrichDNSDiagnosticPath(ctx, params, result, started)
	a.jobDetail(j, "配置预计路径："+str(result["expected"]))
	a.jobDetail(j, "本次观测路径："+str(result["dns_observed_path"]))
	a.jobDetail(j, "实际上游依据："+str(result["dns_upstream_basis"]))
	if device := str(result["dns_actual_interface"]); device != "" {
		a.jobDetail(j, "本次 DNS 出站接口："+device)
	}
	result["resolved_ip"] = ip.String()
	if !yes(result["ok"]) {
		message := firstNonempty(str(result["error"]), "DNS 查询未获得有效 A 记录")
		a.jobDetail(j, message)
		return errors.New(message)
	}
	a.jobDetail(j, fmt.Sprintf("DNS 应答验证通过：%.2f ms；应答 %v", num(result["dns_query_ms"]), result["dns_answers"]))
	if upstream := str(result["dns_actual_upstream"]); upstream != "" {
		a.jobDetail(j, "本次实际 DNS 上游："+upstream)
	}
	for _, v := range arr(result["probe_connections"]) {
		flow := obj(v)
		a.jobDetail(j, fmt.Sprintf("查询连接：%s · %s → %s", str(flow["network"]), str(flow["source"]), str(flow["target"])))
	}
	a.stage(j, diagnosticResultSummary(result)+"；结果已保存至 DNS诊断日志")
	return nil
}
