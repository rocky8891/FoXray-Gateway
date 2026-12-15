package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"time"
)

const warpHostTable = "foxray_warp_host"
const warpCaptureBypassIPv4 = "0.0.0.0/8, 10.0.0.0/8, 100.64.0.0/10, 127.0.0.0/8, 169.254.0.0/16, 172.16.0.0/12, 192.168.0.0/16, 198.18.0.0/15, 224.0.0.0/3"
const warpHostRules = `table ip foxray_warp_host {
 chain output {
  type route hook output priority -125; policy accept;
  meta mark != 0 return
  socket mark != 0 return
  ct direction reply return
  fib daddr type { local, broadcast, multicast } return
  ip daddr { ` + warpCaptureBypassIPv4 + ` } return
  tcp sport { 22, 18880, 18443, 18444 } return
  tcp dport { 80, 443 } meta mark set 0x40000000
  udp dport 443 meta mark set 0x40000000
 }
 chain dns_output {
  type nat hook output priority -100; policy accept;
  meta mark != 0 return
  socket mark != 0 return
  oifname "CloudflareWARP" return
  ip daddr 127.0.0.1 return
  meta l4proto { tcp, udp } th dport 53 redirect to :1054
 }
 chain postrouting {
  type nat hook postrouting priority srcnat; policy accept;
  oifname "CloudflareWARP" meta mark 0x40000000 masquerade
 }
}
`

func warpLANDNSPort(mode string) int {
	if mode == "force" {
		return 1056
	}
	return 1055
}

func warpLANDNSMode(rules string) string {
	if strings.Contains(rules, "chain lan_dns_force {") {
		return "force"
	}
	if strings.Contains(rules, "chain lan_dns_smart {") {
		return "smart"
	}
	return "client"
}

func (a *App) activeWarpLANDNSMode() (string, error) {
	rules, err := a.command(4, "", "nft", "list", "table", "ip", warpHostTable)
	return warpLANDNSMode(rules), err
}

func warpHostRulesForLAN(t Topology, dnsMode string) string {
	lan := fmt.Sprintf(` chain lan_prerouting {
  type filter hook prerouting priority -125; policy accept;
  iifname != %[1]q return
  ip saddr != %[2]s return
  meta mark != 0 return
  ct direction reply return
  fib daddr type { local, broadcast, multicast } return
  ip daddr { %[3]s } return
  ip daddr %[2]s return
  tcp dport { 80, 443 } meta mark set 0x40000000 ct mark set 0x40000000
  udp dport 443 meta mark set 0x40000000 ct mark set 0x40000000
 }
 chain lan_forward {
  type filter hook forward priority -125; policy accept;
  iifname %[1]q ip saddr %[2]s meta mark 0x40000000 oifname "CloudflareWARP" accept
  iifname %[1]q ip saddr %[2]s meta mark 0x40000000 drop
  iifname "CloudflareWARP" oifname %[1]q ip daddr %[2]s ct direction reply ct mark 0x40000000 ct state established,related accept
 }
`, t.Interface, t.LAN, warpCaptureBypassIPv4)
	if dnsMode != "client" {
		lan += fmt.Sprintf(` chain lan_dns_%[1]s {
  type nat hook prerouting priority -100; policy accept;
  iifname %[2]q ip saddr %[3]s meta mark 0 meta l4proto { tcp, udp } th dport 53 redirect to :%[4]d
 }
 chain lan_dns_input {
  type filter hook input priority -5; policy accept;
  iifname %[2]q ip saddr %[3]s meta l4proto { tcp, udp } th dport %[4]d ct status dnat ct original proto-dst 53 accept
  meta l4proto { tcp, udp } th dport %[4]d drop
 }
`, dnsMode, t.Interface, t.LAN, warpLANDNSPort(dnsMode))
	}
	return strings.TrimSuffix(warpHostRules, "}\n") + lan + "}\n"
}

func (a *App) warpHostTableExists() (bool, error) {
	rows, err := a.command(4, "", "nft", "list", "tables")
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(rows, "\n") {
		if strings.TrimSpace(line) == "table ip "+warpHostTable {
			return true, nil
		}
	}
	return false, nil
}

func (n *Network) planWarpHost(p *NetworkPlan, data M) error {
	a := n.app
	op := str(data["operation"])
	if op != "enable" && op != "disable" && op != "replace" {
		return errors.New("WARP 接管操作无效")
	}
	enable := op != "disable"
	upgrade := op == "replace"
	lan, explicitLAN := data["capture_lan"].(bool)
	if data["capture_lan"] != nil && !explicitLAN {
		return errors.New("LAN 接管范围无效")
	}
	dnsMode, explicitDNS := data["lan_dns_mode"].(string)
	if data["lan_dns_mode"] != nil && (!explicitDNS || (dnsMode != "client" && dnsMode != "smart" && dnsMode != "force")) {
		return errors.New("LAN DNS 模式无效")
	}
	if !explicitDNS {
		dnsMode = "client"
	}
	if !enable {
		active, err := a.warpHostTableExists()
		if err != nil {
			return err
		}
		if !active && n.ownedItem("warp-host", "capture") != nil {
			p.Summary = "取消 WARP 接管开机恢复"
			p.Warnings = []string{"确认后清除已保存的接管范围和 LAN DNS 模式。"}
			p.persist = M{"operation": "delete", "item": M{"id": "capture"}}
			p.precondition = func() error {
				active, err := a.warpHostTableExists()
				if err != nil {
					return err
				}
				if active {
					return errors.New("WARP 接管状态已变化，请重新预览")
				}
				return nil
			}
			return nil
		}
	}
	var previousRules string
	var previousSignature string
	if upgrade || !enable {
		var err error
		previousRules, err = a.command(4, "", "nft", "list", "table", "ip", warpHostTable)
		if err != nil {
			return errors.New("无法读取现有 WARP 接管规则")
		}
		previousSignature, err = a.warpRulesSignature()
		if err != nil {
			return err
		}
		if upgrade && !explicitLAN {
			lan = strings.Contains(previousRules, "chain lan_prerouting")
		}
		if upgrade && !explicitDNS {
			dnsMode = warpLANDNSMode(previousRules)
		}
	}
	if !lan {
		dnsMode = "client"
	}
	rules := warpHostRules
	var topology Topology
	var enableForward bool
	if enable && lan {
		var err error
		topology, err = CheckTopology()
		if err != nil || topology.Interface == "CloudflareWARP" || topology.Interface == "fw-uplink" {
			return errors.New("无法确认 LAN 网卡和 IPv4 网段，请检查网关拓扑配置")
		}
		rules = warpHostRulesForLAN(topology, dnsMode)
		forward, err := a.command(4, "", "sysctl", "-n", "net.ipv4.ip_forward")
		if err != nil || (strings.TrimSpace(forward) != "0" && strings.TrimSpace(forward) != "1") {
			return errors.New("无法读取 IPv4 转发状态")
		}
		enableForward = strings.TrimSpace(forward) == "0"
	}
	if uid := dnsmasqUID(); uid != "" {
		rules = strings.Replace(rules, "  ip daddr 127.0.0.1 return", "  ip daddr 127.0.0.1 return\n  meta skuid "+uid+" return", 1)
	}
	if enable {
		a.mu.RLock()
		config := clone(a.cfg)
		a.mu.RUnlock()
		var err error
		rules, err = a.warpRoutingRules(config, topology, dnsMode, lan)
		if err != nil {
			return err
		}
		policy, err := a.compileWarpRoutingPolicy(config)
		if err != nil {
			return err
		}
		rules += a.warpCachedDNSRules(policy)
	}
	priority := []string{"pref", "16077", "fwmark", "0x40000000/0xffffffff", "lookup", "65743"}
	command := func(op string) Step { return Step{Args: append([]string{"ip", "-4", "rule", op}, priority...)} }
	add := Step{Args: []string{"nft", "-f", "-"}, Input: rules}
	remove := Step{Args: []string{"nft", "delete", "table", "ip", warpHostTable}}
	check := func() error {
		present, err := a.warpHostTableExists()
		if err != nil {
			return err
		}
		if present != (upgrade || !enable) {
			return errors.New("WARP 接管状态已变化，请重新预览")
		}
		raw, err := a.command(4, "", "ip", "-4", "rule", "show", "pref", "16077")
		if err != nil {
			return err
		}
		expected := "16077: from all fwmark 0x40000000 lookup 65743"
		if enable && !upgrade && strings.TrimSpace(raw) != "" || (upgrade || !enable) && strings.Join(strings.Fields(raw), " ") != expected {
			return errors.New("WARP 接管策略优先级冲突或规则已变化")
		}
		if upgrade || !enable {
			current, err := a.warpRulesSignature()
			if err != nil || current != previousSignature {
				return errors.New("WARP 接管规则已变化，请重新预览")
			}
		}
		if !enable {
			return nil
		}
		if lan {
			current, err := CheckTopology()
			if err != nil || current != topology {
				return errors.New("LAN 拓扑已变化，请重新预览")
			}
			forward, err := a.command(4, "", "sysctl", "-n", "net.ipv4.ip_forward")
			if err != nil || strings.TrimSpace(forward) != map[bool]string{true: "0", false: "1"}[enableForward] {
				return errors.New("IPv4 转发状态已变化，请重新预览")
			}
		}
		a.mu.RLock()
		applied := a.applied
		a.mu.RUnlock()
		if applied {
			return errors.New("请先关闭 Xray 代理并保存，再启用仅 WARP 接管")
		}
		if !a.moduleEnabled("warp") || !yes(a.warp()["connected"]) {
			return errors.New("请先连接 WARP 隧道")
		}
		table, err := a.command(4, "", "ip", "-4", "route", "show", "table", "65743", "default")
		if err != nil || !strings.Contains(table, "via 10.254.253.2 dev CloudflareWARP") {
			return errors.New("WARP 专用路由不可用")
		}
		candidate := rules
		if upgrade {
			candidate = "delete table ip " + warpHostTable + "\n" + candidate
		}
		_, err = a.command(5, candidate, "nft", "-c", "-f", "-")
		return err
	}
	if err := check(); err != nil {
		return err
	}
	p.precondition = check
	item := M{"id": "capture", "capture_lan": lan, "lan_dns_mode": dnsMode}
	if lan && enable {
		item["interface"], item["lan_cidr"] = topology.Interface, topology.LAN
	}
	p.persist = M{"operation": "replace", "item": item}
	if !enable {
		p.persist["operation"] = "delete"
	}
	p.Warnings = []string{"本机公网 IPv4 TCP、UDP 和 ICMP 按活动规则选择直连、WARP 或阻断；DNS 按同一规则选择上游。内网、SSH、IPv6 保留原路由。域名规则依赖经过 FoXray 的 DNS 应答；共享 IP 按规则优先级处理。120 秒未确认会自动回退；确认后保存并在开机时恢复。"}
	if enable && lan {
		p.Warnings = []string{
			fmt.Sprintf("本机和 %s 上 %s 客户端的公网 IPv4 TCP、UDP、ICMP 按活动规则分流。客户端需将 FoXray 设为 IPv4 网关，域名分流需使用 FoXray DNS。", topology.Interface, topology.LAN),
			map[string]string{
				"client": "LAN DNS 使用客户端原有设置。",
				"smart":  "接管经过本机的 LAN IPv4 DNS，按分流规则选择直连或 WARP 上游，内网保留内网解析。",
				"force":  "强制接管经过本机的 LAN IPv4 DNS，仍按活动分流规则选择上游，代理查询失败不会泄漏到直连。",
			}[dnsMode] + "请从 LAN 客户端验证 DNS 和公网 HTTPS。120 秒未确认会自动回退。",
			"现有防火墙的转发拒绝规则仍有效。确认后保存接管范围与 DNS 模式，开机时等待 WARP 连通再恢复。",
		}
	}
	if enable {
		p.Summary = "启用仅 WARP 接管主机"
		p.applyFiles = func() error {
			if err := a.warpHostDNS.start(); err != nil {
				return err
			}
			if dnsMode != "client" {
				return a.warpLANDNS[dnsMode].start()
			}
			return nil
		}
		p.steps = []Step{command("add"), add}
		p.undo = []Step{command("del"), remove}
		if upgrade {
			prefix := "delete table ip " + warpHostTable + "\n"
			p.steps = []Step{{Args: add.Args, Input: prefix + rules}}
			p.undo = []Step{{Args: add.Args, Input: prefix + previousRules + "\n"}}
		}
		if lan {
			p.Summary = "应用仅 WARP 接管本机和 LAN"
		}
		if enableForward {
			p.steps = append([]Step{{Args: []string{"sysctl", "-qw", "net.ipv4.ip_forward=1"}}}, p.steps...)
			p.undo = append([]Step{{Args: []string{"sysctl", "-qw", "net.ipv4.ip_forward=0"}}}, p.undo...)
		}
		p.postcondition = func() error {
			p.Details = M{"validation_stage": "warp_route", "domain": "www.cloudflare.com"}
			out, err := a.command(4, "", "ip", "-4", "route", "get", "1.1.1.1", "mark", "0x40000000")
			if err != nil || !strings.Contains(out, "dev CloudflareWARP") {
				return errors.New("WARP 接管路由核验失败，已触发回退")
			}
			if lan {
				forward, err := a.command(4, "", "sysctl", "-n", "net.ipv4.ip_forward")
				if err != nil || strings.TrimSpace(forward) != "1" {
					return errors.New("IPv4 转发未启用，已触发回退")
				}
				prefix := netip.MustParsePrefix(topology.LAN)
				source := prefix.Addr()
				if prefix.Bits() < 31 {
					source = source.Next().Next()
				}
				out, err := a.command(4, "", "ip", "-4", "route", "get", "1.1.1.1", "from", source.String(), "iif", topology.Interface, "mark", "0x40000000")
				if err != nil || !strings.Contains(out, "dev CloudflareWARP") {
					return errors.New("LAN 到 WARP 的转发路由核验失败，已触发回退")
				}
			}
			ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
			defer cancel()
			socketResult, socketErr := measureDiagnosticDNS(ctx, "127.0.0.1", 1054, "www.cloudflare.com", false)
			// The diagnostic trace has its own bounded budget, including on socket failure.
			traceCtx, traceCancel := context.WithTimeout(a.ctx, 10*time.Second)
			defer traceCancel()
			result, err := a.measureResolverDNS(traceCtx, "127.0.0.1", 1054, "www.cloudflare.com", false, a.warpHostDNS)
			p.Details = M{"validation_stage": "local_policy_dns", "domain": "www.cloudflare.com", "dns": result, "listener_query": socketResult, "warp_route_ready": true}
			if socketErr != nil {
				return errors.New("本地策略 DNS 监听查询失败（www.cloudflare.com:1054）；上游尝试与集合同步结果见详情，触发回退")
			}
			if err != nil {
				return fmt.Errorf("本地策略 DNS 验证失败（www.cloudflare.com，耗时 %v ms，上游尝试 %v，阶段 %v）；触发回退", result["dns_query_ms"], result["dns_upstream_attempts"], result["dns_forwarding_stages"])
			}
			// A policy DNS success can be direct. Verify WARP independently.
			if _, err := a.command(12, "", "curl", "--noproxy", "*", "--interface", "CloudflareWARP", "--connect-timeout", "4", "--max-time", "10", "--fail", "--silent", "--output", "/dev/null", "https://www.cloudflare.com/cdn-cgi/trace"); err != nil {
				p.Details["validation_stage"] = "warp_https"
				return errors.New("WARP 路由已就绪、本地策略 DNS 已通过，但 WARP HTTPS 出口验证失败；触发回退")
			}
			p.Details["validation_stage"], p.Details["warp_https_verified"] = "ready", true
			return nil
		}
	} else {
		p.Summary = "关闭仅 WARP 接管主机"
		p.steps = []Step{remove, command("del")}
		p.applyFiles = a.warpHostDNS.start
		p.undo = []Step{{Args: add.Args, Input: previousRules + "\n"}, command("add")}
	}
	return nil
}

// Runtime counters, expiring DNS elements and passive observation structures
// (obs_* maps/sets, postobs chain, @obs_* updates) are not forwarding changes.
func (a *App) warpRulesSignature() (string, error) {
	raw, err := a.command(4, "", "nft", "-j", "list", "table", "ip", warpHostTable)
	if err != nil {
		return "", err
	}
	return warpRulesSignatureFromJSON(raw)
}

func warpRulesSignatureFromJSON(raw string) (string, error) {
	var value M
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return "", err
	}
	extractL4Protos := func(expr M) ([]string, bool) {
		match := obj(expr["match"])
		if len(match) == 0 || str(obj(obj(match["left"])["meta"])["key"]) != "l4proto" {
			return nil, false
		}
		if s := str(match["right"]); s != "" {
			return []string{s}, true
		}
		if list := arr(obj(match["right"])["set"]); len(list) > 0 {
			out := make([]string, 0, len(list))
			for _, v := range list {
				if s := str(v); s != "" {
					out = append(out, s)
				}
			}
			sort.Strings(out)
			return out, len(out) > 0
		}
		return nil, false
	}
	rows := []any{}
	var pendingClassify M
	var pendingBaseKey string
	var pendingProtos []string
	var pendingProtoIdx int
	flushPending := func() {
		if pendingClassify == nil {
			return
		}
		exprs := arr(pendingClassify["expr"])
		if pendingProtoIdx >= 0 && pendingProtoIdx < len(exprs) && len(pendingProtos) > 0 {
			sort.Strings(pendingProtos)
			uniqProtos := pendingProtos[:0]
			for _, p := range pendingProtos {
				if len(uniqProtos) == 0 || uniqProtos[len(uniqProtos)-1] != p {
					uniqProtos = append(uniqProtos, p)
				}
			}
			match := obj(obj(exprs[pendingProtoIdx])["match"])
			if len(uniqProtos) == 1 {
				match["right"] = uniqProtos[0]
			} else {
				vals := make([]any, len(uniqProtos))
				for i, p := range uniqProtos {
					vals[i] = p
				}
				match["right"] = M{"set": vals}
			}
		}
		rows = append(rows, M{"rule": pendingClassify})
		pendingClassify = nil
		pendingBaseKey = ""
		pendingProtos = nil
		pendingProtoIdx = -1
	}
	for _, v := range arr(value["nftables"]) {
		row := obj(v)
		if row["metainfo"] != nil {
			continue
		}
		if s := obj(row["set"]); len(s) > 0 && strings.HasPrefix(str(s["name"]), "obs_") {
			continue
		}
		if m := obj(row["map"]); len(m) > 0 && strings.HasPrefix(str(m["name"]), "obs_") {
			continue
		}
		if ch := obj(row["chain"]); len(ch) > 0 && str(ch["name"]) == "postobs" {
			continue
		}
		if r := obj(row["rule"]); len(r) > 0 && str(r["chain"]) == "postobs" {
			continue
		}
		for _, v := range row {
			item := obj(v)
			delete(item, "handle")
			if flags := arr(item["flags"]); len(flags) > 0 {
				for _, flag := range flags {
					if str(flag) == "timeout" {
						delete(item, "elem")
					}
				}
			}
			if exprList := arr(item["expr"]); len(exprList) > 0 {
				filtered := make([]any, 0, len(exprList))
				for _, expr := range exprList {
					em := obj(expr)
					if setOp := obj(em["set"]); len(setOp) > 0 && strings.HasPrefix(str(setOp["set"]), "@obs_") {
						continue
					}
					if mapOp := obj(em["map"]); len(mapOp) > 0 && (strings.HasPrefix(str(mapOp["set"]), "@obs_") || strings.HasPrefix(str(mapOp["map"]), "@obs_")) {
						continue
					}
					if counter := obj(em["counter"]); len(counter) > 0 {
						delete(counter, "packets")
						delete(counter, "bytes")
					}
					filtered = append(filtered, expr)
				}
				item["expr"] = filtered
			}
		}
		if r := obj(row["rule"]); len(r) > 0 && str(r["chain"]) == "classify" && str(r["comment"]) != "" {
			exprs := arr(r["expr"])
			protoIdx := -1
			var protos []string
			for idx, expr := range exprs {
				if p, ok := extractL4Protos(obj(expr)); ok {
					protoIdx = idx
					protos = p
					break
				}
			}
			if protoIdx >= 0 {
				baseClone := clone(r)
				baseExprs := arr(baseClone["expr"])
				obj(obj(baseExprs[protoIdx])["match"])["right"] = "__L4PROTO__"
				baseKey := fingerprint(baseClone)
				if pendingClassify != nil && pendingBaseKey == baseKey {
					pendingProtos = append(pendingProtos, protos...)
					continue
				}
				flushPending()
				pendingClassify = r
				pendingBaseKey = baseKey
				pendingProtos = append([]string{}, protos...)
				pendingProtoIdx = protoIdx
				continue
			}
		}
		flushPending()
		rows = append(rows, row)
	}
	flushPending()
	return fingerprint(M{"rules": rows}), nil
}
