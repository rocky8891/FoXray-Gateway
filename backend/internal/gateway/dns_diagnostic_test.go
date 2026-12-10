package gateway

import (
	"net"
	"strings"
	"testing"
)

func TestDNSDiagnosticPersistsResponseAndCanReplay(t *testing.T) {
	a, _ := fixture(t)
	listener, e := net.ListenPacket("udp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer listener.Close()
	go func() {
		for {
			raw := make([]byte, 65535)
			n, peer, e := listener.ReadFrom(raw)
			if e != nil {
				return
			}
			_, _ = listener.WriteTo(dnsFixtureReply(raw[:n], false), peer)
		}
	}()
	port := listener.LocalAddr().(*net.UDPAddr).Port
	if e = a.audit("diagnostic.result", "path record", true, M{"parameters": M{"target": "localhost"}, "ok": true}); e != nil {
		t.Fatal(e)
	}
	params := M{"kind": "dns", "domain": "www.example.org", "server": "127.0.0.1", "port": port, "mode": "system"}
	if e = a.diagnose(a.ctx, &Job{ID: "dns-first"}, params); e != nil {
		t.Fatal(e)
	}
	result := obj(a.diagnosticResult("dns-first")["result"])
	details := obj(result["details"])
	if !yes(details["ok"]) || !yes(details["dns_response_verified"]) || len(arr(details["dns_answers"])) == 0 || len(arr(details["steps"])) == 0 || len(arr(details["probe_connections"])) == 0 {
		t.Fatal("DNS result, response or execution log missing", details)
	}
	replay := a.diagnosticParams(str(result["id"]))
	if replay["kind"] != "dns" || replay["domain"] != "www.example.org" || replay["mode"] != "system" || int(num(replay["port"])) != port {
		t.Fatal("DNS replay parameters changed", replay)
	}
	if e = a.diagnose(a.ctx, &Job{ID: "dns-replay"}, replay); e != nil {
		t.Fatal(e)
	}
	dns := a.diagnosticHistory("", "dns")["items"].([]M)
	paths := a.diagnosticHistory("", "path")["items"].([]M)
	if len(dns) != 2 || len(paths) != 1 || paths[0]["message"] != "path record" {
		t.Fatal("DNS/path logs mixed", dns, paths)
	}
	if !strings.Contains(str(dns[0]["message"]), "www.example.org") || !strings.Contains(str(dns[0]["message"]), "DNS诊断") {
		t.Fatal("DNS summary missing query", dns[0]["message"])
	}
}

func TestDNSDiagnosticDefaultsAndFailuresAreLogged(t *testing.T) {
	a, _ := fixture(t)
	if a.diagnose(a.ctx, &Job{ID: "dns-defaults"}, M{"kind": "dns", "mode": "invalid"}) == nil {
		t.Fatal("invalid mode accepted")
	}
	result := obj(a.diagnosticResult("dns-defaults")["result"])
	details := obj(result["details"])
	p := obj(details["parameters"])
	if p["domain"] != "www.google.com" || p["server"] != "1.1.1.1" || int(num(p["port"])) != 53 {
		t.Fatal("unexpected DNS defaults", p)
	}
	if yes(details["ok"]) || details["error"] == nil || len(arr(details["steps"])) == 0 || result["status"] != "error" {
		t.Fatal("DNS failure not preserved", result)
	}
	if len(a.diagnosticHistory("", "dns")["items"].([]M)) != 1 || len(a.diagnosticHistory("", "path")["items"].([]M)) != 0 {
		t.Fatal("DNS failure misclassified")
	}
}
