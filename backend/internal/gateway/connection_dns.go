package gateway

import (
	"encoding/binary"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// The cache retains only observed answers, scoped to the client that received them.
type dnsConnectionCache struct {
	mu            sync.Mutex
	answers       map[dnsConnectionKey]map[string]dnsObservation
	entries       int
	pruned        time.Time
	overflowUntil time.Time
}

type dnsConnectionKey struct{ client, target netip.Addr }
type dnsObservation struct{ seen, expires time.Time }
type dnsAddressRecord struct {
	owner string
	ip    netip.Addr
	ttl   uint32
}
type dnsAliasRecord struct {
	target string
	ttl    uint32
}

func endpointAddress(value string) netip.Addr {
	if host, _, err := net.SplitHostPort(value); err == nil {
		value = host
	}
	ip, err := netip.ParseAddr(value)
	if err != nil {
		return netip.Addr{}
	}
	return ip.Unmap()
}

func dnsConnectionAnswers(raw []byte) (string, map[netip.Addr]uint32) {
	q, err := parseDNSQuestion(raw)
	if err != nil || raw[2]&0x82 != 0x80 || raw[3]&15 != 0 || q.class != 1 || (q.kind != 1 && q.kind != 28) || q.name == "" {
		return "", nil
	}
	for _, ch := range q.name {
		if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-' || ch == '.' || ch == '_') {
			return "", nil
		}
	}
	count := int(binary.BigEndian.Uint16(raw[6:8]))
	if count > 128 {
		return "", nil
	}
	addresses := make([]dnsAddressRecord, 0, count)
	aliases := map[string]dnsAliasRecord{}
	offset := q.end
	for i := 0; i < count; i++ {
		owner, end, err := dnsName(raw, offset)
		if err != nil || end+10 > len(raw) {
			return "", nil
		}
		kind := binary.BigEndian.Uint16(raw[end : end+2])
		class := binary.BigEndian.Uint16(raw[end+2 : end+4])
		ttl := binary.BigEndian.Uint32(raw[end+4 : end+8])
		size := int(binary.BigEndian.Uint16(raw[end+8 : end+10]))
		offset = end + 10 + size
		if offset > len(raw) {
			return "", nil
		}
		if class != 1 {
			continue
		}
		switch {
		case kind == 5:
			target, nameEnd, err := dnsName(raw, end+10)
			if err != nil || nameEnd != offset {
				return "", nil
			}
			if old, exists := aliases[owner]; exists {
				if old.target != target {
					return "", nil
				}
				ttl = min(ttl, old.ttl)
			}
			aliases[owner] = dnsAliasRecord{target, ttl}
		case kind == q.kind && (kind == 1 && size == 4 || kind == 28 && size == 16):
			ip, ok := netip.AddrFromSlice(raw[end+10 : offset])
			if ok {
				addresses = append(addresses, dnsAddressRecord{owner, ip.Unmap(), ttl})
			}
		}
	}
	allowed := map[string]uint32{q.name: 600}
	for owner := q.name; len(allowed) <= 16; {
		alias, ok := aliases[owner]
		if !ok {
			break
		}
		if _, cyclic := allowed[alias.target]; cyclic {
			return "", nil
		}
		allowed[alias.target] = min(allowed[owner], alias.ttl)
		owner = alias.target
	}
	result := map[netip.Addr]uint32{}
	for _, address := range addresses {
		if ttl, ok := allowed[address.owner]; ok {
			ttl = min(ttl, address.ttl)
			if previous, exists := result[address.ip]; exists {
				ttl = min(ttl, previous)
			}
			result[address.ip] = ttl
		}
	}
	return q.name, result
}

func (c *dnsConnectionCache) remember(client netip.Addr, raw []byte, seen time.Time) {
	if !client.IsValid() {
		return
	}
	domain, answers := dnsConnectionAnswers(raw)
	if len(answers) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.answers == nil {
		c.answers = map[dnsConnectionKey]map[string]dnsObservation{}
	}
	if seen.Sub(c.pruned) >= time.Minute || c.entries >= 16384 {
		for key, names := range c.answers {
			for name, answer := range names {
				if !seen.Before(answer.expires) {
					delete(names, name)
					c.entries--
				}
			}
			if len(names) == 0 {
				delete(c.answers, key)
			}
		}
		c.pruned = seen
	}
	for target, ttl := range answers {
		if ttl == 0 {
			continue
		}
		key := dnsConnectionKey{client, target}
		names := c.answers[key]
		previous, exists := names[domain]
		if !exists && c.entries >= 16384 {
			c.overflowUntil = maxTime(c.overflowUntil, seen.Add(time.Duration(ttl)*time.Second))
			continue
		}
		if names == nil {
			names = map[string]dnsObservation{}
			c.answers[key] = names
		}
		if !exists {
			c.entries++
		}
		expires := seen.Add(time.Duration(ttl) * time.Second)
		if exists && !seen.After(previous.expires) {
			seenStart := previous.seen
			names[domain] = dnsObservation{seenStart, maxTime(expires, previous.expires)}
		} else {
			names[domain] = dnsObservation{seen, expires}
		}
	}
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func (c *dnsConnectionCache) infer(source, destination string, started time.Time) string {
	key := dnsConnectionKey{endpointAddress(source), endpointAddress(destination)}
	if !key.client.IsValid() || !key.target.IsValid() {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if started.Before(c.overflowUntil) {
		return ""
	}
	domain := ""
	for name, answer := range c.answers[key] {
		if started.Before(answer.seen) || !started.Before(answer.expires) {
			continue
		}
		if domain != "" {
			return ""
		}
		domain = name
	}
	return strings.TrimSuffix(domain, ".")
}
