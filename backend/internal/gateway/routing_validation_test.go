package gateway

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCheckOnlyWarpDNSIsolation(t *testing.T) {
	for _, typ := range []string{"none", "any", "domain"} {
		rules := []any{}
		if typ != "none" {
			r := M{"type": typ, "enabled": true, "network": "icmp", "action": "block"}
			if typ == "domain" {
				r["targets"] = []any{"example.com"}
			}
			rules = append(rules, r)
		}
		set := M{"id": "a", "profile": "gfwlist", "default_action": "direct", "explicit_rules": true, "private_domain_bypass": false, "rules": rules}
		if err := validateRuleSetRules(set); err != nil {
			t.Fatal(err)
		}
		a := &App{base: t.TempDir(), cfg: M{"active_rule_set": "a", "rule_sets": []any{set}, "route_profile": "gfwlist"}}
		snap, err := a.dnsWireSnapshot(true)
		if err != nil {
			t.Fatal(err)
		}
		rt, err := snap.compile()
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"example.com", "example.net"} {
			wa, r, i, e := warpDNSDecisionIndexed(rt.warp, name)
			if e != nil {
				t.Fatal(e)
			}
			la, _ := a.lanDNSDecision(rt.lan, name, "192.0.2.1", "udp")
			if wa != "direct" || la != "direct" || e != nil {
				t.Fatal(wa, la, e)
			}
			t.Logf("rule=%s domain=%s LAN=%s onlyWarp=%s warpRuleIndex=%d matchedNetwork=%v", typ, name, la, wa, i, r["network"])
		}
	}
}

func TestCheckRouteMatrix(t *testing.T) {
	a, _ := fixture(t)
	checked := 0
	data := []byte{10, 14, 10, 2, 'C', 'N', 18, 8, 10, 4, 192, 0, 2, 0, 16, 24}
	hash := fmt.Sprintf("%x", sha256.Sum256(data))
	if err := atomicFile(a.geoPath(hash), data, 0600); err != nil {
		t.Fatal(err)
	}
	for _, strategy := range []string{"AsIs", "IPIfNonMatch", "IPOnDemand"} {
		for _, profile := range []string{"gfwlist", "bypass_cn", "global"} {
			for _, action := range []string{"direct", "proxy"} {
				for _, quic := range []bool{false, true} {
					for _, sel := range []string{"n1", "n2"} {
						cfg := clone(a.cfg)
						cfg["route_profile"] = profile
						cfg["geo_library"] = M{"geoip": M{"sha256": hash}}
						cfg["geo_strategy"] = strategy
						cfg["block_proxy_quic"] = quic
						cfg["vpn_exclusions"] = M{"mode": "custom", "domains": []any{"full:isolated.test"}}
						cfg["active_rule_set"] = "a"
						cfg["endpoints"] = []any{M{"id": "n1", "enabled": true, "kind": "socks", "port": 1080}, M{"id": "n2", "enabled": true, "kind": "socks", "port": 1081}}
						cfg["rule_sets"] = []any{M{"id": "a", "profile": profile, "explicit_rules": true, "private_domain_bypass": false, "default_action": action, "rules": []any{
							M{"action": "direct", "enabled": true, "network": "tcp,udp", "type": "geoip", "targets": []any{"cn"}},
							M{"action": "warp", "enabled": true, "network": "tcp,udp", "type": "domain", "targets": []any{"domain:youtube.com"}},
							M{"action": "proxy", "enabled": true, "network": "tcp,udp", "type": "domain", "targets": []any{"domain:google.com"}, "node_id": "n2"},
						}}}
						if ruleSetFirstRulePriority(cfg) != ruleSetFirstRulePriority(dnsCompileConfig(cfg)) {
							t.Fatal("priority mismatch", profile)
						}
						eng, err := a.buildEngine(cfg, M{}, sel)
						if err != nil {
							t.Fatal(err)
						}
						if err := validateGeneratedRouting(eng); err != nil {
							t.Fatal(err)
						}
						if binary := os.Getenv("FOXRAY_XRAY_BINARY"); binary != "" {
							file := filepath.Join(a.base, "matrix.json")
							if err := writeJSON(file, eng); err != nil {
								t.Fatal(err)
							}
							if output, err := exec.Command(binary, "run", "-test", "-c", file).CombinedOutput(); err != nil {
								t.Fatalf("%v: %.500s", err, output)
							}
						}
						seen := map[string]bool{}
						outs := map[string]bool{}
						for _, o := range arr(eng["outbounds"]) {
							outs[str(obj(o)["tag"])] = true
						}
						want := "out-direct"
						if action == "proxy" {
							want = "out-" + sel
						}
						if obj(eng["routing"])["domainStrategy"] != strategy {
							t.Fatal("strategy", strategy)
						}
						if strategy == "IPIfNonMatch" && obj(arr(eng["outbounds"])[0])["tag"] != want {
							t.Fatal("default outbound mismatch")
						}
						def, blocks, google, geoCount := 0, 0, 0, 0
						for _, v := range arr(obj(eng["routing"])["rules"]) {
							r := obj(v)
							id, dst := str(r["ruleTag"]), str(r["outboundTag"])
							if !outs[dst] {
								t.Fatal("dangling target", dst)
							}
							if id != "" && seen[id] {
								t.Fatal("duplicate", id)
							}
							seen[id] = true
							if ips := stringSlice(r["ip"]); len(ips) == 1 && ips[0] == "192.0.2.0/24" && dst == "out-direct" {
								geoCount++
							}
							if id == "default" {
								if (strategy == "IPIfNonMatch") != (len(stringSlice(r["ip"])) == 2) {
									t.Fatal("IP fallback", strategy)
								}
								def++
								if dst != want {
									t.Fatal("fallback", dst, want)
								}
							}
							if dst == "out-block" {
								blocks++
							}
							if d := stringSlice(r["domain"]); len(d) == 1 && d[0] == "domain:google.com" && dst == "out-n2" {
								google++
							}
						}
						expected := 0
						if quic {
							expected = 2
							if action == "proxy" {
								expected++
							}
						}
						if geoCount != 1 || def != 1 || blocks != expected || google != 1 {
							t.Fatal(profile, action, sel, quic, def, blocks, google)
						}
						checked++
					}
				}
			}
		}
	}
	t.Log("with GeoIP combinations", checked)
}

func TestRoutingPreflightProtectsRunningState(t *testing.T) {
	a, f := fixture(t)
	cfg := clone(a.cfg)
	cfg["endpoints"] = []any{M{"id": "n1", "kind": "socks", "port": 1080, "enabled": true}}
	cfg["route_profile"] = "global"
	cfg["active_rule_set"] = "test"
	cfg["rule_sets"] = []any{M{"id": "test", "profile": "global", "explicit_rules": true, "default_action": "direct", "rules": []any{}}}
	f.fail = "run -test"
	err := a.startEngine(cfg, M{}, "n1")
	if err == nil || !strings.Contains(err.Error(), "核心配置校验失败") {
		t.Fatal(err)
	}
	for _, args := range f.calls {
		if args[0] == "nft" || strings.Contains(strings.Join(args, " "), "restart") {
			t.Fatal("preflight changed network", args[0])
		}
	}
	if _, err := os.Stat(filepath.Join(a.base, "engine.json")); !os.IsNotExist(err) {
		t.Fatal("engine replaced")
	}
	err = routingPreflightError("other output", &commandFailure{stderr: "app/router: duplicate ruleTag P7 extra"})
	if !strings.Contains(err.Error(), "P7") || strings.Contains(err.Error(), "extra") {
		t.Fatal(err)
	}
}

func TestConcurrentWarpCandidatesNotGuessed(t *testing.T) {
	a, _ := fixture(t)
	s := &a.proxyObservations
	at := time.Now()
	stamp := float64(at.Unix())
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, rule := range []string{"P2", "P7"} {
		s.addLocked(proxyObservation{Time: stamp + float64(i), Source: fmt.Sprintf("192.0.2.%d:5031", i+1), Entry: "Xray / tun", OutboundTag: "out-warp", Rule: rule, Protocol: "tcp", Destination: "198.51.100.1:443"}, at)
	}
	s.addLocked(proxyObservation{Time: stamp, Protocol: "tcp", Source: "192.0.2.49:3300", Destination: "198.51.100.1:443", evidence: proofSocket, warpSample: &warpSample{"test", stamp}}, at)
	rows := projectWarp(s.copyLocked(at))
	if len(rows) != 3 || rows[2].Decision != "无法唯一关联" {
		t.Fatal("ambiguous route confirmed")
	}
}
