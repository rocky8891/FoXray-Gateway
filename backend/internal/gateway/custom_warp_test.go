package gateway

import "testing"

func TestCustomWARPRulesUseDedicatedOutbound(t *testing.T) {
	a, _ := fixture(t)
	cfg := clone(a.cfg)
	cfg["route_profile"] = "global"
	// A saved opt-out must still produce the original, unguarded route.
	cfg["block_proxy_quic"] = false
	cfg["endpoints"] = []any{M{"id": "n1", "kind": "socks", "port": 1080, "enabled": true}}
	rule := M{"enabled": true, "type": "domain", "network": "tcp,udp", "targets": []any{"youtube.com", "googlevideo.com"}, "action": "warp"}
	cfg["custom_rules"] = []any{rule}
	if err := validateCustomRules(cfg); err != nil {
		t.Fatal(err)
	}
	engine, err := a.buildEngine(cfg, M{}, "n1")
	if err != nil {
		t.Fatal(err)
	}
	engine = clone(engine)
	var tunRules []M
	for _, item := range arr(obj(engine["routing"])["rules"]) {
		r := obj(item)
		if tags := arr(r["inboundTag"]); len(tags) == 1 && tags[0] == "tun" {
			tunRules = append(tunRules, r)
		}
	}
	if len(tunRules) < 3 || tunRules[0]["outboundTag"] != "out-direct" || tunRules[1]["outboundTag"] != "out-warp" || tunRules[len(tunRules)-1]["outboundTag"] != "out-n1" {
		t.Fatalf("unexpected TUN rules: %v", tunRules)
	}
	domains := arr(tunRules[1]["domain"])
	if len(domains) != 2 || domains[0] != "domain:youtube.com" || domains[1] != "domain:googlevideo.com" {
		t.Fatalf("unexpected WARP domains: %v", domains)
	}
	var warpCount int
	for _, item := range arr(engine["outbounds"]) {
		outbound := obj(item)
		if outbound["tag"] != "out-warp" {
			continue
		}
		warpCount++
		if obj(obj(outbound["streamSettings"])["sockopt"])["interface"] != "CloudflareWARP" {
			t.Fatal("WARP outbound is not bound to the isolated interface")
		}
	}
	if warpCount != 1 || a.lanDNSAction(cfg, "youtube.com", "", "udp") != "warp" {
		t.Fatalf("expected one WARP outbound and matching WARP DNS path, got %d WARP outbounds", warpCount)
	}
}
