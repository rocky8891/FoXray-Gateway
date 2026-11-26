package gateway

import (
	"net/netip"
	"strings"
	"testing"
)

func TestNFTSNATMultipleSourceNetworks(t *testing.T) {
	rule := M{"id": "fixture", "driver": "nftables", "kind": "masquerade", "zone": "host", "source": "192.0.2.10/24, 198.51.100.0/24, 192.0.2.3", "out_interface": "eth0"}
	normalized, err := normalizeFirewall(rule)
	if err != nil {
		t.Fatal(err)
	}
	if got := nativeNFTScript(normalized); !strings.Contains(got, `ip saddr { 192.0.2.0/24, 198.51.100.0/24 } oifname "eth0" counter masquerade`) {
		t.Fatalf("unexpected nftables rule: %s", got)
	}
	for _, sample := range []struct {
		address string
		match   bool
	}{{"192.0.2.5", true}, {"198.51.100.5", true}, {"203.0.113.5", false}} {
		if firewallAddressMatch(str(normalized["source"]), netip.MustParseAddr(sample.address)) != sample.match {
			t.Errorf("unexpected match for %s", sample.address)
		}
	}
	for _, invalid := range []string{"192.0.2.0/24,", "192.0.2.0/24,2001:db8::/32"} {
		bad := clone(rule)
		bad["source"] = invalid
		if _, err := normalizeFirewall(bad); err == nil {
			t.Errorf("accepted invalid source list %q", invalid)
		}
	}
	rule["driver"] = "iptables"
	if _, err := normalizeFirewall(rule); err == nil {
		t.Fatal("unexpected list support in iptables")
	}
}
