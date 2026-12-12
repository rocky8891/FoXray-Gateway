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
