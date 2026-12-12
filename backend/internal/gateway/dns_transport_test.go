package gateway

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"
)

func TestDNSDirectUDPAndTruncatedTCPFallback(t *testing.T) {
	for _, truncated := range []bool{false, true} {
		tcp, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer tcp.Close()
		udp, err := net.ListenPacket("udp4", tcp.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer udp.Close()
		done := make(chan error, 1)
		go func() {
			b := make([]byte, 1024)
			n, peer, e := udp.ReadFrom(b)
			if e != nil {
				done <- e
				return
			}
			reply := dnsErrorReply(b[:n], 0, truncated)
			if _, e = udp.WriteTo(reply, peer); e != nil {
				done <- e
				return
			}
			tcp.(*net.TCPListener).SetDeadline(time.Now().Add(300 * time.Millisecond))
			conn, e := tcp.Accept()
			if !truncated {
				if e == nil {
					conn.Close()
					done <- io.ErrUnexpectedEOF
					return
				}
				done <- nil
				return
			}
			if e != nil {
				done <- e
				return
			}
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(time.Second))
			size := make([]byte, 2)
			if _, e = io.ReadFull(conn, size); e != nil {
				done <- e
				return
			}
			b = make([]byte, int(binary.BigEndian.Uint16(size)))
			if _, e = io.ReadFull(conn, b); e != nil {
				done <- e
				return
			}
			reply = dnsErrorReply(b, 0, false)
			binary.BigEndian.PutUint16(size, uint16(len(reply)))
			_, e = conn.Write(append(size, reply...))
			done <- e
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		raw := testDNSQuery("example.com", 1)
		reply, err := exchangeDNSAddress(ctx, &net.Dialer{}, "127.0.0.1", tcp.Addr().String(), raw)
		cancel()
		if err != nil || !validDNSReply(raw, reply) || reply[2]&2 != 0 {
			t.Fatalf("truncated=%v error=%v reply=%v", truncated, err, reply)
		}
		if err = <-done; err != nil {
			t.Fatal(err)
		}
	}
}

func TestDNSUpstreamTransportModesAndConfigValidation(t *testing.T) {
	raw := testDNSQuery("example.com", 1)

	t.Run("tcp_prefer_succeeds_over_tcp", func(t *testing.T) {
		tcp, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer tcp.Close()
		udp, err := net.ListenPacket("udp4", tcp.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer udp.Close()
		udpHit := make(chan struct{}, 1)
		go func() {
			b := make([]byte, 512)
			if _, _, e := udp.ReadFrom(b); e == nil {
				udpHit <- struct{}{}
			}
		}()
		go func() {
			conn, e := tcp.Accept()
			if e != nil {
				return
			}
			defer conn.Close()
			size := make([]byte, 2)
			if _, e = io.ReadFull(conn, size); e != nil {
				return
			}
			q := make([]byte, int(binary.BigEndian.Uint16(size)))
			if _, e = io.ReadFull(conn, q); e != nil {
				return
			}
			reply := dnsErrorReply(q, 0, false)
			binary.BigEndian.PutUint16(size, uint16(len(reply)))
			_, _ = conn.Write(append(size, reply...))
		}()
		a, _ := fixture(t)
		ctx, row := a.lanDNS.observeDNS(withDNSTransportMode(context.Background(), "tcp_prefer"), raw, "127.0.0.1", "udp")
		ctx, cancel := context.WithTimeout(dnsTraceAction(ctx, "direct"), 2*time.Second)
		defer cancel()
		reply, err := exchangeDNSAddress(ctx, &net.Dialer{}, "127.0.0.1", tcp.Addr().String(), raw)
		if err != nil || !validDNSReply(raw, reply) {
			t.Fatalf("tcp_prefer failed: %v", err)
		}
		if len(row.Attempts) != 1 || row.Attempts[0].Transport != "tcp" {
			t.Fatalf("expected tcp attempt, got %+v", row.Attempts)
		}
		select {
		case <-udpHit:
			t.Fatal("unexpected UDP query when TCP succeeded")
		default:
		}
	})

	t.Run("tcp_prefer_falls_back_to_udp_on_tcp_drop_or_refuse", func(t *testing.T) {
		// Hold a blackhole TCP listener that accepts nothing (or closes/hangs) while UDP answers immediately.
		tcp, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := tcp.Addr().String()
		tcp.Close() // closed TCP port -> immediate connection refused, testing fallback
		udp, err := net.ListenPacket("udp4", addr)
		if err != nil {
			t.Fatal(err)
		}
		defer udp.Close()
		go func() {
			b := make([]byte, 1024)
			n, peer, e := udp.ReadFrom(b)
			if e == nil {
				_, _ = udp.WriteTo(dnsErrorReply(b[:n], 0, false), peer)
			}
		}()
		a, _ := fixture(t)
		ctx, row := a.lanDNS.observeDNS(withDNSTransportMode(context.Background(), "tcp_prefer"), raw, "127.0.0.1", "udp")
		ctx, cancel := context.WithTimeout(dnsTraceAction(ctx, "direct"), 2*time.Second)
		defer cancel()
		reply, err := exchangeDNSAddress(ctx, &net.Dialer{}, "127.0.0.1", addr, raw)
		if err != nil || !validDNSReply(raw, reply) {
			t.Fatalf("tcp_prefer fallback failed: %v", err)
		}
		if len(row.Attempts) != 1 || row.Attempts[0].Transport != "tcp→udp" || row.Attempts[0].Result != "NOERROR" {
			t.Fatalf("expected tcp→udp NOERROR attempt, got %+v", row.Attempts)
		}
	})

	t.Run("tcp_only_and_udp_only_do_not_cross_fallback", func(t *testing.T) {
		tcp, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := tcp.Addr().String()
		tcp.Close()
		udp, err := net.ListenPacket("udp4", addr)
		if err != nil {
			t.Fatal(err)
		}
		defer udp.Close()
		go func() {
			b := make([]byte, 1024)
			for {
				n, peer, e := udp.ReadFrom(b)
				if e != nil {
					return
				}
				_, _ = udp.WriteTo(dnsErrorReply(b[:n], 0, true), peer) // TC=1
			}
		}()
		ctxTCP, cancelTCP := context.WithTimeout(withDNSTransportMode(context.Background(), "tcp_only"), 500*time.Millisecond)
		defer cancelTCP()
		if _, err := exchangeDNSAddress(ctxTCP, &net.Dialer{}, "127.0.0.1", addr, raw); err == nil {
			t.Fatal("tcp_only unexpectedly succeeded without TCP listener")
		}
		ctxUDP, cancelUDP := context.WithTimeout(withDNSTransportMode(context.Background(), "udp_only"), time.Second)
		defer cancelUDP()
		reply, err := exchangeDNSAddress(ctxUDP, &net.Dialer{}, "127.0.0.1", addr, raw)
		if err != nil || !validDNSReply(raw, reply) || reply[2]&2 == 0 {
			t.Fatalf("udp_only expected truncated UDP reply without TCP retry, got err=%v reply=%v", err, reply)
		}
	})

	t.Run("config_validation_and_persistence", func(t *testing.T) {
		a, _ := fixture(t)
		for _, valid := range []string{"udp_prefer", "tcp_prefer", "udp_only", "tcp_only"} {
			if err := a.saveXraySettings(M{"dns_upstream_transport": valid}); err != nil {
				t.Fatalf("reject valid transport %s: %v", valid, err)
			}
			if got := str(a.lanDNS.policySnapshot()["dns_upstream_transport"]); got != valid {
				t.Fatalf("policySnapshot got %s, want %s", got, valid)
			}
		}
		if err := a.saveXraySettings(M{"dns_upstream_transport": "doh"}); err == nil {
			t.Fatal("accepted invalid dns_upstream_transport")
		}
		if err := a.saveXraySettings(M{"dns_upstream_transport": true}); err == nil {
			t.Fatal("accepted non-string dns_upstream_transport")
		}
	})
}
