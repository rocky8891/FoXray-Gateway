package gateway

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"unicode/utf8"
)

const dnsRewriteStage = "DNS 改写 · 本地应答"
const dnsRewriteNoData = "未配置此类型，返回空应答（NODATA）"
const dnsRewriteWarpFailure = "WARP 地址集同步失败，返回 SERVFAIL"
const dnsRewriteTTL = 60

var dnsIPv4Shape = regexp.MustCompile(`^[0-9]+(\.[0-9]+){3}$`)

// Only enabled address pairs cross the worker boundary. UI notes stay in config.
type dnsRewriteWire struct{ Domain, IPv4, IPv6 string }
type dnsRewriteIndex struct {
	exact    map[string]dnsRewriteWire
	wildcard map[string]dnsRewriteWire
}

// c must be a private configuration draft. Publish the normalized list only
// after validating all rows, without writing through shared row references.
func normalizeDNSRewrites(c M) ([]dnsRewriteWire, error) {
	raw, exists := c["dns_rewrites"]
	if !exists {
		return nil, nil
	}
	rows, ok := raw.([]any)
	if !ok || len(rows) > 4096 {
		return nil, errors.New("DNS 改写须为列表，最多 4096 项")
	}
	seen := make(map[string]bool, len(rows))
	normalized := make([]any, 0, len(rows))
	var enabled []dnsRewriteWire
	totalDomains := 0
	for i, v := range rows {
		row := obj(v)
		on, ok := row["enabled"].(bool)
		if !ok {
			return nil, fmt.Errorf("DNS 改写第 %d 项启用状态无效", i+1)
		}
		for key, val := range row {
			switch key {
			case "enabled":
			case "domain", "ipv4", "ipv6", "remark":
				if _, ok := val.(string); !ok {
					return nil, fmt.Errorf("DNS 改写第 %d 项字段类型无效", i+1)
				}
			case "domains":
				list, ok := val.([]any)
				if !ok {
					return nil, fmt.Errorf("DNS 改写第 %d 项字段类型无效", i+1)
				}
				for _, item := range list {
					if _, ok := item.(string); !ok {
						return nil, fmt.Errorf("DNS 改写第 %d 项字段类型无效", i+1)
					}
				}
			default:
				return nil, fmt.Errorf("DNS 改写第 %d 项包含未知字段", i+1)
			}
		}
		var rawNames []string
		if rawList, hasList := row["domains"]; hasList {
			list, _ := rawList.([]any)
			if len(list) == 0 {
				return nil, fmt.Errorf("DNS 改写第 %d 项请填写至少一个域名", i+1)
			}
			rawNames = make([]string, 0, len(list))
			for _, item := range list {
				rawNames = append(rawNames, str(item))
			}
		} else {
			rawNames = []string{str(row["domain"])}
		}
		names := make([]string, 0, len(rawNames))
		for _, rawName := range rawNames {
			name := strings.TrimSuffix(strings.TrimSpace(rawName), ".")
			if !validDNSRewriteDomain(name) {
				return nil, fmt.Errorf("DNS 改写第 %d 项须为精确域名或 *.example.com 形式的通配符域名，不含 IP 或端口", i+1)
			}
			name = strings.ToLower(name)
			if seen[name] {
				return nil, fmt.Errorf("DNS 改写域名重复：%s", name)
			}
			seen[name] = true
			totalDomains++
			if totalDomains > 4096 {
				return nil, errors.New("DNS 改写最多支持 4096 个域名")
			}
			names = append(names, name)
		}
		remark := strings.TrimSpace(str(row["remark"]))
		if utf8.RuneCountInString(remark) > 200 {
			return nil, fmt.Errorf("DNS 改写第 %d 项备注最多 200 字", i+1)
		}
		ipv4 := strings.TrimSpace(str(row["ipv4"]))
		ipv6 := strings.TrimSpace(str(row["ipv6"]))
		for _, name := range names {
			rec := dnsRewriteWire{name, ipv4, ipv6}
			if err := rec.check(); err != nil {
				return nil, fmt.Errorf("DNS 改写第 %d 项：%w", i+1, err)
			}
			ipv4, ipv6 = rec.IPv4, rec.IPv6
			if on {
				enabled = append(enabled, rec)
			}
		}
		entry := M{"domain": names[0], "ipv4": ipv4, "ipv6": ipv6, "enabled": on, "remark": remark}
		if len(names) > 1 {
			domainVals := make([]any, len(names))
			for j, name := range names {
				domainVals[j] = name
			}
			entry["domains"] = domainVals
		}
		normalized = append(normalized, entry)
	}
	c["dns_rewrites"] = normalized
	return enabled, nil
}

func asciiDNSName(s string) bool {
	if len(s) != utf8.RuneCountInString(s) || !validDNSSuffix(strings.ToLower(s)) {
		return false
	}
	return !dnsIPv4Shape.MatchString(s)
}

func validDNSRewriteDomain(s string) bool {
	if strings.HasPrefix(s, "*.") {
		suffix := s[2:]
		return len(s) <= 253 && strings.Contains(suffix, ".") && asciiDNSName(suffix)
	}
	return asciiDNSName(s)
}

func (r *dnsRewriteWire) check() error {
	if !validDNSRewriteDomain(r.Domain) || r.Domain != strings.ToLower(r.Domain) {
		return errors.New("域名无效")
	}
	if r.IPv4 == "" && r.IPv6 == "" {
		return errors.New("请填写 IPv4 或 IPv6 地址")
	}
	if r.IPv4 != "" {
		ip, e := netip.ParseAddr(r.IPv4)
		if e != nil || !ip.Is4() {
			return errors.New("IPv4 地址无效")
		}
		r.IPv4 = ip.String()
	}
	if r.IPv6 != "" {
		ip, e := netip.ParseAddr(r.IPv6)
		if e != nil || !ip.Is6() || ip.Is4In6() || ip.Zone() != "" {
			return errors.New("IPv6 地址无效")
		}
		r.IPv6 = ip.String()
	}
	return nil
}

func installDNSRewrites(c M, rows []dnsRewriteWire) error {
	if len(rows) == 0 {
		return nil
	}
	if len(rows) > 4096 {
		return errors.New("DNS 改写超过容量限制")
	}
	index := dnsRewriteIndex{
		exact:    make(map[string]dnsRewriteWire),
		wildcard: make(map[string]dnsRewriteWire),
	}
	for _, rec := range rows {
		if err := rec.check(); err != nil {
			return err
		}
		if suffix, wild := strings.CutPrefix(rec.Domain, "*."); wild {
			if _, ok := index.wildcard[suffix]; ok {
				return errors.New("DNS 改写域名重复")
			}
			index.wildcard[suffix] = rec
			continue
		}
		if _, ok := index.exact[rec.Domain]; ok {
			return errors.New("DNS 改写域名重复")
		}
		index.exact[rec.Domain] = rec
	}
	c["_dns_rewrites"] = index
	return nil
}

func dnsRewriteMatch(c M, name string) (dnsRewriteWire, bool) {
	index, ok := c["_dns_rewrites"].(dnsRewriteIndex)
	if !ok {
		return dnsRewriteWire{}, false
	}
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	if name == "" {
		return dnsRewriteWire{}, false
	}
	if rec, hit := index.exact[name]; hit {
		return rec, true
	}
	for _, rest, cut := strings.Cut(name, "."); cut && rest != ""; _, rest, cut = strings.Cut(rest, ".") {
		if rec, hit := index.wildcard[rest]; hit {
			return rec, true
		}
	}
	return dnsRewriteWire{}, false
}

func (r dnsRewriteWire) addresses() []string {
	var values []string
	if r.IPv4 != "" {
		values = append(values, r.IPv4)
	}
	if r.IPv6 != "" {
		values = append(values, r.IPv6)
	}
	return values
}

// A match owns the whole name. Missing RR types return NOERROR with no
// answers, including HTTPS/SVCB; never ask an upstream for alternate hints.
func dnsRewriteReply(ctx context.Context, c M, raw []byte, q dnsQuestion) []byte {
	if yes(c["_dns_rewrite_error"]) {
		return dnsErrorReply(raw, 2, false)
	}
	rec, ok := dnsRewriteMatch(c, q.name)
	if !ok {
		return nil
	}
	// A literal dot in one label must not match two labels. Do not echo a
	// compressed question whose pointer could refer into discarded sections.
	if q.name == "" {
		return dnsErrorReply(raw[:12], 1, false)
	}
	offset := 12
	for _, part := range strings.Split(q.name, ".") {
		if offset >= q.end-4 || int(raw[offset]) != len(part) {
			return dnsErrorReply(raw[:12], 1, false)
		}
		offset += len(part) + 1
	}
	if offset+5 != q.end || raw[offset] != 0 {
		return dnsErrorReply(raw[:12], 1, false)
	}
	if q.class != 1 {
		return dnsErrorReply(raw, 5, false)
	}
	ruleName, reason := "DNS 改写", "精确域名"
	if strings.HasPrefix(rec.Domain, "*.") {
		ruleName, reason = "DNS 改写 · "+rec.Domain, "通配符域名"
	}
	dnsObserveDecisionWithMeta(ctx, c, "dns-rewrite:"+rec.Domain, ruleName, "rewrite", false, reason)
	dnsTraceStage(ctx, dnsRewriteStage)
	response := dnsErrorReply(raw, 0, false)
	value := ""
	switch q.kind {
	case 1:
		value = rec.IPv4
	case 28:
		value = rec.IPv6
	}
	if value == "" {
		dnsTraceStage(ctx, dnsRewriteNoData)
		return response
	}
	data := netip.MustParseAddr(value).AsSlice()
	binary.BigEndian.PutUint16(response[6:8], 1)
	response = append(response, 0xc0, 0x0c)
	response = binary.BigEndian.AppendUint16(response, q.kind)
	response = binary.BigEndian.AppendUint16(response, 1)
	response = binary.BigEndian.AppendUint32(response, dnsRewriteTTL)
	response = binary.BigEndian.AppendUint16(response, uint16(len(data)))
	return append(response, data...)
}
