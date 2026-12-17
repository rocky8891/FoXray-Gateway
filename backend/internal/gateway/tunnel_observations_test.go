package gateway

import (
	"net/url"
	"testing"
	"time"
)

func TestWireGuardDirectionAndForwarding(t *testing.T) {
	for _, tc := range []struct{ role, entry, exit, kind string }{
		{"", "未确认", "未确认", "待确认"},
		{"ingress", "WireGuard / wg0", "未确认", "隧道入站"},
		{"forwarded", "WireGuard / wg0", "未确认", "客户端转发"},
		{"egress", "未确认", "wg0", "隧道出站"},
	} {
		a, _ := fixture(t)
		target := businessTarget{"wireguard", "", "wg0"}
		items := []M{meterFixture(target, "ip", "tcp", "up", 20), meterFixture(target, "ip", "tcp", "down", 40)}
		if tc.role != "" {
			items = append(items, meterFixture(target, "ip", "tcp", tc.role, 0))
		}
		rows, err := parseBusinessMeterItems(items, []businessTarget{target}, now())
		if err != nil || len(rows) != 1 || num(rows[0]["upload"]) != 20 || num(rows[0]["download"]) != 40 {
			t.Fatal(rows, err)
		}
		a.observeProxyConnections(rows, nil)
		v := a.proxyObservations.view(url.Values{"f_flow_class": {tc.kind}})
		got := v["items"].([]proxyObservation)
		if len(got) != 1 || got[0].Entry != tc.entry || got[0].Exit != tc.exit || got[0].RuleID != "" {
			t.Fatal(got)
		}
		if tc.role != "egress" && got[0].Outbound == "WireGuard" {
			t.Fatal("reply counted as egress")
		}
	}
}
func TestWarpDelayedProofAndReuse(t *testing.T) {
	a, _ := fixture(t)
	s := &a.proxyObservations
	row := M{"id": "x", "_ct": "/1", "module": "warp", "interface": "CloudflareWARP", "protocol": "tcp", "source": "192.0.2.2:13000", "destination": "198.51.100.5:443", "last_packet": now()}
	collect := func() { a.observeProxyConnections([]M{row}, nil) }
	collect()
	before := s.snapshot()[0]
	q := url.Values{"f_flow_class": {"待确认"}}
	if s.view(q)["total"] != 1 {
		t.Fatal("missing unknown row")
	}
	row["_tunnel_local"] = true
	collect()
	if s.view(q)["total"] != 0 || s.detail(before.ID).FlowClass != "隧道自身" {
		t.Fatal("stale cache")
	}
	row["system_probe"] = true
	collect()
	if got := s.snapshot(); len(got) != 1 || got[0].ID != before.ID || got[0].Time != before.Time || got[0].FlowClass != "系统检测" {
		t.Fatal(got)
	}
	delete(row, "system_probe")
	delete(row, "_tunnel_local")
	row["_ct"] = "/2"
	collect()
	if len(s.snapshot()) != 2 {
		t.Fatal("new conntrack lifetime suppressed")
	}
	s.recordWarpDNSFlow("tcp", str(row["source"]), str(row["destination"]), now())
	collect()
	if len(s.snapshot()) != 1 || s.snapshot()[0].FlowClass != "系统检测" {
		t.Fatal("late DNS record not excluded")
	}
}
func TestWarpLateSocketMergesExistingCoreOnce(t *testing.T) {
	for _, multiple := range []bool{false, true} {
		a, _ := fixture(t)
		s := &a.proxyObservations
		dst := "198.51.100.5:443"
		rows := []M{{"id": "x", "module": "warp", "interface": "CloudflareWARP", "protocol": "tcp", "source": "192.0.2.2:10000", "destination": dst, "last_packet": now()}}
		if multiple {
			r := clone(rows[0])
			r["id"] = "y"
			r["source"] = "192.0.2.2:10001"
			rows = append(rows, r)
		}
		a.observeProxyConnections(rows, nil)
		s.mu.Lock()
		s.addLocked(proxyObservation{Time: now(), Entry: "Xray / tun", OutboundTag: "out-warp", Destination: dst, Protocol: "tcp", RuleID: "test"}, time.Now())
		s.mu.Unlock()
		attr := &warpAttributionContext{xraySockets: map[string]bool{}}
		for _, r := range rows {
			attr.xraySockets[flowKey(r)] = true
		}
		for i := 0; i < 3; i++ {
			a.observeProxyConnectionsWithAttribution(rows, nil, attr)
		}
		got := s.snapshot()
		if multiple {
			if len(got) != 3 {
				t.Fatal("ambiguous source merged", got)
			}
			for _, r := range got {
				if r.linkedKernelKey != "" {
					t.Fatal("incorrect pairing")
				}
			}
		} else if len(got) != 1 || got[0].Exit != "CloudflareWARP" || got[0].RuleID != "test" {
			t.Fatal(got)
		}
	}
}
