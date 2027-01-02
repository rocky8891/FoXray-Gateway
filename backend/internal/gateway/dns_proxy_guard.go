package gateway

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"strconv"
	"strings"
	"time"
)

// Protected by LANResolver.mu. Only the proxy candidate group consumes a slot.
// There is no waiting list, and no client question lives past its own request.
const (
	proxyDNSLimit    = 8
	proxyDNSTotal    = 32
	proxyDNSFailures = 3
	proxyDNSTimeout  = 900 * time.Millisecond
)

type dnsProxyGuard struct {
	exits                              map[string]*dnsProxyExit
	inflight, peak, peakExit           int
	limitedExit, limitedTotal, paused  uint64
	lastProbeMS                        float64
	lastRecovery                       int64
	rejected, trips, probes, recovered uint64
}

type dnsProxyExit struct {
	inflight, failures int
	cancel             context.CancelFunc
}

func (d *LANResolver) clearProxyLocked() {
	for _, e := range d.proxy.exits {
		if e.cancel != nil {
			e.cancel()
		}
	}
	// In-flight callers release the shared budget themselves.
	d.proxy.exits = nil
	d.proxyCache.entries = nil
	d.proxyCache.flights = nil
}

func (d *LANResolver) admitProxy(ctx context.Context, policy M, generation uint64, action string) (*dnsProxyExit, string) {
	key := action
	if port := int(num(policy["_dns_proxy_port"])); action == "proxy" && port > 0 {
		key = "proxy-node:" + strconv.Itoa(port)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if generation != d.policyGeneration || ctx.Err() != nil {
		return nil, "代理 DNS 策略已更新或请求已取消"
	}
	if w := d.app.dnsWorker; w != nil && w.policy.Load() != ctx.Value(dnsPolicyKey{}) {
		return nil, "代理 DNS 策略已更新"
	}
	if d.proxy.inflight >= proxyDNSTotal {
		d.proxy.limitedTotal++
		d.proxy.rejected++
		return nil, "代理 DNS 并发已满"
	}
	if d.proxy.exits == nil {
		d.proxy.exits = make(map[string]*dnsProxyExit)
	}
	e := d.proxy.exits[key]
	if e == nil {
		e = &dnsProxyExit{}
		d.proxy.exits[key] = e
	}
	if e.cancel != nil {
		d.proxy.paused++
		d.proxy.rejected++
		return nil, "代理 DNS 出口暂停，等待恢复探测"
	}
	if e.inflight >= proxyDNSLimit {
		d.proxy.limitedExit++
		d.proxy.rejected++
		return nil, "代理 DNS 并发已满"
	}
	e.inflight++
	d.proxy.peakExit = max(d.proxy.peakExit, e.inflight)
	d.proxy.inflight++
	d.proxy.peak = max(d.proxy.peak, d.proxy.inflight)
	return e, key
}

// Count a failed group once. One bad resolver must not suppress a healthy
// alternate on the same node. Cancellations and server DNS errors aren't
// evidence of transport loss. Late completions cannot close an open circuit.
func (d *LANResolver) finishProxy(e *dnsProxyExit, key, action string, servers []string, replied, failed bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	e.inflight--
	d.proxy.inflight--
	if d.proxy.exits[key] != e || e.cancel != nil {
		return
	}
	if replied {
		e.failures = 0
	}
	if replied || !failed {
		if e.inflight == 0 && e.failures == 0 {
			delete(d.proxy.exits, key)
		}
		return
	}
	e.failures++
	if e.failures < proxyDNSFailures {
		return
	}
	ctx, cancel := context.WithCancel(d.app.ctx)
	e.cancel = cancel
	d.proxy.trips++
	go d.probeProxy(ctx, e, key, action, servers)
}

func proxyDNSAction(action string) bool {
	return action == "proxy" || strings.HasPrefix(action, "proxy-node:")
}

// A single timer chain per tripped exit, even if no more client traffic
// arrives. Rotate the configured upstream, never the node or transport.
func (d *LANResolver) probeProxy(ctx context.Context, e *dnsProxyExit, key, action string, servers []string) {
	delay := 8 * time.Second
	next := 0
	for {
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		d.mu.Lock()
		if ctx.Err() != nil || d.proxy.exits[key] != e {
			d.mu.Unlock()
			return
		}
		if d.proxy.inflight >= proxyDNSTotal || e.inflight != 0 {
			d.mu.Unlock()
			continue
		}
		d.proxy.inflight++
		d.proxy.peak = max(d.proxy.peak, d.proxy.inflight)
		d.proxy.probes++
		d.mu.Unlock()

		// A fixed IN/A question, independent of the user and their DNS history.
		query := dnsRecoveryQuestion()
		started := time.Now()
		probe, cancel := context.WithTimeout(ctx, proxyDNSTimeout)
		server := servers[next]
		reply, err := d.exchange(probe, action, server, query)
		healthy := err == nil && probe.Err() == nil && validProxyProbe(query, reply)
		cancel()

		d.mu.Lock()
		d.proxy.inflight--
		if ctx.Err() != nil || d.proxy.exits[key] != e {
			d.mu.Unlock()
			return
		}
		d.proxy.lastProbeMS = float64(time.Since(started).Microseconds()) / 1000
		if healthy {
			d.proxy.lastRecovery = time.Now().Unix()
			e.cancel()
			delete(d.proxy.exits, key)
			delete(d.cooldown, action+"|"+server)
			d.proxy.recovered++
			d.mu.Unlock()
			return
		}
		d.mu.Unlock()
		next = (next + 1) % len(servers)
		delay = min(2*delay, 30*time.Second)
	}
}

func dnsRecoveryQuestion() []byte {
	query := []byte{0, 0, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 7, 'e', 'x', 'a', 'm', 'p', 'l', 'e', 3, 'c', 'o', 'm', 0, 0, 1, 0, 1}
	rand.Read(query[:2])
	return query
}

func validProxyProbe(query, reply []byte) bool {
	if !validDNSReply(query, reply) || reply[2]&2 != 0 || reply[3]&15 != 0 {
		return false
	}
	q, _ := parseDNSQuestion(reply)
	pos := q.end
	count := int(binary.BigEndian.Uint16(reply[6:8]))
	if count == 0 || count > 128 {
		return false
	}
	aliases := map[string]string{}
	addresses := map[string]bool{}
	for range count {
		owner, end, err := dnsName(reply, pos)
		if err != nil || end+10 > len(reply) {
			return false
		}
		length := int(binary.BigEndian.Uint16(reply[end+8:]))
		pos = end + 10 + length
		if pos > len(reply) {
			return false
		}
		if binary.BigEndian.Uint16(reply[end+2:]) != 1 {
			continue
		}
		switch binary.BigEndian.Uint16(reply[end:]) {
		case 1:
			if length != 4 {
				return false
			}
			addresses[owner] = true
		case 5:
			target, next, err := dnsName(reply, end+10)
			if err != nil || next != pos || target == "" {
				return false
			}
			aliases[owner] = target
		}
	}
	name := q.name
	for range count {
		if addresses[name] {
			return true
		}
		if name = aliases[name]; name == "" {
			break
		}
	}
	return false
}
