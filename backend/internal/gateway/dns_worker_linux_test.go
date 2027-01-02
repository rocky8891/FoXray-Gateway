//go:build linux

package gateway

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestIsolatedDNSMinimalPolicy(t *testing.T) {
	if got := dnsOnlyStrings([]string{"domain:private.internal"}); len(got) != 1 || got[0] != "domain:private.internal" {
		t.Fatal("private-domain projection lost typed selectors")
	}
	tmp := t.TempDir()
	a := &App{base: tmp, applied: true, cfg: M{"route_profile": "global", "capture_lan": true, "lan_dns_intercept": true, "unrelated": "not-in-projection", "dns_private_upstreams": []any{M{"suffix": "example.org", "servers": []any{"127.0.0.3"}, "extra": "not-in-projection"}}, "custom_rules": []any{M{"type": "domain", "network": "all", "enabled": true, "action": "block", "targets": []any{"deny.example.com"}, "extra": "not-in-projection"}}}}
	wire, e := a.dnsWireSnapshot(false)
	if e != nil {
		t.Fatal(e)
	}
	b, e := json.Marshal(wire)
	if e != nil || strings.Contains(string(b), "not-in-projection") {
		t.Fatal("unapproved field in projection")
	}
	p, e := wire.compile()
	if e != nil {
		t.Fatal(e)
	}
	if !p.enabled || a.lanDNSAction(p.lan, "deny.example.com", "", "udp") != "block" || len(dnsPrivateServers(p.lan, "in.example.org")) != 1 {
		t.Fatal("projection changed DNS policy")
	}
	a.dnsWorker = &dnsWorker{}
	if a.handleDNS(dnsMessage{Action: "prepare", Policy: wire, Digest: "wrong"}).OK {
		t.Fatal("bad digest accepted")
	}
	if !a.handleDNS(dnsMessage{Action: "prepare", Policy: wire, Digest: p.digest}).OK {
		t.Fatal("prepare failed")
	}
	a.dnsWorker.policy.Store(&dnsRuntimePolicy{digest: "newer"})
	if a.handleDNS(dnsMessage{Action: "commit", Digest: p.digest}).OK {
		t.Fatal("stale commit accepted")
	}
	if os.Geteuid() == 0 {
		if err := saveDNSPolicy(tmp, wire, p.digest); err != nil {
			t.Fatal(err)
		}
		if _, err := loadDNSPolicy(tmp); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dnsPolicyPath(tmp), 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := loadDNSPolicy(tmp); err == nil {
			t.Fatal("public snapshot accepted")
		}
	}
}

func TestProxyDNSPortProjection(t *testing.T) {
	a := &App{base: t.TempDir(), active: "node", cfg: M{"endpoints": []any{M{"id": "node", "enabled": true}}}}
	if err := writeJSON(filepath.Join(a.base, "engine.json"), M{"inbounds": []any{
		M{"tag": "probe-node", "protocol": "http", "listen": "127.0.0.1", "port": 16103},
	}}); err != nil {
		t.Fatal(err)
	}
	wire, err := a.dnsWireSnapshot(false)
	if err != nil || wire.ProxyPort != 16103 {
		t.Fatal("active alias missing", err)
	}
	rt, err := wire.compile()
	if err != nil || rt.lan["_dns_proxy_port"] != 16103 {
		t.Fatal("alias lost in worker", err)
	}
	wire.ProxyPort = 16104
	if _, err := wire.compile(); err == nil {
		t.Fatal("accepted port absent from projection")
	}
	wire.ProxyPort = 0
	raw, err := json.Marshal(wire)
	if err != nil || strings.Contains(string(raw), "ProxyPort") {
		t.Fatal("changed legacy projection")
	}
	legacy, err := wire.compile()
	if err != nil || legacy.lan["_dns_proxy_port"] != nil || legacy.digest == rt.digest {
		t.Fatal("legacy policy or active change invalid", err)
	}
}

func TestIsolatedDNSManagerRejectsBrokenActivation(t *testing.T) {
	base := t.TempDir()
	if err := atomicFile(filepath.Join(base, "private", "dns-worker.enabled"), []byte("0"), 0600); err != nil {
		t.Fatal(err)
	}
	a := &App{base: base, ctx: context.Background()}
	if err := a.ConnectDNSWorker(); err == nil || a.dnsControl != nil {
		t.Fatal("broken activation must not permit embedded listeners")
	}
}

func TestIsolatedDNSFailedCommitRestoresManager(t *testing.T) {
	a, _ := fixture(t)
	a.dnsControl = &dnsManager{dirty: make(chan struct{}, 1)}
	a.settings["proxy_paused"] = true
	a.cfg["enabled"] = false
	a.cfg["route_profile"] = "global"
	a.applied = false
	a.active = "direct"
	if err := a.proxyControl(M{"route_profile": "gfwlist"}); err == nil {
		t.Fatal("missing worker accepted")
	}
	persisted := M{}
	if readJSON(filepath.Join(a.base, "config.json"), &persisted) != nil || persisted["route_profile"] != "global" || a.cfg["route_profile"] != "global" || a.active != "direct" || !yes(a.settings["proxy_paused"]) {
		t.Fatal("failed commit left manager on new settings")
	}
}
func TestIsolatedDNSRouteLock(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	a := &App{ctx: context.Background(), runner: captureRunnerFunc(func(context.Context, []string, string) (string, error) {
		close(entered)
		<-release
		return "", errors.New("nft offline")
	})}
	a.initDNSResolvers()
	complete := make(chan bool, 1)
	go func() { _, bad := a.systemDNS.systemRoute(a.ctx); complete <- bad }()
	<-entered
	if !a.systemDNS.mu.TryLock() {
		close(release)
		t.Fatal("held resolver lock in nft")
	}
	a.systemDNS.mu.Unlock()
	close(release)
	if !<-complete {
		t.Fatal("route error must fail closed")
	}
}

// Only an isolated namespace may bind the real service ports or install a
// test policy table. No manager daemon, external DNS or real tunnel required.
func TestIsolatedDNSWorkerLifecycle(t *testing.T) {
	if os.Getenv("FOXRAY_DNS_WORKER_TEST") != "1" || os.Geteuid() != 0 {
		t.Skip("requires explicit unshare test")
	}
	if base := os.Getenv("FOXRAY_DNS_CHILD_BASE"); base != "" {
		if e := ServeDNSWorker(context.Background(), base); e != nil {
			t.Fatal(e)
		}
		return
	}
	ns, _ := os.Readlink("/proc/self/ns/net")
	root, _ := os.Readlink("/proc/1/ns/net")
	if ns == "" || root == "" || ns == root {
		t.Fatal("refusing to bind outside an isolated network namespace")
	}
	run := func(args ...string) {
		t.Helper()
		if b, e := exec.Command(args[0], args[1:]...).CombinedOutput(); e != nil {
			t.Fatalf("test setup: %s %v", b, e)
		}
	}
	run("ip", "link", "set", "lo", "up")
	base, e := os.MkdirTemp("", "fxdns-")
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(base)
	private := filepath.Join(base, "private")
	if e = os.Mkdir(private, 0700); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(private, "dns-worker.enabled"), []byte("1"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Mkdir(filepath.Join(base, "rules"), 0700); e != nil {
		t.Fatal(e)
	}
	// A malformed manager configuration cannot be read by this worker.
	if e = os.WriteFile(filepath.Join(base, "config.json"), []byte("{"), 0600); e != nil {
		t.Fatal(e)
	}
	udp, e := net.ListenPacket("udp4", "127.0.0.2:53")
	if e != nil {
		t.Fatal(e)
	}
	defer udp.Close()
	go func() {
		b := make([]byte, 8192)
		for {
			n, p, e := udp.ReadFrom(b)
			if e != nil {
				return
			}
			_, _ = udp.WriteTo(dnsFixtureReply(b[:n], false), p)
		}
	}()
	var child *exec.Cmd
	stop := func() {
		if child != nil {
			_ = child.Process.Kill()
			_ = child.Wait()
			child = nil
		}
	}
	defer stop()
	wait := func(check func() bool) {
		t.Helper()
		for i := 0; i < 150; i++ {
			if check() {
				return
			}
			time.Sleep(30 * time.Millisecond)
		}
		t.Fatal("worker did not settle")
	}
	start := func() {
		t.Helper()
		child = exec.Command(os.Args[0], "-test.run=^TestIsolatedDNSWorkerLifecycle$")
		child.Env = append(os.Environ(), "FOXRAY_DNS_CHILD_BASE="+base)
		child.Stderr = os.Stderr
		child.Stdout = os.Stdout
		if e := child.Start(); e != nil {
			t.Fatal(e)
		}
		wait(func() bool {
			r, e := dnsCall(context.Background(), base, false, dnsMessage{Action: "status"}, time.Second)
			return e == nil && r.Status != nil && r.Status.PID == child.Process.Pid
		})
	}
	start()
	cfg := M{"enabled": true, "capture_host": true, "lan_dns_intercept": true, "dns_direct_servers": []any{"127.0.0.2"}, "dns_proxy_servers": []any{"127.0.0.2"}, "route_profile": "global", "dns_upstream_transport": "udp_only", "custom_rules": []any{M{"type": "domain", "network": "all", "enabled": true, "action": "direct", "targets": []any{"fixture.example.org"}}}}
	manager := func() *App {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		a := &App{base: base, ctx: ctx, cancel: cancel, runner: SystemRunner{}, cfg: clone(cfg), applied: true, monitoringItems: defaultMonitorItems(), routes: newRouteObserver()}
		a.initDNSResolvers()
		a.initLiveTopology()
		if e := a.ConnectDNSWorker(); e != nil {
			cancel()
			t.Fatal(e)
		}
		return a
	}
	a := manager()
	defer func() { a.cancel() }()
	check := func(port int, tcp bool, want byte, address ...string) error {
		transport := "udp4"
		if tcp {
			transport = "tcp4"
		}
		c, e := net.DialTimeout(transport, "127.0.0.1:"+strconv.Itoa(port), time.Second)
		if e != nil {
			return e
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(2 * time.Second))
		q := testDNSQuery("fixture.example.org", 1)
		b := make([]byte, 4096)
		var n int
		if tcp {
			if _, e = c.Write(append([]byte{byte(len(q) >> 8), byte(len(q))}, q...)); e != nil {
				return e
			}
			if _, e = io.ReadFull(c, b[:2]); e != nil {
				return e
			}
			n = int(binary.BigEndian.Uint16(b[:2]))
			if n > len(b) {
				return errors.New("oversize DNS reply")
			}
			if _, e = io.ReadFull(c, b[:n]); e != nil {
				return e
			}
		} else {
			if _, e = c.Write(q); e != nil {
				return e
			}
			if n, e = c.Read(b); e != nil {
				return e
			}
		}
		if !validDNSReply(q, b[:n]) || b[3]&15 != want {
			return errors.New("unexpected DNS reply code " + strconv.Itoa(int(b[3]&15)))
		}
		if len(address) > 0 && (n != len(q)+16 || b[7] != 1 || net.IP(b[n-4:n]).String() != address[0]) {
			return errors.New("unexpected DNS rewrite address")
		}
		return nil
	}
	both := func(port int, want byte) {
		t.Helper()
		for _, tcp := range []bool{false, true} {
			if err := check(port, tcp, want); err != nil {
				t.Fatal(port, tcp, err)
			}
		}
	}
	both(1053, 0)
	both(1057, 0)
	// Cold boot with only loopback: a valid policy and working local DNS
	// must not mask a resolver which rejects every LAN source.
	if a.dnsControl.ready() {
		t.Fatal("loopback alone reported LAN ready")
	}
	if _, err := CheckDNSWorker(base); err == nil {
		t.Fatal("deployment accepted missing LAN topology")
	}
	firstPID := child.Process.Pid
	run("ip", "link", "add", "testlan", "type", "dummy")
	run("ip", "addr", "add", "192.0.2.1/24", "dev", "testlan")
	run("ip", "link", "set", "testlan", "up")
	run("ip", "route", "add", "default", "dev", "testlan")
	wait(func() bool {
		status, err := CheckDNSWorker(base)
		return err == nil && status["pid"] == firstPID && status["lan_probe"] == "udp_tcp" && a.dnsControl.ready()
	})
	wait(func() bool { return len(a.dnsObservations.snapshot(time.Now())) >= 4 })
	lookup := a.lookupDNSDomains([]M{{"module": "xray", "id": "x", "source": "127.0.0.1:40001", "destination": "203.0.113.8:443", "last_packet": now()}}, true, now())
	if lookup["x"] != "fixture.example.org" {
		t.Fatal("domain association missing")
	}
	if result, err := a.measureResolverDNS(a.ctx, "127.0.0.1", 1053, "fixture.example.org", false, a.lanDNS); err != nil || result["dns_actual_upstream"] != "127.0.0.2:53" {
		t.Fatal("diagnostic IPC", err)
	}
	if err := a.syncDNSObservation(false, 100); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	before := len(a.dnsObservations.snapshot(time.Now()))
	both(1057, 0)
	time.Sleep(100 * time.Millisecond)
	if len(a.dnsObservations.snapshot(time.Now())) != before {
		t.Fatal("disabled observation still populated")
	}
	// Keep querying while the complete manager endpoint goes away and returns.
	finished := make(chan error, 1)
	go func() {
		for i := 0; i < 40; i++ {
			if err := check(1057, i%2 == 0, 0); err != nil {
				finished <- err
				return
			}
			time.Sleep(8 * time.Millisecond)
		}
		finished <- nil
	}()
	a.cancel()
	wait(func() bool { _, err := os.Lstat(dnsIPCSocket(base, true)); return os.IsNotExist(err) })
	time.Sleep(80 * time.Millisecond)
	a = manager()
	if e := <-finished; e != nil {
		t.Fatal(e)
	}
	if _, err := CheckDNSWorker(base); err != nil {
		t.Fatal(err)
	}
	// The gateway must use Xray's CONNECT transport whenever DNS selects proxy.
	proxy, e := net.Listen("tcp4", "127.0.0.1:16954")
	if e != nil {
		t.Fatal(e)
	}
	defer proxy.Close()
	handled := make(chan bool, 2)
	go func() {
		for i := 0; i < 2; i++ {
			c, e := proxy.Accept()
			if e != nil {
				return
			}
			c.SetDeadline(time.Now().Add(2 * time.Second))
			reader := bufio.NewReader(c)
			req, e := http.ReadRequest(reader)
			if e != nil || req.Method != "CONNECT" || req.Host != "127.0.0.2:53" {
				c.Close()
				return
			}
			_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
			var n uint16
			if binary.Read(reader, binary.BigEndian, &n) != nil {
				c.Close()
				return
			}
			q := make([]byte, n)
			if _, e = io.ReadFull(reader, q); e != nil {
				c.Close()
				return
			}
			data := dnsFixtureReply(q, false)
			_, _ = c.Write(append([]byte{byte(len(data) >> 8), byte(len(data))}, data...))
			c.Close()
			handled <- true
		}
	}()
	a.mu.Lock()
	obj(arr(a.cfg["custom_rules"])[0])["action"] = "proxy"
	a.mu.Unlock()
	if e := a.syncDNSPolicy(); e != nil {
		t.Fatal(e)
	}
	both(1057, 0)
	both(1053, 0)
	// The first proxy query uses CONNECT. Both transports and both
	// listeners then reuse the same policy-scoped positive reply.
	wait(func() bool { return len(handled) > 0 })
	status, err := CheckDNSWorker(base)
	if err != nil || len(handled) != 1 || num(obj(status["proxy_guard"])["cache_hits"]) != 3 {
		t.Fatal("expected one CONNECT and three cache hits", len(handled), status["proxy_guard"], err)
	}
	a.mu.Lock()
	obj(arr(a.cfg["custom_rules"])[0])["action"] = "block"
	a.mu.Unlock()
	if e := a.syncDNSPolicy(); e != nil {
		t.Fatal(e)
	}
	both(1053, 5)
	both(1057, 5)
	// A local answer overrides the existing block, survives a cold worker
	// start and disappears immediately when its rule is removed.
	rewrite := func(rows []any) {
		t.Helper()
		a.mu.Lock()
		a.cfg["dns_rewrites"] = rows
		a.mu.Unlock()
		if e := a.syncDNSPolicy(); e != nil {
			t.Fatal(e)
		}
	}
	verifyRewrite := func() {
		t.Helper()
		for _, port := range []int{1053, 1057} {
			for _, tcp := range []bool{true, false} {
				if err := check(port, tcp, 0, "10.0.0.8"); err != nil {
					t.Fatal(port, tcp, err)
				}
			}
		}
	}
	rewrite([]any{M{"domain": "fixture.example.org", "ipv4": "10.0.0.8", "enabled": true}})
	verifyRewrite()
	local, err := a.measureResolverDNS(a.ctx, "127.0.0.1", 1053, "fixture.example.org", false, a.lanDNS)
	a.enrichDNSDiagnosticPath(a.ctx, M{"mode": "policy"}, local, time.Now())
	if err != nil || local["dns_forward_action"] != "rewrite" || local["dns_actual_upstream"] != nil || local["upstream_attempts"] != 0 {
		t.Fatal("worker rewrite trace", local, err)
	}
	stop()
	start()
	verifyRewrite()
	rewrite([]any{})
	both(1053, 5)
	both(1057, 5)
	stop()
	start()
	both(1053, 5)
	both(1057, 5)
	a.mu.Lock()
	a.cfg = clone(cfg)
	a.applied = false
	a.cfg["enabled"] = false
	a.mu.Unlock()
	if e := a.syncDNSPolicy(); e != nil {
		t.Fatal(e)
	}
	if err := check(1053, true, 0); err == nil {
		t.Fatal("old listener still bound")
	}
	w, e := a.compileWarpRoutingPolicy(a.cfg)
	if e != nil {
		t.Fatal(e)
	}
	run("nft", "add", "table", "ip", warpHostTable)
	run("nft", "add", "chain", "ip", warpHostTable, "policy_version_"+w.version)
	for i, v := range w.rules {
		if obj(v)["type"] == "domain" {
			run("nft", "add", "set", "ip", warpHostTable, w.setName(i), "{ type ipv4_addr; flags timeout; }")
		}
	}
	if e := a.syncDNSPolicy(); e != nil {
		t.Fatal(e)
	}
	both(1054, 0)
	both(1057, 0)
	run("nft", "delete", "chain", "ip", warpHostTable, "policy_version_"+w.version)
	both(1054, 2)
	run("nft", "delete", "table", "ip", warpHostTable)
	if e := a.syncDNSPolicy(); e != nil {
		t.Fatal(e)
	}
	both(1057, 0)
	if err := check(1054, true, 0); err == nil {
		t.Fatal("retired WARP listener still bound")
	}
	a.cancel()
	stop()
	// Simulate a v250 rollback. Embedded resolvers must regain both transports.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	old := &App{ctx: ctx, cancel: cancel, base: base, runner: SystemRunner{}, cfg: clone(cfg), applied: true}
	old.initDNSResolvers()
	if e := old.systemDNS.start(); e != nil {
		t.Fatal(e)
	}
	if e := old.lanDNS.start(); e != nil {
		t.Fatal(e)
	}
	both(1053, 0)
	both(1057, 0)
	old.systemDNS.stop()
	old.lanDNS.stop()
	if files, _ := filepath.Glob(filepath.Join(base, "*.sqlite3*")); len(files) != 0 {
		t.Fatal("DNS worker opened history database")
	}
}
