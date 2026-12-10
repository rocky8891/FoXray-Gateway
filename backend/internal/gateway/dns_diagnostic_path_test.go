package gateway

import (
	"context"
	"encoding/binary"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDNSDiagnosticTraceRequiresSocketNetworkAndQuestion(t *testing.T) {
	a, _ := fixture(t)
	trace := &dnsDiagnosticTrace{success: -1}
	a.registerDNSProbe("udp", "192.0.2.1:30001", "www.google.com", trace)
	for _, test := range []struct {
		network, source, query string
		match                  bool
	}{
		{"udp", "192.0.2.1:30001", "www.google.com", true},
		{"udp", "192.0.2.1:30002", "www.google.com", false},
		{"tcp", "192.0.2.1:30001", "www.google.com", false},
		{"udp", "192.0.2.1:30001", "other.example", false},
	} {
		ctx := a.dnsProbeContext(a.ctx, test.network, test.source, testDNSQuery(test.query, 1))
		if (ctx.Value(dnsDiagnosticTraceKey{}) == trace) != test.match {
			t.Fatal("unrelated query linked", test)
		}
	}
	a.removeDNSProbe(trace)
	if len(a.dnsProbes) != 0 {
		t.Fatal("probe not removed")
	}
}

func TestDNSDiagnosticPathUsesActualUpstreamAndCoreEvent(t *testing.T) {
	a, _ := fixture(t)
	writeJSON(filepath.Join(a.base, "engine.json"), M{"outbounds": []any{M{"tag": "out-n1", "protocol": "freedom", "settings": M{}, "streamSettings": M{"sockopt": M{"interface": "eth0"}}}}})
	a.native = M{"nodes": []any{M{"id": "n1", "name": "Test node"}}}
	started := time.Now()
	flow := M{"network": "tcp", "source": "127.0.0.1:30001", "target": "8.8.8.8:53", "action": "proxy"}
	a.routes.expectProbe("tcp", str(flow["source"]), str(flow["target"]))
	a.routes.record(routeEvent{Timestamp: time.Now().Unix(), Inbound: "smartdns-proxy", Outbound: "out-n1", Source: str(flow["source"]), Original: "tcp:8.8.8.8:53", Network: "tcp"})
	trace := &dnsDiagnosticTrace{stages: []string{"FoXray 智能 DNS 解析器 :1053"}, flows: []any{flow}, success: 0, attempts: []any{M{"target": "1.0.0.1:53", "action": "proxy"}, M{"target": "8.8.8.8:53", "action": "proxy"}}}
	r := M{"dns_server": "1.1.1.1:53"}
	dnsTraceResult(r, trace)
	a.enrichDNSDiagnosticPath(a.ctx, M{"mode": "system", "server": "1.1.1.1", "domain": "www.google.com"}, r, started)
	if r["dns_actual_upstream"] != "8.8.8.8:53" || !yes(r["fallback_used"]) || !strings.Contains(str(r["dns_observed_path"]), "Test node") || obj(r["actual_node"])["outbound_tag"] != "out-n1" || r["dns_configured_interface"] != "eth0" || r["dns_actual_interface"] != nil {
		t.Fatal("requested target or configured interface mistaken for observed", r)
	}
}

func TestDNSDiagnosticUnknownDoesNotUseSelectedNodeOrTarget(t *testing.T) {
	a, _ := fixture(t)
	a.active = "selected-but-unobserved"
	ctx, cancel := context.WithCancel(a.ctx)
	cancel()
	r := M{"dns_server": "1.1.1.1:53", "probe_connections": []any{M{"network": "udp", "source": "192.0.2.1:30001", "target": "1.1.1.1:53"}}, "dns_response_verified": true}
	a.enrichDNSDiagnosticPath(ctx, M{"mode": "system", "server": "1.1.1.1", "domain": "www.google.com"}, r, time.Now())
	if r["dns_actual_upstream"] != nil || r["actual_node"] != nil || strings.Contains(str(r["dns_observed_path"]), a.active) || r["dns_path_status"] != "partial" {
		t.Fatal("unknown path fabricated", r)
	}
}

func TestDNSDiagnosticPacketRejectsOtherQuestionsRepliesAndFragments(t *testing.T) {
	query := testDNSQuery("www.google.com", 1)
	packet := make([]byte, 28+len(query))
	packet[0] = 0x45
	packet[9] = 17
	binary.BigEndian.PutUint16(packet[2:4], uint16(len(packet)))
	copy(packet[12:16], []byte{192, 0, 2, 1})
	copy(packet[16:20], []byte{1, 1, 1, 1})
	binary.BigEndian.PutUint16(packet[20:22], 30001)
	binary.BigEndian.PutUint16(packet[22:24], 53)
	binary.BigEndian.PutUint16(packet[24:26], uint16(8+len(query)))
	copy(packet[28:], query)
	if row := dnsDiagnosticPacket(packet, "www.google.com"); row == nil || row["source"] != "192.0.2.1:30001" || row["target"] != "1.1.1.1:53" {
		t.Fatal("query not matched", row)
	}
	if dnsDiagnosticPacket(packet, "other.example") != nil {
		t.Fatal("other query matched")
	}
	packet[30] |= 0x80
	if dnsDiagnosticPacket(packet, "www.google.com") != nil {
		t.Fatal("reply matched")
	}
	packet[30] &= 0x7f
	packet[6] = 0x20
	if dnsDiagnosticPacket(packet, "www.google.com") != nil {
		t.Fatal("fragment matched")
	}
}

func TestDNSDiagnosticWARPResolverDoesNotInventInterfaceObservation(t *testing.T) {
	a, _ := fixture(t)
	trace := &dnsDiagnosticTrace{stages: []string{"FoXray WARP DNS 解析器"}, flows: []any{M{"network": "udp", "source": "192.0.2.1:30001", "target": "1.0.0.1:53", "action": "warp"}}, success: 0}
	r := M{"dns_server": "1.1.1.1:53"}
	dnsTraceResult(r, trace)
	ctx, cancel := context.WithCancel(a.ctx)
	cancel()
	a.enrichDNSDiagnosticPath(ctx, M{"mode": "policy-lan", "server": "1.1.1.1", "domain": "www.google.com"}, r, time.Now())
	if r["dns_actual_upstream"] != "1.0.0.1:53" || r["dns_actual_interface"] != nil || !strings.Contains(str(r["dns_observed_path"]), "WARP") || !strings.Contains(str(r["dns_routing_mode"]), "模拟") {
		t.Fatal("WARP path or simulated scope misrepresented", r)
	}
}
