package gateway

import (
	"strings"
)

// This is a public, immutable projection of one versioned core rule, never an
// outbound configuration or a second execution of the routing decision.
type proxyRuleCondition struct {
	Field  string   `json:"field"`
	Label  string   `json:"label"`
	Values []string `json:"values"`
	Total  int      `json:"total"`
}
type proxyRuleSnapshot struct {
	QUICBlock   bool                 `json:"quic_block,omitempty"`
	Name        string               `json:"name"`
	Explanation string               `json:"explanation"`
	Position    int                  `json:"position"`
	Action      string               `json:"action"`
	OutboundTag string               `json:"outbound_tag"`
	Conditions  []proxyRuleCondition `json:"conditions"`
	Unshown     bool                 `json:"unshown_conditions"`
}

func (a *App) proxyRuleSnapshots(engine M, outbounds map[string]proxyOutboundSnapshot) map[string]*proxyRuleSnapshot {
	result := map[string]*proxyRuleSnapshot{}
	clean := clone(engine)
	for _, value := range arr(obj(clean["routing"])["rules"]) {
		delete(obj(value), "webhook")
	}
	version := dnsPolicyFingerprint(clean)
	// v240-v242 generated callbacks before appending these exact telemetry
	// fields. Recognize only that known shape; still verify every selector ID.
	legacyVersion := ""
	telemetry := M{"stats": M{}, "policy": M{"system": M{"statsOutboundUplink": true, "statsOutboundDownlink": true}}, "metrics": M{"listen": trafficMetricsAddress}}
	actual := M{"stats": clean["stats"], "policy": clean["policy"], "metrics": clean["metrics"]}
	if dnsPolicyFingerprint(actual) == dnsPolicyFingerprint(telemetry) {
		legacy := clone(clean)
		for key := range telemetry {
			delete(legacy, key)
		}
		legacyVersion = dnsPolicyFingerprint(legacy)
	}
	fields := [][2]string{{"inboundTag", "接管入口"}, {"domain", "目标域名"}, {"ip", "目标 IP"}, {"port", "目标端口"}, {"network", "传输协议"}, {"protocol", "应用协议"}, {"source", "来源 IP"}, {"sourcePort", "来源端口"}}
	engineRules := arr(obj(engine["routing"])["rules"])
	hasExplicitRuleTag := false
	for _, value := range engineRules {
		if strings.TrimSpace(str(obj(value)["ruleTag"])) != "" {
			hasExplicitRuleTag = true
			break
		}
	}
	var legacyRuleTags map[int]string
	if !hasExplicitRuleTag {
		legacyRuleTags = a.inferLegacyEngineRuleTags(engine)
	}
	for i, value := range engineRules {
		rule := obj(value)
		callback := str(obj(rule["webhook"])["url"])
		prefix := a.routingWebhookPath() + ":/routing/"
		if !strings.HasPrefix(callback, prefix) {
			continue
		}
		key := strings.TrimPrefix(callback, prefix)
		parts := strings.Split(key, "/")
		if len(parts) != 2 || (parts[0] != version && (legacyVersion == "" || parts[0] != legacyVersion)) || len(parts[1]) != 16 {
			continue
		}
		// Verify the callback identifies this exact selector and priority.
		selector := clone(rule)
		delete(selector, "webhook")
		if dnsPolicyFingerprint(M{"index": i + 1, "rule": selector}) != parts[1] {
			continue
		}
		tag := str(rule["outboundTag"])
		action := map[string]string{"direct": "直连", "blocked": "阻断", "proxy": "代理"}[outbounds[tag].class]
		if tag == "out-warp" {
			action = "WARP"
		}
		if action == "" {
			action = "指定出口（类型未确认）"
		}
		snapshot := &proxyRuleSnapshot{Position: i + 1, Action: action, OutboundTag: tag, Conditions: []proxyRuleCondition{}}
		allowed := map[string]bool{"type": true, "outboundTag": true, "webhook": true, "ruleTag": true}
		for _, field := range fields {
			allowed[field[0]] = true
			var values []string
			switch v := rule[field[0]].(type) {
			case string:
				if v != "" {
					values = []string{v}
				}
			case []any:
				for _, item := range v {
					if text, ok := item.(string); ok {
						values = append(values, text)
					}
				}
			case []string:
				values = append(values, v...)
			}
			if len(values) > 0 {
				snapshot.Conditions = append(snapshot.Conditions, proxyRuleCondition{Field: field[0], Label: field[1], Values: append([]string{}, values[:min(len(values), 200)]...), Total: len(values)})
			}
		}
		for field := range rule {
			if !allowed[field] {
				snapshot.Unshown = true
			}
		}
		kind := "默认"
		for _, field := range []struct{ key, label string }{{"domain", "域名"}, {"ip", "IP"}, {"port", "端口"}, {"protocol", "应用协议"}, {"network", "传输协议"}, {"source", "来源"}, {"sourcePort", "来源端口"}} {
			if rule[field.key] != nil {
				kind = field.label
				break
			}
		}
		if isCatchAllIPFallback(rule) {
			kind = "默认"
		}
		if snapshot.Unshown {
			kind = "组合条件"
		}
		rawPriorityTag := strings.TrimSpace(str(rule["ruleTag"]))
		derived := strings.HasSuffix(rawPriorityTag, ".quic")
		priorityTag := rawPriorityTag
		if priorityTag == "" && legacyRuleTags != nil {
			priorityTag = legacyRuleTags[i]
		}
		priorityTag = strings.TrimSuffix(priorityTag, ".quic")
		if strings.HasPrefix(priorityTag, "legacy.default.") {
			priorityTag = "default"
		}
		if priorityTag == "" && kind == "默认" && (isSingleTunInbound(rule) || rule["inboundTag"] == nil) {
			priorityTag = "default"
		}
		nameAction := action
		if derived && i+1 < len(engineRules) {
			parent := obj(engineRules[i+1])
			parentTag := strings.TrimSuffix(strings.TrimSpace(str(parent["ruleTag"])), ".quic")
			if parentTag == priorityTag {
				protocols := stringSlice(rule["protocol"])
				snapshot.QUICBlock = tag == "out-block" && str(rule["network"]) == "udp" && len(protocols) == 1 && protocols[0] == "quic"
				switch parentOutbound := str(parent["outboundTag"]); parentOutbound {
				case "out-warp":
					nameAction = "WARP"
				case "out-direct":
					nameAction = "直连"
				case "out-block":
					nameAction = "阻断"
				default:
					nameAction = "代理"
				}
			}
		}
		baseName := kind + nameAction
		// A QUIC blocking rule is a derived execution of the same concrete
		// rule. Keep the original rule name so the list identifies the rule
		// that matched; the final blocked action is represented by the status
		// color and snapshot action instead of duplicating the position/name.
		if priorityTag != "" {
			snapshot.Name = priorityTag + " · " + baseName
		} else {
			snapshot.Name = baseName
		}
		snapshot.Explanation = "按核心顺序匹配，前面的规则未命中且满足本条所有条件时，选择" + action + "出口。"
		if snapshot.QUICBlock {
			snapshot.Explanation = "已启用「屏蔽代理 QUIC」。这是同一条代理规则自动生成的阻断分支，只阻断命中该规则且被识别为 QUIC 的 UDP 流量。其他匹配流量仍按原规则处理。"
		} else if kind == "默认" {
			snapshot.Explanation += "这是默认兜底规则：目标域名、目标 IP、目标端口、传输协议和应用协议均不限（any）；仍受列出的接管入口等条件约束。"
		}
		result[key] = snapshot
	}
	return result
}

func isCatchAllIPFallback(rule M) bool {
	for _, k := range []string{"domain", "port", "protocol", "network", "source", "sourcePort"} {
		if rule[k] != nil {
			return false
		}
	}
	vals := stringSlice(rule["ip"])
	return len(vals) == 2 && vals[0] == "0.0.0.0/0" && vals[1] == "::/0"
}

func stringSlice(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func isSingleTunInbound(rule M) bool {
	in := stringSlice(rule["inboundTag"])
	return len(in) == 1 && in[0] == "tun"
}

func isUnconditionalTunFallback(rule M) bool {
	if !isSingleTunInbound(rule) {
		return false
	}
	for _, k := range []string{"domain", "ip", "port", "protocol", "network", "source", "sourcePort"} {
		if rule[k] != nil {
			return false
		}
	}
	return true
}

func stripRuleMetadata(rule M) M {
	clean := clone(rule)
	delete(clean, "webhook")
	delete(clean, "ruleTag")
	return clean
}

// For pre-v0.9.268 engine.json files that do not yet embed ruleTag, recover exact
// UI priority tags if and only if the current config compiles to the exact same
// sequence of tun routing rule selectors. Never guesses on drift.
func (a *App) inferLegacyEngineRuleTags(engine M) map[int]string {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	cfg := clone(a.cfg)
	active := a.active
	a.mu.RUnlock()
	if len(cfg) == 0 {
		return nil
	}
	type indexedRule struct {
		idx  int
		rule M
	}
	actualTun := []indexedRule{}
	for i, v := range arr(obj(engine["routing"])["rules"]) {
		r := obj(v)
		if isSingleTunInbound(r) {
			actualTun = append(actualTun, indexedRule{idx: i, rule: r})
		}
	}
	if len(actualTun) == 0 {
		return nil
	}
	resolved, err := a.resolveGeoRules(cfg, activeRules(cfg))
	if err != nil {
		return nil
	}
	dnsServers, err := directDNSServers(cfg)
	if err != nil {
		return nil
	}
	candidates := []string{}
	addCandidate := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		for _, existing := range candidates {
			if existing == s {
				return
			}
		}
		candidates = append(candidates, s)
	}
	addCandidate(active)
	addCandidate(str(cfg["selected"]))
	for _, item := range actualTun {
		tag := str(item.rule["outboundTag"])
		if strings.HasPrefix(tag, "out-") && tag != "out-direct" && tag != "out-block" && tag != "out-warp" {
			addCandidate(strings.TrimPrefix(tag, "out-"))
		}
	}
	outs := arr(engine["outbounds"])
	available := enabledRuleNodes(cfg)
	for _, selected := range candidates {
		expected, err := a.compileTunRules(compileRoutingPlan(cfg), cfg, resolved, dnsServers, selected, available, outs, nil)
		if err != nil {
			return nil
		}
		if len(expected) == 0 {
			continue
		}
		out := map[int]string{}
		matchLen := len(actualTun)
		if len(actualTun) == len(expected)+1 && isUnconditionalTunFallback(actualTun[len(actualTun)-1].rule) {
			out[actualTun[len(actualTun)-1].idx] = "default"
			matchLen = len(expected)
		}
		if matchLen != len(expected) {
			continue
		}
		exact := true
		for k := 0; k < matchLen; k++ {
			if dnsPolicyFingerprint(stripRuleMetadata(actualTun[k].rule)) != dnsPolicyFingerprint(stripRuleMetadata(obj(expected[k]))) {
				exact = false
				break
			}
			if tag := str(obj(expected[k])["ruleTag"]); tag != "" {
				out[actualTun[k].idx] = tag
			}
		}
		if exact {
			return out
		}
	}
	return nil
}
