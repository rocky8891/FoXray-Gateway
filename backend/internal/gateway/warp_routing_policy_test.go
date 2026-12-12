package gateway

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func warpTestConfig() M {
	return M{"route_profile": "gfwlist", "active_rule_set": "gfw", "rule_sets": []any{M{"id": "gfw", "explicit_rules": true, "default_action": "direct", "rules": []any{
		M{"enabled": true, "name": "blocked", "type": "domain", "targets": []any{"blocked.example"}, "network": "tcp,udp", "action": "block"},
		M{"enabled": true, "name": "google", "type": "domain", "targets": []any{"google.com"}, "network": "tcp,udp", "action": "proxy"},
		M{"enabled": true, "name": "ip", "type": "ip", "targets": []any{"1.1.1.1/32"}, "network": "icmp", "action": "warp"},
	}}}}
}
func TestWarpFreshDefaultSurvivesExplicitEditor(t *testing.T) {
	base := t.TempDir()
	if err := InitializeModules(base, false, true, false, false); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(base, "rules", "gfwlist_domains.json"), M{"direct": []any{"baidu.com"}, "proxy": []any{"google.com"}}); err != nil {
		t.Fatal(err)
	}
	a, err := New(base, t.TempDir(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if !explicitRuleSet(a.cfg) || routingDefaultAction(a.cfg) != "direct" {
		t.Fatal("fresh WARP rules must be explicit and direct by default")
	}
	p, err := a.compileWarpRoutingPolicy(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"baidu.com": "direct", "google.com": "warp"} {
		got, _, err := warpDNSDecision(M{"_warp_policy": p}, name)
		if err != nil || got != want {
			t.Fatal(name, got, err)
		}
	}
	if err := validateRuleSets(a.cfg); err != nil {
		t.Fatal(err)
	}
}
func TestXrayDoesNotRenderICMPRules(t *testing.T) {
	rules := []any{M{"enabled": true, "type": "ip", "targets": []any{"1.1.1.1"}, "network": "icmp", "action": "warp"}}
	if got := renderEngineRules(rules, "node", nil); len(got) != 0 {
		t.Fatal("Xray must not render ICMP", got)
	}
}
func TestWarpRoutingDNSAndTransportSharePolicy(t *testing.T) {
	a, _ := fixture(t)
	c := warpTestConfig()
	p, err := a.compileWarpRoutingPolicy(c)
	if err != nil {
		t.Fatal(err)
	}
	c["_warp_policy"] = p
	for domain, want := range map[string]string{"baidu.com": "direct", "www.google.com": "warp", "blocked.example": "block"} {
		action, _, err := warpDNSDecision(c, domain)
		if err != nil || action != want {
			t.Fatal(domain, action, err)
		}
	}
	rules, err := a.warpRoutingRules(c, Topology{Interface: "lan0", LAN: "192.0.2.0/24"}, "force", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"jump classify", "meta l4proto { tcp, udp, icmp }", "counter drop", "default-direct", "meta l4proto icmp", "redirect to :1056", "ct mark 0x40000000 meta mark set 0x40000000 return"} {
		if !strings.Contains(rules, want) {
			t.Fatal("missing", want, rules)
		}
	}
	if strings.Contains(rules, "tcp dport { 80, 443 }") || strings.Contains(rules, "\\n") {
		t.Fatal("legacy ports or literal newlines", rules)
	}
	raw := dnsErrorReply(testDNSQuery("www.google.com", 1), 0, false)
	raw[7] = 1
	raw = append(raw, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 28, 32, 0, 4, 142, 250, 1, 1)
	raw = capWarpDNSTTL(raw)
	_, answers := dnsConnectionAnswers(raw)
	for _, ttl := range answers {
		if ttl != 600 {
			t.Fatal("TTL exceeds kernel lifetime", ttl)
		}
	}
	if err := a.rememberWarpDNS(c, raw); err != nil {
		t.Fatal(err)
	}
	restored := a.warpCachedDNSRules(p)
	if !strings.Contains(restored, "142.250.1.1") {
		t.Fatal("valid answer not restored", restored)
	}
	p2 := *p
	p2.version = "newgeneration"
	if got := a.warpCachedDNSRules(&p2); strings.Contains(got, p.version) || !strings.Contains(got, "newgeneration") {
		t.Fatal(got)
	}
}
func TestWarpRoutingRejectsUnsupportedRulesBeforeMutation(t *testing.T) {
	a, _ := fixture(t)
	for _, field := range []string{"protocol", "node_id"} {
		c := warpTestConfig()
		obj(arr(obj(arr(c["rule_sets"])[0])["rules"])[1])[field] = "tls"
		if _, err := a.compileWarpRoutingPolicy(c); err == nil {
			t.Fatal("silently ignored", field)
		}
	}
	c := warpTestConfig()
	r := obj(arr(obj(arr(c["rule_sets"])[0])["rules"])[1])
	r["network"], r["port"] = "tcp", "443"
	p, err := a.compileWarpRoutingPolicy(c)
	if err != nil {
		t.Fatal(err)
	}
	action, _, _ := warpDNSDecision(M{"_warp_policy": p}, "google.com")
	if action != "direct" {
		t.Fatal("DNS cannot infer a port-scoped application", action)
	}
	if err := validateCustomRules(M{"custom_rules": []any{M{"enabled": true, "action": "warp", "network": "icmp", "type": "ip", "targets": []any{"1.1.1.1"}, "port": "443"}}}); err == nil {
		t.Fatal("ICMP accepted a port")
	}
}
func TestWarpDNSCNAMEAddressLifetime(t *testing.T) {
	raw := dnsErrorReply(testDNSQuery("google.com", 1), 0, false)
	raw[7] = 2
	raw = append(raw, 0xc0, 0x0c, 0, 5, 0, 1, 0, 0, 0, 5, 0, 7, 1, 'a', 3, 'c', 'o', 'm', 0)
	raw = append(raw, 1, 'a', 3, 'c', 'o', 'm', 0, 0, 1, 0, 1, 0, 0, 28, 32, 0, 4, 142, 250, 1, 1)
	capped := capWarpDNSTTL(raw)
	_, values := dnsConnectionAnswers(capped)
	if len(values) != 1 {
		t.Fatal("missing alias answer")
	}
	for _, ttl := range values {
		if ttl != 5 {
			t.Fatal(ttl)
		}
	}
}
func TestWarpRoutingExportForKernel(t *testing.T) {
	directory := os.Getenv("FOXRAY_WARP_EXPORT")
	if directory == "" {
		t.Skip("explicit isolated kernel fixture export")
	}
	a, _ := fixture(t)
	c := warpTestConfig()
	p, err := a.compileWarpRoutingPolicy(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, lan := range []bool{false, true} {
		rules, err := a.warpRoutingRules(c, Topology{Interface: "lan0", LAN: "192.0.2.0/24"}, "force", lan)
		if err != nil {
			t.Fatal(err)
		}
		name := "host.nft"
		if lan {
			name = "lan.nft"
		}
		if err := os.WriteFile(filepath.Join(directory, name), []byte(rules), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Log("google DNS set", p.setName(2))
}
