package gateway

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSystemDNSUsesTheSavedXrayPolicy(t *testing.T) {
	a, _ := fixture(t)
	a.applied = true
	a.cfg["capture_host"] = true
	a.cfg["lan_dns_intercept"] = true
	a.systemDNS.systemRouteAt = time.Now()
	a.systemDNS.systemWarp = false
	calls := []string{}
	a.lanDNS.exchange = func(_ context.Context, action, server string, raw []byte) ([]byte, error) {
		calls = append(calls, action+"|"+server)
		return dnsFixtureReply(raw, false), nil
	}
	raw := testDNSQuery("www.example.cn", 1)
	reply := a.systemDNS.resolve(a.ctx, raw, "127.0.0.1", "udp")
	if !validDNSReply(raw, reply) || reply[3]&15 != 0 || len(calls) != 1 || !strings.HasPrefix(calls[0], "direct|") {
		t.Fatal(calls, reply)
	}
	if num(a.systemDNS.status()["queries"]) != 1 || num(a.systemDNS.status()["answers"]) != 1 {
		t.Fatal(a.systemDNS.status())
	}
}

func TestSystemDNSDoesNotFallBackWhenCaptureStateIsUnknown(t *testing.T) {
	a, _ := fixture(t)
	a.systemDNS.systemRouteAt = time.Now()
	a.systemDNS.systemRouteError = true
	calls := 0
	a.lanDNS.exchange = func(context.Context, string, string, []byte) ([]byte, error) { calls++; return nil, nil }
	raw := testDNSQuery("www.example.com", 1)
	reply := a.systemDNS.resolve(a.ctx, raw, "127.0.0.1", "udp")
	if calls != 0 || !validDNSReply(raw, reply) || reply[3]&15 != 2 {
		t.Fatal(calls, reply)
	}
}

func TestSystemDNSUsesLANOnlyPolicyAndConfiguredActions(t *testing.T) {
	a, _ := fixture(t)
	a.applied = true
	a.cfg["capture_host"] = false
	a.cfg["capture_lan"] = true
	a.cfg["lan_dns_intercept"] = true
	a.cfg["rule_sets"] = []any{}
	a.systemDNS.systemRouteAt = time.Now()
	a.systemDNS.systemWarp = false
	for _, action := range []string{"direct", "warp", "block"} {
		a.cfg["custom_rules"] = []any{M{"enabled": true, "type": "domain", "targets": []any{"policy-check.example.org"}, "network": "tcp,udp", "action": action}}
		a.lanDNS.invalidate()
		calls := []string{}
		a.lanDNS.exchange = func(_ context.Context, got, server string, raw []byte) ([]byte, error) {
			calls = append(calls, got)
			return dnsFixtureReply(raw, false), nil
		}
		raw := testDNSQuery("policy-check.example.org", 1)
		reply := a.systemDNS.resolve(a.ctx, raw, "127.0.0.1", "udp")
		if action == "block" {
			if len(calls) != 0 || reply[3]&15 != 5 {
				t.Fatal(action, calls, reply)
			}
		} else if len(calls) != 1 || calls[0] != action || reply[3]&15 != 0 {
			t.Fatal(action, calls, reply)
		}
	}
}

func TestDNSSetupRestoresExistingAndNewFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dns.conf")
	original := []byte("search corp.example\nnameserver 192.0.2.53\n")
	if e := os.WriteFile(path, original, 0600); e != nil {
		t.Fatal(e)
	}
	saved, e := snapshotDNSSetupFile(path)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(path, []byte("nameserver 127.0.0.1\n"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = restoreDNSSetupFile(saved); e != nil {
		t.Fatal(e)
	}
	restored, _ := os.ReadFile(path)
	if string(restored) != string(original) {
		t.Fatal("original DNS configuration lost")
	}
	absent := filepath.Join(t.TempDir(), "new.conf")
	saved, e = snapshotDNSSetupFile(absent)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(absent, []byte("temporary"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = restoreDNSSetupFile(saved); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(absent); !os.IsNotExist(e) {
		t.Fatal("new configuration not removed")
	}
}

func TestCaptureRulesLetTheLocalResolverReceiveDNS(t *testing.T) {
	cfg := M{"capture_host": true, "lan_dns_intercept": true}
	if !strings.Contains(lanDNSCaptureRules(cfg, "123"), "ip daddr 127.0.0.1 return;") || !strings.Contains(warpHostRules, "ip daddr 127.0.0.1 return") {
		t.Fatal("local dnsmasq would be bypassed by DNS interception")
	}
	groups := dnsmasqGroups(managedDNSMasqFile, []byte("server=127.0.0.1#1057\n"))
	if len(groups) != 1 || yes(groups[0]["editable"]) {
		t.Fatal("policy adapter can be overwritten from upstream editor")
	}
}
