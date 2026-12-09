package gateway

import (
	"encoding/binary"
	"net"
	"strconv"
)

// Only a matching outbound IPv4 TCP SYN is accepted as interface evidence.
func matchesWarpDiagnosticSYN(packet []byte, target net.IP, sourcePort, targetPort uint16) bool {
	if len(packet) < 40 || packet[0]>>4 != 4 || packet[9] != 6 || binary.BigEndian.Uint16(packet[6:8])&0x3fff != 0 {
		return false
	}
	offset := int(packet[0]&15) * 4
	if offset < 20 || len(packet) < offset+20 || !net.IP(packet[16:20]).Equal(target) {
		return false
	}
	tcp := packet[offset:]
	return binary.BigEndian.Uint16(tcp[:2]) == sourcePort && binary.BigEndian.Uint16(tcp[2:4]) == targetPort && tcp[13]&0x12 == 0x02
}

func (a *App) warpDiagnosticRoute(scope, protocol, target string, port int) (string, bool) {
	if scope != "host" || (protocol != "tls" && protocol != "tcp") || (port != 80 && port != 443) || net.ParseIP(target).To4() == nil || captureBypassAddress([]string{"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.168.0.0/16", "198.18.0.0/15", "224.0.0.0/3"}, target) {
		return "", false
	}
	if active, err := a.warpHostTableExists(); err != nil || !active {
		return "", false
	}
	rows, err := a.commandJSON("ip", "-j", "-4", "route", "get", target, "mark", "0x40000000")
	if err == nil && len(rows) > 0 && str(obj(rows[0])["dev"]) == "CloudflareWARP" {
		return "WARP → CloudflareWARP（按接管标记查询）", true
	}
	return "WARP 接管已启用，未确认带标记路由", true
}

func diagnosticSourcePort(source string) uint16 {
	_, p, err := net.SplitHostPort(source)
	if err != nil {
		return 0
	}
	n, _ := strconv.ParseUint(p, 10, 16)
	return uint16(n)
}
