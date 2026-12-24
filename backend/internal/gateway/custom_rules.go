package gateway

import (
	"errors"
	"net"
	"regexp"
	"strconv"
	"strings"
)

func supportedApplicationProtocol(protocol string) bool {
	switch protocol {
	case "http", "tls", "quic", "bittorrent":
		return true
	}
	return false
}

var ruleNodeID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

var ruleDomainPattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)

func validateCustomRules(c M) error {
	rows := arr(c["custom_rules"])
	if len(rows) > 100 {
		return errors.New("自定义规则最多100条")
	}
	for _, v := range rows {
		r := obj(v)
		if _, ok := r["enabled"].(bool); !ok {
			return errors.New("规则启用状态无效")
		}
		action := str(r["action"])
		if action != "direct" && action != "proxy" && action != "block" && action != "warp" {
			return errors.New("规则动作无效")
		}
		if node := str(r["node_id"]); node != "" && (action != "proxy" || !ruleNodeID.MatchString(node) || node == "warp" || node == "direct" || node == "block") {
			return errors.New("规则代理节点无效")
		}
		if protocol := str(r["protocol"]); protocol != "" && !supportedApplicationProtocol(protocol) {
			return errors.New("不支持此应用协议")
		}
		kind := str(r["type"])
		if kind != "domain" && kind != "ip" && kind != "geoip" && kind != "geosite" && kind != "subscription" && kind != "any" {
			return errors.New("规则目标类型无效")
		}
		targets := arr(r["targets"])
		if kind == "any" && (len(targets) != 0 || (str(r["port"]) == "" && str(r["protocol"]) == "" && str(r["network"]) != "icmp")) {
			return errors.New("不限目标规则必须指定端口或应用协议")
		}
		if (kind != "any" && len(targets) == 0) || len(targets) > 500 {
			return errors.New("每条规则须包含1～500个目标")
		}
		for _, v := range targets {
			s := str(v)
			if kind == "subscription" {
				if !ruleNodeID.MatchString(s) || len(targets) > 32 {
					return errors.New("无效的订阅引用")
				}
				continue
			}
			if kind == "geoip" || kind == "geosite" {
				if !geoTag.MatchString(s) {
					return errors.New("共享规则标签无效")
				}
				continue
			}
			if kind == "ip" {
				if net.ParseIP(s) == nil {
					if _, _, e := net.ParseCIDR(s); e != nil {
						return errors.New("IP/CIDR 目标无效")
					}
				}
			} else {
				if strings.HasPrefix(s, "regexp:") {
					pattern := strings.TrimPrefix(s, "regexp:")
					if len(pattern) > 1024 {
						return errors.New("域名正则过长")
					}
					if _, err := regexp.Compile(pattern); err != nil {
						return errors.New("域名正则无效")
					}
					continue
				}
				for _, prefix := range []string{"domain:", "full:", "keyword:"} {
					s = strings.TrimPrefix(s, prefix)
				}
				s = strings.TrimPrefix(s, "*.")
				if len(s) > 253 || !ruleDomainPattern.MatchString(s) {
					return errors.New("域名目标无效，仅支持域名、domain/full/keyword 前缀")
				}
			}
		}
		network := str(r["network"])
		if network != "tcp" && network != "udp" && network != "tcp,udp" && network != "all" && network != "icmp" {
			return errors.New("传输协议无效")
		}
		if (network == "all" || network == "icmp") && (str(r["port"]) != "" || str(r["protocol"]) != "") {
			return errors.New("包含 ICMP 的规则不能设置端口或应用协议")
		}
		if network == "icmp" && (action == "proxy" || str(r["node_id"]) != "") {
			return errors.New("ICMP 仅支持直连、WARP 或阻断")
		}
		if s := str(r["port"]); s != "" {
			for _, part := range strings.Split(s, ",") {
				bounds := strings.Split(part, "-")
				if len(bounds) > 2 {
					return errors.New("端口格式无效")
				}
				last := 0
				for _, v := range bounds {
					n, e := strconv.Atoi(v)
					if e != nil || n < 1 || n > 65535 || n < last {
						return errors.New("端口范围无效")
					}
					last = n
				}
			}
		}
	}
	return nil
}
func customEngineRules(c M, selected string) []any {
	return renderEngineRules(activeRules(c), selected, enabledRuleNodes(c))
}
func enabledRuleNodes(c M) map[string]bool {
	nodes := map[string]bool{}
	for _, v := range arr(c["endpoints"]) {
		n := obj(v)
		id := str(n["id"])
		if id != "warp" && yes(n["enabled"]) {
			nodes[id] = true
		}
	}
	return nodes
}
func renderEngineRules(rows []any, selected string, available map[string]bool) []any {
	return renderEngineRulesWithPriority(rows, selected, available, 0)
}
func renderEngineRulesWithPriority(rows []any, selected string, available map[string]bool, firstPriority int) []any {
	out := []any{}
	for idx, v := range rows {
		r := obj(v)
		if !yes(r["enabled"]) {
			continue
		}
		if r["network"] == "icmp" {
			continue
		}
		tag := "out-" + selected
		if node := str(r["node_id"]); r["action"] == "proxy" && node != "" {
			tag = "out-block"
			if available[node] {
				tag = "out-" + node
			}
		}
		if str(r["action"]) == "direct" {
			tag = "out-direct"
		} else if str(r["action"]) == "block" {
			tag = "out-block"
		} else if str(r["action"]) == "warp" {
			tag = "out-warp"
		}
		rule := M{"type": "field", "inboundTag": []string{"tun"}, "network": r["network"], "outboundTag": tag}
		if str(r["layer"]) == "fallback" {
			// A legacy IPv4 selector can precede the final all-family fallback.
			rule["ruleTag"] = "legacy.default." + strconv.Itoa(idx+1)
		} else if firstPriority > 0 {
			rule["ruleTag"] = rulePriority(r, idx, firstPriority)
		}
		if r["network"] == "all" {
			rule["network"] = "tcp,udp"
		}
		if str(r["port"]) != "" {
			rule["port"] = r["port"]
		}
		if protocol := str(r["protocol"]); protocol != "" {
			rule["protocol"] = []string{protocol}
		}
		values := []string{}
		for _, v := range arr(r["targets"]) {
			s := str(v)
			if str(r["type"]) == "domain" && !strings.Contains(s, ":") {
				s = "domain:" + strings.TrimPrefix(s, "*.")
			}
			values = append(values, s)
		}
		if str(r["type"]) == "ip" {
			rule["ip"] = values
		} else if str(r["type"]) != "any" {
			rule["domain"] = values
		}
		out = append(out, rule)
	}
	return out
}
