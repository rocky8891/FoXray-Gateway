package gateway

import (
	"context"
	"encoding/binary"
	"slices"
	"strings"
	"time"
)

type dnsCachedReply struct {
	id, domain      string
	negative        bool
	window          time.Duration
	staleTTL        uint32
	raw             []byte
	ttls            []int
	stored, expires time.Time
}

// Plain IN questions and empty EDNS(0) only. Never cache client-specific
// EDNS options, TSIG, SIG(0), DNSSEC queries or additional answer data.
func dnsPlainTail(raw []byte, pos int) bool {
	n := binary.BigEndian.Uint16(raw[10:])
	tail := raw[pos:]
	return (n == 0 && len(tail) == 0) || (n == 1 && len(tail) == 11 && tail[0] == 0 &&
		binary.BigEndian.Uint16(tail[1:]) == 41 && binary.BigEndian.Uint32(tail[5:]) == 0 && binary.BigEndian.Uint16(tail[9:]) == 0)
}

func (d *LANResolver) policyCurrentLocked(ctx context.Context, generation uint64) bool {
	w := d.app.dnsWorker
	return generation == d.policyGeneration && (w == nil || w.policy.Load() == ctx.Value(dnsPolicyKey{}))
}

func cacheableDNSQuery(ctx context.Context, raw []byte, q dnsQuestion) bool {
	if ctx.Value(dnsDiagnosticTraceKey{}) != nil || q.class != 1 || q.name == "" || len(raw) > 512 ||
		raw[2]&0xfe != 0 || raw[3]&^byte(0x20) != 0 || binary.BigEndian.Uint32(raw[6:]) != 0 || !dnsPlainTail(raw, q.end) {
		return false
	}
	// No compressed QNAME in a single-question request. In particular it must
	// not point into the transaction ID, the only bytes omitted from the key.
	for pos := 12; pos < q.end-4; {
		if raw[pos] > 63 {
			return false
		}
		pos += int(raw[pos]) + 1
	}
	return true
}

// Bound each listener's cache without a rescan or background goroutine.
func storeDNSReply[K comparable](entries map[K]*dnsCachedReply, key K, entry *dnsCachedReply, limit int) map[K]*dnsCachedReply {
	if entries == nil {
		entries = make(map[K]*dnsCachedReply)
	}
	if len(entries) >= limit && entries[key] == nil {
		for k := range entries {
			delete(entries, k)
			break
		}
	}
	entries[key] = entry
	return entries
}

// Only an ordered CNAME chain ending in addresses or, for direct DNS,
// a single covering SOA is reusable. Never treat an OPT field as a TTL.
func newDNSCachedReply(query, reply []byte, now time.Time, allowNegative bool) *dnsCachedReply {
	if len(reply) > 4096 || !validDNSReply(query, reply) || reply[2]&2 != 0 || reply[3]&0x50 != 0 {
		return nil
	}
	rcode := reply[3] & 15
	authority := binary.BigEndian.Uint16(reply[8:])
	if rcode != 0 && !(allowNegative && rcode == 3) || authority > 1 {
		return nil
	}
	q, _ := parseDNSQuestion(reply)
	if q.end > len(query) || !slices.Equal(query[12:q.end], reply[12:q.end]) {
		return nil
	}
	count := int(binary.BigEndian.Uint16(reply[6:]))
	if count > 128 || (q.kind != 1 && q.kind != 28) || q.class != 1 {
		return nil
	}
	pos := q.end
	owner := q.name
	seen := map[string]bool{owner: true}
	hasIP := false
	ttl := uint32(1<<31 - 1)
	offsets := make([]int, 0, count)
	for range count {
		name, end, err := dnsName(reply, pos)
		if err != nil || name != owner || end+10 > len(reply) || binary.BigEndian.Uint16(reply[end+2:]) != 1 {
			return nil
		}
		length := int(binary.BigEndian.Uint16(reply[end+8:]))
		pos = end + 10 + length
		if pos > len(reply) {
			return nil
		}
		value := binary.BigEndian.Uint32(reply[end+4:])
		if value == 0 || value >= 1<<31 {
			return nil
		}
		ttl = min(ttl, value)
		offsets = append(offsets, end+4)
		switch binary.BigEndian.Uint16(reply[end:]) {
		case 5:
			target, next, err := dnsName(reply, end+10)
			if hasIP || err != nil || next != pos || target == "" || seen[target] {
				return nil
			}
			owner = target
			seen[target] = true
		case q.kind:
			if (q.kind == 1 && length != 4) || (q.kind == 28 && length != 16) {
				return nil
			}
			hasIP = true
		default:
			return nil
		}
	}
	var soaOffset int
	var soaTTL uint32
	if hasIP {
		if authority != 0 || rcode != 0 {
			return nil
		}
	} else {
		if !allowNegative || authority != 1 {
			return nil
		}
		pos, soaOffset, soaTTL = negativeSOA(reply, pos, owner)
		if soaTTL == 0 {
			return nil
		}
		ttl = min(ttl, soaTTL)
		offsets = append(offsets, soaOffset)
	}
	if !dnsPlainTail(reply, pos) {
		return nil
	}
	cached := slices.Clone(reply)
	if soaOffset != 0 {
		binary.BigEndian.PutUint32(cached[soaOffset:], soaTTL)
	}
	return &dnsCachedReply{raw: cached, ttls: offsets, stored: now, expires: now.Add(time.Duration(ttl) * time.Second), domain: q.name, negative: !hasIP, window: proxyStaleWindow, staleTTL: proxyStaleTTL}
}

// RFC 2308 sections 3 and 5. Validate both variable-length names and
// the five integers before reading MINIMUM. Do not cache empty referrals.
func negativeSOA(raw []byte, pos int, owner string) (next, offset int, ttl uint32) {
	zone, end, err := dnsName(raw, pos)
	if err != nil || end+10 > len(raw) || (zone != "" && owner != zone && !strings.HasSuffix(owner, "."+zone)) ||
		binary.BigEndian.Uint16(raw[end:]) != 6 || binary.BigEndian.Uint16(raw[end+2:]) != 1 {
		return 0, 0, 0
	}
	next = end + 10 + int(binary.BigEndian.Uint16(raw[end+8:]))
	if next > len(raw) {
		return 0, 0, 0
	}
	pos = end + 10
	for range 2 {
		_, pos, err = dnsName(raw, pos)
		if err != nil || pos > next {
			return 0, 0, 0
		}
	}
	if pos+20 != next {
		return 0, 0, 0
	}
	value := binary.BigEndian.Uint32(raw[end+4:])
	if value >= 1<<31 {
		return 0, 0, 0
	}
	return next, end + 4, min(value, binary.BigEndian.Uint32(raw[next-4:]))
}

func (e *dnsCachedReply) answer(query []byte, now time.Time, stale bool) []byte {
	out := slices.Clone(e.raw)
	copy(out[:2], query[:2])
	age := uint32(now.Sub(e.stored) / time.Second)
	for _, offset := range e.ttls {
		ttl := binary.BigEndian.Uint32(out[offset:])
		if stale {
			out[3] &^= 0x20 // AD cannot be asserted for stale data.
			ttl = min(e.staleTTL, uint32((e.expires.Add(e.window).Sub(now))/time.Second))
		} else {
			ttl -= age
		}
		binary.BigEndian.PutUint32(out[offset:], ttl)
	}
	return out
}
