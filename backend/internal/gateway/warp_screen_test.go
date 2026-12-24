package gateway

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWarpScreenChecksPortsRecoveryAndCancellation(t *testing.T) {
	targets := []string{"162.159.198.1:443", "162.159.198.2:443", "162.159.199.1:443", "162.159.199.2:500", "[2606:4700:103::1]:443"}
	var attempts []string
	s := udpScreen{}
	got, err := s.run(t.Context(), targets, nil, "", func(target string, slow bool) bool {
		attempts = append(attempts, target)
		return target == targets[3] || target == targets[4] || slow && target == targets[0]
	}, func() bool { return false })
	if err != nil || attempts[1] != targets[3] || s.skipped != 1 || s.slowOK != 1 || !slices.Equal(got, []string{targets[0], targets[3], targets[4]}) {
		t.Fatal(err, attempts, got, s.summary())
	}
	ctx, stop := context.WithCancel(t.Context())
	_, err = s.run(ctx, targets, nil, "", func(string, bool) bool { stop(); return false }, func() bool { t.Fatal("network check on cancellation"); return false })
	if err != context.Canceled {
		t.Fatal(err)
	}
}
func TestWarpScreenOutageKeepsControl(t *testing.T) {
	s := udpScreen{}
	rows, err := s.run(t.Context(), smartUDP(""), nil, "", func(string, bool) bool { return false }, func() bool { return true })
	if err == nil || !strings.Contains(err.Error(), "保留原候选") || len(rows) != 0 || s.fast != 4 || s.slow != 0 {
		t.Fatal(err, rows, s)
	}
	checks := 0
	if warpLikelyOffline(t.Context(), func(context.Context) bool { checks++; return checks == 2 }) || checks != 2 {
		t.Fatal("transient failure classified as outage")
	}
}
func TestWarpScreenRotationAndCooldown(t *testing.T) {
	a, _ := fixture(t)
	at := time.Now().Unix()
	const current = "162.159.198.1:443"
	makePlan := func(c warpCoverage, v6 bool) warpSmartPlan {
		plan := a.planSmartUDP(nil, nil, nil, current, at, 0)
		plan.rotate(c, warpRechecks{"162.159.199.2:443": {lastTest: at, failures: 1}}, nil, at, 0, func(string) bool { return v6 })
		if len(plan.targets) > 32 || len(uniq(plan.targets)) != len(plan.targets) || plan.targets[0] != current || slices.Contains(plan.targets, "162.159.199.2:443") {
			t.Fatal(plan.targets)
		}
		return plan
	}
	if p := makePlan(nil, false); len(p.targets) <= 21 || slices.ContainsFunc(p.targets, isWarpV6) {
		t.Fatal(p.targets)
	}
	p := makePlan(nil, true)
	if !slices.ContainsFunc(p.targets, isWarpV6) {
		t.Fatal(p.targets)
	}
	c := warpCoverage{}
	for _, v := range p.targets {
		c[v] = warpVisit{Last: at}
	}
	second := makePlan(c, true)
	if c[second.targets[1]].Last != 0 {
		t.Fatal("untested address starved", second.targets)
	}
	for i := 1; i < 600; i++ {
		c[fmt.Sprintf("162.159.%d.%d:443", 197+i/250, 1+i%250)] = warpVisit{Last: at - int64(i)}
	}
	c["162.159.197.1:500"] = warpVisit{Last: at - officialWindow}
	c.trim(at)
	if len(c) != warpCoverageLimit || c["162.159.197.1:500"].Last != 0 {
		t.Fatal("coverage bound", len(c))
	}
}
func TestWarpScreenV6InputsAndColo(t *testing.T) {
	const valid = "[2606:4700:103::1]:443"
	options, e := parseWarpDiscoveryOptions(M{"candidate_source": "manual", "candidate_entries": valid, "candidate_ranges": "2606:4700:103::/48"}, "masque", 0)
	if e != nil {
		t.Fatal(e)
	}
	targets := options.listTargets(valid+"\n[2606:4700:103:0::1]:443\n[::1]:443\n[::ffff:127.0.0.1]:443\n[2606:4700:103::2%lo]:443\n[2606:4700:103::1]:65535", 0)
	if !slices.Equal(targets, []string{valid}) || !endpointValid(valid) || endpointValid("[::1]:443") || endpointValid("[2001:db8::1]:443") {
		t.Fatal(targets)
	}
	m := mergeScoutMetrics(M{"colo": "NRT"}, M{"endpoint": valid, "durable": true, "colo": "hkg"}, nil)
	if m["colo"] != "HKG" || warpColo("X1X") != "" {
		t.Fatal(m)
	}
	if mergeScoutMetrics(m, M{"durable": false}, nil)["colo"] != nil {
		t.Fatal("stale colo")
	}
}
func TestWarpScreenHandshakeStopsChild(t *testing.T) {
	a, _ := fixture(t)
	stopped := make(chan struct{})
	a.runner = scoutSocksRunner{t: t, stopped: stopped}
	if !a.warpHandshake(t.Context(), scoutProbeEnvironment{}, "162.159.198.1:443", false) {
		t.Fatal("handshake")
	}
	select {
	case <-stopped:
	default:
		t.Fatal("child not reaped")
	}
}
