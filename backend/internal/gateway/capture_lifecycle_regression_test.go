package gateway

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestWarpApplyDNSResponseCanSynchronizePolicy(t *testing.T) {
	for _, failSync := range []bool{false, true} {
		t.Run(strconv.FormatBool(failSync), func(t *testing.T) {
			a, f := fixture(t)
			c := warpTestConfig()
			policy, err := a.compileWarpRoutingPolicy(c)
			if err != nil {
				t.Fatal(err)
			}
			c["_warp_policy"] = policy
			listener, err := net.ListenPacket("udp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			finished := make(chan error, 1)
			go func() {
				b := make([]byte, 4096)
				n, peer, e := listener.ReadFrom(b)
				if e != nil {
					finished <- e
					return
				}
				reply := dnsFixtureReply(b[:n], false)
				e = a.rememberWarpDNS(c, reply)
				if e != nil {
					reply = dnsErrorReply(b[:n], 2, false)
				}
				listener.WriteTo(reply, peer)
				finished <- e
			}()
			if failSync {
				f.fail = "nft -f"
			}
			_, port, _ := net.SplitHostPort(listener.LocalAddr().String())
			number, _ := strconv.Atoi(port)
			p := &NetworkPlan{ID: id(), Kind: "warp-host", Status: "preview", Created: now(), Summary: "regression"}
			p.postcondition = func() error {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_, err := measureDiagnosticDNS(ctx, "127.0.0.1", number, "www.google.com", false)
				return err
			}
			a.network.plans[p.ID] = p
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			started := time.Now()
			err = a.network.ApplyProgress(ctx, p.ID, nil)
			if time.Since(started) > 2500*time.Millisecond {
				t.Fatal("DNS response blocked behind apply policy lock")
			}
			if !failSync && err != nil {
				t.Fatal(err)
			}
			if failSync && err == nil {
				t.Fatal("set synchronization failure accepted")
			}
			select {
			case e := <-finished:
				if !failSync && e != nil {
					t.Fatal(e)
				}
			case <-time.After(time.Second):
				t.Fatal("response writer still blocked")
			}
			if failSync && p.Status != "rolled_back" {
				t.Fatal("failed validation did not roll back", p.Status)
			}
		})
	}
}
func TestWarpStaleGenerationCannotUpdateCache(t *testing.T) {
	a, f := fixture(t)
	c := warpTestConfig()
	p, _ := a.compileWarpRoutingPolicy(c)
	c["_warp_policy"] = p
	f.fail = "nft list chain"
	if err := a.rememberWarpDNS(c, dnsFixtureReply(testDNSQuery("www.google.com", 1), false)); err == nil {
		t.Fatal("stale generation accepted")
	}
	if _, err := os.Stat(filepath.Join(a.base, "rules", "warp-dns-addresses.json")); !os.IsNotExist(err) {
		t.Fatal("stale DNS wrote cache")
	}
}

type captureRunnerFunc func(context.Context, []string, string) (string, error)

func (f captureRunnerFunc) Run(c context.Context, args []string, input string) (string, error) {
	return f(c, args, input)
}
func captureTestEngine() M {
	return M{"inbounds": []any{M{"protocol": "tun", "settings": M{"name": "vpm-tun"}}}}
}
func TestCaptureTUNScopedWriteReadbackAndFailure(t *testing.T) {
	for _, failed := range []bool{false, true} {
		value := "1"
		writes := []string{}
		r := captureRunnerFunc(func(_ context.Context, args []string, _ string) (string, error) {
			line := strings.Join(args, " ")
			if args[0] == "cat" {
				return "7", nil
			}
			if args[1] == "-n" {
				return value, nil
			}
			writes = append(writes, line)
			if failed {
				return "", errors.New("denied")
			}
			value = "2"
			return "", nil
		})
		err := configureCaptureTUN(context.Background(), r, captureTestEngine())
		if (err != nil) != failed {
			t.Fatal(err)
		}
		if len(writes) != 1 || writes[0] != "sysctl -qw net.ipv4.conf.vpm-tun.rp_filter=2" {
			t.Fatal("unexpected sysctl scope", writes)
		}
	}
}
func TestCaptureTUNDoesNotRestoreOldValueToRecreatedInterface(t *testing.T) {
	reads, writes := 0, 0
	r := captureRunnerFunc(func(_ context.Context, args []string, _ string) (string, error) {
		if args[0] == "cat" {
			reads++
			if reads == 1 {
				return "7", nil
			}
			return "8", nil
		}
		if args[1] == "-n" {
			return "1", nil
		}
		writes++
		return "", nil
	})
	if err := configureCaptureTUN(context.Background(), r, captureTestEngine()); err == nil || writes != 1 {
		t.Fatal("replacement interface accepted or restored", err, writes)
	}
}
func TestFailedStartupPreservesDesiredCapture(t *testing.T) {
	base := t.TempDir()
	if err := writeJSON(filepath.Join(base, "config.json"), M{"enabled": true, "selected": "saved-node", "capture_host": true, "capture_lan": true}); err != nil {
		t.Fatal(err)
	}
	a, err := New(base, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if !yes(a.cfg["enabled"]) || a.applied || a.recoveryIssue == "" {
		t.Fatal("startup destroyed desired capture state")
	}
}
func TestCaptureNFTHashRetainsExpressionsIgnoresCounters(t *testing.T) {
	a := `{"nftables":[{"rule":{"handle":1,"expr":[{"counter":{"packets":1,"bytes":2}},{"accept":null}]}}]}`
	b := strings.ReplaceAll(strings.ReplaceAll(a, `"packets":1`, `"packets":9`), `"handle":1`, `"handle":8`)
	if captureNFTHash(a) != captureNFTHash(b) {
		t.Fatal("volatile counter changed baseline")
	}
	if captureNFTHash(a) == captureNFTHash(strings.ReplaceAll(a, "accept", "drop")) {
		t.Fatal("rule change not detected")
	}
}

func TestCaptureRestoreUsesCheckpointRulesWithoutResolvingNodes(t *testing.T) {
	a, _ := fixture(t)
	writeJSON(filepath.Join(a.base, "engine.json"), M{})
	rules := "table inet vpm { chain output { ip daddr 203.0.113.8 return; } }\n"
	writes := 0
	a.runner = captureRunnerFunc(func(_ context.Context, args []string, input string) (string, error) {
		if args[0] == "ip" {
			if strings.Contains(strings.Join(args, " "), "-j") {
				return "[]", nil
			}
			return "", nil
		}
		if args[0] == "nft" {
			if input != "" {
				writes++
				if input != "delete table inet vpm\n"+rules {
					t.Fatalf("original exclusions/order changed: %s", input)
				}
			}
			return "", nil
		}
		t.Fatalf("restore unexpectedly rebuilt rules: %v", args)
		return "", nil
	})
	// Rebuilding would resolve this unavailable node and require vpm-engine.
	native := M{"nodes": []any{M{"outbound": M{"server": "unavailable.invalid"}}}}
	if err := a.attachConfig(M{"enabled": true}, native, rules); err != nil || writes != 2 {
		t.Fatal("checkpoint restore/check failed", err, writes)
	}
}
