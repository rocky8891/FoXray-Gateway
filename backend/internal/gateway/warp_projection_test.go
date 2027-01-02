package gateway

import (
	"fmt"
	"net/url"
	"strconv"
	"testing"
	"time"
)

func testWarpPair(at float64, i int, dst, tag string) (proxyObservation, M) {
	rule := &proxyRuleSnapshot{ruleTag: tag, Name: tag + " · 示例", Action: "WARP", nameKey: "edit", OutboundTag: "out-warp"}
	core := proxyObservation{Time: at, Source: fmt.Sprintf("192.0.2.9:%d", 5000+i), Protocol: "tcp", Destination: dst,
		Entry: "Xray / tun", FlowClass: "Xray 接管", OutboundTag: "out-warp", Outbound: "WARP", RuleSnapshot: rule, Rule: rule.Name, RuleID: "id-" + tag, PolicyVersion: "v1", Exit: "CloudflareWARP", ExitExpected: true, Result: "selected"}
	return core, M{"module": "warp", "id": strconv.Itoa(i), "protocol": "tcp", "source": fmt.Sprintf("192.0.2.1:%d", 9000+i), "destination": dst, "interface": "CloudflareWARP", "last_packet": at + 1, "_tunnel_forwarded": true}
}

func TestWarpGroupProjection(t *testing.T) {
	a, _ := fixture(t)
	s := &a.proxyObservations
	at := now() - 8
	attr := &warpAttributionContext{warpHostIPs: map[string]bool{"192.0.2.1": true}, xraySockets: map[string]bool{}}
	var batch []M
	for j, n := range []int{6, 4, 3} {
		for i := 0; i < n; i++ {
			c, r := testWarpPair(at, len(batch), fmt.Sprintf("198.51.100.%d:443", 1+j), "P8")
			if i == 0 {
				attr.xraySockets[flowKey(r)] = true
			}
			s.addLocked(c, time.Now())
			batch = append(batch, r)
		}
	}
	for range 2 {
		a.observeProxyConnectionsWithAttribution(batch, nil, attr)
	}
	v := s.view(url.Values{"page_size": {"3"}, "page": {"2"}})
	if v["total"] != 13 || v["retained"] != 13 || len(v["items"].([]proxyObservation)) != 3 {
		t.Fatal(v["total"], v["retained"])
	}
	for _, r := range s.snapshot() {
		detail := s.detail(r.ID)
		if detail == nil || detail.AssociationStatus != "group" || detail.TranslatedSource != "" || !detail.ExitExpected || detail.Decision != "P8 · 示例" {
			t.Fatalf("false precision: %+v", detail)
		}
	}
	if v := s.view(url.Values{"q": {"192.0.2.1:"}}); v["total"] != 0 {
		t.Fatal("filter resurrected hidden sockets")
	}
	status := a.proxyObservationStatus()
	if status["warp_duplicates"] != 13 || status["warp_group"] != 13 || status["warp_exact"] != 0 {
		t.Fatal(status)
	}
	// A late different rule makes the previously projected group ambiguous.
	c, _ := testWarpPair(at, 22, "198.51.100.1:443", "P9")
	s.addLocked(c, time.Now())
	if len(s.snapshot()) != 20 {
		t.Fatal("late callback not reflected")
	}
}

func TestWarpProjectionBoundaries(t *testing.T) {
	for _, why := range []string{"policy", "name", "rule", "unbalanced", "no-ownership", "other-port", "time", "direct", "system", "missing-snapshot", "local", "dns"} {
		t.Run(why, func(t *testing.T) {
			a, _ := fixture(t)
			s := &a.proxyObservations
			at := now() - 2
			attr := &warpAttributionContext{warpHostIPs: map[string]bool{"192.0.2.1": true}}
			c, r := testWarpPair(at, 1, "198.51.100.3:443", "P8")
			d, u := testWarpPair(at, 2, c.Destination, "P8")
			batch := []M{r, u}
			want := 4
			switch why {
			case "policy":
				d.PolicyVersion = "v2"
			case "name":
				d.RuleSnapshot.nameKey = "changed"
			case "rule":
				d.RuleID = "another"
			case "unbalanced":
				batch = batch[:1]
				want = 3
			case "no-ownership":
				attr.warpHostIPs = nil
			case "other-port":
				u["destination"] = "198.51.100.3:8443"
			case "time":
				c.Time -= 30
				d.Time -= 30
			case "direct":
				attr.warpHostActive = true
			case "system":
				u["system_probe"] = true
			case "missing-snapshot":
				d.RuleSnapshot = nil
			case "local":
				u["_tunnel_forwarded"] = false
				u["_tunnel_local"] = true
			case "dns":
				s.recordWarpDNSFlow("tcp", str(u["source"]), c.Destination, at)
				want = 3
			}
			a.observeProxyConnectionsWithAttribution(batch, nil, attr)
			s.addLocked(c, time.Now())
			s.addLocked(d, time.Now())
			got := s.snapshot()
			if len(got) != want {
				t.Fatalf("%d rows, want %d", len(got), want)
			}
			for _, r := range got {
				if r.linkedKernelKey != "" || r.AssociationStatus == "group" {
					t.Fatal("unsafe match", r)
				}
			}
		})
	}
}

func TestWarpSessionMixedRulesWithoutSocket(t *testing.T) {
	a, _ := fixture(t)
	s := &a.proxyObservations
	at := time.Now().Add(-3 * time.Second)
	s.generation = uint64(at.Add(-time.Second).UnixNano())
	stamp := float64(at.Unix())
	attr := &warpAttributionContext{warpHostIPs: map[string]bool{"192.0.2.1": true}}
	var batch []M
	for i, tag := range []string{"P8", "P9"} {
		c, r := testWarpPair(stamp, i, "198.51.100.1:443", tag)
		s.addLocked(c, time.Now())
		batch = append([]M{r}, batch...)
		emitDial(s, at, i, c, r)
	}
	if s.warpSessions.received != 2 {
		t.Fatal("missing session trace")
	}
	a.observeProxyConnectionsWithAttribution(batch, nil, attr)
	rows := s.snapshot()
	if len(rows) != 2 {
		t.Fatal("wrong cardinality", len(rows))
	}
	for _, r := range rows {
		if r.TranslatedSource != "192.0.2.1:9"+r.Source[len(r.Source)-3:] || r.AssociationStatus != "confirmed" || r.warpDial == nil || r.ExitExpected {
			t.Fatal("bad pair", r)
		}
	}
	if a.proxyObservationStatus()["warp_exact"] != 2 {
		t.Fatal("counted as group")
	}
}

func emitDial(s *proxyObservationStore, at time.Time, i int, c proxyObservation, r M) {
	route := c.Destination
	if i == 0 {
		route = "video.example:443"
	}
	prefix := at.Format("2006/01/02 15:04:05.000000") + fmt.Sprintf(" [Info] [%d] ", i+1)
	for _, msg := range []string{
		"proxy/tun: processing from tcp:" + c.Source + " to tcp:" + c.Destination,
		"app/dispatcher: Hit route rule: [" + c.RuleSnapshot.ruleTag + "] so taking detour [out-warp] for [tcp:" + route + "]",
		"proxy/freedom: connection opened to tcp:" + c.Destination + ", local endpoint " + str(r["source"]) + ", remote endpoint " + c.Destination,
	} {
		s.warpSessions.consume(prefix+msg, now(), s.generation)
	}
}
func TestWarpSessionRejectsConflictAndStale(t *testing.T) {
	for _, why := range []string{"stale", "reused", "wrong-port", "wrong-source", "wrong-tag", "generation", "wrong-destination", "duplicate-callback"} {
		t.Run(why, func(t *testing.T) {
			a, _ := fixture(t)
			s := &a.proxyObservations
			at := time.Now().Add(-2 * time.Second)
			s.generation = uint64(at.Add(-time.Second).UnixNano())
			c, r := testWarpPair(float64(at.Unix()), 1, "198.51.100.1:443", "P8")
			s.addLocked(c, time.Now())
			switch why {
			case "stale":
				at = at.Add(-time.Minute)
			case "generation":
				s.generation = uint64(time.Now().UnixNano())
			case "reused":
				emitDial(s, at, 1, c, r)
			case "wrong-source":
				c.Source = "192.0.2.3:1234"
			case "wrong-tag":
				c.RuleSnapshot = &proxyRuleSnapshot{ruleTag: "P3"}
			case "wrong-destination":
				c.Destination = "198.51.100.4:443"
			case "duplicate-callback":
				s.addLocked(c, time.Now())
			}
			emitDial(s, at, 1, c, r)
			if why == "wrong-port" {
				r["source"] = "192.0.2.1:6000"
			}
			a.observeProxyConnectionsWithAttribution([]M{r}, nil, &warpAttributionContext{warpHostIPs: map[string]bool{"192.0.2.1": true}})
			for _, row := range s.snapshot() {
				if row.TranslatedSource != "" || row.linkedKernelKey != "" || why == "wrong-port" && (row.AssociationStatus == "group" || row.warpSample != nil && row.RuleSnapshot != nil) {
					t.Fatal("false precision", row)
				}
			}
		})
	}
}

func TestWarpSessionRouteOnly(t *testing.T) {
	d := warpDial{warpIngress: warpIngress{proto: "tcp", dst: "192.0.2.8:443"}}
	for _, bad := range []string{"udp:video.example:443]", "tcp:video.example:53]", "tcp:192.0.2.7:443]", "tcp:video.example:443", "tcp::443]"} {
		if d.matchesRoute(bad) {
			t.Fatal("invalid detour", bad)
		}
	}
}
