package gateway

import (
	"net"
	"net/url"
	"strings"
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

func TestWireGuardLocalInputRequiresAssignedAddressAndUpdatesTopology(t *testing.T) {
	a, _ := fixture(t)
	m := &ConnectionMonitor{app: a}
	s := &a.proxyObservations
	local := M{"id": "in", "module": "wireguard", "interface": "wg0", "protocol": "tcp", "source": "10.0.0.2:4132", "destination": "192.0.2.1:18443", "_tunnel_ingress": true}
	rows := []M{local}
	q := url.Values{"scope": {"system"}, "f_flow_class": {"访问本机"}}
	attr := &warpAttributionContext{hostLocalIPs: parseIPAddrJSON(`[{"ifname":"lan0","addr_info":[{"local":"192.0.2.1","broadcast":"192.0.2.255"}]}]`)}
	collect := func() {
		m.confirmWireGuardInputs(t.Context(), rows, attr)
		a.observeProxyConnections(rows, nil)
	}
	collect()
	initial := s.snapshot()[0]
	if s.view(q)["total"] != 0 {
		t.Fatal("address alone classified as local")
	}
	local["_tunnel_input"] = true
	for _, tc := range []struct{ dst, conflict string }{
		{"192.0.2.255:138", ""}, {"[ff02::1]:53", ""}, {"198.51.100.1:443", ""},
		{"192.0.2.1:22", "_tunnel_forwarded"}, {"192.0.2.1:80", "_tunnel_egress"},
	} {
		r := clone(local)
		r["id"], r["destination"] = tc.dst, tc.dst
		if tc.conflict != "" {
			r[tc.conflict] = true
		}
		rows = append(rows, r)
	}
	collect()
	view := s.view(q)
	items := view["items"].([]proxyObservation)
	if len(items) != 1 || items[0].ID != initial.ID || items[0].Time != initial.Time || len(s.snapshot()) != len(rows) {
		t.Fatal(items)
	}
	got := s.detail(initial.ID)
	if got.FlowClass != "访问本机" || got.Exit != "无" || got.ExitExpected || got.Outbound != "本机服务" || got.Entry != "WireGuard / wg0" || got.Rule != "访问本机" {
		t.Fatal(got)
	}
	edges := view["edges"].([]*dnsTopologyEdge)
	found := false
	for _, e := range edges {
		if e.Expected {
			t.Fatal("inferred link for a confirmed local path", e)
		}
		found = found || e.To == "exit:无"
	}
	if !found {
		t.Fatal("missing local exit node")
	}
}

func TestWireGuardSystemServiceScopeAndEvidence(t *testing.T) {
	a, _ := fixture(t)
	m := &ConnectionMonitor{app: a}
	s := &a.proxyObservations
	attr := &warpAttributionContext{hostBroadcasts: make(interfaceBroadcasts)}
	attr.hostLocalIPs = parseLinkAddresses(`[{"ifname":"wg-home","addr_info":[{"local":"10.24.255.1","prefixlen":24}]}]`, attr.hostBroadcasts)
	row := M{"id": "nbns", "module": "wireguard", "interface": "wg-home", "source": "10.24.255.2:137", "destination": "10.24.255.255:137", "protocol": "udp", "_tunnel_ingress": true}
	collect := func() {
		rows := []M{row}
		m.confirmWireGuardInputs(t.Context(), rows, attr)
		a.observeProxyConnections(rows, nil)
	}
	collect()
	first := s.snapshot()[0]
	if first.FlowClass != systemService || first.Exit != "未确认" || first.RuleStatus != "not_applicable" {
		t.Fatal(first)
	}
	row["_tunnel_input"] = true
	collect()
	q := url.Values{"scope": {"system"}, "domain_state": {"service"}}
	if err := validateObservationQuery(q, proxyObservationFields); err != nil {
		t.Fatal(err)
	}
	view := s.view(q)
	items := view["items"].([]proxyObservation)
	if len(items) != 1 || items[0].ID != first.ID || items[0].Time != first.Time {
		t.Fatal(items)
	}
	d := s.detail(first.ID)
	if d.Rule != "NBNS 名称服务" || d.Decision != d.Rule || d.DecisionTone != "neutral" || d.Outbound != "局域网广播" || d.Exit != "无" || d.RuleID != "" || !strings.Contains(d.Basis, "推断") {
		t.Fatal(d)
	}
	if s.view(nil)["total"] != 0 || s.view(url.Values{"scope": {"all"}, "domain_state": {"rule_missing"}})["total"] != 0 {
		t.Fatal("system traffic leaked into business or missing filters")
	}
	quality := proxyQuality(s.snapshot())
	if quality.Total != 1 || quality.Business != 0 || quality.RuleMissing != 0 || quality.Eligible != 0 || quality.ExitEligible != 0 {
		t.Fatal(quality)
	}
	if v := s.view(url.Values{"scope": {"all"}, "node": {items[0].RuleNode}}); v["total"] != 1 || items[0].RuleNode != "rule:|NBNS 名称服务" {
		t.Fatal(v)
	}

	// A later FORWARD observation outranks even a local multicast copy.
	row["_tunnel_forwarded"] = true
	collect()
	if updated := s.detail(first.ID); updated.FlowClass != "客户端转发" || updated.RuleStatus != "missing" || s.view(q)["total"] != 0 || s.view(nil)["total"] != 1 {
		t.Fatal(updated)
	}
}

func TestWireGuardServiceBoundaries(t *testing.T) {
	m := &ConnectionMonitor{}
	attr := &warpAttributionContext{hostBroadcasts: make(interfaceBroadcasts)}
	attr.hostLocalIPs = parseLinkAddresses(`[{"ifname":"wg0","addr_info":[{"local":"10.0.0.1","prefixlen":25}]},{"ifname":"wg1","addr_info":[{"local":"10.0.0.1","prefixlen":23}]},{"ifname":"wg2","addr_info":[{"local":"10.0.0.2","prefixlen":31}]}]`, attr.hostBroadcasts)
	row := M{"module": "wireguard", "interface": "wg0", "source": "10.0.1.2:137", "destination": "10.0.0.127:137", "protocol": "udp", "_tunnel_ingress": true}
	m.confirmWireGuardInputs(t.Context(), []M{row}, attr)
	if yes(row["_wg_broadcast"]) {
		t.Fatal("source outside ingress subnet")
	}
	row["source"] = "10.0.0.2:137"
	m.confirmWireGuardInputs(t.Context(), []M{row}, attr)
	if !yes(row["_wg_broadcast"]) {
		t.Fatal("expected directed broadcast")
	}
	m.confirmWireGuardInputs(t.Context(), []M{row}, &warpAttributionContext{})
	if yes(row["_wg_broadcast"]) {
		t.Fatal("reused a previous address snapshot")
	}
	for _, tc := range []struct{ dev, dst, proto, flag, want string }{
		{"wg0", "10.0.0.127:137", "udp", "", "NBNS 名称服务"},
		{"wg0", "10.0.0.127:138", "udp", "", "NetBIOS 数据报"},
		{"wg0", "255.255.255.255:137", "udp", "", "NBNS 名称服务"},
		{"wg0", "224.0.0.251:5353", "udp", "", "mDNS 名称解析"},
		{"wg0", "[ff02::1:3]:5355", "udp", "", "LLMNR 名称解析"},
		{"wg0", "239.255.255.250:1900", "udp", "", "SSDP 设备发现"},
		{"wg0", "10.0.0.127:137", "tcp", "", ""},
		{"wg0", "10.0.0.127:443", "udp", "", ""},
		{"wg0", "10.0.0.126:137", "udp", "", ""},
		{"wg1", "10.0.0.127:137", "udp", "", ""},
		{"wg1", "10.0.0.255:137", "udp", "", ""},
		{"wg2", "10.0.0.3:137", "udp", "", ""},
		{"wg0", "10.0.0.127:137", "udp", "_tunnel_forwarded", ""},
		{"wg0", "10.0.0.127:137", "udp", "_tunnel_egress", ""},
		{"wg0", "10.0.0.127:137", "udp", "_wg_conflict", ""},
		{"wg0", "192.0.2.1:5353", "udp", "", ""},
	} {
		r := M{"module": "wireguard", "interface": tc.dev, "source": "10.0.0.2:137", "destination": tc.dst, "protocol": tc.proto, "_tunnel_ingress": true}
		if tc.flag != "" {
			r[tc.flag] = true
		}
		m.confirmWireGuardInputs(t.Context(), []M{r}, attr)
		obs := proxyObservation{Protocol: tc.proto, Destination: tc.dst, Rule: "未采集"}
		classifyWireGuard(&obs, r, tc.dev)
		normalizeProxyObservationStatuses(&obs)
		if (tc.want != "") != (obs.FlowClass == systemService) || (tc.want != "" && obs.Decision != tc.want) || (tc.want == "" && obs.RuleStatus != "missing") {
			t.Fatalf("%+v: %+v", tc, obs)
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
	if s.view(q)["total"] != 0 || s.detail(before.ID).FlowClass != "后台通信" {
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

func TestWireGuardMeasuredLANAndSNAT(t *testing.T) {
	target := businessTarget{"wireguard", "", "wg0"}
	targets := []businessTarget{target}
	exit := func(dev string) M {
		v := meterFixture(target, "ip", "tcp", "lanexit", 0)
		tuple := obj(obj(obj(arr(obj(v["set"])["elem"])[0])["elem"])["val"])
		tuple["concat"] = append(arr(tuple["concat"]), dev)
		return v
	}
	items := []M{meterFixture(target, "ip", "tcp", "down", 80), meterFixture(target, "ip", "tcp", "forwarded", 0)}
	rows, err := parseBusinessMeterItems(append(items, exit("lan5")), targets, now())
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	r := rows[0]
	topo := Topology{Interface: "lan5", LAN: "198.51.100.0/24"}
	nets := []net.Addr{&net.IPNet{IP: net.ParseIP("198.51.100.1"), Mask: net.CIDRMask(24, 32)}}
	ct := "tcp ESTABLISHED src=192.0.2.2 dst=198.51.100.5 sport=12345 dport=443 src=198.51.100.5 dst=198.51.100.1 sport=443 dport=4242 id=45"
	track := businessStates(ct)[flowKey(r)]
	if track.conflict || track.snat != "198.51.100.1:4242" {
		t.Fatal(track)
	}
	if !businessStates(strings.Replace(ct, "src=198.51.100.5", "src=198.51.100.4", 1))[flowKey(r)].conflict || !businessStates(ct + "\n" + ct)[flowKey(r)].conflict {
		t.Fatal("DNAT/zone conflict accepted")
	}
	a, _ := fixture(t)
	a.observeProxyConnections(rows, nil)
	before := a.proxyObservations.snapshot()[0]
	r["_wg_lan"] = wireGuardLAN(r, topo, nets)
	r["_wg_snat"] = track.snat
	a.observeProxyConnections(rows, nil)
	got := a.proxyObservations.snapshot()
	if len(got) != 1 || got[0].ID != before.ID || got[0].Exit != "lan5" || got[0].Outbound != "直连" || got[0].TranslatedSource != track.snat || got[0].Decision != "局域网直连" || got[0].DecisionTone != "direct" || got[0].ExitExpected {
		t.Fatal(got)
	}
	for k, v := range (M{"_wg_exit": "ppp0", "_wg_conflict": true, "_tunnel_input": true, "_tunnel_egress": true, "destination": "203.0.113.1:443", "_tunnel_forwarded": false}) {
		alt := clone(r)
		alt[k] = v
		if wireGuardLAN(alt, topo, nets) {
			t.Fatal(k)
		}
	}
	rows, err = parseBusinessMeterItems(append(items, exit("lan5"), exit("lan6")), targets, now())
	if err != nil || wireGuardLAN(rows[0], topo, nets) || num(rows[0]["download"]) != 80 {
		t.Fatal("ambiguous exit damaged counters", rows, err)
	}
}
func TestProbeDNSUsesSocketTimeAndProtocol(t *testing.T) {
	a, _ := fixture(t)
	stamp := now()
	r := M{"module": "warp", "interface": "CloudflareWARP", "protocol": "udp", "source": "172.16.0.2:43500", "destination": "1.1.1.1:53", "last_packet": stamp, "_tunnel_local": true, "id": "dns"}
	evidence := clone(r)
	evidence["at"], evidence["kind"] = stamp-0.5, "域名解析"
	a.probeFlows.take(M{"_probe_flows": []any{evidence}}, stamp)
	other, wrong, ntp := clone(r), clone(r), clone(r)
	other["source"], other["id"] = "172.16.0.2:43501", "other"
	wrong["protocol"], wrong["id"] = "tcp", "tcp"
	ntp["destination"], ntp["id"] = "198.51.100.1:123", "ntp"
	rows := []M{r, other, wrong, ntp}
	a.probeFlows.annotate(rows, stamp)
	a.observeProxyConnections(rows, nil)
	if !yes(r["system_probe"]) || yes(other["system_probe"]) || yes(wrong["system_probe"]) {
		t.Fatal(rows)
	}
	s := &a.proxyObservations
	if s.view(url.Values{})["total"] != 0 {
		t.Fatal("system flows leaked")
	}
	v := s.view(url.Values{"scope": {"system"}})
	if v["total"] != 4 || obj(v["quality"])["eligible"] != 0 {
		t.Fatal(v)
	}
	labels := map[string]int{}
	for _, n := range v["nodes"].([]*dnsTopologyNode) {
		if n.Kind == "rule" {
			labels[n.Label] = n.Count
		}
	}
	if labels["域名解析"] != 1 || labels["时间同步"] != 1 || labels["后台通信"] != 2 {
		t.Fatal(labels)
	}
	reused := clone(r)
	delete(reused, "system_probe")
	reused["last_packet"] = stamp + 3
	a.probeFlows.annotate([]M{reused}, stamp+3)
	if yes(reused["system_probe"]) {
		t.Fatal("stale marker reused")
	}
}
func TestProxyScopeQualityAndExitEvidence(t *testing.T) {
	s := &proxyObservationStore{}
	for _, r := range []proxyObservation{
		{FlowClass: "访问本机", Rule: "不适用", Entry: "WireGuard", Exit: "无"},
		{FlowClass: "局域网转发", Entry: "WireGuard", Exit: "lan0", Outbound: "直连"},
		{FlowClass: "客户端转发", Entry: "WireGuard", Exit: "未确认", Outbound: "未确认", Rule: "未采集"},
		{FlowClass: "Xray 接管", Entry: "Xray / tun", Exit: "CloudflareWARP（配置绑定）", ExitExpected: true, Outbound: "WARP", Rule: "P5 · 测试 · 第 3 条", RuleID: "P5"},
		{FlowClass: "延迟检测", Entry: "FoXray / 检测", Exit: "CloudflareWARP", Outbound: "WARP", Rule: "不适用"},
	} {
		r.Time = now()
		s.addLocked(r, time.Now())
	}
	q := obj(s.view(url.Values{"page_size": {"1"}})["quality"])
	if q["business"] != 3 || q["eligible"] != 2 || q["rule_confirmed"] != 1 || q["entry_confirmed"] != 3 || q["exit_eligible"] != 3 || q["exit_confirmed"] != 1 {
		t.Fatal(q)
	}
	v := s.view(url.Values{"scope": {"all"}, "node": {"exit:CloudflareWARP"}})
	if v["total"] != 2 || obj(v["quality"])["system"] != 1 {
		t.Fatal(v)
	}
	for _, n := range v["nodes"].([]*dnsTopologyNode) {
		if n.Kind == "exit" && (n.Measured != 1 || n.Configured != 1) {
			t.Fatal(n)
		}
	}
	if s.view(url.Values{"f_rule": {"局域网直连"}})["total"] != 1 || s.view(url.Values{"scope": {"system"}})["total"] != 2 || s.view(url.Values{})["total"] != 3 {
		t.Fatal("scope cache mismatch")
	}
	for _, test := range []struct {
		scope string
		want  int
	}{{"business", 0}, {"system", 1}, {"all", 1}} {
		local := s.view(url.Values{"scope": {test.scope}, "domain_state": {"local"}, "f_flow_class": {"访问本机"}})
		if local["total"] != test.want || obj(local["quality"])["business"] != 0 || obj(local["quality"])["system"] != test.want {
			t.Fatal("local scope mismatch", test.scope, local)
		}
	}
	if validateObservationQuery(url.Values{"scope": {"invalid"}}, proxyObservationFields) == nil {
		t.Fatal("scope not validated")
	}
}

func TestTopologyIgnoresIdlePreRestartMeters(t *testing.T) {
	a, _ := fixture(t)
	r := M{"id": "old", "module": "wireguard", "last_packet": now() - 80}
	a.observeProxyConnections([]M{r}, nil)
	if len(a.proxyObservations.snapshot()) != 0 {
		t.Fatal("idle meter replayed")
	}
	r["last_packet"], r["_tunnel_forwarded"] = now(), true
	a.observeProxyConnections([]M{r}, nil)
	if got := a.proxyObservations.snapshot(); len(got) != 1 || got[0].FlowClass != "客户端转发" {
		t.Fatal(got)
	}
}
