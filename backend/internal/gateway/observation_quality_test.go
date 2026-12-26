package gateway

import (
	"net/url"
	"testing"
	"time"
)

func TestObservationQualityAndUnifiedStatuses(t *testing.T) {
	a, _ := fixture(t)
	s := &a.proxyObservations
	s.mu.Lock()
	s.addLocked(proxyObservation{Time: now(), Source: "192.0.2.1:40001", Destination: "198.51.100.1:443", Domain: "example.org", DomainBasis: "TLS SNI", Entry: "Xray / tun", Rule: "P1", RuleID: "P1", RuleSnapshot: &proxyRuleSnapshot{Name: "P1"}, Outbound: "直连", Exit: "eth0", evidence: proofFinal, Result: "selected"}, time.Now())
	s.addLocked(proxyObservation{Time: now(), Source: "192.0.2.1:40002", Destination: "198.51.100.2:443", Domain: "example.net", DomainBasis: "DNS 推断", Entry: "Xray / tun", Rule: "未采集", Outbound: "WARP", Exit: "未确认", Result: "observed"}, time.Now())
	s.addLocked(proxyObservation{Time: now(), Source: "192.0.2.1:40003", Destination: "192.0.2.1:18443", FlowClass: "访问本机", Rule: "不适用", Outbound: "本机服务", Exit: "无", Result: "observed"}, time.Now())
	s.mu.Unlock()
	v := s.view(url.Values{})
	q := obj(v["quality"])
	if q["total"] != 3 || q["eligible"] != 2 || q["domain_core"] != 1 || q["domain_dns"] != 1 || q["rule_confirmed"] != 1 || q["rule_not_applicable"] != 0 {
		t.Fatalf("unexpected quality: %+v", q)
	}
	rows := v["items"].([]proxyObservation)
	if rows[0].RuleStatus == "" || rows[1].DomainStatus != "dns_inferred" || rows[2].AssociationStatus != "not_applicable" {
		t.Fatalf("unified status missing: %+v", rows)
	}
	nodes := v["nodes"].([]*dnsTopologyNode)
	for _, n := range nodes {
		if n.Kind == "source" && n.Label != "192.0.2.1" {
			t.Fatalf("source port leaked into topology: %+v", n)
		}
	}
}

func TestObservationQualityExcludesDiagnosticsAndNonBusinessRows(t *testing.T) {
	a, _ := fixture(t)
	s := &a.dnsObservations
	s.add(&dnsQueryObservation{Domain: "business.example", Result: "NOERROR", Rule: "P1", RuleID: "P1"}, time.Now())
	s.add(&dnsQueryObservation{Domain: "diagnostic.example", Result: "NOERROR", Diagnostic: true, Rule: "P1", RuleID: "P1"}, time.Now())
	q := obj(s.view(url.Values{})["quality"])
	if q["total"] != 1 || q["diagnostics"] != 1 || q["eligible"] != 1 {
		t.Fatalf("diagnostic row leaked into business quality: %+v", q)
	}
}

func TestObservationWindowGrowsOnDemand(t *testing.T) {
	s := observationWindow[proxyObservation]{policy: topologyLane{enabled: true, refresh: 5, minutes: 1, capacity: 10000}}
	at := time.Now()
	for i := 0; i < 300; i++ {
		s.pushLocked(proxyObservation{Time: float64(at.Unix())}, at)
	}
	if s.count != 300 || len(s.rows) >= 10000 {
		t.Fatalf("window allocated maximum eagerly: count=%d cap=%d", s.count, len(s.rows))
	}
}

func TestObservationWindowTracksEvictionAndDrop(t *testing.T) {
	s := observationWindow[proxyObservation]{policy: topologyLane{enabled: true, refresh: 5, minutes: 1, capacity: 2}}
	at := time.Now()
	s.pushLocked(proxyObservation{Time: float64(at.Unix()), Source: "a"}, at)
	s.pushLocked(proxyObservation{Time: float64(at.Unix()), Source: "b"}, at)
	s.pushLocked(proxyObservation{Time: float64(at.Unix()), Source: "c"}, at)
	s.pushLocked(proxyObservation{Time: float64(at.Add(-2 * time.Minute).Unix()), Source: "old"}, at)
	_, result, _ := s.prepare(url.Values{})
	if result.evicted != 1 || result.dropped != 1 {
		t.Fatalf("unexpected window counters: evicted=%d dropped=%d", result.evicted, result.dropped)
	}
}
