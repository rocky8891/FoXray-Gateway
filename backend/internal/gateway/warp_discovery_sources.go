package gateway

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// Built-in discovery samples known WARP ingress networks.
var warpDiscoveryNetworks = map[string][]string{
	"wg":        {"162.159.192.0/24", "162.159.193.0/24", "162.159.195.0/24", "188.114.96.0/22"},
	"masque":    {"162.159.198.1/32", "162.159.198.2/32", "162.159.199.1/32", "162.159.199.2/32", "2606:4700:103::1/128", "2606:4700:103::2/128", "2606:4700:104::1/128", "2606:4700:104::2/128"},
	"masque-h2": {"162.159.198.0/24", "162.159.199.0/24"},
}

const bestCFWarpList = "https://bestcf.pages.dev/WARP/WARP-MINI-443.txt"
const bestCFWarpAlt = "https://bestcf.pages.dev/WARP/WARP-MINI-8443.txt"

func smartUDP(pinned string) []string {
	// Use the actual consumer ingress as a control, then cover every supported
	// UDP port at both known endpoints. No synthetic /24 sweep.
	out := []string{}
	if endpointValid(pinned) {
		out = append(out, pinned)
	}
	for _, p := range scoutProtocols["masque"] {
		for _, ip := range []string{"162.159.198.1", "162.159.198.2"} {
			addr := net.JoinHostPort(ip, strconv.Itoa(p))
			if !slices.Contains(out, addr) {
				out = append(out, addr)
			}
		}
	}
	return out
}

type warpDiscoveryOptions struct {
	source       string
	networks     []netip.Prefix
	entries      string
	allowedPorts []int
	deep         bool
	smart        bool
}

func parseWarpDiscoveryOptions(data M, protocol string, port int) (*warpDiscoveryOptions, error) {
	source := str(data["candidate_source"])
	if source == "" {
		return nil, nil
	}
	switch source {
	case "builtin", "bestcf", "manual", "online":
	default:
		return nil, errors.New("候选来源无效")
	}
	ranges := strings.FieldsFunc(str(data["candidate_ranges"]), func(c rune) bool { return c == ',' || c == '，' || c == ' ' || c == '\n' || c == '\r' || c == '\t' })
	if len(ranges) > 8 {
		return nil, errors.New("一次最多选择 8 个候选网段")
	}
	options := &warpDiscoveryOptions{source: source, entries: str(data["candidate_entries"])}
	if port == 0 && protocol != "masque-h2" {
		options.allowedPorts = scoutProtocols[protocol]
	}
	if len(options.entries) > 16384 {
		return nil, errors.New("候选清单超过 16 KiB")
	}
	if len(ranges) == 0 && source == "builtin" {
		ranges = warpDiscoveryNetworks[protocol]
		if protocol == "wg" {
			ranges = ranges[:1]
		}
	}
	for _, raw := range ranges {
		prefix, err := netip.ParsePrefix(raw)
		if err != nil || (!prefix.Addr().Is4() && !warpIPv6Candidate(prefix.Addr())) {
			return nil, fmt.Errorf("无效的 IPv4 或 WARP IPv6 候选网段：%s", raw)
		}
		prefix = prefix.Masked()
		if source == "builtin" {
			// Preserve explicit legacy /24 selections, never add them to the consumer defaults.
			supported := protocol != "wg" && (prefix.String() == "162.159.197.0/24" || prefix.String() == "162.159.198.0/24")
			for _, known := range warpDiscoveryNetworks[protocol] {
				allowed := netip.MustParsePrefix(known)
				if prefix.Bits() >= allowed.Bits() && allowed.Contains(prefix.Addr()) {
					supported = true
					break
				}
			}
			if !supported {
				return nil, fmt.Errorf("该协议的 WARP 候选网段不包含 %s", prefix)
			}
		}
		options.networks = append(options.networks, prefix)
	}
	if source == "manual" && len(options.listTargets(options.entries, port)) == 0 {
		return nil, errors.New("清单中没有符合所选协议、端口和网段的公网候选")
	}
	return options, nil
}

func (o *warpDiscoveryOptions) matches(address string, port int) bool {
	host, value, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	candidatePort, err := strconv.Atoi(value)
	if err != nil || candidatePort < 1 || candidatePort > 65535 || value != strconv.Itoa(candidatePort) || (port != 0 && candidatePort != port) {
		return false
	}
	if len(o.allowedPorts) != 0 && !slices.Contains(o.allowedPorts, candidatePort) {
		return false
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !(ip.Is4() && publicWarpFeedIP(ip) || warpIPv6Candidate(ip)) {
		return false
	}
	if len(o.networks) == 0 {
		return true
	}
	for _, prefix := range o.networks {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}

func (o *warpDiscoveryOptions) listTargets(content string, port int) []string {
	results := []string{}
	seen := map[string]bool{}
	for _, line := range strings.Split(content, "\n") {
		line, _, _ = strings.Cut(strings.TrimPrefix(line, "\ufeff"), "#")
		fields := strings.FieldsFunc(line, func(c rune) bool { return c == ',' || c == ' ' || c == '\t' || c == '\r' })
		if len(fields) == 0 {
			continue
		}
		address := strings.Trim(fields[0], `"`)
		if ip, err := netip.ParseAddr(address); err == nil && (ip.Is4() || warpIPv6Candidate(ip)) {
			if port == 0 {
				continue
			}
			address = net.JoinHostPort(ip.String(), strconv.Itoa(port))
		}
		if ap, err := netip.ParseAddrPort(address); err == nil && ap.Addr().Is6() {
			address = ap.String()
		}
		if o.matches(address, port) && !seen[address] {
			results = append(results, address)
			seen[address] = true
			if len(results) == 64 {
				break
			}
		}
	}
	return results
}

func (o *warpDiscoveryOptions) targets(ctx context.Context, port, seed int) ([]string, error) {
	switch o.source {
	case "manual":
		return o.listTargets(o.entries, port), nil
	}
	// Interleave ranges so a large first range cannot consume the sample budget.
	pools := make([][]netip.Addr, len(o.networks))
	for i, prefix := range o.networks {
		if prefix.Addr().Is6() {
			// Only fixed IPv6 ingress points are built in. Never enumerate an IPv6 range.
			if prefix.IsSingleIP() && warpIPv6Candidate(prefix.Addr()) {
				pools[i] = []netip.Addr{prefix.Addr()}
			}
			continue
		}
		for ip := prefix.Addr(); prefix.Contains(ip); ip = ip.Next() {
			bytes := ip.As4()
			if bytes[3] != 0 && bytes[3] != 255 {
				pools[i] = append(pools[i], ip)
			}
		}
	}
	result := []string{}
	seen := map[string]bool{}
	for round := 0; round < 1024 && len(result) < 64; round++ {
		for _, pool := range pools {
			if round >= len(pool) {
				continue
			}
			address := net.JoinHostPort(pool[(seed+round)%len(pool)].String(), strconv.Itoa(port))
			if seen[address] {
				continue
			}
			result = append(result, address)
			seen[address] = true
			if len(result) == 64 {
				break
			}
		}
	}
	return result, nil
}
