//go:build !linux

package gateway

import "net"

func enableDNSOriginalDestination(conn *net.UDPConn) error { return nil }
func dnsOriginalUDP(oob []byte) string                     { return "" }
func dnsOriginalTCP(conn net.Conn) string                  { return "" }

func dnsOriginalConntrack(peer string, listenerPort int) string { return "" }

func dnsLocalUDP(oob []byte) string { return "" }
func writeDNSReplyUDP(conn *net.UDPConn, raw []byte, peer *net.UDPAddr, local string) {
	conn.WriteToUDP(raw, peer)
}

func dnsOriginalTCPPort(conn net.Conn, port uint16) string { return "" }
