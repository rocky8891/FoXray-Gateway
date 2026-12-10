//go:build linux

package gateway

import (
	"golang.org/x/sys/unix"
	"net"
	"sync"
	"time"
)

// A short-lived read-only packet socket. Nothing is installed in nftables or
// conntrack. Only outgoing DNS-like UDP and TCP SYN headers enter the queue;
// user-space retains this question and exact diagnostic tuples only.
func observeDNSDiagnosticPackets(domain string) (func([]any) []any, func()) {
	none := func([]any) []any { return nil }
	proto := int(uint16(unix.ETH_P_ALL)<<8 | uint16(unix.ETH_P_ALL)>>8)
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, proto)
	if err != nil {
		return none, func() {}
	}
	filter := []unix.SockFilter{
		{Code: 0x30, K: 0}, {Code: 0x54, K: 0xf0}, {Code: 0x15, Jt: 1, K: 0x40}, {Code: 0x15, Jt: 6, Jf: 13, K: 0x60},
		{Code: 0x30, K: 9}, {Code: 0x15, Jt: 10, K: 17}, {Code: 0x15, Jf: 10, K: 6},
		{Code: 0xb1, K: 0}, {Code: 0x50, K: 13}, {Code: 0x45, Jt: 6, Jf: 7, K: 2},
		{Code: 0x30, K: 6}, {Code: 0x15, Jt: 4, K: 17}, {Code: 0x15, Jf: 4, K: 6},
		{Code: 0x30, K: 53}, {Code: 0x45, Jt: 1, Jf: 2, K: 2},
		{Code: 0x06, K: 0},
		{Code: 0x06, K: 2048}, {Code: 0x06, K: 0},
	}
	if err = unix.SetsockoptSockFprog(fd, unix.SOL_SOCKET, unix.SO_ATTACH_FILTER, &unix.SockFprog{Len: uint16(len(filter)), Filter: &filter[0]}); err != nil {
		unix.Close(fd)
		return none, func() {}
	}
	var mu sync.Mutex
	rows := []M{}
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		buffer := make([]byte, 4096)
		stopping := false
		for {
			for i := 0; i < 512; i++ {
				n, sa, e := unix.Recvfrom(fd, buffer, 0)
				if e != nil {
					break
				}
				link, ok := sa.(*unix.SockaddrLinklayer)
				if !ok || link.Pkttype != unix.PACKET_OUTGOING {
					continue
				}
				row := dnsDiagnosticPacket(buffer[:n], domain)
				if row == nil {
					continue
				}
				iface, e := net.InterfaceByIndex(link.Ifindex)
				if e != nil {
					continue
				}
				row["interface"] = iface.Name
				mu.Lock()
				if len(rows) < 512 {
					rows = append(rows, row)
				}
				mu.Unlock()
			}
			if stopping {
				return
			}
			select {
			case <-done:
				stopping = true
			case <-ticker.C:
			}
		}
	}()
	var once sync.Once
	stop := func() { once.Do(func() { close(done); <-finished; unix.Close(fd) }) }
	return func(flows []any) []any {
		// Drain before snapshot, including packets queued immediately before reply.
		stop()
		mu.Lock()
		defer mu.Unlock()
		matched := []any{}
		seen := map[string]bool{}
		for _, row := range rows {
			for _, value := range flows {
				flow := obj(value)
				key := socketMetadataKey(str(flow["network"]), str(flow["source"]), str(flow["target"]))
				if socketMetadataKey(str(row["network"]), str(row["source"]), str(row["target"])) == key && !seen[key+str(row["interface"])] {
					matched = append(matched, row)
					seen[key+str(row["interface"])] = true
				}
			}
		}
		return matched
	}, stop
}
