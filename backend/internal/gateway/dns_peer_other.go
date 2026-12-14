//go:build !linux

package gateway

import "net"

func dnsTrusted(net.Conn) bool  { return false }
func dnsSocketStale(error) bool { return false }
