package gateway

import (
	"net/netip"
	"regexp"
	"slices"
	"strings"
)

// Immutable once published. A suffix hash lookup per DNS label avoids one
// allocation per trie edge; only keyword/regexp selectors need a scan.
type selectorIndex struct {
	suffix, full map[string]string
	keywords     []string
	patterns     []*regexp.Regexp
	prefixes     map[netip.Prefix]string
	bits         []int
}

func buildSelectors(rows []any, shared map[string]*selectorIndex) []*selectorIndex {
	result := make([]*selectorIndex, len(rows))
	for i, v := range rows {
		r := obj(v)
		if !yes(r["enabled"]) || r["type"] != "domain" && r["type"] != "ip" {
			continue
		}
		key := str(r["type"]) + fingerprint(r["targets"])
		if idx := shared[key]; idx != nil {
			result[i] = idx
			continue
		}
		idx := &selectorIndex{suffix: map[string]string{}, full: map[string]string{}, prefixes: map[netip.Prefix]string{}}
		for _, v := range arr(r["targets"]) {
			raw := strings.TrimSpace(str(v))
			if r["type"] == "ip" {
				prefix, e := netip.ParsePrefix(raw)
				if e != nil {
					ip, e := netip.ParseAddr(raw)
					if e != nil {
						continue
					}
					prefix = netip.PrefixFrom(ip, ip.BitLen())
				}
				idx.prefixes[prefix.Masked()] = raw
				if !slices.Contains(idx.bits, prefix.Bits()) {
					idx.bits = append(idx.bits, prefix.Bits())
				}
				continue
			}
			if pattern, ok := strings.CutPrefix(raw, "regexp:"); ok {
				if re, err := regexp.Compile(pattern); err == nil {
					idx.patterns = append(idx.patterns, re)
				}
				continue
			}
			s := strings.ToLower(strings.TrimSuffix(raw, "."))
			switch {
			case strings.HasPrefix(s, "full:"):
				idx.full[s[5:]] = raw
			case strings.HasPrefix(s, "keyword:"):
				idx.keywords = append(idx.keywords, s[8:])
			default:
				idx.suffix[strings.TrimPrefix(strings.TrimPrefix(s, "domain:"), "*.")] = raw
			}
		}
		slices.Sort(idx.bits)
		slices.Reverse(idx.bits)
		result[i] = idx
		if shared != nil {
			shared[key] = idx
		}
	}
	return result
}
func (x *selectorIndex) find(domain, ip string) string {
	if x == nil {
		return ""
	}
	if ip != "" && len(x.bits) > 0 {
		if addr, e := netip.ParseAddr(ip); e == nil {
			for _, size := range x.bits {
				if size <= addr.BitLen() {
					if v := x.prefixes[netip.PrefixFrom(addr, size).Masked()]; v != "" {
						return v
					}
				}
			}
		}
	}
	if domain == "" {
		return ""
	}
	if s := x.full[domain]; s != "" {
		return s
	}
	for part := domain; part != ""; {
		if s := x.suffix[part]; s != "" {
			return s
		}
		_, part, _ = strings.Cut(part, ".")
	}
	for _, s := range x.keywords {
		if strings.Contains(domain, s) {
			return "keyword:" + s
		}
	}
	for _, re := range x.patterns {
		if re.MatchString(domain) {
			return "regexp:" + re.String()
		}
	}
	return ""
}
func selectorHit(index []*selectorIndex, i int, r M, domain, ip string) bool {
	if i < len(index) && index[i] != nil {
		return index[i].find(domain, ip) != ""
	}
	for _, v := range arr(r["targets"]) {
		if r["type"] == "domain" && dnsDomainMatches(domain, str(v)) {
			return true
		}
		if r["type"] == "ip" {
			addr, e := netip.ParseAddr(ip)
			if e != nil {
				return false
			}
			if p, e := netip.ParsePrefix(str(v)); e == nil && p.Contains(addr) {
				return true
			}
			if a, e := netip.ParseAddr(str(v)); e == nil && a == addr {
				return true
			}
		}
	}
	return false
}
