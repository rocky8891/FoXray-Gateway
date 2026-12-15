package gateway

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWarpAttributionTunnelInternalAndLateReply(t *testing.T) {
	a, _ := fixture(t)
	attr := &warpAttributionContext{
		warpLocalIPs: map[string]bool{
			"172.16.0.2":                 true,
			"10.254.253.2":               true,
			"2606:4700:110:8480::1":      true,
		},
		warpHostIPs: map[string]bool{"10.254.253.1": true},
	}
	rows := []M{
		{"id": "ntp", "module": "warp", "interface": "CloudflareWARP", "source": "172.16.0.2:41695", "destination": "162.159.200.1:123", "protocol": "udp"},
		{"id": "probe", "module": "warp", "interface": "CloudflareWARP", "source": "172.16.0.2:50084", "destination": "142.251.156.119:443", "protocol": "tcp"},
		{"id": "late-fin", "module": "warp", "interface": "CloudflareWARP", "source": "142.251.150.4:443", "destination": "172.16.0.2:47596", "protocol": "tcp"},
	}
	a.observeProxyConnectionsWithAttribution(rows, nil, attr)
	got := a.proxyObservations.snapshot()
	if len(got) != 3 {
		t.Fatalf("expected 3 tunnel-internal rows, got %d", len(got))
	}
	for _, r := range got {
		if r.Entry != warpInternalEntry || r.Rule != warpInternalRule || r.Exit != "CloudflareWARP" || r.ExitExpected {
			t.Fatalf("unexpected tunnel-internal attribution: %+v", r)
		}
	}
	v := a.proxyObservations.view(url.Values{})
	for _, e := range v["edges"].([]*dnsTopologyEdge) {
		if e.Expected {
			t.Fatalf("tunnel-internal edge should be solid observed, got expected: %+v", e)
		}
	}
}

func TestWarpAttributionXrayCoreCorrelationAndDNSExclusion(t *testing.T) {
	a, _ := fixture(t)
	engine := M{
		"outbounds": []any{
			M{"tag": "out-warp", "protocol": "freedom", "streamSettings": M{"sockopt": M{"interface": "CloudflareWARP"}}},
		},
		"routing": M{
			"rules": []any{
				M{"type": "field", "inboundTag": []string{"tun"}, "domain": []string{"domain:youtube.com"}, "outboundTag": "out-warp"},
			},
		},
	}
	a.attachExistingRoutingWebhooks(engine)
	raw, _ := json.Marshal(engine)
	enginePath := filepath.Join(a.base, "engine.json")
	if err := os.WriteFile(enginePath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().Add(-time.Second)
	_ = os.Chtimes(enginePath, stamp, stamp)

	cb := str(obj(obj(arr(obj(engine["routing"])["rules"])[0])["webhook"])["url"])
	ruleID := cb[len(cb)-16:]
	ver := routingEventVersion(engine)
	nowTs := time.Now().Unix()

	// 1. Normal order: Xray core event arrives first, then WARP tunnel observes 10.254.253.1:<ephemeral> -> dst.
	a.observeProxyRoute(routeEvent{
		Timestamp:     nowTs,
		Inbound:       "tun",
		Outbound:      "out-warp",
		Network:       "tcp",
		Source:        "192.168.1.50:54321",
		Original:      "142.251.154.4:443",
		Target:        "www.youtube.com:443",
		RuleID:        ruleID,
		PolicyVersion: ver,
	})
	// Record a FoXray DNS worker flow to verify it is excluded from proxy observations.
	a.proxyObservations.recordWarpDNSFlow("udp", "10.254.253.1:35903", "1.1.1.1:53", float64(nowTs))

	ssSample := `tcp ESTAB 0 0 10.254.253.1%CloudflareWARP:50380 142.251.154.4:443 users:(("xray",pid=2902072,fd=22))
tcp ESTAB 0 0 10.254.253.1%CloudflareWARP:50390 198.51.100.9:443 users:(("xray",pid=2902072,fd=23))
`
	attr := &warpAttributionContext{
		warpLocalIPs: map[string]bool{"172.16.0.2": true},
		warpHostIPs:  map[string]bool{"10.254.253.1": true},
		xraySockets:  parseXrayOwnedSockets(ssSample),
	}
	rows := []M{
		{"id": "yt-1", "module": "warp", "interface": "CloudflareWARP", "source": "10.254.253.1:50380", "destination": "142.251.154.4:443", "protocol": "tcp", "first_seen": float64(nowTs), "last_packet": float64(nowTs + 1)},
		{"id": "dns-1", "module": "warp", "interface": "CloudflareWARP", "source": "10.254.253.1:35903", "destination": "1.1.1.1:53", "protocol": "udp", "first_seen": float64(nowTs), "last_packet": float64(nowTs)},
		// Reverse-order socket: observed before webhook arrives.
		{"id": "rev-1", "module": "warp", "interface": "CloudflareWARP", "source": "10.254.253.1:50390", "destination": "198.51.100.9:443", "protocol": "tcp", "first_seen": float64(nowTs), "last_packet": float64(nowTs)},
	}
	a.observeProxyConnectionsWithAttribution(rows, nil, attr)

	got := a.proxyObservations.snapshot()
	if len(got) != 2 {
		t.Fatalf("expected 2 rows (1 upgraded yt-1 + 1 pending rev-1, dns-1 excluded), got %d: %+v", len(got), got)
	}
	var yt, rev *proxyObservation
	for i := range got {
		if got[i].Destination == "142.251.154.4:443" {
			yt = &got[i]
		}
		if got[i].Destination == "198.51.100.9:443" {
			rev = &got[i]
		}
	}
	if yt == nil || yt.Source != "192.168.1.50:54321" || yt.Entry != "Xray / tun" || yt.Rule != "域名WARP · 第 1 条" || yt.Exit != "CloudflareWARP" || yt.ExitExpected || yt.Result != "observed" || yt.RuleSnapshot == nil {
		t.Fatalf("Xray->WARP correlation failed: %+v", yt)
	}
	if rev == nil || rev.Entry != "Xray / 出站" || !strings.HasPrefix(rev.Rule, "未采集") {
		t.Fatalf("pending Xray socket attribution failed: %+v", rev)
	}

	// Now webhook arrives for rev-1 -> must upgrade rev-1 in place without adding a 3rd row.
	a.observeProxyRoute(routeEvent{
		Timestamp:     nowTs,
		Inbound:       "tun",
		Outbound:      "out-warp",
		Network:       "tcp",
		Source:        "192.168.1.51:60000",
		Original:      "198.51.100.9:443",
		RuleID:        ruleID,
		PolicyVersion: ver,
	})
	gotAfter := a.proxyObservations.snapshot()
	if len(gotAfter) != 2 {
		t.Fatalf("reverse-order correlation created duplicate row: %d", len(gotAfter))
	}
	var revUpgraded *proxyObservation
	for i := range gotAfter {
		if gotAfter[i].Destination == "198.51.100.9:443" {
			revUpgraded = &gotAfter[i]
		}
	}
	if revUpgraded == nil || revUpgraded.Source != "192.168.1.51:60000" || revUpgraded.Entry != "Xray / tun" || revUpgraded.Rule != "域名WARP · 第 1 条" || revUpgraded.Exit != "CloudflareWARP" || revUpgraded.ExitExpected || revUpgraded.RuleSnapshot == nil {
		t.Fatalf("reverse-order upgrade failed: %+v", revUpgraded)
	}
}

func TestWarpAttributionDirectTakeoverNFTAndConntrackFallback(t *testing.T) {
	a, _ := fixture(t)
	cfg := warpTestConfig()
	policy, err := a.compileWarpRoutingPolicy(cfg)
	if err != nil {
		t.Fatal(err)
	}
	rulesText, err := a.warpRoutingRules(cfg, Topology{Interface: "enp1s0", LAN: "172.20.0.0/16"}, "smart", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"map obs_rule_tcp", "map obs_rule_udp", "map obs_snat_host_tcp", "map obs_snat_lan_tcp", "chain postobs", "add @obs_rule_tcp", "update @obs_snat_host_tcp"} {
		if !strings.Contains(rulesText, want) {
			t.Fatalf("warpRoutingRules missing %q:\n%s", want, rulesText)
		}
	}

	googleIdx := 0
	for i, v := range policy.rules {
		if str(obj(v)["name"]) == "google" {
			googleIdx = i + 1
			break
		}
	}
	if googleIdx == 0 {
		t.Fatal("google rule not found in compiled policy")
	}

	// Simulate real nft 1.0.9 -j list table ip foxray_warp_host output with 4-tuple maps.
	nftJSON := `{
		"nftables": [
			{"chain": {"family": "ip", "table": "foxray_warp_host", "name": "policy_version_` + policy.version + `"}},
			{"rule": {"family": "ip", "table": "foxray_warp_host", "chain": "lan_prerouting", "expr": [{"match": {"op": "!=", "left": {"meta": {"key": "iifname"}}, "right": "enp1s0"}}]}},
			{"map": {"name": "obs_snat_host_tcp", "elem": [
				[{"elem": {"val": {"concat": ["10.254.253.1", 47936, "142.251.153.119", 443]}, "expires": 599}}, {"concat": ["172.20.18.96", 51234]}]
			]}},
			{"map": {"name": "obs_snat_lan_tcp", "elem": [
				[{"elem": {"val": {"concat": ["10.254.253.1", 39576, "142.251.157.119", 443]}, "expires": 599}}, {"concat": ["172.20.1.50", 60123]}]
			]}},
			{"map": {"name": "obs_rule_tcp", "elem": [
				[{"elem": {"val": {"concat": ["172.20.18.96", 51234, "142.251.153.119", 443]}, "expires": 599}}, ` + strconv.Itoa(googleIdx) + `],
				[{"elem": {"val": {"concat": ["172.20.1.50", 60123, "142.251.157.119", 443]}, "expires": 599}}, ` + strconv.Itoa(googleIdx) + `]
			]}}
		]
	}`
	ver, lanIface, snatMap, ruleMap := parseWarpHostNFTAttribution(nftJSON)
	if ver != policy.version || lanIface != "enp1s0" || len(snatMap) != 2 || len(ruleMap) != 2 {
		t.Fatalf("parseWarpHostNFTAttribution failed: ver=%q lan=%q snat=%d rules=%d", ver, lanIface, len(snatMap), len(ruleMap))
	}

	attr := &warpAttributionContext{
		warpLocalIPs:      map[string]bool{"172.16.0.2": true},
		warpHostIPs:       map[string]bool{"10.254.253.1": true},
		warpHostActive:    true,
		warpHostVersion:   ver,
		warpHostLANIface:  lanIface,
		warpHostSNAT:      snatMap,
		warpHostRules:     ruleMap,
		warpRuleSnapshots: warpPolicyRuleSnapshots(policy),
	}
	rows := []M{
		{"id": "h1", "module": "warp", "interface": "CloudflareWARP", "source": "10.254.253.1:47936", "destination": "142.251.153.119:443", "protocol": "tcp"},
		{"id": "l1", "module": "warp", "interface": "CloudflareWARP", "source": "10.254.253.1:39576", "destination": "142.251.157.119:443", "protocol": "tcp"},
	}
	a.observeProxyConnectionsWithAttribution(rows, nil, attr)
	got := a.proxyObservations.snapshot()
	if len(got) != 2 {
		t.Fatalf("expected 2 direct-takeover rows, got %d", len(got))
	}
	byDst := map[string]proxyObservation{}
	for _, r := range got {
		byDst[r.Destination] = r
	}
	wantName := policy.priorities[googleIdx-1] + " · google · 第 " + strconv.Itoa(googleIdx) + " 条"
	if policy.priorities[googleIdx-1] == "" {
		t.Fatalf("expected non-empty UI priority for google rule, got %+v", policy.priorities)
	}
	wantRuleID := "rule-" + strconv.Itoa(googleIdx)
	h1 := byDst["142.251.153.119:443"]
	if h1.Source != "172.20.18.96:51234" || h1.Entry != "WARP / 本机" || h1.Rule != wantName || h1.RuleID != wantRuleID || h1.PolicyVersion != policy.version || h1.RuleSnapshot == nil {
		t.Fatalf("host direct takeover mismatch: %+v", h1)
	}
	l1 := byDst["142.251.157.119:443"]
	if l1.Source != "172.20.1.50:60123" || l1.Entry != "WARP / enp1s0" || l1.Rule != wantName || l1.RuleSnapshot == nil {
		t.Fatalf("LAN direct takeover mismatch: %+v", l1)
	}

	// Legacy conntrack fallback (when foxray_warp_host predates obs_snat/obs_rule): never invents rule!
	ctRaw := "ipv4 2 tcp 6 431999 ESTABLISHED src=172.20.1.99 dst=142.251.158.1 sport=55555 dport=443 src=142.251.158.1 dst=10.254.253.1 sport=443 dport=48888 [ASSURED] mark=1073741824 use=1\n"
	ctSNAT := parseWarpHostConntrackFallback(ctRaw, map[string]bool{"10.254.253.1": true}, map[string]bool{"172.20.18.96": true}, "enp1s0")
	legacyAttr := &warpAttributionContext{
		warpHostIPs:    map[string]bool{"10.254.253.1": true},
		warpHostActive: true,
		warpHostSNAT:   ctSNAT,
	}
	a.observeProxyConnectionsWithAttribution([]M{
		{"id": "legacy-1", "module": "warp", "interface": "CloudflareWARP", "source": "10.254.253.1:48888", "destination": "142.251.158.1:443", "protocol": "tcp"},
	}, nil, legacyAttr)
	var leg *proxyObservation
	for _, r := range a.proxyObservations.snapshot() {
		if r.Destination == "142.251.158.1:443" {
			copyR := r
			leg = &copyR
		}
	}
	if leg == nil || leg.Source != "172.20.1.99:55555" || leg.Entry != "WARP / enp1s0" || leg.Rule != "未采集" || leg.RuleSnapshot != nil {
		t.Fatalf("legacy conntrack fallback mismatch: %+v", leg)
	}
}

func TestParseIPAddrJSONAndXrayZoneStrip(t *testing.T) {
	ipJSON := `[
		{"ifname":"lo","addr_info":[{"local":"127.0.0.1"},{"local":"::1"}]},
		{"ifname":"CloudflareWARP","addr_info":[{"local":"172.16.0.2"},{"local":"2606:4700:110::2"},{"local":"fe80::1"}]},
		{"ifname":"fw-uplink","addr_info":[{"local":"10.254.253.2"}]}
	]`
	ips := parseIPAddrJSON(ipJSON, "CloudflareWARP", "fw-uplink")
	if !ips["172.16.0.2"] || !ips["2606:4700:110::2"] || !ips["10.254.253.2"] || ips["127.0.0.1"] || ips["fe80::1"] {
		t.Fatalf("unexpected parsed IPs: %+v", ips)
	}
	ss := `tcp ESTAB 0 0 10.254.253.1%CloudflareWARP:50380 142.251.154.4:443 users:(("xray",pid=1,fd=2))`
	socks := parseXrayOwnedSockets(ss)
	if !socks[socketMetadataKey("tcp", "10.254.253.1:50380", "142.251.154.4:443")] {
		t.Fatalf("failed to normalize %%CloudflareWARP zone suffix: %+v", socks)
	}
}

func TestWarpRulesSignatureInvarianceAcrossPassiveObs(t *testing.T) {
	oldJSON := `{"nftables":[
		{"metainfo":{"version":"1.0.9"}},
		{"table":{"family":"ip","name":"foxray_warp_host","handle":1}},
		{"chain":{"family":"ip","table":"foxray_warp_host","name":"classify","handle":2}},
		{"rule":{"family":"ip","table":"foxray_warp_host","chain":"classify","handle":10,"comment":"rule-2","expr":[
			{"match":{"op":"==","left":{"payload":{"protocol":"ip","field":"daddr"}},"right":"@d_v1_1"}},
			{"match":{"op":"==","left":{"meta":{"key":"l4proto"}},"right":{"set":["icmp","tcp","udp"]}}},
			{"counter":{"packets":5,"bytes":300}},
			{"mangle":{"key":{"meta":{"key":"mark"}},"value":1073741824}},
			{"mangle":{"key":{"ct":{"key":"mark"}},"value":1073741824}},
			{"return":null}
		]}}
	]}`
	newJSON := `{"nftables":[
		{"metainfo":{"version":"1.0.9"}},
		{"table":{"family":"ip","name":"foxray_warp_host","handle":99}},
		{"map":{"family":"ip","table":"foxray_warp_host","name":"obs_rule_tcp","handle":3,"flags":["timeout","dynamic"]}},
		{"map":{"family":"ip","table":"foxray_warp_host","name":"obs_snat_host_tcp","handle":4,"flags":["timeout","dynamic"]}},
		{"chain":{"family":"ip","table":"foxray_warp_host","name":"classify","handle":20}},
		{"chain":{"family":"ip","table":"foxray_warp_host","name":"postobs","handle":21}},
		{"rule":{"family":"ip","table":"foxray_warp_host","chain":"classify","handle":30,"comment":"rule-2","expr":[
			{"match":{"op":"==","left":{"payload":{"protocol":"ip","field":"daddr"}},"right":"@d_v1_1"}},
			{"match":{"op":"==","left":{"meta":{"key":"l4proto"}},"right":"tcp"}},
			{"counter":{"packets":99,"bytes":9999}},
			{"mangle":{"key":{"meta":{"key":"mark"}},"value":1073741824}},
			{"mangle":{"key":{"ct":{"key":"mark"}},"value":1073741824}},
			{"set":{"op":"add","elem":{"concat":[]},"set":"@obs_rule_tcp"}},
			{"return":null}
		]}},
		{"rule":{"family":"ip","table":"foxray_warp_host","chain":"classify","handle":31,"comment":"rule-2","expr":[
			{"match":{"op":"==","left":{"payload":{"protocol":"ip","field":"daddr"}},"right":"@d_v1_1"}},
			{"match":{"op":"==","left":{"meta":{"key":"l4proto"}},"right":"udp"}},
			{"counter":{"packets":1,"bytes":60}},
			{"mangle":{"key":{"meta":{"key":"mark"}},"value":1073741824}},
			{"mangle":{"key":{"ct":{"key":"mark"}},"value":1073741824}},
			{"set":{"op":"add","elem":{"concat":[]},"set":"@obs_rule_udp"}},
			{"return":null}
		]}},
		{"rule":{"family":"ip","table":"foxray_warp_host","chain":"classify","handle":32,"comment":"rule-2","expr":[
			{"match":{"op":"==","left":{"payload":{"protocol":"ip","field":"daddr"}},"right":"@d_v1_1"}},
			{"match":{"op":"==","left":{"meta":{"key":"l4proto"}},"right":"icmp"}},
			{"counter":{"packets":0,"bytes":0}},
			{"mangle":{"key":{"meta":{"key":"mark"}},"value":1073741824}},
			{"mangle":{"key":{"ct":{"key":"mark"}},"value":1073741824}},
			{"return":null}
		]}},
		{"rule":{"family":"ip","table":"foxray_warp_host","chain":"postobs","handle":40,"expr":[{"return":null}]}}
	]}`
	changedJSON := strings.ReplaceAll(newJSON, "@d_v1_1", "@d_v1_9")
	sigOld, err1 := warpRulesSignatureFromJSON(oldJSON)
	sigNew, err2 := warpRulesSignatureFromJSON(newJSON)
	sigChanged, err3 := warpRulesSignatureFromJSON(changedJSON)
	if err1 != nil || err2 != nil || err3 != nil {
		t.Fatalf("signature error: %v %v %v", err1, err2, err3)
	}
	if sigOld != sigNew {
		t.Fatalf("passive obs changed forwarding signature: old=%s new=%s", sigOld, sigNew)
	}
	if sigChanged == sigNew {
		t.Fatal("real forwarding selector change was not detected by signature")
	}
}
