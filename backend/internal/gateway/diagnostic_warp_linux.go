//go:build linux

package gateway

import (
	"encoding/binary"
	"net"

	"golang.org/x/sys/unix"
)

func observeWarpDiagnostic(target string, port int) (func(string) bool, func()) {
	no := func(string) bool { return false }
	noop := func() {}
	iface, err := net.InterfaceByName("CloudflareWARP")
	if err != nil {
		return no, noop
	}
	// Linux packet sockets expect the protocol field in network byte order.
	proto := int(uint16(unix.ETH_P_ALL)<<8 | uint16(unix.ETH_P_ALL)>>8)
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, 0)
	if err != nil {
		return no, noop
	}
	closeSocket := func() { _ = unix.Close(fd) }
	ip := net.ParseIP(target).To4()
	if ip == nil {
		closeSocket()
		return no, noop
	}
	// Restrict queued packets to the diagnostic destination and SYN headers.
	filter := []unix.SockFilter{
		{Code: 0x30, K: 0}, {Code: 0x54, K: 0xf0}, {Code: 0x15, Jf: 10, K: 0x40},
		{Code: 0x30, K: 9}, {Code: 0x15, Jf: 8, K: 6},
		{Code: 0x20, K: 16}, {Code: 0x15, Jf: 6, K: binary.BigEndian.Uint32(ip)},
		{Code: 0xb1, K: 0}, {Code: 0x48, K: 2}, {Code: 0x15, Jf: 3, K: uint32(port)},
		{Code: 0x50, K: 13}, {Code: 0x45, Jf: 1, K: 2},
		{Code: 0x06, K: 96}, {Code: 0x06, K: 0},
	}
	if err = unix.SetsockoptSockFprog(fd, unix.SOL_SOCKET, unix.SO_ATTACH_FILTER, &unix.SockFprog{Len: uint16(len(filter)), Filter: &filter[0]}); err != nil {
		closeSocket()
		return no, noop
	}
	if err = unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: uint16(proto), Ifindex: iface.Index}); err != nil {
		closeSocket()
		return no, noop
	}
	return func(source string) bool {
		sp := diagnosticSourcePort(source)
		if sp == 0 {
			return false
		}
		var buf [96]byte
		for i := 0; i < 4096; i++ {
			n, sa, err := unix.Recvfrom(fd, buf[:], 0)
			if err != nil {
				return false
			}
			link, ok := sa.(*unix.SockaddrLinklayer)
			if ok && link.Pkttype == unix.PACKET_OUTGOING && matchesWarpDiagnosticSYN(buf[:n], ip, sp, uint16(port)) {
				return true
			}
		}
		return false
	}, closeSocket
}
