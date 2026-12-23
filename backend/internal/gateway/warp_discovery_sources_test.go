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
	for _, raw := range []string{"http://example.com/list", "https://example.com:8080/list", "https://example.com/list?secret=fixture", "https://example.com/list?port=%zz", "https://example.com/list#fragment"} {
		if _, err := warpFeedURL(raw); err == nil {
			t.Fatal("accepted unsupported URL")
		}
	}
}

func TestWarpFeedQueryAndPerEntryPorts(t *testing.T) {
	const address = "https://example.com/?ips=50&level=198&port=random"
	if got, err := warpFeedURL(address); err != nil || got != address {
		t.Fatalf("expected URL query to be preserved: %v", err)
	}
	const content = "162.159.198.10:443#one\n162.159.198.10:8443#two\n162.159.198.10:12345\n162.159.198.20\n162.159.198.30:65536\n127.0.0.1:8443\n"
	options := warpDiscoveryOptions{}
	want := []string{"162.159.198.10:443", "162.159.198.10:8443", "162.159.198.10:12345"}
	if got := options.listTargets(content, 0); !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected per-entry endpoints: %v", got)
	}
	if got := options.listTargets(content, 12345); !reflect.DeepEqual(got, []string{"162.159.198.10:12345", "162.159.198.20:12345"}) {
		t.Fatalf("unexpected fixed-port endpoints: %v", got)
	}
	udp, err := parseWarpDiscoveryOptions(M{"candidate_source": "manual", "candidate_entries": content}, "masque", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := udp.listTargets(content, 0); !reflect.DeepEqual(got, want[:2]) {
		t.Fatalf("unexpected MASQUE UDP list endpoints: %v", got)
	}
	if !warpFeedHasCandidates("162.159.198.10:12345") || !warpFeedHasCandidates("162.159.198.10") {
		t.Fatal("expected both custom-port and bare-IP lists to be cacheable")
	}
}

func TestWarpFeedBestCFSettingsAreIndependent(t *testing.T) {
	a, _ := fixture(t)
	settings := a.warpFeedView("bestcf")
	if len(settings.Feeds) != 2 || settings.Feeds[0].URL != bestCFWarpList || settings.Feeds[1].URL != bestCFWarpAlt || settings.Interval != 0 {
		t.Fatalf("unexpected BestCF defaults: %+v", settings)
	}
	if err := a.saveWarpFeeds("online", M{"urls": "https://example.com/online.txt", "interval_hours": 3}); err != nil {
		t.Fatal(err)
	}
	if err := a.saveWarpFeeds("bestcf", M{"urls": "https://example.com/bestcf.txt", "interval_hours": 12}); err != nil {
		t.Fatal(err)
	}
	best := a.warpFeedView("bestcf")
	online := a.warpFeedView("online")
	if len(best.Feeds) != 1 || best.Feeds[0].URL != "https://example.com/bestcf.txt" || best.Interval != 12 || len(online.Feeds) != 1 || online.Feeds[0].URL != "https://example.com/online.txt" || online.Interval != 3 {
		t.Fatalf("feed settings crossed: BestCF=%+v online=%+v", best, online)
	}
}
