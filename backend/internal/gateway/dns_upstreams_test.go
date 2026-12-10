package gateway

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

// Explicit opt-in for release verification on a live host: reads configuration
// and service state, never rewrites files or starts/stops services.
func TestDNSLiveInventoryReadOnly(t *testing.T) {
	if os.Getenv("FOXRAY_DNS_READONLY_CHECK") != "1" {
		t.Skip("explicit live read-only verification only")
	}
	a := &App{ctx: context.Background(), runner: SystemRunner{}, cfg: M{}}
	view := (&Network{app: a}).DNSUpstreams()
	total := 0
	for _, group := range view["groups"].([]M) {
		total += group["domain_count"].(int)
	}
	expected, _ := strconv.Atoi(os.Getenv("FOXRAY_DNS_MIN_DOMAINS"))
	if !yes(view["complete"]) || total < expected {
		t.Fatal("incomplete DNS inventory", view["issues"], total)
	}
	t.Logf("dnsmasq_active=%v, groups=%d, domain_conditions=%d", view["dnsmasq_active"], len(view["groups"].([]M)), total)
}

func TestDNSMasqReplacePreservesDomainConditionsAndOtherDirectives(t *testing.T) {
	original := "# user config\nno-resolv\nserver=1.1.1.1\n  server=/corp.example/internal.example/10.0.0.53#5353\nserver=/other.example/10.0.0.54\naddress=/local.example/192.0.2.1\n"
	replaced, count := replaceDNSMasqUpstream([]byte(original), "10.0.0.53#5353", "10.0.0.55#5353")
	if count != 1 || string(replaced) != strings.Replace(original, "10.0.0.53#5353", "10.0.0.55#5353", 1) {
		t.Fatal(count, string(replaced))
	}
	groups := dnsmasqGroups("/etc/dnsmasq.d/test.conf", replaced)
	if len(groups) != 3 {
		t.Fatal(groups)
	}
	for _, group := range groups {
		if group["upstream"] == "10.0.0.55#5353" && group["domain_count"] != 2 {
			t.Fatal(group)
		}
	}
}

func TestDNSMasqLargeDomainListIsGroupedAndNotFlattened(t *testing.T) {
	var raw strings.Builder
	const count = 218830
	for i := 0; i < count; i++ {
		fmt.Fprintf(&raw, "server=/host%d.example/192.0.2.53\n", i)
	}
	groups := dnsmasqGroups("/etc/dnsmasq.d/domains.conf", []byte(raw.String()))
	if len(groups) != 1 || groups[0]["domain_count"] != count || len(groups[0]["samples"].([]string)) != 5 {
		t.Fatal(groups)
	}
	result, changed := replaceDNSMasqUpstream([]byte(raw.String()), "192.0.2.53", "192.0.2.54")
	if changed != count || strings.Count(string(result), "192.0.2.54") != count || strings.Contains(string(result), "192.0.2.53") {
		t.Fatal("domain rules lost")
	}
}

func TestDNSMasqUnsafeSelectorsRemainReadOnly(t *testing.T) {
	for _, value := range []string{"", "#", "1.1.1.1@eth0", "1.1.1.1#0", "1.1.1.1#65536", "1.1.1.1\nconf-file=/tmp/x", "resolver.example", "0.0.0.0", "224.0.0.1"} {
		if dnsmasqUpstreamValid(value) {
			t.Fatal(value)
		}
	}
	for _, value := range []string{"1.1.1.1", "10.0.0.53#5353", "2001:db8::53#53"} {
		if !dnsmasqUpstreamValid(value) {
			t.Fatal(value)
		}
	}
	for _, path := range []string{"/etc/dnsmasq.d/../passwd", "/tmp/x.conf", "/etc/dnsmasq.d/sub/x.conf"} {
		if dnsmasqManagedPath(path) {
			t.Fatal(path)
		}
	}
}

func TestDNSResolverReplacementRetainsSearchAndOptions(t *testing.T) {
	original := []byte("# configured\nsearch corp.example\noptions timeout:1\nnameserver 127.0.2.2\nnameserver 127.0.2.3\n")
	result := string(replaceResolverServers(original, []string{"192.0.2.53"}))
	if !strings.Contains(result, "search corp.example\noptions timeout:1\n") || strings.Contains(result, "127.0.2") || strings.Count(result, "nameserver") != 1 {
		t.Fatal(result)
	}
}

func TestDNSPrivateUpstreamLongestSuffixAndValidation(t *testing.T) {
	for _, value := range []string{"", ".", "a..b", "-corp.example", "corp-.example"} {
		if validDNSSuffix(value) {
			t.Fatal("invalid suffix accepted", value)
		}
	}
	if !validDNSSuffix("lan") {
		t.Fatal("single-label suffix rejected")
	}
	c := M{"dns_private_upstreams": []any{M{"suffix": "corp.example", "servers": []any{"10.0.0.53"}}, M{"suffix": "dev.corp.example", "servers": []any{"10.0.1.53", "10.0.1.54"}}}}
	if e := validateDNSPrivateUpstreams(c); e != nil {
		t.Fatal(e)
	}
	if servers := dnsPrivateServers(c, "A.DEV.CORP.EXAMPLE."); len(servers) != 2 || servers[0] != "10.0.1.53" {
		t.Fatal(servers)
	}
	if len(dnsPrivateServers(c, "notcorp.example")) != 0 {
		t.Fatal("suffix boundary ignored")
	}
	c["dns_private_upstreams"] = []any{M{"suffix": "corp.example", "servers": []any{"10.0.0.53"}}, M{"suffix": "corp.example", "servers": []any{"10.0.1.53"}}}
	if validateDNSPrivateUpstreams(c) == nil {
		t.Fatal("duplicate suffix accepted")
	}
	c["dns_private_upstreams"] = []any{M{"suffix": "corp.example", "servers": []any{"10.0.0.53; bad"}}}
	if validateDNSPrivateUpstreams(c) == nil {
		t.Fatal("invalid IP accepted")
	}
}

func TestDNSPrivateMappingsFailClosedAndNeverFallBackToPublic(t *testing.T) {
	a, _ := fixture(t)
	a.applied = true
	a.cfg["lan_dns_intercept"] = true
	a.cfg["capture_host"] = true
	a.cfg["dns_private_upstreams"] = []any{M{"suffix": "corp.example", "servers": []any{"10.0.0.53", "10.0.0.54"}}}
	attempts := []string{}
	a.lanDNS.exchange = func(_ context.Context, action, server string, _ []byte) ([]byte, error) {
		attempts = append(attempts, action+"|"+server)
		return nil, errors.New("private DNS down")
	}
	raw := testDNSQuery("app.corp.example", 1)
	reply := a.lanDNS.resolve(a.ctx, raw, "1.1.1.1", "udp")
	if !validDNSReply(raw, reply) || reply[3]&15 != 2 || len(attempts) != 2 || attempts[0] != "private|10.0.0.53" || attempts[1] != "private|10.0.0.54" {
		t.Fatal(attempts, reply)
	}
}
