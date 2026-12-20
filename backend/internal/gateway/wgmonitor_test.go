package gateway

import (
	"encoding/base64"
	"errors"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestWGMonitorOnlyRecordsLiveTargetsAndResumes(t *testing.T) {
	a, runner := fixture(t)
	policy := a.wgMonitorPolicy()
	policy["enabled"] = true
	policy["peer_targets"] = M{
		"wg-a|live":     M{"enabled": true, "target": "192.0.2.2"},
		"wg-a|paused":   M{"enabled": false, "target": "192.0.2.3"},
		"wg-a|disabled": M{"enabled": true, "target": "192.0.2.4"},
	}
	a.settings["wireguard_monitor"] = policy
	read := func(name string) (*WGProfile, error) {
		return &WGProfile{Name: name, Peers: []WGPeer{
			{PublicKey: "live", AllowedIPs: []string{"192.0.2.2/32"}},
			{PublicKey: "paused", AllowedIPs: []string{"192.0.2.3/32"}},
			{PublicKey: "disabled", AllowedIPs: []string{"192.0.2.4/32"}, Disabled: true},
		}}, nil
	}
	runner.responses = map[string]string{
		"wg show interfaces":           "wg-ab",
		"wg show wg-a allowed-ips":     "live 192.0.2.2/32",
		"ip -j -4 route get 192.0.2.2": `[{"dev":"wg-a"}]`,
	}
	check := func(want int) {
		t.Helper()
		var n int
		if err := a.histdb.QueryRow("SELECT count(*) FROM icmp_samples").Scan(&n); err != nil || n != want {
			t.Fatalf("expected %d ICMP samples, got %d: %v", want, n, err)
		}
	}
	a.collectWGPeerICMP(policy, read)
	check(0)
	if len(runner.calls) != 1 {
		t.Fatal("stopped interface probed")
	}
	runner.responses["wg show interfaces"] = "wg-ab wg-a"
	a.collectWGPeerICMP(policy, read)
	check(1)
	var id string
	var ms float64
	if err := a.histdb.QueryRow("SELECT node,latency FROM icmp_samples").Scan(&id, &ms); err != nil || id != "wg:wg-a|live|192.0.2.2|icmp" || ms >= 0 {
		t.Fatalf("unreachable peer lost: %s, %v, %v", id, ms, err)
	}
	for _, call := range runner.calls {
		if call[0] == "ping" && strings.HasSuffix(strings.Join(call, " "), " 192.0.2.2") {
			return
		}
	}
	t.Fatal("probe did not resume without a handshake")
}

func TestWGMonitorAutoTargetsSavePartialResults(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	good := M{"enabled": true, "mode": "auto", "recognition_error": "old error"}
	bad := M{"enabled": true, "mode": "auto", "target": "192.0.2.9"}
	targets := M{"wg-good|" + key: good, "wg-bad|" + key: bad}
	err := resolveWGMonitorTargets(targets, func(name, _ string, _ M) (netip.Addr, error) {
		if name == "wg-bad" {
			return netip.Addr{}, errors.New("no unique candidate")
		}
		return netip.MustParseAddr("192.0.2.1"), nil
	})
	if err != nil || good["target"] != "192.0.2.1" || good["recognition_error"] != nil ||
		bad["target"] != "" || bad["recognition_error"] != "no unique candidate" {
		t.Fatalf("unexpected resolution: %v, %v", targets, err)
	}
}

func TestWGMonitorDisabledByDefaultAndStrictInputs(t *testing.T) {
	a, r := fixture(t)
	if yes(a.wgMonitorPolicy()["enabled"]) {
		t.Fatal("default probe enabled")
	}
	p := M{"enabled": false, "interval": 60, "count": 3, "size": 56, "timeout": 2, "targets": M{"wg-home": "10.24.255.2"}}
	if err := a.saveWGMonitor(p); err != nil {
		t.Fatal(err)
	}
	if len(r.calls) != 0 {
		t.Fatal("policy changed routes")
	}
	p["targets"] = M{"wg-home": "127.0.0.1"}
	if a.saveWGMonitor(p) == nil {
		t.Fatal("loopback target accepted")
	}
}

func TestWGCandidatesAreSpecificPeerHosts(t *testing.T) {
	got := wgProbeCandidates([]string{"10.24.255.1/32", "10.24.255.2/32", "10.0.0.0/24", "0.0.0.0/0", "::/0"}, []string{"10.24.255.1/24"})
	if len(got) != 1 || got[0] != "10.24.255.2" {
		t.Fatal(got)
	}
}

func TestWGMonitorSettingsAudit(t *testing.T) {
	for _, status := range []string{"success", "partial", "error"} {
		t.Run(status, func(t *testing.T) {
			a, _ := fixture(t)
			a.components["wireguard"] = true
			policy := M{"enabled": true, "interval": 30, "count": 3, "size": 56, "timeout": 2}
			if status == "partial" {
				key := base64.StdEncoding.EncodeToString(make([]byte, 32))
				policy["peer_targets"] = M{"test-icmp-audit|" + key: M{"enabled": true, "mode": "auto"}}
			}
			if status == "error" {
				policy["interval"] = 1
			}
			r := httptest.NewRequest("POST", "/api/wireguard/monitor-policy", nil)
			r.Header.Set("X-Foxray-UI-Action", testUIAction)
			if _, err := a.postAPI(r, policy); (err != nil) != (status == "error") {
				t.Fatalf("unexpected save error: %v", err)
			}
			items := a.operations("", "")["items"].([]M)
			if len(items) != 1 || items[0]["action"] != "monitor.wireguard.icmp.policy" || items[0]["status"] != status {
				t.Fatalf("unexpected operations: %v", items)
			}
			details := obj(items[0]["details"])
			if details["ui_action"] != testUIAction || (status == "partial" && num(details["failed_peers"]) != 1) {
				t.Fatalf("unexpected audit details: %v", details)
			}
		})
	}
}
