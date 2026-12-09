package gateway

import (
	"strings"
	"testing"
)

func TestWarpLANDNSModeRules(t *testing.T) {
	topology := Topology{Interface: "lan0", LAN: "192.0.2.0/24"}
	for mode, port := range map[string]string{"client": "", "smart": "1055", "force": "1056"} {
		t.Run(mode, func(t *testing.T) {
			rules := warpHostRulesForLAN(topology, mode)
			if got := warpLANDNSMode(rules); got != mode {
				t.Fatalf("mode = %s, want %s", got, mode)
			}
			if port == "" {
				if strings.Contains(rules, "chain lan_dns_") {
					t.Fatal("client mode redirects DNS")
				}
				return
			}
			for _, want := range []string{`iifname "lan0" ip saddr 192.0.2.0/24 meta mark 0 meta l4proto { tcp, udp } th dport 53 redirect to :` + port, "th dport " + port + " ct status dnat ct original proto-dst 53 accept", "th dport " + port + " drop"} {
				if !strings.Contains(rules, want) {
					t.Errorf("missing %s", want)
				}
			}
		})
	}
}
