package gateway

import (
	"net/netip"
	"strings"
	"testing"
)

func TestFirewallPortsAndDiagnostics(t *testing.T) {
	r, err := normalizeFirewall(M{"zone": "public", "protocol": "tcpudp", "port": "18880, 18443，80,8000-8010,8001-8020,80"})
	if err != nil || r["port"] != "80,8000-8020,18443,18880" {
		t.Fatal(r, err)
	}
	for p, expected := range map[int]bool{79: false, 80: true, 81: false, 8000: true, 8020: true, 8021: false, 18443: true, 18500: false, 18880: true} {
		if firewallFlowMatches(r, firewallFlow{protocol: "udp", port: p, source: netip.MustParseAddr("192.0.2.5")}) != expected {
			t.Fatal("wrong match", p)
		}
	}
	if len(firewallSpecs(r)) != 8 || len(nativeIPSpecs(r)) != 8 || !strings.Contains(nativeNFTScript(r), "udp dport { 80, 8000-8020, 18443, 18880 }") {
		t.Fatal("driver expansion")
	}
	for _, p := range []any{"22,", "1, ,9", ",443", "22,,33", "22,0", "22,65536", "22,443-80", "22,-1", "22,3:5", "22,5x", strings.Repeat("1,", 16) + "2", 2.5} {
		if _, err := firewallPorts(p); err == nil {
			t.Errorf("accepted %v", p)
		}
	}
	rich, err := normalizeFirewall(M{"zone": "public", "kind": "rich", "family": "ipv4", "rich_match": "port", "port": "80,443", "protocol": "tcpudp", "action": "drop"})
	if err != nil || len(firewallSpecs(rich)) != 4 {
		t.Fatal(err)
	}
	cross, err := normalizeFirewall(M{"kind": "cross-zone", "ingress_zone": "public", "egress_zone": "internal", "source": "192.0.2.0/24", "destination": "198.51.100.0/24", "protocol": "tcpudp", "port": "22,80-90"})
	if err != nil || len(crossZoneRules(cross)) != 4 {
		t.Fatal(err)
	}
	for _, target := range []string{"", "8443", "80,443", "8000-8080"} {
		fw, err := normalizeFirewall(M{"zone": "public", "kind": "forward", "target_ip": "192.0.2.10", "port": "80,443", "protocol": "tcp", "target_port": target})
		if target == "" || target == "8443" {
			if err != nil || len(firewallSpecs(fw)) != 2 || len(nativeIPSpecs(fw)) != 2 {
				t.Fatal(target, err)
			}
		} else if err == nil {
			t.Fatal("ambiguous mapping", target)
		}
	}
}

func TestFirewallPortLifecycle(t *testing.T) {
	a, f := fixture(t)
	preview := func(op string, item M) *NetworkPlan {
		p, err := a.network.Preview(M{"kind": "firewall", "operation": op, "item": item})
		if err != nil {
			t.Fatal(err)
		}
		if len(p.steps) != len(p.undo) {
			t.Fatal("missing rollback")
		}
		for i, step := range p.steps {
			cmd := strings.Join(step.Args, " ")
			if strings.Contains(cmd, ",") || strings.NewReplacer("--add-", "--remove-", "--remove-", "--add-").Replace(cmd) != strings.Join(p.undo[i].Args, " ") {
				t.Fatal("incorrect inverse", cmd)
			}
		}
		return p
	}
	p := preview("add", M{"zone": "public", "protocol": "tcpudp", "port": "18880,18443"})
	if len(p.steps) != 8 {
		t.Fatal(p.Preview)
	}
	item := obj(p.persist["item"])
	a.network.managed["firewall"] = []any{item}
	entries := map[string]M{}
	f.responses = map[string]string{}
	for i, spec := range firewallSpecs(item) {
		entries[spec[0]+"|"+compactRule(spec[1])] = M{"permanent": true, "runtime": i != 0}
		for _, perm := range []bool{true, false} {
			f.responses[strings.Join(firewallCommand("public", "query", spec, perm), " ")] = "yes"
		}
	}
	mergeManagedZoneRows(entries, "public", []any{item}, nil, nil, true, true)
	if len(entries) != 1 || !yes(entries["managed|"+str(item["id"])]["partial_runtime"]) {
		t.Fatal(entries)
	}
	if len(preview("replace", M{"id": item["id"], "port": "18880,443"}).steps) != 8 {
		t.Fatal("edit changed retained port")
	}
	if len(preview("replace", M{"id": item["id"], "enabled": false}).steps) != 8 || len(preview("delete", item).steps) != 8 {
		t.Fatal("incomplete delete")
	}
	item["enabled"] = false
	f.responses = nil
	if len(preview("replace", M{"id": item["id"], "enabled": true}).steps) != 8 {
		t.Fatal("incomplete enable")
	}
}
