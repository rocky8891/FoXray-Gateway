package gateway

import (
	"errors"
	"net"
	"strings"
)

var defaultCaptureExclusions = []string{"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.168.0.0/16", "224.0.0.0/3"}

// Additional IPv4 ranges in v2fly/geoip's PRIVATE set. IPv6 is not captured.
var privateIPv4Exclusions = []string{"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24"}

func hasPrivateBypass(profile string) bool {
	return profile == "global" || profile == "gfwlist" || profile == "bypass_cn"
}

func captureExclusions(profile string) []string {
	ranges := append([]string(nil), defaultCaptureExclusions...)
	if hasPrivateBypass(profile) {
		ranges = append(ranges, privateIPv4Exclusions...)
	}
	return ranges
}

// The configured list only controls this rule; local routes and VPN exclusions are separate.
func privateIPRanges(c M) []string {
	for _, v := range arr(c["rule_sets"]) {
		set := obj(v)
		if str(set["id"]) == "" || set["id"] != c["active_rule_set"] {
			continue
		}
		policy := obj(set["private_ip_bypass"])
		switch str(policy["mode"]) {
		case "off":
			return []string{}
		case "custom":
			ranges, err := parsePrivateIPRanges(policy["cidrs"])
			if err == nil {
				return ranges
			}
		}
		break
	}
	return captureExclusions(str(c["route_profile"]))
}

func parsePrivateIPRanges(raw any) ([]string, error) {
	rows, ok := raw.([]any)
	if !ok || len(rows) < 1 || len(rows) > 100 {
		return nil, errors.New("请输入 1～100 个 IPv4 CIDR 网段")
	}
	ranges := make([]string, 0, len(rows))
	for _, row := range rows {
		ip, subnet, err := net.ParseCIDR(strings.TrimSpace(str(row)))
		if err != nil || ip.To4() == nil || len(subnet.Mask) != net.IPv4len {
			return nil, errors.New("私网 IP 排除仅支持 IPv4 CIDR，例如 192.168.0.0/16")
		}
		ranges = append(ranges, subnet.String())
	}
	return uniq(ranges), nil
}

func validatePrivateIPBypass(raw any) error {
	p, ok := raw.(map[string]any)
	if !ok {
		return errors.New("私网 IP 排除配置无效")
	}
	switch str(p["mode"]) {
	case "default":
		return nil
	case "off":
		if rows, ok := p["cidrs"].([]any); p["cidrs"] == nil || (ok && len(rows) == 0) {
			return nil
		}
		_, err := parsePrivateIPRanges(p["cidrs"])
		return err
	case "custom":
		_, err := parsePrivateIPRanges(p["cidrs"])
		return err
	default:
		return errors.New("私网 IP 排除模式无效")
	}
}

func defaultCaptureBypass(address string) bool {
	return profileCaptureBypass("", address)
}

func profileCaptureBypass(profile, address string) bool {
	return captureBypassAddress(captureExclusions(profile), address)
}

func captureBypassAddress(ranges []string, address string) bool {
	ip := net.ParseIP(address)
	if ip == nil || ip.To4() == nil {
		return true
	}
	for _, value := range ranges {
		_, subnet, _ := net.ParseCIDR(value)
		if subnet.Contains(ip) {
			return true
		}
	}
	return false
}
func defaultVPNExclusions() M {
	return M{"mode": "default", "interface_override": false, "interfaces": []any{}, "cidrs": []any{}, "domains": []any{}}
}
func normalizeVPNExclusions(value any) (M, error) {
	p := defaultVPNExclusions()
	if value == nil {
		return p, nil
	}
	input, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("VPN排除配置无效")
	}
	for key, v := range input {
		if _, ok := p[key]; !ok {
			return nil, errors.New("VPN排除包含未知字段")
		}
		p[key] = v
	}
	if mode := str(p["mode"]); mode != "default" && mode != "custom" {
		return nil, errors.New("VPN排除模式无效")
	}
	if _, ok := p["interface_override"].(bool); !ok {
		return nil, errors.New("接口排除配置无效")
	}
	for _, key := range []string{"interfaces", "cidrs", "domains"} {
		rows, ok := p[key].([]any)
		if !ok || len(rows) > 100 {
			return nil, errors.New("VPN排除每类最多100项")
		}
		clean := []any{}
		seen := map[string]bool{}
		for _, v := range rows {
			s, ok := v.(string)
			if !ok {
				return nil, errors.New("VPN排除内容必须是文本")
			}
			s = strings.TrimSpace(s)
			switch key {
			case "interfaces":
				if iface(s) != nil {
					return nil, errors.New("VPN排除接口名称无效")
				}
			case "cidrs":
				_, subnet, err := net.ParseCIDR(s)
				if err != nil {
					return nil, errors.New("VPN排除须填写有效CIDR")
				}
				s = subnet.String()
			case "domains":
				prefix := "domain:"
				if strings.HasPrefix(s, "full:") {
					prefix = "full:"
					s = strings.TrimPrefix(s, "full:")
				} else {
					s = strings.TrimPrefix(strings.TrimPrefix(s, "domain:"), "*.")
				}
				if !safeHostname(s) || net.ParseIP(s) != nil {
					return nil, errors.New("VPN排除域名无效；支持example.com、*.example.com或full:example.com")
				}
				s = prefix + strings.ToLower(s)
			}
			if !seen[s] {
				clean = append(clean, s)
				seen[s] = true
			}
		}
		p[key] = clean
	}
	return p, nil
}
func customVPNExclusions(c M) M {
	p, err := normalizeVPNExclusions(c["vpn_exclusions"])
	if err != nil {
		return defaultVPNExclusions()
	}
	if p["mode"] != "custom" {
		if yes(p["interface_override"]) {
			return M{"interfaces": p["interfaces"]}
		}
		return defaultVPNExclusions()
	}
	return p
}
func vpnExcludedTarget(c M, host, address string) bool {
	p := customVPNExclusions(c)
	ip := net.ParseIP(address)
	for _, v := range arr(p["cidrs"]) {
		_, subnet, err := net.ParseCIDR(str(v))
		if err == nil && subnet.Contains(ip) {
			return true
		}
	}
	for _, v := range arr(p["domains"]) {
		s := str(v)
		name := strings.TrimPrefix(strings.TrimPrefix(s, "domain:"), "full:")
		if strings.EqualFold(host, name) || !strings.HasPrefix(s, "full:") && strings.HasSuffix(strings.ToLower(host), "."+name) {
			return true
		}
	}
	return false
}
