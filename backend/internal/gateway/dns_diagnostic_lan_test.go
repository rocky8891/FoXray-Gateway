package gateway

import (
	"context"
	"strings"
	"testing"
)

func TestLANDNSCaptureDecisionMatchesEntryAndExclusions(t *testing.T) {
	topology := Topology{Interface: "lan0", LAN: "192.0.2.0/24"}
	cfg := M{"capture_lan": true, "lan_dns_intercept": true}
	params := M{"source": "192.0.2.10", "ingress": "lan0", "server": "223.5.5.5", "transport": "udp", "source_port": 53000}
	for _, tc := range []struct {
		name     string
		change   func(M, M)
		applied  bool
		warp     string
		captured bool
		reason   string
	}{
		{"xray", nil, true, "", true, "Xray LAN"},
		{"wrong source", func(c, p M) { p["source"] = "198.51.100.10" }, true, "", false, "网段"},
		{"wrong interface", func(c, p M) { p["ingress"] = "wg0" }, true, "", false, "接口"},
		{"not applied", nil, false, "", false, "未启用"},
		{"host only", func(c, p M) { c["capture_lan"] = false }, true, "", false, "未启用"},
		{"no dns", func(c, p M) { c["lan_dns_intercept"] = false }, true, "", false, "未启用"},
		{"interface exclusion", func(c, p M) { c["vpn_exclusions"] = M{"interface_override": true, "interfaces": []any{"lan0"}} }, true, "", false, "已排除"},
		{"custom destination exclusion", func(c, p M) {
			c["capture_exclusions"] = []any{M{"scope": "lan", "enabled": true, "protocol": "udp", "ip": "223.5.5.0/24", "source_port": "53000-53010", "destination_port": "53"}}
		}, true, "", false, "排除条件"},
		{"tcp exclusion not udp", func(c, p M) {
			c["capture_exclusions"] = []any{M{"scope": "lan", "enabled": true, "protocol": "tcp", "destination_port": "53"}}
		}, true, "", true, "Xray LAN"},
		{"source port mismatch", func(c, p M) {
			c["capture_exclusions"] = []any{M{"scope": "both", "enabled": true, "protocol": "udp", "source_port": "54000"}}
		}, true, "", true, "Xray LAN"},
		{"warp smart", nil, false, "smart", true, "智能"},
		{"warp force", nil, false, "force", true, "强制"},
		{"warp client", nil, true, "client", false, "沿用客户端"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, p := clone(cfg), clone(params)
			if tc.change != nil {
				tc.change(c, p)
			}
			decision := lanDNSCaptureDecision(c, tc.applied, topology, tc.warp, p)
			if yes(decision["captured"]) != tc.captured || !strings.Contains(str(decision["reason"]), tc.reason) {
				t.Fatal(decision)
			}
		})
	}
}

func TestLANDNSValidationRejectsLoopbackIPv6AndInvalidPorts(t *testing.T) {
	params := M{"source": "192.0.2.10", "server": "223.5.5.5", "ingress": "lan0", "source_port": 53000, "port": 53}
	if err := validateLANDNSParams(params); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		k string
		v any
	}{{"source", "127.0.0.1"}, {"source", "::1"}, {"server", "127.0.0.1"}, {"server", "::1"}, {"source_port", 0}, {"source_port", 65536}, {"port", 853}, {"ingress", "bad;name"}} {
		p := clone(params)
		p[tc.k] = tc.v
		if validateLANDNSParams(p) == nil {
			t.Fatal("accepted invalid", tc)
		}
	}
}

func TestLANDNSDiagnosticQueriesResolverAndPersistsReplayInputs(t *testing.T) {
	useTopologyFixture(t)
	a, f := fixture(t)
	f.responses = map[string]string{"nft list table inet vpm": "table inet vpm { chain dns_prerouting { } }", "ip -j address show": `[{"ifname":"ens3"}]`}
	a.applied = true
	a.cfg["capture_lan"], a.cfg["lan_dns_intercept"] = true, true
	a.lanDNS.exchange = func(_ context.Context, _, _ string, raw []byte) ([]byte, error) {
		return dnsFixtureReply(raw, false), nil
	}
	params := M{"kind": "dns", "scope": "lan", "domain": "www.example.org", "server": "223.5.5.5", "source": "172.18.0.10", "ingress": "ens3", "source_port": 53001, "transport": "tcp"}
	if err := a.diagnose(a.ctx, &Job{ID: "lan-dns"}, params); err != nil {
		t.Fatal(err)
	}
	operation := obj(a.diagnosticResult("lan-dns")["result"])
	result := obj(operation["details"])
	if !yes(result["ok"]) || !yes(result["dns_response_verified"]) || !yes(obj(result["lan_capture"])["captured"]) || result["lan_test_mode"] != "resolver" {
		t.Fatal(result)
	}
	replay := a.diagnosticParams(str(operation["id"]))
	for _, k := range []string{"source", "ingress", "source_port", "scope", "transport"} {
		if strOrNumber(replay[k]) != strOrNumber(params[k]) {
			t.Fatal("replay changed", k, replay)
		}
	}
	if !strings.Contains(str(result["expected"]), "172.18.0.10") || !strings.Contains(str(result["dns_routing_mode"]), "不伪造") {
		t.Fatal("scope misrepresented", result)
	}
}

func TestLANDNSRuntimeMismatchFailsBeforeQuery(t *testing.T) {
	useTopologyFixture(t)
	a, f := fixture(t)
	f.responses = map[string]string{"ip -j address show": `[{"ifname":"ens3"}]`}
	a.applied = true
	a.cfg["capture_lan"], a.cfg["lan_dns_intercept"] = true, true
	queried := false
	a.lanDNS.exchange = func(_ context.Context, _, _ string, raw []byte) ([]byte, error) {
		queried = true
		return dnsFixtureReply(raw, false), nil
	}
	r := M{}
	_, err := a.testLANDNSDiagnostic(a.ctx, M{"source": "172.18.0.10", "ingress": "ens3", "server": "223.5.5.5", "source_port": 53000, "port": 53, "transport": "udp", "domain": "www.example.org"}, r)
	if err == nil || queried || !yes(obj(r["lan_capture"])["unknown"]) {
		t.Fatal("runtime mismatch ignored", r, err)
	}
}

func TestLANDNSUncapturedUsesClientDNSWithoutResolver(t *testing.T) {
	useTopologyFixture(t)
	a, f := fixture(t)
	f.responses = map[string]string{"ip -j address show": `[{"ifname":"ens3"}]`}
	a.cfg["capture_lan"] = false
	queried := false
	a.lanDNS.exchange = func(_ context.Context, _, _ string, raw []byte) ([]byte, error) {
		queried = true
		return dnsFixtureReply(raw, false), nil
	}
	ctx, cancel := context.WithCancel(a.ctx)
	cancel()
	p := M{"source": "172.18.0.10", "ingress": "ens3", "server": "223.5.5.5", "source_port": 53000, "port": 53, "transport": "tcp", "domain": "www.example.org", "mode": "policy-lan"}
	r := M{}
	measured, err := a.testLANDNSDiagnostic(ctx, p, r)
	if err != nil || queried || yes(obj(r["lan_capture"])["captured"]) || r["lan_test_mode"] != "client-dns" || yes(measured["ok"]) || p["mode"] != "policy-lan" || !strings.Contains(str(measured["path"]), "绕过本机接管") {
		t.Fatal("uncaptured path must not use policy resolver", r, measured, err)
	}
}

func TestLANDNSMissingTopologyIsUnknown(t *testing.T) {
	d := lanDNSCaptureDecision(M{}, false, Topology{}, "", M{})
	if !yes(d["unknown"]) {
		t.Fatal("missing topology must not imply uncaptured", d)
	}
}
