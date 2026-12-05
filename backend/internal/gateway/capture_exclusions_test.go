package gateway

import (
	"strings"
	"testing"
)

func TestCaptureExclusionPortsPrecedeCaptureAndDNSRedirect(t *testing.T) {
	useTopologyFixture(t)
	a, _ := fixture(t)
	cfg := M{"capture_host": true, "capture_lan": true, "lan_dns_intercept": true, "capture_exclusions": []any{
		M{"scope": "lan", "enabled": true, "interface": "ens3", "protocol": "tcp", "ip": "198.51.100.7/24", "destination_port": "21115-21119"},
		M{"scope": "host", "enabled": true, "protocol": "udp", "source_port": "5000"},
		M{"scope": "both", "enabled": false, "protocol": "udp", "destination_port": "6000"},
	}}
	script, err := a.captureRulesForEngine(cfg, M{}, "123")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ chain, match, other, next string }{
		{"prerouting", `iifname "ens3" ip daddr 198.51.100.0/24 meta l4proto tcp th dport 21115-21119 return`, "th sport 5000", "meta mark set"},
		{"dns_prerouting", `iifname "ens3" ip daddr 198.51.100.0/24 meta l4proto tcp th dport 21115-21119 return`, "th sport 5000", "redirect to"},
		{"output", "meta l4proto udp th sport 5000 return", "21115-21119", "meta mark set"},
		{"dns_output", "meta l4proto udp th sport 5000 return", "21115-21119", "redirect to"},
	} {
		_, body, ok := strings.Cut(script, " chain "+tc.chain+" {")
		body, _, _ = strings.Cut(body, " }\n")
		start, next := strings.Index(body, tc.match), strings.Index(body, tc.next)
		if !ok || start < 0 || next < start || strings.Contains(body, tc.other) || strings.Contains(body, "6000") {
			t.Fatalf("unexpected %s: %s", tc.chain, body)
		}
	}
}

func TestCaptureExclusionMigrationPreservesLegacyDomainState(t *testing.T) {
	cfg := M{"vpn_exclusions": M{"mode": "default", "interfaces": []any{"wg0"}, "cidrs": []any{"198.51.100.0/24"}, "domains": []any{"example.com"}}}
	migrateLegacyCaptureExclusions(cfg)
	migrateLegacyCaptureExclusions(cfg)
	rows := arr(cfg["capture_exclusions"])
	if len(rows) != 1 || yes(obj(rows[0])["enabled"]) {
		t.Fatalf("unexpected migrated rows: %v", rows)
	}
	policy := obj(cfg["vpn_exclusions"])
	policy["interface_override"] = true
	if len(arr(customVPNExclusions(cfg)["interfaces"])) != 1 || vpnExcludedTarget(cfg, "example.com", "") {
		t.Fatal("interface selection must not activate legacy domains")
	}
	policy["mode"] = "custom"
	if !vpnExcludedTarget(cfg, "example.com", "") {
		t.Fatal("active legacy domain was not preserved")
	}
	for _, field := range []string{"domain", "application", "destination_port"} {
		rule := M{"scope": "both", "enabled": true, "protocol": "tcp", "destination_port": "53"}
		rule[field] = "invalid"
		if _, err := normalizeCaptureExclusions([]any{rule}); err == nil {
			t.Fatalf("accepted invalid %s", field)
		}
	}
}
