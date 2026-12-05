package gateway

import (
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

var exclusionPort = regexp.MustCompile(`^[0-9]{1,5}(-[0-9]{1,5})?$`)

func normalizeCaptureExclusions(value any) ([]any, error) {
	result := []any{}
	if value == nil {
		return result, nil
	}
	rows, ok := value.([]any)
	if !ok || len(rows) > 100 {
		return nil, fmt.Errorf("自定义排除最多 100 条")
	}
	for i, v := range rows {
		fail := func(s string) ([]any, error) { return nil, fmt.Errorf("自定义排除第 %d 条：%s", i+1, s) }
		row, ok := v.(map[string]any)
		if !ok {
			return fail("格式无效")
		}
		for k, v := range row {
			switch k {
			case "enabled":
				if _, ok := v.(bool); !ok {
					return fail("启用状态无效")
				}
			case "scope", "interface", "ip", "protocol", "source_port", "destination_port":
				if _, ok := v.(string); !ok {
					return fail("字段须为文本")
				}
			default:
				return fail("包含不支持的字段")
			}
		}
		scope := str(row["scope"])
		if scope != "host" && scope != "lan" && scope != "both" {
			return fail("请选择本机、LAN 或两者")
		}
		if _, ok := row["enabled"].(bool); !ok {
			return fail("缺少启用状态")
		}
		dev := strings.TrimSpace(str(row["interface"]))
		ip := strings.TrimSpace(str(row["ip"]))
		proto := str(row["protocol"])
		if dev != "" && iface(dev) != nil {
			return fail("接口名称无效")
		}
		if ip != "" {
			if addr, err := netip.ParseAddr(ip); err == nil && addr.Is4() {
				ip = addr.String()
			} else if p, err := netip.ParsePrefix(ip); err == nil && p.Addr().Is4() {
				ip = p.Masked().String()
			} else {
				return fail("仅支持 IPv4 地址或 CIDR")
			}
		}
		if proto != "tcp" && proto != "udp" && proto != "tcp,udp" {
			return fail("协议无效")
		}
		normalized := M{"scope": scope, "enabled": row["enabled"], "interface": dev, "ip": ip, "protocol": proto}
		for _, k := range []string{"source_port", "destination_port"} {
			port := strings.TrimSpace(str(row[k]))
			if port != "" {
				if !exclusionPort.MatchString(port) {
					return fail("端口须为 1–65535 或连续范围，例如 21115-21119")
				}
				lo, hi, rangePort := strings.Cut(port, "-")
				l, _ := strconv.Atoi(lo)
				h := l
				if rangePort {
					h, _ = strconv.Atoi(hi)
				}
				if l < 1 || h > 65535 || h < l {
					return fail("端口范围无效")
				}
				port = strconv.Itoa(l)
				if h > l {
					port += "-" + strconv.Itoa(h)
				}
			}
			normalized[k] = port
		}
		if dev == "" && ip == "" && proto == "tcp,udp" && normalized["source_port"] == "" && normalized["destination_port"] == "" {
			return fail("至少指定一个匹配条件")
		}
		result = append(result, normalized)
	}
	return result, nil
}

// Uses only fields available before Xray capture; the filters within a row are ANDed.
func captureExclusionReturns(c M, scope string) string {
	rows, err := normalizeCaptureExclusions(c["capture_exclusions"])
	if err != nil {
		return ""
	}
	var b strings.Builder
	for _, v := range rows {
		row := obj(v)
		if !yes(row["enabled"]) || (row["scope"] != scope && row["scope"] != "both") {
			continue
		}
		b.WriteString("  meta nfproto ipv4 ")
		if dev := str(row["interface"]); dev != "" {
			direction := "oifname"
			if scope == "lan" {
				direction = "iifname"
			}
			fmt.Fprintf(&b, "%s %q ", direction, dev)
		}
		if ip := str(row["ip"]); ip != "" {
			fmt.Fprintf(&b, "ip daddr %s ", ip)
		}
		proto := str(row["protocol"])
		if proto == "tcp,udp" {
			proto = "{ tcp, udp }"
		}
		fmt.Fprintf(&b, "meta l4proto %s ", proto)
		for _, p := range []struct{ k, expr string }{{"source_port", "sport"}, {"destination_port", "dport"}} {
			if port := str(row[p.k]); port != "" {
				fmt.Fprintf(&b, "th %s %s ", p.expr, port)
			}
		}
		b.WriteString("return\n")
	}
	return b.String()
}

func migrateLegacyCaptureExclusions(c M) {
	old, err := normalizeVPNExclusions(c["vpn_exclusions"])
	if err != nil {
		return
	}
	rows, err := normalizeCaptureExclusions(c["capture_exclusions"])
	if err != nil {
		return
	}
	var remaining []any
	for _, v := range arr(old["cidrs"]) {
		if p, e := netip.ParsePrefix(str(v)); e == nil && p.Addr().Is4() && len(rows) < 100 {
			rows = append(rows, M{"scope": "both", "enabled": old["mode"] == "custom", "ip": p.String(), "protocol": "tcp,udp"})
		} else {
			remaining = append(remaining, v)
		}
	}
	old["cidrs"] = append([]any{}, remaining...)
	c["vpn_exclusions"], c["capture_exclusions"] = old, rows
}
