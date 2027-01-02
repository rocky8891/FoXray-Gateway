package gateway

import (
	"errors"
	"strings"
	"unicode/utf8"
)

func dnsPrivateEnabled(row M) bool {
	if on, ok := row["enabled"].(bool); ok {
		return on
	}
	return true
}

func dnsPrivateSuffixes(row M) []string {
	if rawList, ok := row["suffixes"].([]any); ok && len(rawList) > 0 {
		out := make([]string, 0, len(rawList))
		for _, item := range rawList {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	if s := str(row["suffix"]); s != "" {
		return []string{s}
	}
	return nil
}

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
	total := 0
	for _, v := range rows {
		row, ok := v.(map[string]any)
		if !ok {
			return errors.New("域名 DNS 上游条目无效")
		}
		if rawEnabled, exists := row["enabled"]; exists {
			if _, ok := rawEnabled.(bool); !ok {
				return errors.New("域名 DNS 上游启用状态无效")
			}
		}
		if rawRemark, exists := row["remark"]; exists {
			remark, ok := rawRemark.(string)
			if !ok {
				return errors.New("域名 DNS 上游备注无效")
			}
			if utf8.RuneCountInString(strings.TrimSpace(remark)) > 200 {
				return errors.New("域名 DNS 上游备注最多 200 字")
			}
		}
		var suffixes []string
		if rawList, exists := row["suffixes"]; exists {
			list, ok := rawList.([]any)
			if !ok || len(list) == 0 {
				return errors.New("域名后缀须为不重复的小写域名，不带通配符")
			}
			suffixes = make([]string, 0, len(list))
			for _, item := range list {
				s, ok := item.(string)
				if !ok {
					return errors.New("域名后缀须为不重复的小写域名，不带通配符")
				}
				suffixes = append(suffixes, s)
			}
		} else {
			suffixes = []string{str(row["suffix"])}
		}
		for _, suffix := range suffixes {
			if suffix != strings.ToLower(strings.Trim(suffix, ". ")) || !validDNSSuffix(suffix) || seen[suffix] {
				return errors.New("域名后缀须为不重复的小写域名，不带通配符")
			}
			seen[suffix] = true
			total++
			if total > 128 {
				return errors.New("域名 DNS 上游最多支持 128 个域名后缀")
			}
		}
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
		if !dnsPrivateEnabled(row) {
			continue
		}
		servers, e := dnsServers(row["servers"])
		if e != nil {
			continue
		}
		for _, suffix := range dnsPrivateSuffixes(row) {
			if suffix != "" && len(suffix) > len(longest) && (name == suffix || strings.HasSuffix(name, "."+suffix)) {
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
