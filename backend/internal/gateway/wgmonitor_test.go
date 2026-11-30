package gateway

import (
	"encoding/base64"
	"errors"
	"net/http/httptest"
	"net/netip"
	"testing"
)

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
