package gateway

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
)

const communityDirect = "https://raw.githubusercontent.com/Loyalsoldier/v2ray-rules-dat/release/direct-list.txt"
const communityProxy = "https://raw.githubusercontent.com/Loyalsoldier/v2ray-rules-dat/release/proxy-list.txt"

func migratePresetSources(c M) {
	for _, v := range arr(c["rule_sets"]) {
		r := obj(v)
		if r["id"] == "preset_gfwlist" && (r["name"] == "GFWList 分流" || r["name"] == "GFWList分流") {
			r["name"] = "GFW 分流"
		}
		old := str(r["source"])
		if !yes(r["predefined"]) || !strings.HasPrefix(old, "https://raw.githubusercontent.com/rocky8891/FoXray-Gateway/main/rules/sets/") {
			continue
		}
		switch str(r["profile"]) {
		case "bypass_cn":
			r["source"] = communityDirect
			r["source_format"] = "domain-list"
		case "gfwlist":
			r["source"] = communityProxy
			r["source_format"] = "domain-list"
		case "global":
			r["source"] = ""
			r["auto_update"] = false
		}
	}
}
func mergePublicRules(existing, downloaded []any) []any {
	merged := make([]any, 0, len(existing)+len(downloaded))
	for _, rule := range existing {
		if obj(rule)["layer"] != "public_list" {
			merged = append(merged, rule)
		}
	}
	for _, rule := range downloaded {
		row := clone(obj(rule))
		row["layer"] = "public_list"
		merged = append(merged, row)
	}
	return orderedRoutingRules(merged)
}

func validateRuleSetRules(r M) error {
	if yes(r["explicit_rules"]) {
		for _, rule := range arr(r["rules"]) {
			row := obj(rule)
			switch str(row["layer"]) {
			case "", "builtin", "public_list":
			case "direct_exception":
				if row["action"] != "direct" {
					return errors.New("直连例外的动作必须为直连")
				}
			case "fallback":
				targets := arr(row["targets"])
				if row["type"] != "ip" || len(targets) != 1 || targets[0] != "0.0.0.0/0" || row["port"] != "" || row["network"] != "tcp,udp" {
					return errors.New("兜底规则须匹配全部已接管的 IPv4 TCP/UDP")
				}
			default:
				return errors.New("规则分组无效")
			}
		}
	}
	rules := arr(r["rules"])
	if str(r["source_format"]) != "domain-list" && str(r["source_format"]) != "gfwlist-base64" {
		return validateCustomRules(M{"custom_rules": rules})
	}
	if len(rules) > 500 {
		return errors.New("公共域名列表最多500条分组规则")
	}
	for start := 0; start < len(rules); start += 100 {
		if err := validateCustomRules(M{"custom_rules": rules[start:min(start+100, len(rules))]}); err != nil {
			return err
		}
	}
	return nil
}
func decodeRuleSource(raw []byte, previous M) ([]any, error) {
	format := str(previous["source_format"])
	if format == "gfwlist-base64" {
		decoded, err := base64.StdEncoding.DecodeString(string(bytes.TrimSpace(raw)))
		if err != nil || !bytes.HasPrefix(bytes.TrimSpace(decoded), []byte("[AutoProxy")) {
			return nil, errors.New("GFWList Base64 格式无效，保留原规则")
		}
		var domains []string
		for _, line := range strings.Split(string(decoded), "\n") {
			domain, ok := strings.CutPrefix(strings.TrimSpace(line), "||")
			domain = strings.ToLower(strings.TrimSuffix(domain, "^"))
			if ok && gfwExceptionDomain.MatchString(domain) && len(domain) <= 253 {
				domains = append(domains, domain)
			}
		}
		raw = []byte(strings.Join(domains, "\n"))
	}
	if format == "domain-list" || format == "gfwlist-base64" {
		action := "proxy"
		if format == "domain-list" && str(previous["profile"]) == "bypass_cn" {
			action = "direct"
		}
		targets := []any{}
		seen := map[string]bool{}
		for _, line := range strings.Split(string(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})), "\n") {
			value := strings.TrimSpace(line)
			if value == "" || strings.HasPrefix(value, "#") {
				continue
			}
			if !strings.Contains(value, ":") {
				value = "domain:" + value
			}
			if !seen[value] {
				seen[value] = true
				targets = append(targets, value)
			}
			if len(targets) > 250000 {
				return nil, errors.New("公共列表目标超过250000条，保留原规则")
			}
		}
		if len(targets) == 0 {
			return nil, errors.New("公共域名列表为空，保留原规则")
		}
		rules := []any{}
		for start := 0; start < len(targets); start += 500 {
			rules = append(rules, M{"name": "公共域名列表", "layer": "public_list", "enabled": true, "action": action, "type": "domain", "targets": targets[start:min(start+500, len(targets))], "network": "tcp,udp", "port": ""})
		}
		r := clone(previous)
		r["rules"] = rules
		if err := validateRuleSetRules(r); err != nil {
			return nil, err
		}
		return rules, nil
	}
	var doc any
	if json.Unmarshal(raw, &doc) != nil {
		return nil, errors.New("规则源须为JSON，或选择公共域名列表格式")
	}
	var rules []any
	switch v := doc.(type) {
	case []any:
		rules = v
	case map[string]any:
		var ok bool
		rules, ok = v["rules"].([]any)
		if !ok {
			return nil, errors.New("规则源缺少rules数组")
		}
	default:
		return nil, errors.New("规则源结构无效")
	}
	if err := validateCustomRules(M{"custom_rules": rules}); err != nil {
		return nil, err
	}
	return rules, nil
}
