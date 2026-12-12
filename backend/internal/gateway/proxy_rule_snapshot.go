package gateway

import (
	"strconv"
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
	for i, value := range arr(obj(engine["routing"])["rules"]) {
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
		allowed := map[string]bool{"type": true, "outboundTag": true, "webhook": true}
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
		if snapshot.Unshown {
			kind = "组合条件"
		}
		snapshot.Name = kind + action + " · 第 " + strconv.Itoa(i+1) + " 条"
		snapshot.Explanation = "按核心顺序匹配，前面的规则未命中且满足本条所有条件时，选择" + action + "出口。"
		if kind == "默认" {
			snapshot.Explanation += "这是默认兜底规则：目标域名、目标 IP、目标端口、传输协议和应用协议均不限（any）；仍受列出的接管入口等条件约束。"
		}
		result[key] = snapshot
	}
	return result
}
