package gateway

import (
	"context"
	"net/netip"
	"reflect"
	"testing"
)

func TestWarpDiscoverySourceFilters(t *testing.T) {
	options, err := parseWarpDiscoveryOptions(M{"candidate_source": "manual", "candidate_ranges": "162.159.198.0/25", "candidate_entries": "IP,RTT\n162.159.198.87:8443\n162.159.198.87:443#accepted\n162.159.198.87,12\n162.159.198.135\n127.0.0.1\n"}, "masque-h2", 443)
	if err != nil {
		t.Fatal(err)
	}
	got, err := options.targets(context.Background(), 443, 0)
	if err != nil || !reflect.DeepEqual(got, []string{"162.159.198.87:443"}) {
		t.Fatalf("unexpected candidates: %v %v", got, err)
	}
	for _, bad := range []string{"0.0.0.0/0", "162.159.192.0/24", "127.0.0.0/8"} {
		if _, err := parseWarpDiscoveryOptions(M{"candidate_source": "builtin", "candidate_ranges": bad}, "masque-h2", 443); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}

func TestWarpDiscoveryListAcceptsPublicAddressesOutsideBuiltInRanges(t *testing.T) {
	const list = "172.64.229.10:443#edge\n104.16.88.166\n172.64.229.10:443\n104.16.0.109:8443\n127.0.0.1:443\n169.254.169.254:443\n"
	for _, source := range []string{"online", "manual", "bestcf"} {
		options, err := parseWarpDiscoveryOptions(M{"candidate_source": source, "candidate_entries": list}, "masque-h2", 443)
		if err != nil {
			t.Fatalf("%s: %v", source, err)
		}
		if got := options.listTargets(list, 443); !reflect.DeepEqual(got, []string{"172.64.229.10:443", "104.16.88.166:443"}) {
			t.Fatalf("%s: unexpected candidates %v", source, got)
		}
	}
	options, err := parseWarpDiscoveryOptions(M{"candidate_source": "online", "candidate_ranges": "104.16.0.0/16"}, "masque-h2", 443)
	if err != nil {
		t.Fatal(err)
	}
	if got := options.listTargets(list, 443); !reflect.DeepEqual(got, []string{"104.16.88.166:443"}) {
		t.Fatalf("optional CIDR did not filter candidates: %v", got)
	}
	if !warpFeedHasCandidates("172.64.229.10:443#edge") || warpFeedHasCandidates("127.0.0.1:443") {
		t.Fatal("online refresh must accept public candidates and reject local addresses")
	}
}

func TestWarpFeedRestrictedDestinations(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "10.20.1.1", "100.100.100.200", "169.254.169.254", "240.0.0.1", "::1"} {
		if publicWarpFeedIP(netip.MustParseAddr(raw)) {
			t.Fatalf("accepted %s", raw)
		}
	}
	for _, raw := range []string{"http://example.com/list", "https://example.com:8080/list", "https://example.com/list?secret=fixture"} {
		if _, err := warpFeedURL(raw); err == nil {
			t.Fatal("accepted unsupported URL")
		}
	}
}
