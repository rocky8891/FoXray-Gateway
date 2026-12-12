package gateway

import (
	"bufio"
	"bytes"
	"fmt"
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

// Uses the installed core and a private loopback fixture, never production rules.
func TestRealCoreReportsMatchedRuleAndVersion(t *testing.T) {
	binary := os.Getenv("FOXRAY_XRAY_BINARY")
	if binary == "" {
		t.Skip("requires actual Xray binary")
	}
	a, _ := fixture(t)
	shortBase, err := os.MkdirTemp("", "fx-core-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(shortBase)
	a.base = shortBase
	if err := os.MkdirAll(filepath.Dir(a.routingWebhookPath()), 0700); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("unix", a.routingWebhookPath())
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	events := make(chan routeEvent, 8)
	a.routes.onRecord = func(e routeEvent) { a.observeProxyRoute(e); events <- e }
	receiver := &http.Server{Handler: a.routes}
	go receiver.Serve(listener)
	defer receiver.Close()
	targets := []net.Listener{}
	inbounds := []any{}
	rules := []any{}
	addresses := []string{}
	for i := 0; i < 2; i++ {
		target, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		targets = append(targets, target)
		defer target.Close()
		go func(l net.Listener) {
			for {
				c, e := l.Accept()
				if e != nil {
					return
				}
				go func() { defer c.Close(); io.Copy(c, c) }()
			}
		}(target)
		_, port, _ := net.SplitHostPort(target.Addr().String())
		reserve, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		address := reserve.Addr().String()
		_, ip, _ := net.SplitHostPort(address)
		inPort, _ := strconv.Atoi(ip)
		reserve.Close()
		addresses = append(addresses, address)
		if i == 0 {
			inbounds = append(inbounds, M{"tag": "tun", "listen": "127.0.0.1", "port": inPort, "protocol": "http", "settings": M{}})
		}
		rules = append(rules, M{"type": "field", "port": port, "outboundTag": "out-direct"})
	}
	engine := M{"log": M{"loglevel": "none"}, "inbounds": inbounds, "outbounds": []any{M{"tag": "out-direct", "protocol": "freedom", "settings": M{}}}, "routing": M{"domainStrategy": "AsIs", "rules": rules}}
	if err := os.MkdirAll(filepath.Join(a.base, "private"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(a.base, "private", "traffic-policy.json"), M{"enabled": true}); err != nil {
		t.Fatal(err)
	}
	a.engineTelemetry(engine)
	// Keep the statistics integration fixture independent of production ports.
	obj(engine["metrics"])["listen"] = "127.0.0.1:0"
	a.attachExistingRoutingWebhooks(engine)
	path := filepath.Join(a.base, "engine.json")
	if err := writeJSON(path, engine); err != nil {
		t.Fatal(err)
	}
	core := exec.Command(binary, "run", "-c", path)
	var coreLog bytes.Buffer
	core.Stdout = &coreLog
	core.Stderr = &coreLog
	if err := core.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { core.Process.Kill(); core.Wait() }()
	ids := []string{}
	for i := range addresses {
		var c net.Conn
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			c, err = net.DialTimeout("tcp", addresses[0], 100*time.Millisecond)
			if err == nil {
				break
			}
			time.Sleep(30 * time.Millisecond)
		}
		if err != nil {
			t.Fatal("isolated core not listening", coreLog.String())
		}
		a.routes.expectProbe("tcp", c.LocalAddr().String(), targets[i].Addr().String())
		c.SetDeadline(time.Now().Add(3 * time.Second))
		fmt.Fprintf(c, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", targets[i].Addr(), targets[i].Addr())
		response, connectErr := http.ReadResponse(bufio.NewReader(c), &http.Request{Method: "CONNECT"})
		if connectErr != nil || response.StatusCode != 200 {
			t.Fatal("isolated HTTP tunnel failed", connectErr)
		}
		c.Write([]byte("probe"))
		buf := make([]byte, 5)
		_, err = io.ReadFull(c, buf)
		c.Close()
		if err != nil || string(buf) != "probe" {
			t.Fatal("isolated forwarding failed", err)
		}
		select {
		case event := <-events:
			hook := str(obj(obj(rules[i])["webhook"])["url"])
			parts := strings.Split(hook, "/")
			if event.RuleID != parts[len(parts)-1] || event.PolicyVersion != routingEventVersion(engine) || event.Outbound != "out-direct" {
				t.Fatal("core callback identity mismatch", event)
			}
			ids = append(ids, event.RuleID)
			rows := a.proxyObservations.snapshot()
			if len(rows) != i+1 || rows[i].RuleSnapshot == nil || rows[i].RuleSnapshot.Position != i+1 {
				t.Fatal("actual core callback did not attach exact statistics-enabled rule snapshot")
			}
		case <-time.After(4 * time.Second):
			t.Fatal("core did not invoke per-rule Unix callback")
		}
	}
	if ids[0] == ids[1] {
		t.Fatal("different matched rules sharing an outbound are indistinguishable")
	}
}
