package gateway

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func proxyFixture(t *testing.T) (*LANResolver, context.Context) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	a := &App{ctx: ctx, dnsWorker: &dnsWorker{}}
	a.initDNSResolvers()
	p := &dnsPolicyWire{Schema: 1, LAN: true, ForceProxy: true, Direct: []string{"192.0.2.1"}, Proxy: []string{"198.51.100.1", "198.51.100.2"}, Ports: map[string]int{"same": 16100, "other": 16101}, ProxyPort: 16100}
	for _, r := range []struct{ name, node, action string }{{"same", "same", "proxy"}, {"other", "other", "proxy"}, {"local", "", "direct"}} {
		p.Rules = append(p.Rules, dnsRuleWire{Enabled: true, Type: "domain", Targets: []string{r.name + ".test"}, Network: "tcp,udp", Node: r.node, Action: r.action})
	}
	rt, err := p.compile()
	if err != nil {
		t.Fatal(err)
	}
	a.dnsWorker.policy.Store(rt)
	return a.lanDNS, ctx
}
func proxyAnswer(q []byte) []byte {
	b := dnsErrorReply(q, 0, false)
	b[7] = 1
	return append(b, 192, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 192, 0, 2, 9)
}
func askProxy(d *LANResolver, ctx context.Context, name string) byte {
	return d.resolve(ctx, testDNSQuery(name+".test", 1), "192.0.2.10", "udp")[3] & 15
}

func TestProxyDNSBoundedOutage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, ctx := proxyFixture(t)
		var calls int
		var probeTimes []time.Duration
		start := time.Now()
		d.exchange = func(ctx context.Context, action, server string, q []byte) ([]byte, error) {
			if action == "direct" || action == "proxy-node:16101" {
				return proxyAnswer(q), nil
			}
			calls++
			question, _ := parseDNSQuestion(q)
			if question.name == "example.com" {
				probeTimes = append(probeTimes, time.Since(start))
				if action != "proxy" {
					t.Error("changed probe route")
				}
				switch len(probeTimes) {
				case 1:
					return dnsErrorReply(q, 2, false), nil
				case 2:
					b := proxyAnswer(q)
					b[0]++
					return b, nil
				case 3:
					return proxyAnswer(q)[:len(q)+1], nil
				default:
					return proxyAnswer(q), nil
				}
			}
			if len(probeTimes) == 4 {
				return proxyAnswer(q), nil
			}
			return nil, errors.New("offline")
		}
		for i := 0; i < 600; i++ {
			if askProxy(d, ctx, "proxy") != 2 {
				t.Fatal(i)
			}
		}
		if askProxy(d, ctx, "same") != 2 || calls != 6 || askProxy(d, ctx, "other") != 0 || askProxy(d, ctx, "local") != 0 {
			t.Fatal("exit isolation", calls)
		}
		for i, delay := range []time.Duration{8, 16, 30, 30} {
			time.Sleep(delay * time.Second)
			synctest.Wait()
			if len(probeTimes) != i+1 {
				t.Fatalf("probe %v", probeTimes)
			}
			if i < 3 && askProxy(d, ctx, "same") != 2 {
				t.Fatal("bad probe reopened")
			}
		}
		if askProxy(d, ctx, "same") != 0 || calls != 11 {
			t.Fatal("no automatic recovery", calls)
		}
		s := obj(d.status()["proxy_guard"])
		if s["open"] != 0 || s["inflight"] != 0 || s["recovered"] != uint64(1) {
			t.Fatal(s)
		}
	})
}

func TestProxyDNSConcurrencyAndGeneration(t *testing.T) {
	d, ctx := proxyFixture(t)
	started := make(chan struct{}, proxyDNSLimit)
	release := make(chan struct{})
	var wg sync.WaitGroup
	d.exchange = func(ctx context.Context, action, server string, q []byte) ([]byte, error) {
		if action == "proxy-node:16101" {
			return proxyAnswer(q), nil
		}
		if action != "proxy" {
			return nil, errors.New("alias bypassed limit")
		}
		select {
		case started <- struct{}{}:
		case <-release:
			return nil, errors.New("stale")
		}
		<-release
		return nil, errors.New("offline")
	}
	for i := 0; i < proxyDNSLimit; i++ {
		// Identical queries share one exit slot. Fill it with distinct questions.
		wg.Go(func() { askProxy(d, ctx, "proxy"+strconv.Itoa(i)) })
		<-started
	}
	if askProxy(d, ctx, "same") != 2 || askProxy(d, ctx, "other") != 0 {
		t.Error("wrong budget")
	}
	d.invalidate()
	close(release)
	wg.Wait()
	s := obj(d.status()["proxy_guard"])
	if s["inflight"] != 0 || s["trips"] != uint64(0) || s["rejected"] != uint64(1) {
		t.Fatal(s)
	}
}

func TestProxyDNSProbeCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, ctx := proxyFixture(t)
		started, done := make(chan struct{}), make(chan struct{})
		d.exchange = func(ctx context.Context, action, server string, q []byte) ([]byte, error) {
			question, _ := parseDNSQuestion(q)
			if question.name == "example.com" {
				close(started)
				<-ctx.Done()
				close(done)
			}
			return nil, errors.New("offline")
		}
		for range 3 {
			askProxy(d, ctx, "proxy")
		}
		<-started
		d.stop()
		<-done
		synctest.Wait()
		if obj(d.status()["proxy_guard"])["inflight"] != 0 {
			t.Fatal("probe leaked")
		}
	})
}

func TestProxyDNSFallbackBeforeBreaker(t *testing.T) {
	d, ctx := proxyFixture(t)
	d.exchange = func(_ context.Context, action, server string, q []byte) ([]byte, error) {
		if server == "198.51.100.1" {
			return nil, errors.New("bad primary")
		}
		return proxyAnswer(q), nil
	}
	for range 20 {
		if askProxy(d, ctx, "same") != 0 {
			t.Fatal("healthy alternate suppressed")
		}
	}
	if obj(d.status()["proxy_guard"])["trips"] != uint64(0) {
		t.Fatal("false trip")
	}
}

func TestProxyDNSFailureEvidence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, ctx := proxyFixture(t)
		fail := errors.New("offline")
		mode := "short"
		d.exchange = func(child context.Context, action, server string, q []byte) ([]byte, error) {
			switch mode {
			case "short", "long":
				<-child.Done()
				return nil, child.Err()
			case "refused":
				return dnsErrorReply(q, 5, false), nil
			}
			return nil, fail
		}
		for _, timeout := range []time.Duration{50 * time.Millisecond, 1200 * time.Millisecond} {
			for range 4 {
				child, cancel := context.WithTimeout(ctx, timeout)
				askProxy(d, child, "same")
				cancel()
			}
		}
		for range 3 {
			mode = "offline"
			for range 2 {
				askProxy(d, ctx, "proxy")
			}
			mode = "refused"
			askProxy(d, ctx, "same")
		}
		if obj(d.status()["proxy_guard"])["trips"] != uint64(0) {
			t.Fatal("client deadline or valid error tripped breaker")
		}
		mode = "long"
		var upstream []any
		for i := 1; i <= 32; i++ {
			upstream = append(upstream, "192.0.2."+strconv.Itoa(i))
		}
		d.app.dnsWorker.policy.Load().lan["dns_proxy_servers"] = upstream
		// The system DNS adapter (:1057) owns the outer deadline even
		// when the actual upstream exchange goes through :1053.
		for range 3 {
			child, cancel := context.WithTimeoutCause(ctx, 7*time.Second, errSystemDNSBudget)
			askProxy(d, child, "proxy")
			cancel()
		}
		if obj(d.status()["proxy_guard"])["open"] != 1 {
			t.Fatal("whole request timeout defeated outage detection")
		}
	})
}

func TestProxyDNSProbeAnswer(t *testing.T) {
	q := testDNSQuery("example.com", 1)
	unrelated := append(append([]byte{}, proxyAnswer(q)[:len(q)]...), append([]byte{1, 'x', 0}, proxyAnswer(q)[len(q)+2:]...)...)
	truncated := proxyAnswer(q)
	truncated[2] |= 2
	if validProxyProbe(q, unrelated) || validProxyProbe(q, truncated) || validProxyProbe(q, dnsErrorReply(q, 0, false)) {
		t.Fatal("accepted unrelated, partial or empty answer")
	}
	alias := append([]byte{}, unrelated[:len(q)]...)
	alias[7] = 2
	alias = append(alias, 192, 12, 0, 5, 0, 1, 0, 0, 0, 60, 0, 3, 1, 'x', 0)
	alias = append(alias, unrelated[len(q):]...)
	if !validProxyProbe(q, alias) {
		t.Fatal("rejected matching CNAME chain")
	}
}

func TestProxyDNSGlobalLimit(t *testing.T) {
	d, ctx := proxyFixture(t)
	started := make(chan struct{}, 32)
	release := make(chan struct{})
	var wg sync.WaitGroup
	d.exchange = func(_ context.Context, action, server string, q []byte) ([]byte, error) {
		if action == "direct" || action == "proxy-node:16114" {
			return proxyAnswer(q), nil
		}
		select {
		case started <- struct{}{}:
		case <-release:
		}
		<-release
		return proxyAnswer(q), nil
	}
	p := d.app.dnsWorker.policy.Load().lan
	for n := 0; n < 5; n++ {
		node := "exit" + strconv.Itoa(n)
		obj(p["_dns_node_ports"])[node] = 16110 + n
		p["custom_rules"] = append(arr(p["custom_rules"]), M{"enabled": true, "type": "domain", "action": "proxy", "node_id": node, "targets": []any{node + ".test"}, "network": "all"})
	}
	for i := 0; i < 32; i++ {
		wg.Go(func() { askProxy(d, ctx, strconv.Itoa(i)+".exit"+strconv.Itoa(i%4)) })
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			close(release)
			wg.Wait()
			t.Fatal("unexpected rejection", i)
		}
	}
	if askProxy(d, ctx, "exit4") != 2 || askProxy(d, ctx, "local") != 0 {
		t.Error("global budget or direct path")
	}
	close(release)
	wg.Wait()
	if askProxy(d, ctx, "exit4") != 0 {
		t.Fatal("budget not released")
	}
}

// TestProxyDNSLoopback is driven by third_party/xray/loopback_v1.0.8.py.
// It needs a dedicated test core, never a management or production listener.
func TestProxyDNSLoopback(t *testing.T) {
	value := os.Getenv("FOXRAY_TEST_LOOPBACK_PROXY_PORT")
	if value == "" {
		t.Skip("requires the isolated Xray harness")
	}
	port, err := strconv.Atoi(value)
	if err != nil || port < 16100 || port > 65535 {
		t.Fatal("invalid test port")
	}
	d, ctx := proxyFixture(t)
	p := d.app.dnsWorker.policy.Load().lan
	obj(p["_dns_node_ports"])["same"] = port
	p["_dns_proxy_port"] = port
	p["dns_proxy_servers"] = []any{"192.0.2.1", "192.0.2.2"}
	var wg sync.WaitGroup
	var calls atomic.Int64
	d.exchange = func(ctx context.Context, action, server string, q []byte) ([]byte, error) {
		calls.Add(1)
		if action != "proxy-node:"+value {
			t.Errorf("wrong route: %s", action)
			return nil, errors.New("wrong test route")
		}
		return exchangeLANQuery(ctx, action, server, q)
	}
	start := time.Now()
	for i := 0; i < 600; i++ {
		time.Sleep(time.Until(start.Add(time.Duration(i) * 20 * time.Millisecond)))
		wg.Go(func() {
			if code := askProxy(d, ctx, strconv.Itoa(i)+".same"); code != 2 {
				t.Errorf("outage returned %d", code)
			}
		})
	}
	wg.Wait()
	stat := func() M { return obj(d.status()["proxy_guard"]) }
	s := stat()
	if calls.Load() > 2*proxyDNSLimit+2*proxyDNSFailures+1 || s["trips"] != uint64(1) || s["open"] != 1 || s["probes"] != uint64(1) || s["inflight"] != 0 {
		t.Fatal("unexpected outage", calls.Load(), s)
	}
	t.Log("outage", calls.Load(), s)
	fmt.Println("FOXRAY_TEST_RESTORE")
	for deadline := time.Now().Add(24 * time.Second); time.Now().Before(deadline); {
		if stat()["recovered"] == uint64(1) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	s = stat()
	if s["recovered"] != uint64(1) || s["probes"] != uint64(2) || s["open"] != 0 || askProxy(d, ctx, "same") != 0 {
		t.Fatal("automatic recovery failed", s)
	}
	t.Log("recovered", s)
}
