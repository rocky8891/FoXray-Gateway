package gateway

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestV2rayNGPresetRulesValidate(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "frontend", "src", "v2rayng_presets.json"))
	if err != nil {
		t.Fatal(err)
	}
	var presets map[string][]any
	if err = json.Unmarshal(raw, &presets); err != nil {
		t.Fatal(err)
	}
	for profile, n := range map[string]int{"global": 3, "gfwlist": 11, "bypass_cn": 8} {
		rows := presets[profile]
		if profile == "gfwlist" && len(rows) == n {
			// Supply example subscription results for the two template slots.
			for i, layer := range map[int]string{2: "direct_exception", 7: "public_list"} {
				r := obj(rows[i])
				if r["layer"] != layer {
					t.Fatalf("missing %s slot before broader rules", layer)
				}
				r["type"], r["network"], r["enabled"] = "domain", "tcp,udp", true
				r["action"], r["targets"] = "direct", []any{"safe.example.org"}
				if layer == "public_list" {
					r["action"], r["targets"] = "proxy", []any{"example.org"}
				}
			}
			for _, v := range rows {
				r := obj(v)
				if r["type"] == "any" && r["action"] == "block" {
					t.Fatal("GFW should not block all UDP 443 traffic")
				}
			}
		}
		if len(rows) != n {
			t.Fatalf("%s: got %d rules", profile, len(rows))
		}
		if err = validateRuleSetRules(M{"explicit_rules": true, "rules": rows}); err != nil {
			t.Fatalf("%s: %v", profile, err)
		}
	}
}

func TestRuleNodeBindingAndProtocol(t *testing.T) {
	a, _ := fixture(t)
	row := M{"enabled": true, "action": "proxy", "node_id": "n2", "type": "any", "port": "53", "network": "tcp,udp"}
	cfg := M{"custom_rules": []any{row}, "_dns_node_ports": M{"n2": 16105}}
	for _, tc := range []struct {
		nodes map[string]bool
		want  string
	}{{map[string]bool{"n2": true}, "out-n2"}, {nil, "out-block"}} {
		got := obj(renderEngineRules(arr(cfg["custom_rules"]), "n1", tc.nodes)[0])
		if got["outboundTag"] != tc.want || got["domain"] != nil {
			t.Fatalf("bad route: %v", got)
		}
	}
	if got, _ := a.lanDNSDecision(cfg, "example.com", "", "udp"); got != "proxy-node:16105" {
		t.Fatal(got)
	}
	delete(cfg, "_dns_node_ports")
	if got, _ := a.lanDNSDecision(cfg, "example.com", "", "udp"); got != "block" {
		t.Fatal(got)
	}
	row["protocol"] = "bittorrent"
	row["port"] = ""
	if err := validateCustomRules(cfg); err != nil {
		t.Fatal(err)
	}
	if got := obj(renderEngineRules(arr(cfg["custom_rules"]), "n1", map[string]bool{"n2": true})[0]); len(got["protocol"].([]string)) != 1 {
		t.Fatal(got)
	}
}
