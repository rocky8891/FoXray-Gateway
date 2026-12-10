//go:build linux

package gateway

import (
	"context"
	"net"
	"os"
	"testing"
)

func TestDNSDiagnosticPacketSocketMatchesThisQuery(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("packet observation requires CAP_NET_RAW")
	}
	listener, e := net.ListenPacket("udp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer listener.Close()
	go func() {
		raw := make([]byte, 2048)
		n, peer, e := listener.ReadFrom(raw)
		if e == nil {
			listener.WriteTo(dnsFixtureReply(raw[:n], false), peer)
		}
	}()
	observe, stop := observeDNSDiagnosticPackets("www.example.org")
	defer stop()
	result, e := measureDiagnosticDNS(context.Background(), "127.0.0.1", listener.LocalAddr().(*net.UDPAddr).Port, "www.example.org", false)
	if e != nil {
		t.Fatal(e)
	}
	rows := observe(arr(result["probe_connections"]))
	if len(rows) != 1 || obj(rows[0])["interface"] != "lo" {
		t.Fatal("matching query not observed", rows)
	}
	if extra := observe([]any{M{"network": "udp", "source": "127.0.0.1:1", "target": listener.LocalAddr().String()}}); len(extra) != 0 {
		t.Fatal("unrelated tuple matched", extra)
	}
}
