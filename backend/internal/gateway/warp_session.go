package gateway

import (
	"math"
	"net"
	"strconv"
	"strings"
	"time"
)

// The core webhook precedes dialing. The in-memory stream supplies only the
// missing translation; the immutable callback remains the sole rule authority.
type warpIngress struct{ proto, src, dst string }
type warpDial struct {
	warpIngress
	tag, local              string
	start, decision, opened float64
	rejected                bool
}
type warpSessionBuffer struct {
	connected bool
	received  uint64
	partial   map[uint64]*warpDial
	nextPrune float64
}

const maxWarpSessions = 8192

func (b *warpSessionBuffer) reset() {
	b.partial = nil
	b.received = 0
	b.nextPrune = 0
}
func (b *warpSessionBuffer) prune(stamp float64) {
	if b.nextPrune > stamp {
		return
	}
	b.nextPrune = stamp + 2
	for id, d := range b.partial {
		if stamp-d.start > 45 || d.start > stamp+2 {
			delete(b.partial, id)
		}
	}
}

func warpEndpoint(value string) (string, string) {
	proto, addr, _ := strings.Cut(value, ":")
	if proto != "tcp" && proto != "udp" {
		return "", ""
	}
	return proto, webhookAddress(addr)
}

// With routeOnly sniffing, the dispatcher reports a name, while both TUN
// and freedom still report the original IP. Do not retain or resolve the name.
func (d *warpDial) matchesRoute(target string) bool {
	target, ok := strings.CutSuffix(target, "]")
	if !ok {
		return false
	}
	endpoint, ok := strings.CutPrefix(target, d.proto+":")
	if !ok {
		return false
	}
	if endpoint == d.dst {
		return true
	}
	host, port, err := net.SplitHostPort(endpoint)
	_, originalPort, _ := net.SplitHostPort(d.dst)
	return err == nil && port == originalPort && net.ParseIP(host) == nil && safeHostname(host)
}

func (b *warpSessionBuffer) consume(line string, stamp float64, generation uint64) {
	const layout = "2006/01/02 15:04:05.000000"
	if len(line) < 40 || !strings.HasPrefix(line[len(layout):], " [Info] [") {
		return
	}
	raw, msg, ok := strings.Cut(line[len(layout)+9:], "] ")
	if !ok || len(raw) > 10 {
		return
	}
	id, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || id == 0 {
		return
	}
	const enter = "proxy/tun: processing from "
	const route = "app/dispatcher: Hit route rule: ["
	const dial = "proxy/freedom: connection opened to "
	d := b.partial[id]
	entry := strings.HasPrefix(msg, enter)
	if !entry && (d == nil || d.rejected || (!strings.HasPrefix(msg, route) && !strings.HasPrefix(msg, dial))) {
		return
	}
	at, err := time.ParseInLocation(layout, line[:len(layout)], time.Local)
	ts := float64(at.UnixMicro()) / 1e6
	if err != nil || ts < stamp-15 || ts > stamp+2 || at.UnixNano() < int64(generation) {
		return
	}
	if entry {
		if d != nil {
			d.rejected = true
			return
		}
		if len(b.partial) >= maxWarpSessions {
			return
		}
		from, to, _ := strings.Cut(msg[len(enter):], " to ")
		proto, src := warpEndpoint(from)
		network, dst := warpEndpoint(to)
		if proto != network || src == "" || dst == "" {
			return
		}
		if b.partial == nil {
			b.partial = map[uint64]*warpDial{}
		}
		b.partial[id] = &warpDial{warpIngress: warpIngress{proto, src, dst}, start: ts}
		return
	}
	if ts < d.start || ts-d.start > warpWindow || d.opened != 0 {
		d.rejected = true
		return
	}
	if strings.HasPrefix(msg, route) {
		tag, target, ok := strings.Cut(msg[len(route):], "] so taking detour [out-warp] for [")
		if !ok || len(tag) == 0 || len(tag) > 96 || d.tag != "" || !d.matchesRoute(target) {
			d.rejected = true
			return
		}
		d.tag, d.decision = strings.Clone(tag), ts
		return
	}
	target, endpoints, _ := strings.Cut(msg[len(dial):], ", local endpoint ")
	local, remote, ok := strings.Cut(endpoints, ", remote endpoint ")
	if d.tag == "" || ts < d.decision || !ok || target != d.proto+":"+d.dst || webhookAddress(remote) != d.dst || webhookAddress(local) == "" {
		d.rejected = true
		return
	}
	d.local, d.opened = webhookAddress(local), ts
	b.received++
}

// Bind at the existing collection cadence, not by scanning the ring for every
// log line. A repeated ingress within the callback clock tolerance is ambiguous.
func (s *proxyObservationStore) attachWarpDialsLocked(stamp float64) {
	b := &s.warpSessions
	b.prune(stamp)
	if len(b.partial) == 0 {
		return
	}
	pending := map[warpIngress]*warpDial{}
	for _, d := range b.partial {
		if d.opened == 0 || d.rejected {
			continue
		}
		if _, exists := pending[d.warpIngress]; exists {
			pending[d.warpIngress] = nil
		} else {
			pending[d.warpIngress] = d
		}
	}
	if len(pending) == 0 {
		return
	}
	matches := map[*warpDial]*proxyObservation{}
	for i := 0; i < s.count; i++ {
		r := &s.rows[(s.head+i)%len(s.rows)]
		if r.Entry != "Xray / tun" || r.OutboundTag != "out-warp" || r.RuleSnapshot == nil || r.Time < stamp-50 {
			continue
		}
		d := pending[warpIngress{r.Protocol, r.Source, r.Destination}]
		if d == nil || d.tag != r.RuleSnapshot.ruleTag || math.Abs(r.Time-d.decision) > 2 {
			continue
		}
		if _, seen := matches[d]; seen {
			matches[d] = nil
		} else {
			matches[d] = r
		}
	}
	for d, r := range matches {
		if r == nil || r.warpDial != nil {
			continue
		}
		immutable := *d
		r.warpDial = &immutable
		s.invalidateLocked()
	}
}
