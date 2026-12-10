package gateway

import (
	"encoding/binary"
	"net"
	"strconv"
	"strings"
)

// Packet sockets use SOCK_DGRAM: packet begins at the IP header. Reject
// fragments and extension headers rather than attributing unrelated traffic.
func dnsDiagnosticPacket(packet []byte, domain string) M {
	var source, target net.IP
	var protocol byte
	offset := 0
	if len(packet) >= 20 && packet[0]>>4 == 4 {
		if binary.BigEndian.Uint16(packet[6:8])&0x3fff != 0 {
			return nil
		}
		offset = int(packet[0]&15) * 4
		if offset < 20 || len(packet) < offset+8 {
			return nil
		}
		length := int(binary.BigEndian.Uint16(packet[2:4]))
		if length < offset+8 || length > len(packet) {
			return nil
		}
		packet = packet[:length]
		protocol, source, target = packet[9], net.IP(packet[12:16]), net.IP(packet[16:20])
	} else if len(packet) >= 48 && packet[0]>>4 == 6 {
		offset = 40
		length := 40 + int(binary.BigEndian.Uint16(packet[4:6]))
		if length < 48 || length > len(packet) {
			return nil
		}
		packet = packet[:length]
		protocol, source, target = packet[6], net.IP(packet[8:24]), net.IP(packet[24:40])
	} else {
		return nil
	}
	transport := packet[offset:]
	network := ""
	if protocol == 17 {
		length := int(binary.BigEndian.Uint16(transport[4:6]))
		if length < 20 || length > len(transport) {
			return nil
		}
		question, err := parseDNSQuestion(transport[8:length])
		if err != nil || transport[10]&0x80 != 0 || !strings.EqualFold(strings.TrimSuffix(question.name, "."), strings.TrimSuffix(domain, ".")) {
			return nil
		}
		network = "udp"
	} else if protocol == 6 && len(transport) >= 20 && transport[13]&0x12 == 0x02 {
		network = "tcp"
	} else {
		return nil
	}
	return M{"network": network, "source": net.JoinHostPort(source.String(), strconv.Itoa(int(binary.BigEndian.Uint16(transport[:2])))), "target": net.JoinHostPort(target.String(), strconv.Itoa(int(binary.BigEndian.Uint16(transport[2:4]))))}
}
