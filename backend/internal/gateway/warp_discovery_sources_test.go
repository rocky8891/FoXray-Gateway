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
