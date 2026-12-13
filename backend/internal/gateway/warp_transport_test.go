package gateway

import (
	"path/filepath"
	"testing"
	"time"
)

func TestWarpTunnelTransportClassification(t *testing.T) {
	cases := []struct {
		name          string
		protocol      string
		masqueOptions string
		stats         string
		want          string
	}{
		{"masque_udp_stats", "MASQUE", "h3-with-h2-fallback", "Tunnel Protocol: MASQUE (HTTPS via UDP)\nEndpoints: 162.159.198.2, ::", "MASQUE UDP"},
		{"masque_tcp_stats", "MASQUE", "h3-with-h2-fallback", "Tunnel Protocol: MASQUE (HTTPS via TCP)\nEndpoints: 162.159.198.2:443", "MASQUE TCP"},
		{"wireguard_stats", "WireGuard", "", "Tunnel Protocol: WireGuard\nEndpoints: 162.159.192.1:2408", "WireGuard UDP"},
		{"masque_h2_configured", "MASQUE", "h2-only", "", "MASQUE TCP"},
		{"masque_h3_configured", "MASQUE", "h3-only", "", "MASQUE UDP"},
		{"masque_fallback_configured", "MASQUE", "h3-with-h2-fallback", "", "MASQUE UDP"},
		{"wireguard_configured", "WireGuard", "", "", "WireGuard UDP"},
	}
	for _, tc := range cases {
		if got := warpTunnelTransport(tc.protocol, tc.masqueOptions, tc.stats); got != tc.want {
			t.Fatalf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	if got := scoutProtocol(M{"transport": "MASQUE UDP", "protocol": "MASQUE"}); got != "masque" {
		t.Fatalf("expected masque protocol for MASQUE UDP, got %q", got)
	}
	if got := scoutProtocol(M{"transport": "MASQUE TCP", "protocol": "MASQUE"}); got != "masque-h2" {
		t.Fatalf("expected masque-h2 protocol for MASQUE TCP, got %q", got)
	}
	if got := scoutProtocol(M{"transport": "WireGuard UDP", "protocol": "WireGuard"}); got != "wg" {
		t.Fatalf("expected wg protocol for WireGuard UDP, got %q", got)
	}
}

func TestScoutStatusPopulatesCandidateTransportsAndClearsStaleCurrent(t *testing.T) {
	a, _ := fixture(t)
	base := a.base
	a.components["warp"] = true
	a.warpCache = M{
		"state":            "connected",
		"connected":        true,
		"protocol":         "MASQUE",
		"masque_options":   "h3-with-h2-fallback",
		"transport":        "MASQUE UDP",
		"endpoint_address": "162.159.198.2:443",
		"checked_at":       now(),
	}
	a.warpMu.Lock()
	a.warpAt = time.Now()
	a.warpMu.Unlock()
	_ = writeJSON(filepath.Join(base, "warp-scout-results.json"), M{
		"collections": M{
			"masque-h2": []any{M{"endpoint": "162.159.198.2:443", "durable": true, "current": true}},
			"masque":    []any{M{"endpoint": "162.159.198.2:443", "durable": true, "current": false}},
			"wg":        []any{M{"endpoint": "162.159.192.1:2408", "durable": true, "current": true}},
		},
	})
	a.warpMu.Lock()
	a.warpAt = time.Now()
	a.warpMu.Unlock()

	status := a.scoutStatus()
	collections := obj(status["collections"])

	tcpRow := obj(arr(collections["masque-h2"])[0])
	if str(tcpRow["transport"]) != "MASQUE TCP" || str(tcpRow["protocol"]) != "masque-h2" || yes(tcpRow["current"]) {
		t.Fatalf("unexpected masque-h2 row: %#v", tcpRow)
	}
	udpRow := obj(arr(collections["masque"])[0])
	if str(udpRow["transport"]) != "MASQUE UDP" || str(udpRow["protocol"]) != "masque" || !yes(udpRow["current"]) {
		t.Fatalf("unexpected masque row: %#v", udpRow)
	}
	wgRow := obj(arr(collections["wg"])[0])
	if str(wgRow["transport"]) != "WireGuard UDP" || str(wgRow["protocol"]) != "wg" || yes(wgRow["current"]) {
		t.Fatalf("unexpected wg row: %#v", wgRow)
	}

	if _, err := a.warpAction("/api/warp/scout", M{
		"operation": "scan",
		"items": []any{
			M{"protocol": "bad-proto", "endpoint": "162.159.198.2:443"},
		},
		"metrics": []any{"latency"},
	}); err == nil {
		t.Fatal("expected invalid item protocol to be rejected")
	}
}
