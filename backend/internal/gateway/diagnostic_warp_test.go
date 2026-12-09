package gateway

import (
	"context"
	"encoding/binary"
	"net"
	"os"
	"testing"
	"time"
)

func TestWarpDiagnosticEvidence(t *testing.T) {
	packet := make([]byte, 40)
	packet[0], packet[9], packet[33] = 0x45, 6, 2
	ip := net.ParseIP("142.251.151.119")
	copy(packet[16:20], ip.To4())
	binary.BigEndian.PutUint16(packet[20:22], 42000)
	binary.BigEndian.PutUint16(packet[22:24], 443)
	if !matchesWarpDiagnosticSYN(packet, ip, 42000, 443) || matchesWarpDiagnosticSYN(packet, ip, 42001, 443) {
		t.Fatal("SYN must match the probe tuple")
	}
	packet[33] = 18
	if matchesWarpDiagnosticSYN(packet, ip, 42000, 443) {
		t.Fatal("SYN-ACK is not outbound evidence")
	}
}

func TestLiveWarpDiagnosticEvidence(t *testing.T) {
	if os.Getenv("FOXRAY_TEST_WARP_DIAGNOSTIC") != "1" {
		t.Skip("requires active WARP host capture")
	}
	const target = "142.251.151.119"
	observe, stop := observeWarpDiagnostic(target, 443)
	defer stop()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	result, err := measureDiagnosticHTTPS(ctx, "www.google.com", target, 443, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !observe(str(result["local_source"])) {
		t.Fatal("matching SYN not observed on CloudflareWARP")
	}
	t.Log("HTTP 204; matching SYN observed on CloudflareWARP")
}
