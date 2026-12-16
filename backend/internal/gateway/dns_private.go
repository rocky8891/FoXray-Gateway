package gateway

import (
	"errors"
	"strings"
)

func validateDNSPrivateUpstreams(c M) error {
	raw, exists := c["dns_private_upstreams"]
	if !exists {
		return nil
	}
	rows, ok := raw.([]any)
	if !ok || len(rows) > 128 {
		return errors.New("域名 DNS 上游须为列表，最多 128 项")
	}
	seen := map[string]bool{}
	for _, v := range rows {
		row, ok := v.(map[string]any)
		if !ok {
			return errors.New("域名 DNS 上游条目无效")
		}
		suffix := str(row["suffix"])
		if suffix != strings.ToLower(strings.Trim(suffix, ". ")) || !validDNSSuffix(suffix) || seen[suffix] {
			return errors.New("域名后缀须为不重复的小写域名，不带通配符")
		}
		seen[suffix] = true
		if _, e := dnsServers(row["servers"]); e != nil {
			return e
		}
	}
	return nil
}

func dnsPrivateServers(c M, name string) []string {
	_, servers := dnsPrivateMatch(c, name)
	return servers
}

func dnsPrivateMatch(c M, name string) (string, []string) {
	name = strings.TrimSuffix(strings.ToLower(name), ".")
	longest := ""
	var selected []string
	for _, v := range arr(c["dns_private_upstreams"]) {
		row := obj(v)
		suffix := str(row["suffix"])
		if suffix != "" && len(suffix) > len(longest) && (name == suffix || strings.HasSuffix(name, "."+suffix)) {
			servers, e := dnsServers(row["servers"])
			if e == nil {
				longest = suffix
				selected = servers
			}
		}
	}
	return longest, selected
}

func validDNSSuffix(value string) bool {
	if len(value) == 0 || len(value) > 253 {
		return false
	}
	for _, label := range strings.Split(value, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, char := range label {
			if !(char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '-') {
				return false
			}
		}
	}
	return true
}
