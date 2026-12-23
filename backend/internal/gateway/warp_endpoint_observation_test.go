package gateway

import (
	"strings"
	"testing"
)

func TestWarpObservedTransports(t *testing.T) {
	const ss = "ip netns exec foxray-warp ss -H -ntup dst 162.159.198.2"
	const ct = "ip netns exec foxray-warp conntrack -L -f ipv4 -d 162.159.198.2"
	const tcp = `tcp ESTAB 0 0 10.254.253.2%fw-uplink:52432 162.159.198.2:443 users:(("warp-svc",pid=42,fd=12))`
	const flow = "tcp 6 431999 ESTABLISHED src=10.254.253.2 dst=162.159.198.2 sport=52432 dport=443 src=162.159.198.2 dst=10.254.253.2 sport=443 dport=52432 [ASSURED]"
	const udp = `udp ESTAB 0 0 10.254.253.2:52111 162.159.198.2:2408 users:(("warp-svc",pid=42,fd=13))`
	const udpFlow = "udp 17 118 src=10.254.253.2 dst=162.159.198.2 sport=52111 dport=2408 src=162.159.198.2 dst=10.254.253.2 sport=2408 dport=52111 [ASSURED]"
	a, f := fixture(t)
	a.components["warp"] = true
	for _, tc := range []struct{ protocol, sockets, tracks, want string }{
		{"MASQUE (HTTPS via TCP)", tcp + "\n" + udp, flow + "\n" + udpFlow, "162.159.198.2:443"},
		{"MASQUE (HTTPS via TCP)", tcp, strings.Replace(flow, "ESTABLISHED", "TIME_WAIT", 1), ""},
		{"MASQUE", tcp, flow, "162.159.198.2:443"},
		{"MASQUE", tcp + "\n" + udp, flow + "\n" + udpFlow, ""},
		{"WireGuard", tcp + "\n" + udp, flow + "\n" + udpFlow, "162.159.198.2:2408"},
	} {
		f.responses = map[string]string{
			"warp-cli --accept-tos status":       "Status update: Connected",
			"warp-cli --accept-tos settings":     "HTTP Version: HTTP/3 with HTTP/2 fallback\nOverride WARP endpoint: 162.159.198.2:1701",
			"warp-cli --accept-tos tunnel stats": "Tunnel Protocol: " + tc.protocol + "\nEndpoints: 162.159.198.2, ::",
			ss:                                   tc.sockets, ct: tc.tracks,
		}
		a.invalidateWarp()
		got := a.warp()
		if str(got["observed_endpoint_address"]) != tc.want || (tc.want == "162.159.198.2:443" && str(got["transport"]) != "MASQUE TCP") {
			t.Fatal(tc.protocol, got)
		}
	}
}

func TestWarpObservedEndpoint(t *testing.T) {
	const ip = "162.159.198.2"
	const ss = "ip netns exec foxray-warp ss -H -ntup dst " + ip
	const ct = "ip netns exec foxray-warp conntrack -L -f ipv4 -d " + ip
	const stats = "warp-cli --accept-tos tunnel stats"
	const status = "warp-cli --accept-tos status"
	const udp = "Tunnel Protocol: MASQUE (HTTPS via UDP)\nEndpoints: " + ip
	const sockets = `udp ESTAB 0 0 10.254.253.2:51245 162.159.198.2:4500 users:(("warp-svc",pid=42,fd=308))
udp ESTAB 16000 0 10.254.253.2:53371 162.159.198.2:443 users:(("warp-svc",pid=42,fd=96))
udp ESTAB 0 0 10.254.253.2:43830 162.159.198.2:443 users:(("warp-svc",pid=42,fd=26))
udp ESTAB 0 0 10.254.253.2:48292 162.159.198.2:500 users:(("warp-svc",pid=42,fd=134))
udp ESTAB 0 0 10.254.253.2:46559 162.159.198.2:500 users:(("warp-svc",pid=42,fd=136))
udp ESTAB 0 0 10.254.253.2:38479 162.159.198.2:1701 users:(("warp-svc",pid=42,fd=304))`
	const flow = "udp 17 119 src=10.254.253.2 dst=162.159.198.2 sport=46559 dport=500 src=162.159.198.2 dst=10.254.253.2 sport=500 dport=46559 [ASSURED] mark=0 use=1"
	a, f := fixture(t)
	a.components["warp"] = true
	f.responses = map[string]string{status: "Status update: Connected", stats: udp + ", ::", ss: sockets, ct: flow}
	s := a.scoutStatus()
	current := obj(s["current"])
	key, label := warpMetricKey(current)
	if str(current["observed_endpoint_address"]) != ip+":500" || !strings.Contains(label, ip+":500") ||
		key != "tunnel:masque:"+ip || !yes(s["tunnel_only"]) || yes(s["can_compare_current"]) || warpCandidateAddress(current) != "" {
		t.Fatal("wrong peer or observation promoted to candidate", current, key, label)
	}
	calls := len(f.calls)
	if str(a.warp()["observed_endpoint_address"]) != ip+":500" || len(f.calls) != calls {
		t.Fatal("cache missed")
	}
	// A comparison needs enough information to restore automatic mode.
	f.responses["warp-cli --accept-tos settings"] = "WARP tunnel protocol: MASQUE\nHTTP Version: HTTP/3 with HTTP/2 fallback"
	a.invalidateWarp()
	view := a.scoutStatus()
	base := obj(view["current"])
	if !yes(view["can_compare_current"]) || warpComparisonAddress(base) != ip+":500" ||
		warpCandidateAddress(base) != "" || !yes(view["tunnel_only"]) || len(arr(obj(view["collections"])["masque"])) != 0 {
		t.Fatal("expected a comparison only, without an invented candidate", view)
	}
	if !sameWarpBaseline(base, clone(base)) {
		t.Fatal("unchanged baseline rejected")
	}
	for field, value := range (M{"connected": false, "endpoint": "162.159.198.1", "override": ip + ":443", "observed_endpoint_address": ip + ":443", "masque_options": "h3-only", "transport": "MASQUE TCP"}) {
		changed := clone(base)
		changed[field] = value
		if sameWarpBaseline(base, changed) {
			t.Fatal("comparison accepted changed evidence", field)
		}
	}
	changed := clone(base)
	changed["observed_endpoint_address"] = ip + ":443"
	if !warpSettingsRestored(changed, base) || warpEndpointConfirmed(changed, ip+":500") {
		t.Fatal("automatic mode must be restored without confirming the wrong port")
	}
	delete(changed, "observed_endpoint_address")
	if !warpSettingsRestored(changed, base) || sameWarpBaseline(base, changed) {
		t.Fatal("restored automatic settings do not imply a confirmed port")
	}
	changed = clone(base)
	changed["masque_options"] = "unknown"
	if warpComparisonAddress(changed) != "" {
		t.Fatal("unknown MASQUE mode is not restorable")
	}
	other := strings.NewReplacer("46559", "53371", "500", "443").Replace(flow)
	for _, tc := range []struct{ name, sockets, tracks, want string }{
		{"same port", sockets, flow + "\n" + strings.ReplaceAll(flow, "46559", "48292"), ip + ":500"},
		{"conflict", sockets, flow + "\n" + other, ""},
		{"unanswered", sockets, flow + "\n" + strings.ReplaceAll(other, "[ASSURED]", "[UNREPLIED]"), ip + ":500"},
		{"not assured", sockets, strings.ReplaceAll(flow, "[ASSURED]", ""), ""},
		{"wrong process", strings.ReplaceAll(sockets, "pid=42,", "pid=420,"), flow, ""},
		{"different local port", sockets, strings.ReplaceAll(flow, "46559", "46550"), ""},
		{"different IP", strings.ReplaceAll(sockets, ip, "162.159.198.1"), flow, ""},
		{"wrong protocol", strings.ReplaceAll(sockets, "udp", "tcp"), flow, ""},
		{"removed socket", "", flow, ""},
		{"no flow", sockets, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.responses[ss], f.responses[ct] = tc.sockets, tc.tracks
			a.invalidateWarp()
			got := a.warp()
			if warpComparisonAddress(got) != tc.want {
				t.Fatal("unsafe comparison baseline", got)
			}
			if str(got["observed_endpoint_address"]) != tc.want || got["connected_since"] != current["connected_since"] || !yes(got["connected"]) {
				t.Fatal(got)
			}
		})
	}
	f.responses[ss] = sockets
	delete(f.responses, ct)
	f.fail = "conntrack"
	a.invalidateWarp()
	if got := a.warp(); got["observed_endpoint_address"] != nil || str(got["endpoint"]) != ip {
		t.Fatal("failed observation must keep IP only", got)
	}
	f.responses[stats] = udp + ":1701, ::"
	f.calls = nil
	a.invalidateWarp()
	if got := a.warp(); str(got["endpoint_address"]) != ip+":1701" || got["observed_endpoint_address"] != nil {
		t.Fatal("CLI address must win", got)
	}
	f.responses[status] = "Status update: Disconnected"
	a.invalidateWarp()
	if got := a.warp(); got["observed_endpoint_address"] != nil || got["endpoint_address"] != nil {
		t.Fatal("peer survived disconnect", got)
	}
	for _, call := range f.calls {
		if call[0] == "ip" {
			t.Fatal("unexpected observation", call)
		}
	}
}
