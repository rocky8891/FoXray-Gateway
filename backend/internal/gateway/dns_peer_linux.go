//go:build linux

package gateway

import (
	"errors"
	"golang.org/x/sys/unix"
	"net"
)

func dnsTrusted(conn net.Conn) bool {
	c, ok := conn.(*net.UnixConn)
	if !ok {
		return false
	}
	raw, e := c.SyscallConn()
	if e != nil {
		return false
	}
	trusted := false
	e = raw.Control(func(fd uintptr) {
		cred, err := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
		trusted = err == nil && cred.Uid == 0
	})
	return trusted && e == nil
}
func dnsSocketStale(e error) bool { return errors.Is(e, unix.ECONNREFUSED) }
