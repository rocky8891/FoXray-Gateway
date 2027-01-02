package gateway

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// These are predictions for an unmarked new request arriving at the gateway.
// The query itself is never sent with a spoofed client address.
func lanDNSCaptureDecision(c M, applied bool, topology Topology, warpMode string, p M) M {
	d := M{"captured": false, "module": "无", "rule": "未匹配 DNS 接管规则",
		"basis": "按当前配置推演；假设新的未标记请求已经到达此网关，不代表客户端或内核实测"}
	source, _ := netip.ParseAddr(str(p["source"]))
	prefix, err := netip.ParsePrefix(topology.LAN)
	if err != nil || topology.Interface == "" {
		d["reason"] = "无法识别网关 LAN 接口与网段"
		d["unknown"] = true
		return d
	}
	d["lan_interface"], d["lan_cidr"] = topology.Interface, topology.LAN
	if str(p["ingress"]) != topology.Interface {
		d["reason"] = "入口接口不属于当前 LAN 接管接口"
		return d
	}
	if !prefix.Contains(source) {
		d["reason"] = "客户端 IP 不属于当前 LAN 接管网段"
		return d
	}
	if warpMode != "" {
		d["module"] = "WARP"
		if warpMode == "client" {
			d["reason"] = "WARP 未启用 LAN DNS 接管，沿用客户端 DNS"
			return d
		}
		d["captured"], d["resolver_mode"] = true, warpMode
		d["rule"] = "foxray_warp_host / lan_dns_" + warpMode
		d["reason"] = map[string]string{"smart": "符合 WARP LAN 智能接管入口条件", "force": "符合 WARP LAN 强制接管入口条件"}[warpMode]
		return d
	}
	if !applied || !yes(c["capture_lan"]) || !yes(c["lan_dns_intercept"]) {
		d["reason"] = "Xray LAN DNS 接管未启用或尚未应用"
		return d
	}
	d["module"] = "Xray"
	for _, value := range arr(customVPNExclusions(c)["interfaces"]) {
		if str(value) == str(p["ingress"]) {
			d["rule"], d["reason"] = "接口直连", "入口接口已排除 DNS 接管"
			return d
		}
	}
	rows, err := normalizeCaptureExclusions(c["capture_exclusions"])
	if err != nil {
		d["reason"] = "自定义排除配置无效，无法可靠推演"
		d["unknown"] = true
		return d
	}
	for i, value := range rows {
		row := obj(value)
		if !yes(row["enabled"]) || (row["scope"] != "lan" && row["scope"] != "both") {
			continue
		}
		if dev := str(row["interface"]); dev != "" && dev != str(p["ingress"]) {
			continue
		}
		if target := str(row["ip"]); target != "" && !dnsDiagnosticAddressMatches(target, str(p["server"])) {
			continue
		}
		if proto := str(row["protocol"]); proto != "tcp,udp" && proto != str(p["transport"]) {
			continue
		}
		if !dnsDiagnosticPortMatches(str(row["source_port"]), int(num(p["source_port"]))) || !dnsDiagnosticPortMatches(str(row["destination_port"]), 53) {
			continue
		}
		d["rule"] = fmt.Sprintf("自定义排除第 %d 条", i+1)
		d["reason"] = "客户端原 DNS、协议、模拟源端口与入口接口符合排除条件"
		return d
	}
	d["captured"], d["resolver_mode"] = true, "xray"
	d["rule"], d["reason"] = "vpm / dns_prerouting", "符合 Xray LAN 智能 DNS 接管入口条件"
	return d
}

func dnsDiagnosticAddressMatches(value, target string) bool {
	ip, err := netip.ParseAddr(target)
	if err != nil {
		return false
	}
	if prefix, err := netip.ParsePrefix(value); err == nil {
		return prefix.Contains(ip)
	}
	return value == target
}
func dnsDiagnosticPortMatches(value string, port int) bool {
	if value == "" {
		return true
	}
	lo, hi, found := strings.Cut(value, "-")
	low, _ := strconv.Atoi(lo)
	high := low
	if found {
		high, _ = strconv.Atoi(hi)
	}
	return port >= low && port <= high
}

func validateLANDNSParams(p M) error {
	source := net.ParseIP(str(p["source"]))
	if source == nil || source.To4() == nil || !source.IsGlobalUnicast() || source.IsLoopback() {
		return errors.New("请填写有效的 LAN 客户端 IPv4 地址")
	}
	server := net.ParseIP(str(p["server"]))
	if server == nil || server.To4() == nil || !server.IsGlobalUnicast() || server.IsLoopback() {
		return errors.New("LAN 客户端 DNS 须为非回环 IPv4 地址；127.0.0.1 表示电脑自身，不能由网关代测")
	}
	if iface(str(p["ingress"])) != nil || str(p["ingress"]) == "lo" {
		return errors.New("请选择有效的 LAN 入口接口")
	}
	if port := int(num(p["source_port"])); port < 1 || port > 65535 || float64(port) != num(p["source_port"]) {
		return errors.New("模拟源端口须为 1–65535")
	}
	if num(p["port"]) != 53 {
		return errors.New("LAN DNS 模拟仅支持传统 DNS 53 端口")
	}
	return nil
}

func (a *App) testLANDNSDiagnostic(ctx context.Context, p, result M) (M, error) {
	if err := validateLANDNSParams(p); err != nil {
		return nil, err
	}
	a.mu.RLock()
	cfg, applied := clone(a.cfg), a.applied
	a.mu.RUnlock()
	active, err := a.warpHostTableExists()
	if err != nil {
		return nil, errors.New("无法读取运行时 DNS 接管状态，未执行代测")
	}
	warpMode := ""
	if active {
		warpMode, err = a.activeWarpLANDNSMode()
		if err != nil {
			return nil, errors.New("无法读取 WARP LAN DNS 接管状态")
		}
	}
	decision := lanDNSCaptureDecision(cfg, applied, currentTopology(), warpMode, p)
	result["lan_capture"] = decision
	if net.ParseIP(str(p["source"])) != nil {
		rows, e := a.commandJSON("ip", "-j", "address", "show")
		if e != nil {
			decision["captured"], decision["unknown"] = false, true
			return nil, errors.New("无法读取入口接口，未执行 LAN 代测")
		}
		found := false
		for _, value := range rows {
			row := obj(value)
			found = found || row["ifname"] == p["ingress"]
		}
		if !found {
			decision["captured"], decision["unknown"] = false, true
			return nil, errors.New("所选入口接口已不存在，请刷新后重新选择")
		}
	}
	result["lan_simulation_note"] = "客户端 IP、入口和源端口仅用于规则推演，不伪造客户端发包。真实查询由网关发起；未验证 PC 缓存、DoH/DoT、到网关链路、其他防火墙或路由器内部转发。同网段 DNS 可能不经过此网关。UDP 截断后的 TCP 重试入口条件需另选 TCP 检查。"
	if yes(decision["unknown"]) {
		return nil, errors.New(str(decision["reason"]))
	}
	if yes(decision["captured"]) && decision["module"] == "Xray" {
		policy := a.lanDNS.policySnapshot()
		name := strings.TrimSuffix(strings.ToLower(str(p["domain"])), ".")
		action := "rewrite"
		if _, match := dnsRewriteMatch(policy, name); !match {
			if len(dnsPrivateServers(policy, name)) > 0 {
				action = "private"
			} else {
				action = a.lanDNSAction(policy, name, str(p["server"]), str(p["transport"]))
			}
		}
		decision["dns_policy_action"] = action
	}
	if yes(decision["captured"]) && decision["module"] == "Xray" {
		rules, e := a.command(4, "", "nft", "list", "table", "inet", "vpm")
		if e != nil || !strings.Contains(rules, "chain dns_prerouting {") {
			decision["captured"], decision["unknown"] = false, true
			decision["reason"] = "配置与运行时入口链不一致，无法确认接管"
			return nil, errors.New(str(decision["reason"]))
		}
	}
	tcp := p["transport"] == "tcp"
	if yes(decision["captured"]) {
		resolver := a.lanDNS
		if decision["module"] == "WARP" {
			resolver = newLANResolver(a)
			resolver.warpHost, resolver.warpLANMode = true, str(decision["resolver_mode"])
		}
		measured, e := a.measureResolverDNS(ctx, str(p["server"]), 53, str(p["domain"]), tcp, resolver)
		measured["path"] = "LAN 入口规则推演 → 网关解析器真实查询"
		measured["ok"], measured["tested_at"] = e == nil, now()
		if e != nil {
			measured["error"] = e.Error()
		}
		result["lan_test_mode"] = "resolver"
		return measured, nil
	}
	request := clone(p)
	request["mode"] = "vpn" // Bypass host interception; the client was not captured.
	result["lan_test_mode"] = "client-dns"
	measured, e := a.testDNSUpstream(ctx, request)
	if measured != nil {
		measured["path"] = "未接管：网关经系统路由代测客户端 DNS（绕过本机接管）"
	}
	return measured, e
}
