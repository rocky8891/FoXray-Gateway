//go:build linux

package gateway

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestKernelWarpRoutingPackets(t *testing.T) {
	if os.Getenv("FOXRAY_WARP_KERNEL_CHILD") != "1" {
		if os.Getenv("FOXRAY_KERNEL_TESTS") != "1" {
			t.Skip("isolated kernel test")
		}
		cmd := exec.Command("unshare", "-n", os.Args[0], "-test.run=^TestKernelWarpRoutingPackets$", "-test.v")
		cmd.Env = append(os.Environ(), "FOXRAY_WARP_KERNEL_CHILD=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(string(out), err)
		}
		t.Log(string(out))
		return
	}
	run := func(input string, args ...string) string {
		t.Helper()
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(args, string(out), err)
		}
		return string(out)
	}
	run("", "ip", "link", "set", "lo", "up")
	for _, dev := range []string{"direct0", "CloudflareWARP"} {
		run("", "ip", "link", "add", dev, "type", "dummy")
		run("", "ip", "link", "set", dev, "up")
	}
	run("", "ip", "link", "add", "lan0", "type", "veth", "peer", "name", "client0")
	run("", "ip", "link", "set", "lan0", "up")
	run("", "ip", "link", "set", "client0", "up")
	run("", "ip", "addr", "add", "192.0.2.1/24", "dev", "lan0")
	run("", "sysctl", "-w", "net.ipv4.ip_forward=1", "net.ipv4.conf.all.rp_filter=0", "net.ipv4.conf.lan0.rp_filter=0")
	run("", "ip", "addr", "add", "198.51.100.1/24", "dev", "direct0")
	run("", "ip", "addr", "add", "10.254.253.1/30", "dev", "CloudflareWARP")
	run("", "ip", "route", "add", "default", "dev", "direct0")
	run("", "ip", "route", "add", "table", "65743", "default", "dev", "CloudflareWARP")
	run("", "ip", "rule", "add", "pref", "16077", "fwmark", "0x40000000", "lookup", "65743")
	a, _ := fixture(t)
	a.runner = SystemRunner{}
	c := warpTestConfig()
	p, err := a.compileWarpRoutingPolicy(c)
	if err != nil {
		t.Fatal(err)
	}
	rules, err := a.warpRoutingRules(c, Topology{Interface: "lan0", LAN: "192.0.2.0/24"}, "force", true)
	if err != nil {
		t.Fatal(err)
	}
	run(rules, "nft", "-c", "-f", "-")
	run(rules, "nft", "-f", "-")
	signature, err := a.warpRulesSignature()
	if err != nil {
		t.Fatal(err)
	}
	c["_warp_policy"] = p
	raw := dnsErrorReply(testDNSQuery("www.google.com", 1), 0, false)
	raw[7] = 1
	raw = append(raw, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 142, 250, 1, 1)
	if err := a.rememberWarpDNS(c, raw); err != nil {
		t.Fatal(err)
	}
	if err := a.rememberWarpDNS(c, raw); err != nil {
		t.Fatal(err)
	}
	run(`add table ip proof
add chain ip proof out { type filter hook postrouting priority 110; policy accept; }
add rule ip proof out oifname CloudflareWARP ip daddr 1.1.1.1 ip protocol icmp counter comment "icmp-warp"
add rule ip proof out oifname direct0 ip daddr 8.8.4.4 ip protocol icmp counter comment "icmp-direct"
add rule ip proof out oifname CloudflareWARP ip daddr 142.250.1.1 tcp dport 8443 counter comment "tcp-warp"
add rule ip proof out oifname CloudflareWARP ip daddr 142.250.1.1 udp dport 12345 counter comment "udp-warp"
`, "nft", "-f", "-")
	exec.Command("ping", "-n", "-c", "1", "-W", "1", "1.1.1.1").Run()
	exec.Command("ping", "-n", "-c", "1", "-W", "1", "8.8.4.4").Run()
	run("", "python3", "-c", `import socket
s=socket.socket();s.settimeout(.2)
try:s.connect(("142.250.1.1",8443))
except OSError:pass
s.close()
s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM);s.sendto(b"warp-test",("142.250.1.1",12345));s.close()`)
	observed := run("", "nft", "list", "table", "ip", "proof")
	count := 0
	for _, line := range strings.Split(observed, string(rune(10))) {
		if strings.Contains(line, "comment") {
			count++
			if strings.Contains(line, "packets 0 ") {
				t.Fatal("wrong exit", observed)
			}
		}
	}
	if count != 4 {
		t.Fatal("missing counters", observed)
	}
	run(`add rule ip proof out iifname lan0 oifname CloudflareWARP ip daddr 1.1.1.1 ip protocol icmp counter comment "lan-icmp-warp"
add rule ip proof out iifname lan0 oifname direct0 ip daddr 8.8.4.4 ip protocol icmp counter comment "lan-icmp-direct"
`, "nft", "-f", "-")
	run("", "python3", "-c", `import socket,struct,time,fcntl
def mac(dev):
 s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM)
 try:return fcntl.ioctl(s.fileno(),0x8927,struct.pack("256s",dev.encode()))[18:24]
 finally:s.close()
def checksum(b):
 if len(b)%2:b+=b"\0"
 s=sum(struct.unpack("!%dH"%(len(b)//2),b));s=(s&65535)+(s>>16);s=(s&65535)+(s>>16);return (~s)&65535
s=socket.socket(socket.AF_PACKET,socket.SOCK_RAW);s.bind(("client0",0))
for dest in ["1.1.1.1","8.8.4.4"]:
 payload=struct.pack("!BBHHH",8,0,0,1234,1);payload=payload[:2]+struct.pack("!H",checksum(payload))+payload[4:]
 h=struct.pack("!BBHHHBBH4s4s",69,0,28,1,0,64,1,0,socket.inet_aton("192.0.2.2"),socket.inet_aton(dest));h=h[:10]+struct.pack("!H",checksum(h))+h[12:]
 s.send(mac("lan0")+mac("client0")+b"\x08\x00"+h+payload)
time.sleep(.1);s.close()`)
	proof := run("", "nft", "list", "table", "ip", "proof")
	for _, line := range strings.Split(proof, string(rune(10))) {
		if strings.Contains(line, "lan-icmp") && strings.Contains(line, "packets 0 ") {
			t.Fatal("LAN packet wrong exit", proof)
		}
	}
	if after, e := a.warpRulesSignature(); e != nil || after != signature {
		t.Fatal("runtime traffic changed configuration signature", after, signature, e)
	}
	host, err := a.warpRoutingRules(c, Topology{}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	run("delete table ip "+warpHostTable+string(rune(10))+host+a.warpCachedDNSRules(p), "nft", "-f", "-")
	if _, err := a.syncActiveWarpRouting(c); err != nil {
		t.Fatal(err)
	}
	if got := run("", "nft", "list", "set", "ip", warpHostTable, p.setName(2)); !strings.Contains(got, "142.250.1.1") {
		t.Fatal(got)
	}
	t.Log(observed)
}
