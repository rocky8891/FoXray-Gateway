package gateway

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"
)

// Called inside the worker. A healthy manager can have a different topology
// snapshot; its own interface address is not evidence of worker admission.
func dnsLANAddress() (string, bool) {
	t := currentTopology()
	if t.LAN == "" || t.Interface == "" {
		return "", false
	}
	nic, err := net.InterfaceByName(t.Interface)
	if err != nil || nic.Flags&net.FlagUp == 0 {
		return "", false
	}
	addrs, _ := nic.Addrs()
	hasIPv4 := false
	for _, addr := range addrs {
		ip, _, err := net.ParseCIDR(addr.String())
		if err == nil && ip.To4() != nil && ip.IsGlobalUnicast() {
			hasIPv4 = true
			if lanDNSClientAllowed(ip) {
				return ip.String(), false
			}
		}
	}
	// Explicit client-only CIDRs can intentionally exclude the gateway.
	// Never expand the ACL to accommodate the self-test.
	return "", t.explicitLAN && hasIPv4
}

func (s *dnsStatus) lanReady() bool {
	return s.RestrictedLAN || s.LANAddress != "" || !yes(s.Listeners[1053]["ready"]) &&
		!yes(s.Listeners[1055]["ready"]) && !yes(s.Listeners[1056]["ready"])
}

// Only run in the deployment check. An empty question produces FORMERR after
// the real source ACL, without any upstream request or topology observation.
func probeDNSIngress(host string) error {
	for _, network := range []string{"udp4", "tcp4"} {
		if err := probeDNSProtocol(network, host); err != nil {
			return fmt.Errorf("智能 DNS 局域网入口 %s 自检失败: %w", network, err)
		}
	}
	return nil
}

func probeDNSProtocol(network, host string) error {
	ip := net.ParseIP(host)
	if ip.To4() == nil || !ip.IsGlobalUnicast() {
		return errors.New("局域网地址无效")
	}
	c, err := net.DialTimeout(network, net.JoinHostPort(host, strconv.Itoa(lanDNSPort)), time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	local, _, err := net.SplitHostPort(c.LocalAddr().String())
	if err != nil || !net.ParseIP(local).Equal(ip) {
		return errors.New("自检来源不是局域网地址")
	}
	c.SetDeadline(time.Now().Add(time.Second))
	q := make([]byte, 12)
	rand.Read(q[:2])
	want := dnsErrorReply(q, 1, false)
	if network == "tcp4" {
		q = append([]byte{0, 12}, q...)
		want = append([]byte{0, 12}, want...)
	}
	if _, err = c.Write(q); err != nil {
		return err
	}
	raw := make([]byte, 16)
	var n int
	if network == "tcp4" {
		n, err = io.ReadFull(c, raw[:len(want)])
	} else {
		n, err = c.Read(raw)
	}
	if err != nil {
		return err
	}
	if !bytes.Equal(raw[:n], want) {
		return errors.New("未收到预期的入口自检响应")
	}
	return nil
}
