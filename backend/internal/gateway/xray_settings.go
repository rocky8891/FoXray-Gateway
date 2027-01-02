package gateway

import (
	"errors"
	"path/filepath"
	"time"
)

func validateICMPPolicy(policy M) error {
	for _, field := range []struct {
		key      string
		min, max int
	}{{"interval", 0, 3600}, {"count", 1, 20}, {"size", 0, 1400}, {"timeout", 1, 5}} {
		if _, err := integer(policy[field.key], field.min, field.max); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) saveXraySettings(data M, uiAction ...string) error {
	a.mutate.Lock()
	defer a.mutate.Unlock()
	return a.saveXraySettingsLocked(data, uiAction...)
}
func (a *App) saveXraySettingsLocked(data M, uiAction ...string) error {
	started := time.Now()
	if captureMaintenanceActive(a.base) {
		return errors.New("接管维护进行中，暂缓配置写入")
	}
	a.mu.RLock()
	oldConfig, oldICMP, wasApplied := clone(a.cfg), clone(a.icmp), a.applied
	a.mu.RUnlock()
	next := clone(oldConfig)
	newICMP := clone(oldICMP)
	for key, value := range data {
		if key == "endpoints" || key == "fallback_active" {
			continue
		}
		if key == "icmp_policy" {
			newICMP = obj(value)
			if err := validateICMPPolicy(newICMP); err != nil {
				return err
			}
			continue
		}
		if _, ok := next[key]; !ok && key != "dns_cache" {
			return errors.New("配置包含未知字段")
		}
		next[key] = value
	}
	policy, err := normalizeVPNExclusions(next["vpn_exclusions"])
	if err != nil {
		return err
	}
	next["vpn_exclusions"] = policy
	migrateLegacyCaptureExclusions(next)
	rows, err := normalizeCaptureExclusions(next["capture_exclusions"])
	if err != nil {
		return err
	}
	next["capture_exclusions"] = rows
	if err := validateProtectedRuleSets(oldConfig, next); err != nil {
		return err
	}
	if err := hydrateRuleTargets(next, oldConfig); err != nil {
		return err
	}
	for _, v := range arr(next["rule_sets"]) {
		r := obj(v)
		if str(r["id"]) == str(next["active_rule_set"]) {
			next["route_profile"] = r["profile"]
		}
	}
	if err := validateConfig(next); err != nil {
		return err
	}
	if err := a.validateGeoReferences(next); err != nil {
		return err
	}
	if _, ok := data["rule_sets"]; ok {
		if err := a.checkpointFeeds(oldConfig, next); err != nil {
			return err
		}
	}
	icmpChanged := fingerprint(newICMP) != fingerprint(oldICMP)
	if icmpChanged {
		if err := writeJSON(filepath.Join(a.base, "icmp-policy.json"), newICMP); err != nil {
			return err
		}
	}
	networkConfig := clone(next)
	for _, key := range []string{"speed_enabled", "speed_url", "speed_timeout", "speed_size_mb", "speed_concurrency", "latency_concurrency", "latency_enabled", "latency_health_only", "interval", "timeout", "latency_url", "mode", "exit_order", "failures", "hold", "improvement", "confirmations", "score_metrics", "score_weights", "score_latency_window_minutes", "score_latency_min_samples", "dns_upstream_transport", "dns_direct_fallback", "dns_cache", "dns_rewrites"} {
		if v, ok := oldConfig[key]; ok {
			networkConfig[key] = v
		} else {
			delete(networkConfig, key)
		}
	}
	// Private and proxied resolver lists belong to DNS, not the Xray
	// engine or its capture rules. WARP-only mode still needs host policy sync.
	if wasApplied && yes(oldConfig["enabled"]) && yes(next["enabled"]) {
		for _, key := range []string{"dns_proxy_servers", "dns_private_upstreams"} {
			if value, ok := oldConfig[key]; ok {
				networkConfig[key] = value
			} else {
				delete(networkConfig, key)
			}
		}
	}
	routingChanged := fingerprint(routingComparable(networkConfig)) != fingerprint(routingComparable(oldConfig))
	appliedByProxy := routingChanged && (yes(next["enabled"]) || wasApplied)
	if appliedByProxy {
		if err := a.proxyControlConfigLocked(next, next, uiAction...); err != nil {
			if icmpChanged {
				_ = writeJSON(filepath.Join(a.base, "icmp-policy.json"), oldICMP)
			}
			return err
		}
	}
	previousWarpRules := ""
	if routingChanged && !yes(next["enabled"]) && !wasApplied {
		previousWarpRules, err = a.syncActiveWarpRouting(next)
		if err != nil {
			if icmpChanged {
				_ = writeJSON(filepath.Join(a.base, "icmp-policy.json"), oldICMP)
			}
			return err
		}
	}
	a.mu.Lock()
	a.icmp = newICMP
	// The proxy path already persisted the normalized configuration and committed DNS.
	if !appliedByProxy {
		a.cfg = next
		err = a.persist()
	}
	a.mu.Unlock()
	if err == nil && !appliedByProxy {
		err = a.syncDNSPolicy()
	}
	if err != nil {
		if previousWarpRules != "" {
			if unlock, err := a.lockWarpPolicy(); err == nil {
				_, _ = a.command(10, "delete table ip "+warpHostTable+"\n"+previousWarpRules, "nft", "-f", "-")
				unlock()
			}
		}
		a.mu.Lock()
		a.cfg, a.icmp = oldConfig, oldICMP
		a.invalidateDNSPolicies()
		a.mu.Unlock()
		a.markDNSDirty()
	}
	if err != nil {
		err = errors.Join(err, writeJSON(filepath.Join(a.base, "config.json"), oldConfig))
		if icmpChanged {
			_ = writeJSON(filepath.Join(a.base, "icmp-policy.json"), oldICMP)
		}
		return err
	}
	a.invalidateDNSPolicies()
	a.flushDNSMasqCache()
	a.routes.setDomainCollection(yes(next["domain_identification"]))
	if !yes(next["domain_identification"]) {
		a.proxyObservations.clearDomains()
	}
	fields := changedPolicyFields(oldConfig, next)
	if icmpChanged {
		fields = append(fields, "icmp_policy")
	}
	a.audit("policy.save", "Xray 配置与 ICMP 设置已统一保存", true, M{"routing_changed": routingChanged, "proxy_applied": appliedByProxy, "changed_fields": fields, "duration": time.Since(started).Seconds(), "icmp_changed": icmpChanged}, uiAction...)
	return nil
}
