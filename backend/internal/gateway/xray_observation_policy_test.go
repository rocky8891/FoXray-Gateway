package gateway

import (
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDNSPolicyCustomRulesPrecedeOptionalForceAndDirectList(t *testing.T) {
	for _, force := range []bool{false, true} {
		a, _ := fixture(t)
		c := clone(a.cfg)
		c["route_profile"] = "global"
		c["dns_force_proxy"] = force
		c["dns_direct_servers"] = []any{"114.114.114.114"}
		c["endpoints"] = []any{M{"id": "n1", "kind": "socks", "port": 1080, "enabled": true}}
		c["custom_rules"] = []any{M{"id": "r1", "enabled": true, "type": "ip", "network": "tcp,udp", "targets": []any{"114.114.114.114/32"}, "port": "53", "action": "block"}}
		engine, err := a.buildEngine(c, M{}, "n1")
		if err != nil {
			t.Fatal(err)
		}
		engine = clone(engine)
		tun := []M{}
		for _, r := range arr(obj(engine["routing"])["rules"]) {
			v := obj(r)
			if len(arr(v["inboundTag"])) > 0 && str(arr(v["inboundTag"])[0]) == "tun" {
				tun = append(tun, v)
			}
		}
		if len(tun) < 4 || tun[0]["outboundTag"] != "out-direct" || len(arr(tun[0]["domain"])) == 0 || tun[1]["outboundTag"] != "out-block" {
			t.Fatal("private domains must bypass first, followed by the custom DNS rule", tun)
		}
		dns := tun[2]
		if dns["port"] != "53" {
			t.Fatal("DNS rule missing", dns)
		}
		if force {
			if dns["outboundTag"] != "out-n1" || dns["ip"] != nil {
				t.Fatal("force switch did not override direct list", dns)
			}
		} else {
			if dns["outboundTag"] != "out-direct" || len(arr(dns["ip"])) != 1 {
				t.Fatal("explicit DNS not direct", dns)
			}
			for _, r := range tun {
				if r["port"] == "53" && r["ip"] == nil && r["outboundTag"] == "out-n1" {
					t.Fatal("unconditional DNS force remains")
				}
			}
		}
		tags := map[string]bool{}
		for _, v := range arr(engine["outbounds"]) {
			tag := str(obj(v)["tag"])
			if tags[tag] {
				t.Fatal("duplicate outbound", tag)
			}
			tags[tag] = true
		}
	}
}
func TestObservationPolicyValidationAndSniffing(t *testing.T) {
	for _, bad := range []M{{"dns_direct_servers": []any{"example.com"}}, {"dns_direct_servers": []any{"1.1.1.1:53"}}, {"dns_direct_servers": []any{"0.0.0.0"}}, {"dns_force_proxy": "true"}, {"domain_identification": 1}} {
		if validateObservationPolicy(bad) == nil {
			t.Fatal("invalid accepted", bad)
		}
	}
	values, err := directDNSServers(M{"dns_direct_servers": []any{"1.1.1.1", "1.1.1.1", "2001:4860:4860::8888"}})
	if err != nil || len(values) != 2 {
		t.Fatal(values, err)
	}
	a, _ := fixture(t)
	c := clone(a.cfg)
	c["route_profile"] = "global"
	c["domain_identification"] = true
	c["endpoints"] = []any{M{"id": "n1", "kind": "socks", "port": 1080, "enabled": true}}
	engine, err := a.buildEngine(c, M{}, "n1")
	if err != nil {
		t.Fatal(err)
	}
	engine = clone(engine)
	sniff := obj(obj(arr(engine["inbounds"])[0])["sniffing"])
	if !yes(sniff["enabled"]) || !yes(sniff["routeOnly"]) || sniff["metadataOnly"] != false || len(arr(sniff["destOverride"])) != 3 {
		t.Fatal(sniff)
	}
	if obj(engine["log"])["access"] != "none" {
		t.Fatal("domain toggle enabled file logging")
	}
}
func TestWebhookDomainsUseExactTupleAndRespectSwitch(t *testing.T) {
	o := newRouteObserver()
	event := routeEvent{Timestamp: time.Now().Unix(), Inbound: "tun", Outbound: "out-n1", Source: "192.0.2.2:41000", Original: "tcp:198.51.100.3:443", Target: "tcp:WWW.Example.com:443", Network: "tcp", Protocol: "tls"}
	if !o.record(event) || len(o.domainHints()) != 0 {
		t.Fatal("collection should default off")
	}
	o.setDomainCollection(true)
	for _, protocol := range []string{"http", "tls", "quic"} {
		event.Protocol = protocol
		event.Source = net.JoinHostPort("192.0.2.2", strconv.Itoa(41000+len(protocol)))
		if !o.record(event) {
			t.Fatal("event rejected")
		}
		key := eventKey(event)
		evidence := o.domainHints()[key]
		if evidence.domain != "www.example.com" || !strings.Contains(evidence.note, "Webhook") {
			t.Fatal(evidence)
		}
	}
	rows := []M{{"module": "xray", "protocol": "tcp", "source": event.Source, "destination": "198.51.100.3:443"}, {"module": "xray", "protocol": "tcp", "source": event.Source, "destination": "198.51.100.4:443"}}
	enrichWebhookDomains(rows, o.domainHints(), true)
	if rows[0]["domain"] != "www.example.com" || rows[1]["domain"] != nil {
		t.Fatal("domain joined different target", rows)
	}
	event.Target = "other.example:443"
	o.record(event)
	if _, exists := o.domainHints()[eventKey(event)]; exists {
		t.Fatal("ambiguous domain accepted")
	}
	o.setDomainCollection(false)
	for _, events := range o.events {
		for _, e := range events {
			if e.Target != "" || strings.Contains(e.Destination, "example") {
				t.Fatal("domain cache not cleared")
			}
		}
	}
	enrichWebhookDomains(rows, nil, false)
	if rows[0]["domain"] != "" || !strings.Contains(str(rows[0]["domain_note"]), "已关闭") {
		t.Fatal(rows)
	}
}

func TestPrivateBypassAndBlockAcrossRoutingProfiles(t *testing.T) {
	a, _ := fixture(t)
	for _, profile := range []string{"global", "gfwlist", "bypass_cn"} {
		cfg := M{"route_profile": profile, "dns_force_proxy": true, "custom_rules": []any{
			M{"enabled": true, "type": "domain", "targets": []any{"router.home.arpa", "blocked.example.com"}, "action": "block", "network": "tcp,udp"},
		}}
		if !profileCaptureBypass(profile, "198.18.1.1") || !profileCaptureBypass(profile, "fd00::1") || profileCaptureBypass(profile, "8.8.8.8") {
			t.Fatalf("%s: incorrect capture exclusions", profile)
		}
		for host, want := range map[string]string{"Router.Home.Arpa.": "direct", "routerlogin.com": "direct", "foo.routerlogin.com": "proxy", "blocked.example.com": "block", "ordinary.example.com": "proxy"} {
			if got, fallback := a.lanDNSDecision(cfg, host, "", "udp"); got != want || fallback {
				t.Errorf("%s %s: got %s (fallback %v), want %s", profile, host, got, fallback, want)
			}
		}
	}
	cfg := M{"rule_sets": []any{M{"id": "preset_gfwlist", "name": "GFWList 分流", "source": communityProxy}, M{"id": "mine", "name": "GFWList 分流"}}}
	migratePresetSources(cfg)
	sets := arr(cfg["rule_sets"])
	if obj(sets[0])["name"] != "GFW 分流" || obj(sets[0])["source"] != communityProxy || obj(sets[1])["name"] != "GFWList 分流" {
		t.Fatal("preset rename must preserve the rule source and custom names")
	}
}
func TestPrivateDomainBypassFollowsActiveRuleSet(t *testing.T) {
	a, _ := fixture(t)
	cfg := clone(a.cfg)
	cfg["endpoints"] = []any{M{"id": "n1", "kind": "socks", "port": 1080, "enabled": true}}
	for _, profile := range []string{"global", "gfwlist", "bypass_cn"} {
		set := M{"id": "active", "profile": profile, "explicit_rules": true, "default_action": "proxy"}
		cfg["route_profile"], cfg["active_rule_set"], cfg["rule_sets"] = profile, "active", []any{set}
		before := fingerprint(routingComparable(cfg))
		set["private_domain_bypass"] = false
		if before == fingerprint(routingComparable(cfg)) {
			t.Fatal("private domain change must trigger a routing apply")
		}
		for _, enabled := range []bool{false, true} {
			set["private_domain_bypass"] = enabled
			a.cfg = cfg
			a.lanDNS.invalidate()
			want := "proxy"
			if enabled {
				want = "direct"
			}
			if got := a.lanDNSAction(a.lanDNS.policySnapshot(), "router.home.arpa", "", "udp"); got != want {
				t.Errorf("%s: DNS = %s, want %s", profile, got, want)
			}
			engine, err := a.buildEngine(cfg, M{}, "n1")
			if err != nil {
				t.Fatal(err)
			}
			hasPrivateRule := false
			for _, raw := range arr(obj(clone(engine)["routing"])["rules"]) {
				for _, target := range arr(obj(raw)["domain"]) {
					if target == "domain:home.arpa" && obj(raw)["outboundTag"] == "out-direct" {
						hasPrivateRule = true
					}
				}
			}
			if hasPrivateRule != enabled || !profileCaptureBypass(profile, "192.168.0.1") {
				t.Errorf("%s: invalid domain rule or private IP exclusion", profile)
			}
		}
	}
}

func TestWebhookApplicationProtocolRequiresMatchingEvidence(t *testing.T) {
	o := newRouteObserver()
	stamp := time.Now().Unix()
	e := routeEvent{Timestamp: stamp, Inbound: "tun", Outbound: "out-n1", Source: "192.0.2.2:41000", Original: "udp:198.51.100.3:443", Network: "udp", Protocol: "quic"}
	row := M{"protocol": "udp", "source": e.Source, "destination": "198.51.100.3:443"}
	if got := o.connectionProtocol(row, float64(stamp)); got != "" {
		t.Fatal("port alone must not identify QUIC")
	}
	if !o.record(e) || o.connectionProtocol(row, float64(stamp)) != "quic" {
		t.Fatal("core evidence not joined")
	}
	if o.connectionProtocol(row, float64(stamp+6)) != "" {
		t.Fatal("old event joined to a newer observation")
	}
	e.Protocol = "bittorrent"
	if !o.record(e) || o.connectionProtocol(row, float64(stamp)) != "" {
		t.Fatal("conflicting observations must remain unknown")
	}
}

func TestApplicationProtocolRulesGenerateSniffingWithoutDomainCollection(t *testing.T) {
	a, _ := fixture(t)
	cfg := clone(a.cfg)
	cfg["route_profile"] = "global"
	cfg["domain_identification"] = false
	cfg["endpoints"] = []any{M{"id": "n1", "kind": "socks", "port": 1080, "enabled": true}}
	for _, protocol := range []string{"http", "tls", "quic", "bittorrent"} {
		cfg["custom_rules"] = []any{M{"enabled": true, "action": "block", "type": "any", "network": "tcp,udp", "port": "", "protocol": protocol, "targets": []any{}}}
		if err := validateCustomRules(cfg); err != nil {
			t.Fatal(err)
		}
		engine, err := a.buildEngine(cfg, M{}, "n1")
		if err != nil {
			t.Fatal(err)
		}
		if !yes(obj(obj(arr(engine["inbounds"])[0])["sniffing"])["enabled"]) {
			t.Fatalf("%s requires sniffing", protocol)
		}
		found := false
		for _, item := range arr(obj(clone(engine)["routing"])["rules"]) {
			rule := obj(item)
			if tags := arr(rule["protocol"]); len(tags) == 1 && tags[0] == protocol && rule["outboundTag"] == "out-block" && rule["port"] == nil {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s did not compile to a protocol match", protocol)
		}
	}
}

func TestPrivateDomainTargetsApplyInEngineAndDNS(t *testing.T) {
	a, _ := fixture(t)
	cfg := clone(a.cfg)
	cfg["route_profile"], cfg["active_rule_set"] = "global", "custom"
	cfg["endpoints"] = []any{M{"id": "n1", "kind": "socks", "port": 1080, "enabled": true}}
	set := M{"id": "custom", "name": "test", "profile": "global", "explicit_rules": true, "default_action": "proxy"}
	cfg["rule_sets"] = []any{set}
	before := fingerprint(routingComparable(cfg))
	set["private_domain_targets"] = []any{"*.private.example", "full:only.example"}
	if err := validateRuleSets(cfg); err != nil {
		t.Fatal(err)
	}
	if fingerprint(routingComparable(cfg)) == before {
		t.Fatal("private target changes must apply routing")
	}
	engine, err := a.buildEngine(cfg, M{}, "n1")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, raw := range arr(obj(clone(engine)["routing"])["rules"]) {
		row := obj(raw)
		if domains := arr(row["domain"]); row["outboundTag"] == "out-direct" && len(domains) == 2 && domains[0] == "domain:private.example" && domains[1] == "full:only.example" {
			found = true
		}
	}
	if !found {
		t.Fatal("configured private targets missing from Xray routing")
	}
	a.cfg = cfg
	a.lanDNS.invalidate()
	dns := a.lanDNS.policySnapshot()
	for host, want := range map[string]string{"sub.private.example": "direct", "only.example": "direct", "sub.only.example": "proxy", "router.home.arpa": "proxy"} {
		if got := a.lanDNSAction(dns, host, "", "udp"); got != want {
			t.Errorf("%s: got %s, want %s", host, got, want)
		}
	}
	set["private_domain_targets"] = []any{"regexp:["}
	if validateRuleSets(cfg) == nil {
		t.Fatal("invalid private domain regex accepted")
	}
}

func TestProxyQUICBlockPreservesRoutingOrder(t *testing.T) {
	a, _ := fixture(t)
	c := clone(a.cfg)
	c["route_profile"] = "global"
	c["endpoints"] = []any{M{"id": "n1", "kind": "socks", "enabled": true, "port": 1080}}
	c["custom_rules"] = []any{
		M{"type": "domain", "enabled": true, "action": "direct", "network": "tcp,udp", "targets": []any{"direct.example"}},
		M{"type": "domain", "enabled": true, "action": "proxy", "network": "tcp,udp", "targets": []any{"proxy.example"}},
		M{"type": "domain", "enabled": true, "action": "warp", "network": "udp", "targets": []any{"warp.example"}},
		M{"type": "domain", "enabled": true, "action": "proxy", "network": "tcp", "targets": []any{"tcp.example"}},
		M{"type": "domain", "enabled": true, "action": "warp", "network": "udp", "protocol": "bittorrent", "targets": []any{"bt.example"}},
	}
	for _, enabled := range []bool{false, true} {
		c["block_proxy_quic"] = enabled
		engine, err := a.buildEngine(c, M{}, "n1")
		if err != nil {
			t.Fatal(err)
		}
		rules := arr(obj(clone(engine)["routing"])["rules"])
		blocks := 0
		for i, v := range rules {
			row := obj(v)
			if row["outboundTag"] != "out-block" {
				continue
			}
			blocks++
			if len(arr(row["protocol"])) != 1 || arr(row["protocol"])[0] != "quic" || row["network"] != "udp" {
				t.Fatalf("unexpected block: %v", row)
			}
			if i+1 >= len(rules) {
				t.Fatal("block has no corresponding proxy rule")
			}
			next := obj(rules[i+1])
			if next["outboundTag"] != "out-n1" && next["outboundTag"] != "out-warp" {
				t.Fatalf("unexpected following rule: %v", next)
			}
			if fingerprint(row["domain"]) != fingerprint(next["domain"]) {
				t.Fatal("block did not retain destination match")
			}
		}
		if (!enabled && blocks != 0) || (enabled && blocks != 3) {
			t.Fatalf("enabled=%v: got %d blocks", enabled, blocks)
		}
	}
}
