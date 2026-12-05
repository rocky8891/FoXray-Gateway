package gateway

import (
	"net"
	"strings"
	"testing"
)

func useTopologyFixture(t *testing.T) {
	t.Helper()
	old := topologyCache
	topologyCache = func() (Topology, error) {
		return Topology{Interface: "ens3", LAN: "172.18.0.0/16", DNS: "172.18.0.53"}, nil
	}
	t.Cleanup(func() { topologyCache = old })
}

func TestTopologyUsesLowestMetricIPv4Default(t *testing.T) {
	raw := "Iface Destination Gateway Flags RefCnt Use Metric Mask\nwg0 00000000 00000000 0000 0 0 1 00000000\nens18 00000000 0100000A 0003 0 0 300 00000000\nens3 00000000 010012AC 0003 0 0 100 00000000\n"
	if got := defaultRouteInterface(raw); got != "ens3" {
		t.Fatalf("route interface = %q", got)
	}
}

func TestPortableLANCaptureAndDNSAgree(t *testing.T) {
	useTopologyFixture(t)
	a, _ := fixture(t)
	c := M{"capture_lan": true, "lan_dns_intercept": true}
	rules, err := a.captureRulesForEngine(c, M{}, "123")
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{`iifname != "ens3" return`, `ip saddr != 172.18.0.0/16 return`, `iifname "ens3" ip saddr 172.18.0.0/16`} {
		if !strings.Contains(rules, expected) {
			t.Fatalf("missing %s in %s", expected, rules)
		}
	}
	if outboundSocket(true)["interface"] != "ens3" || !lanDNSClientAllowed(net.ParseIP("172.18.30.166")) || lanDNSClientAllowed(net.ParseIP("192.168.1.8")) {
		t.Fatal("topology not propagated")
	}
}

func TestPrivateIPBypassPerRuleSetCapture(t *testing.T) {
	useTopologyFixture(t)
	a, _ := fixture(t)
	active := M{"id": "active", "name": "active", "profile": "global"}
	inactive := M{"id": "inactive", "name": "inactive", "profile": "global", "private_ip_bypass": M{"mode": "off"}}
	cfg := M{"route_profile": "global", "active_rule_set": "active", "capture_host": true, "rule_sets": []any{active, inactive}, "bypass_ips": []any{"203.0.113.7/32"}}
	defaultFingerprint := fingerprint(routingComparable(cfg))
	for _, tc := range []struct {
		mode         string
		cidrs        []any
		want, absent string
	}{
		{"default", nil, "10.0.0.0/8", "198.51.100.0/25"},
		{"off", nil, "", "10.0.0.0/8"},
		{"custom", []any{"198.51.100.17/25"}, "198.51.100.0/25", "10.0.0.0/8"},
	} {
		active["private_ip_bypass"] = M{"mode": tc.mode, "cidrs": tc.cidrs}
		if err := validateRuleSets(cfg); err != nil {
			t.Fatalf("%s: %v", tc.mode, err)
		}
		text, err := a.captureRulesForEngine(cfg, M{}, "123")
		if err != nil || (tc.want != "" && !strings.Contains(text, tc.want)) || strings.Contains(text, tc.absent) || !strings.Contains(text, "172.18.0.0/16") || !strings.Contains(text, "203.0.113.7/32") || !strings.Contains(text, "fib daddr type local return") {
			t.Fatalf("%s: capture output inconsistent: %v\n%s", tc.mode, err, text)
		}
		if tc.mode != "default" && fingerprint(routingComparable(cfg)) == defaultFingerprint {
			t.Fatalf("%s must trigger reapply", tc.mode)
		}
	}
	active["private_ip_bypass"] = M{"mode": "custom", "cidrs": []any{"fd00::/8"}}
	if validateRuleSets(cfg) == nil {
		t.Fatal("IPv6 cannot be configured as an IPv4 capture exclusion")
	}
}
