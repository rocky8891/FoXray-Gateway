//go:build linux

package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDNSLifecycleMigrationAndRollback(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("root-owned private marker")
	}
	dir := t.TempDir()
	root, flag := filepath.Join(dir, "system"), filepath.Join(dir, "private/dns-worker.enabled")
	unit := filepath.Join(root, "foxray-dns.service")
	local := unit + ".d/40-foxray-network-online.conf"
	link := filepath.Join(root, "foxray.service.d/50-foxray-dns.conf")
	order := unit + ".d/50-foxray-dns-network.conf"
	write := func(path, body string) {
		t.Helper()
		if err := atomicFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(path, body string) {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil || string(raw) != body {
			t.Fatalf("%s overwritten: %v", path, err)
		}
	}
	absent := func(path string) {
		t.Helper()
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("%s: expected absent, got %v", path, err)
		}
	}
	write(local, "[Unit]\nAfter=network-online.target\n")
	write(unit, dnsUnitText)
	write(flag, "1")
	write(link, "# administrator\n")
	for _, op := range []string{"check", "install", "remove"} {
		if manageDNSUnits(root, flag, op) == nil {
			t.Fatal("accepted foreign override", op)
		}
		absent(order)
		check(link, "# administrator\n")
		check(flag, "1")
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(local, link); err != nil {
		t.Fatal(err)
	}
	if manageDNSUnits(root, flag, "install") == nil {
		t.Fatal("followed drop-in symlink")
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := manageDNSUnits(root, flag, "check"); err != nil {
		t.Fatal(err)
	}
	absent(order)
	for i := 0; i < 2; i++ {
		if err := manageDNSUnits(root, flag, "install"); err != nil {
			t.Fatal(err)
		}
		check(unit, dnsUnitText)
		check(flag, "1")
		check(link, dnsManagerOrder)
		check(order, dnsNetworkOrder)
	}
	for i := 0; i < 2; i++ {
		if err := manageDNSUnits(root, flag, "remove"); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{unit, flag, link, order} {
			absent(p)
		}
		check(local, "[Unit]\nAfter=network-online.target\n")
	}
	if err := manageDNSUnits(root, flag, "install"); err != nil {
		t.Fatal(err)
	}
	check(unit, dnsUnitText)
	check(flag, "1\n")
	check(link, dnsManagerOrder)
	check(order, dnsNetworkOrder)
	write(unit, "# unmanaged")
	if manageDNSUnits(root, flag, "remove") == nil {
		t.Fatal("removed foreign unit")
	}
	check(flag, "1\n")
	check(unit, "# unmanaged")
}

func TestDNSReadinessHealth(t *testing.T) {
	a, _ := fixture(t)
	check := func(code int, dns any) {
		t.Helper()
		r := httptest.NewRequest("GET", "http://localhost/api/health", nil)
		r.RemoteAddr = "127.0.0.1:5555"
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		var row M
		if json.Unmarshal(w.Body.Bytes(), &row) != nil || w.Code != code || row["dns_ready"] != dns || row["ok"] != (code == 200) || strings.Contains(w.Body.String(), "192.0.2") {
			t.Fatalf("health returned %d %s", w.Code, w.Body.String())
		}
	}
	check(200, nil)
	m := &dnsManager{}
	a.dnsControl = m
	m.expected.Store(&dnsExpectation{pid: 101, policy: "v1", lan: true})
	check(503, false)
	s := &dnsStatus{PID: 101, Policy: "v1", Listeners: map[int]M{1057: {"ready": true}}, checked: time.Now()}
	m.status.Store(s)
	check(503, false)
	s.Listeners[1053] = M{"ready": true}
	check(503, false)
	s.LANAddress = "192.0.2.1"
	check(200, true)
	s.Policy = "different"
	check(503, false)
	s.Policy = "v1"
	s.PID++
	check(503, false)
	s.PID--
	s.checked = time.Now().Add(-15 * time.Second)
	check(503, false)
	s.checked = time.Now()
	s.RestrictedLAN = true
	s.LANAddress = ""
	check(200, true)
	m.status.Store(nil)
	check(503, false)
}
