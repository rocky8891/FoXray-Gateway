package gateway

import (
	"context"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Only enabled by the isolated loopback harness. No real DNS servers are
// contacted: Xray's server redirects the reserved test networks to FakeDNS.
func TestDNSGuardLoopback(t *testing.T) {
	port := os.Getenv("FOXRAY_TEST_LOOPBACK_PORT")
	if port == "" {
		t.Skip("run via third_party/xray/loopback_v1.0.5.py")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 16100 || n > 65535 {
		t.Fatal("invalid loopback port")
	}
	d, ctx := proxyFixture(t)
	var calls atomic.Int32
	d.exchange = func(child context.Context, action, server string, q []byte) ([]byte, error) {
		if action != "proxy" || (server != "198.51.100.1" && server != "198.51.100.2") {
			t.Errorf("unexpected route %s", action)
			return nil, context.Canceled
		}
		calls.Add(1)
		return exchangeLANQuery(child, "proxy-node:"+port, server, q)
	}
	var wg sync.WaitGroup
	start := time.Now()
	for i := range 600 {
		wg.Go(func() {
			if code := askProxy(d, ctx, "proxy"+strconv.Itoa(i)); code != 2 {
				t.Errorf("unexpected outage response %d", code)
			}
		})
		time.Sleep(200 * time.Millisecond)
	}
	wg.Wait()
	state := func() M { return obj(d.status()["proxy_guard"]) }
	s := state()
	t.Log("outage", time.Since(start), "upstream attempts", calls.Load(), s)
	if s["open"] != 1 || s["trips"] != uint64(1) || s["rejected"].(uint64) < 580 || calls.Load() > 32 {
		t.Fatal("outage budget exceeded")
	}
	// The harness turns on the server after this signal. The client remains
	// silent until a probe has successfully reopened the circuit.
	signal, err := os.OpenFile("restore-loopback", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err := signal.Close(); err != nil {
		t.Fatal(err)
	}
	restored := time.Now()
	for state()["open"] != 0 && time.Since(restored) < 39*time.Second {
		time.Sleep(50 * time.Millisecond)
	}
	if state()["recovered"] != uint64(1) || askProxy(d, ctx, "proxy") != 0 {
		t.Fatal("did not recover", state())
	}
	t.Log("automatic recovery", time.Since(restored), "upstream attempts", calls.Load(), state())
}
