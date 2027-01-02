package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

const dnsProtocol = 1
const dnsPolicyLimit = 64 << 20

type dnsWorker struct {
	mu       sync.Mutex
	policy   atomic.Pointer[dnsRuntimePolicy]
	pending  *dnsRuntimePolicy
	wire     *dnsPolicyWire
	deadline time.Time
	mode     atomic.Pointer[dnsMode]
	events   chan dnsEvent
	dropped  atomic.Uint64
	temp     map[int]time.Time
}
type dnsMode struct {
	Enabled    bool
	Generation uint64
}
type dnsEvent struct {
	Row        *dnsQueryObservation
	Generation uint64
}
type dnsStatus struct {
	PID           int
	Policy        string
	Listeners     map[int]M
	Dropped       uint64
	LANAddress    string
	RestrictedLAN bool
	checked       time.Time // manager's local receive time, never supplied by IPC
}
type dnsMessage struct {
	Cache                   dnsCacheRequest
	Protocol                int
	Version                 string
	Action                  string
	Policy                  *dnsPolicyWire
	Previous, Digest        string
	Mode                    dnsMode
	Port                    int
	Lookup                  []dnsLookup
	TraceKey, TraceID       string
	Network, Source, Target string
	Raw                     []byte
	Observations            []dnsEvent
}
type dnsResult struct {
	Cache   M
	OK      bool
	Result  string
	Status  *dnsStatus
	Domains []string
	Trace   *dnsTraceWire
	Raw     []byte
}

func dnsIPCSocket(base string, manager bool) string {
	name := "dns.sock"
	if manager {
		name = "dns-manager.sock"
	}
	return filepath.Join(base, "private", name)
}
func dnsCall(ctx context.Context, base string, manager bool, msg dnsMessage, timeout time.Duration) (dnsResult, error) {
	var result dnsResult
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c, err := (&net.Dialer{}).DialContext(ctx, "unix", dnsIPCSocket(base, manager))
	if err != nil {
		return result, errors.New("独立 DNS 控制通道未就绪")
	}
	defer c.Close()
	if !dnsTrusted(c) {
		return result, errors.New("DNS 控制端身份不匹配")
	}
	if end, ok := ctx.Deadline(); ok {
		c.SetDeadline(end)
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	msg.Protocol = dnsProtocol
	msg.Version = Version
	if json.NewEncoder(c).Encode(msg) != nil || json.NewDecoder(io.LimitReader(c, 4<<20)).Decode(&result) != nil || !result.OK {
		return result, fmt.Errorf("独立 DNS 服务未确认 %s", msg.Action)
	}
	return result, nil
}
func listenDNSIPC(ctx context.Context, base string, manager bool, handler func(dnsMessage) dnsResult) (net.Listener, error) {
	dir := filepath.Join(base, "private")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if info, e := os.Lstat(dir); e != nil || !info.IsDir() || !securePlan(info) {
		return nil, errors.New("DNS 控制目录须为 root 私有目录")
	}
	path := dnsIPCSocket(base, manager)
	if s, e := os.Lstat(path); e == nil {
		if s.Mode()&os.ModeSocket == 0 || !securePlan(s) {
			return nil, errors.New("拒绝覆盖非受管 DNS 套接字")
		}
		c, e := net.DialTimeout("unix", path, 200*time.Millisecond)
		if e == nil {
			c.Close()
			return nil, errors.New("已有活动 DNS 控制端")
		}
		if !dnsSocketStale(e) {
			return nil, e
		}
		if e = os.Remove(path); e != nil {
			return nil, e
		}
	}
	l, e := net.Listen("unix", path)
	if e != nil {
		return nil, e
	}
	if e = os.Chmod(path, 0600); e != nil {
		l.Close()
		return nil, e
	}
	slots := make(chan struct{}, 16)
	context.AfterFunc(ctx, func() { l.Close() })
	go func() {
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			if !dnsTrusted(c) {
				c.Close()
				continue
			}
			select {
			case slots <- struct{}{}:
			default:
				c.Close()
				continue
			}
			go func(c net.Conn) {
				defer func() { c.Close(); <-slots }()
				c.SetDeadline(time.Now().Add(12 * time.Second))
				limit := int64(dnsPolicyLimit + 1024)
				if manager {
					limit = 4 << 20
				}
				var msg dnsMessage
				if json.NewDecoder(io.LimitReader(c, limit)).Decode(&msg) != nil || msg.Protocol != dnsProtocol || msg.Version != Version {
					return
				}
				_ = json.NewEncoder(c).Encode(handler(msg))
			}(c)
		}
	}()
	return l, nil
}
func (a *App) workerStatus() *dnsStatus {
	w := a.dnsWorker
	s := &dnsStatus{PID: os.Getpid(), Listeners: map[int]M{}, Dropped: w.dropped.Load()}
	if p := w.policy.Load(); p != nil {
		s.Policy = p.digest
	}
	for port := 1053; port <= 1057; port++ {
		s.Listeners[port] = a.resolverAt(port).status()
	}
	if yes(s.Listeners[1053]["ready"]) || yes(s.Listeners[1055]["ready"]) || yes(s.Listeners[1056]["ready"]) {
		s.LANAddress, s.RestrictedLAN = dnsLANAddress()
	}
	return s
}

// Bind both transports before activation. Removing a listener is deferred
// until its replacement is ready, so a failed prepare leaves old service intact.
func (a *App) workerListeners(p *dnsRuntimePolicy) (map[int]bool, error) {
	want := map[int]bool{1057: true, 1053: p.enabled}
	warp, err := a.warpHostTableExists()
	if err != nil {
		return nil, errors.New("无法核验 WARP 接管")
	}
	if warp {
		policy, _ := p.warp["_warp_policy"].(*warpRoutingPolicy)
		if policy == nil || p.enabled {
			return nil, errors.New("WARP 与当前 DNS 策略不兼容")
		}
		if _, err = a.command(3, "", "nft", "list", "chain", "ip", warpHostTable, "policy_version_"+policy.version); err != nil {
			return nil, errors.New("WARP 策略代次不一致")
		}
		mode, e := a.activeWarpLANDNSMode()
		if e != nil {
			return nil, e
		}
		want[1054] = true
		if mode != "client" {
			want[warpLANDNSPort(mode)] = true
		}
	}
	for port, until := range a.dnsWorker.temp {
		if time.Now().Before(until) {
			want[port] = true
		} else {
			delete(a.dnsWorker.temp, port)
		}
	}
	return want, nil
}
func (a *App) workerStart(want map[int]bool) error {
	var started []*LANResolver
	for port := 1053; port <= 1057; port++ {
		if !want[port] {
			continue
		}
		d := a.resolverAt(port)
		if yes(d.status()["ready"]) {
			continue
		}
		if err := d.start(); err != nil {
			for _, r := range started {
				r.stop()
			}
			return err
		}
		started = append(started, d)
	}
	return nil
}
func (a *App) workerReconcile(p *dnsRuntimePolicy, wire *dnsPolicyWire) error {
	w := a.dnsWorker
	want, err := a.workerListeners(p)
	if err != nil {
		return err
	}
	before := a.workerStatus()
	if err = a.workerStart(want); err != nil {
		return err
	}
	if wire != nil && before.Policy != p.digest {
		if err = saveDNSPolicy(a.base, wire, p.digest); err != nil {
			for port := range want {
				if !yes(before.Listeners[port]["ready"]) {
					a.resolverAt(port).stop()
				}
			}
			return err
		}
	}
	if w.policy.Load() != p {
		w.policy.Store(p)
		a.invalidateDNSPolicies()
	} else {
		// Rechecking listeners must not defeat an ongoing outage backoff.
		a.systemDNS.invalidate()
	}
	for port := 1053; port <= 1056; port++ {
		if !want[port] {
			a.resolverAt(port).stop()
		}
	}
	return nil
}
func (a *App) handleDNS(msg dnsMessage) dnsResult {
	w := a.dnsWorker
	no := dnsResult{}
	ok := dnsResult{OK: true}
	switch msg.Action {
	case "cache":
		result := a.lanDNS.manageCache(msg.Cache)
		return dnsResult{OK: true, Cache: result}
	case "status":
		return dnsResult{OK: true, Status: a.workerStatus()}
	case "observation":
		w.mode.Store(&msg.Mode)
		if !msg.Mode.Enabled {
			for len(w.events) > 0 {
				select {
				case <-w.events:
				default:
					return ok
				}
			}
		}
		return ok
	case "lookup":
		if len(msg.Lookup) > 1024 {
			return no
		}
		for _, x := range msg.Lookup {
			ok.Domains = append(ok.Domains, a.lanDNS.connectionDNS.infer(x.Source, x.Target, time.UnixMilli(x.Start)))
		}
		return ok
	case "trace-start", "trace-result", "trace-end":
		return a.workerTrace(msg)
	case "trace-resolve":
		d := a.resolverAt(msg.Port)
		if d == nil || len(msg.Raw) > 65535 || len(msg.Raw) < 12 || (msg.Network != "udp" && msg.Network != "tcp") {
			return no
		}
		t := &dnsDiagnosticTrace{remote: a, success: -1}
		ctx, cancel := context.WithTimeout(a.ctx, 9*time.Second)
		defer cancel()
		data := d.resolve(context.WithValue(ctx, dnsDiagnosticTraceKey{}, t), msg.Raw, msg.Target, msg.Network)
		return dnsResult{OK: true, Raw: data, Trace: t.wire()}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	current := w.policy.Load()
	switch msg.Action {
	case "listener":
		d := a.resolverAt(msg.Port)
		if d == nil || current == nil || d.start() != nil {
			return no
		}
		w.temp[msg.Port] = time.Now().Add(40 * time.Second)
		return ok
	case "prepare":
		if current != nil && msg.Previous != current.digest || current == nil && msg.Previous != "" {
			return no
		}
		p, err := msg.Policy.compile()
		if err != nil || p.digest != msg.Digest {
			return no
		}
		w.pending, w.wire, w.deadline = p, msg.Policy, time.Now().Add(20*time.Second)
		return ok
	case "abort":
		if w.pending != nil && w.pending.digest == msg.Digest {
			w.pending = nil
			w.wire = nil
		}
		return ok
	case "commit":
		if current != nil && current.digest == msg.Digest {
			return dnsResult{OK: true, Status: a.workerStatus()}
		}
		if w.pending == nil || time.Now().After(w.deadline) || msg.Digest != w.pending.digest || current != nil && current.digest != msg.Previous {
			return no
		}
		if err := a.workerReconcile(w.pending, w.wire); err != nil {
			return no
		}
		w.pending = nil
		w.wire = nil
	case "refresh":
		if current == nil {
			return no
		}
		w.temp = map[int]time.Time{}
		if err := a.workerReconcile(current, nil); err != nil {
			return no
		}
	default:
		return no
	}
	return dnsResult{OK: true, Status: a.workerStatus()}
}
func ServeDNSWorker(ctx context.Context, base string) error {
	if os.Geteuid() != 0 {
		return errors.New("独立 DNS 仅支持系统服务")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	w := &dnsWorker{events: make(chan dnsEvent, 512), temp: map[int]time.Time{}}
	a := &App{base: base, ctx: ctx, cancel: cancel, runner: SystemRunner{}, dnsWorker: w}
	a.initDNSResolvers()
	p, err := loadDNSPolicy(base)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if p != nil {
		// The manager may be restoring nft state during boot. Keep the IPC endpoint
		// available for a new verified snapshot even if an old version is rejected.
		if err = a.workerReconcile(p, nil); err != nil {
			w.policy.Store(p)
		}
	}
	l, err := listenDNSIPC(ctx, base, false, a.handleDNS)
	if err != nil {
		return err
	}
	defer l.Close()
	go a.forwardDNSEvents()
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			w.mu.Lock()
			if w.pending != nil && time.Now().After(w.deadline) {
				w.pending = nil
				w.wire = nil
			}
			if p = w.policy.Load(); p != nil && (!yes(a.systemDNS.status()["ready"]) || len(w.temp) > 0) {
				_ = a.workerReconcile(p, nil)
			}
			w.mu.Unlock()
			a.expireDNSTraces()
		}
	}
}
func CheckDNSWorker(base string) (M, error) {
	res, e := dnsCall(context.Background(), base, false, dnsMessage{Action: "status"}, 2*time.Second)
	if e != nil {
		return nil, e
	}
	s := res.Status
	if s == nil || s.Policy == "" || !yes(s.Listeners[1057]["ready"]) {
		return nil, errors.New("独立 DNS 策略或监听尚未就绪")
	}
	stored, e := loadDNSPolicy(base)
	if e != nil || stored.digest != s.Policy {
		return nil, errors.New("DNS 落盘策略与活动策略不一致")
	}
	if stored.enabled && !yes(s.Listeners[1053]["ready"]) {
		return nil, errors.New("智能 DNS 监听尚未就绪")
	}
	if !s.lanReady() {
		return nil, errors.New("独立 DNS 未识别可接受的 LAN 地址")
	}
	if base == "/opt/foxray" {
		if err := verifyDNSOrder(); err != nil {
			return nil, err
		}
	}
	if stored.enabled && !s.RestrictedLAN {
		if err := probeDNSIngress(s.LANAddress); err != nil {
			return nil, err
		}
	}
	ports := []int{}
	for port := 1053; port <= 1057; port++ {
		if yes(s.Listeners[port]["ready"]) {
			ports = append(ports, port)
		}
	}
	probe := "not_applicable"
	if stored.enabled {
		probe = "udp_tcp"
		if s.RestrictedLAN {
			probe = "client_required"
		}
	}
	out := M{"pid": s.PID, "version": Version, "ports": ports, "dropped": s.Dropped, "protocol": dnsProtocol, "lan_probe": probe}
	directGuards := M{}
	for _, port := range ports {
		if guard := s.Listeners[port]["direct_guard"]; guard != nil {
			directGuards[fmt.Sprint(port)] = guard
		}
	}
	out["direct_guards"] = directGuards
	if stored.enabled {
		out["proxy_guard"] = s.Listeners[1053]["proxy_guard"]
	}
	return out, nil
}
func (a *App) effectiveDNSObservationMode() (bool, uint64) {
	if w := a.dnsWorker; w != nil {
		if m := w.mode.Load(); m != nil {
			return m.Enabled, m.Generation
		}
		return false, 0
	}
	return a.dnsObservationMode()
}
func (a *App) publishDNSObservation(row *dnsQueryObservation, at time.Time) {
	row.Completed = float64(at.UnixMilli()) / 1000
	if w := a.dnsWorker; w != nil {
		if enabled, gen := a.effectiveDNSObservationMode(); !enabled || row.generation != gen {
			return
		}
		select {
		case w.events <- dnsEvent{row, row.generation}:
		default:
			w.dropped.Add(1)
		}
		return
	}
	a.receiveDNSObservation(row, row.generation)
}
func (a *App) forwardDNSEvents() {
	w := a.dnsWorker
	for {
		var first dnsEvent
		select {
		case <-a.ctx.Done():
			return
		case first = <-w.events:
		}
		batch := []dnsEvent{first}
		timer := time.NewTimer(40 * time.Millisecond)
	Collect:
		for len(batch) < 64 {
			select {
			case <-a.ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				break Collect
			case e := <-w.events:
				batch = append(batch, e)
			}
		}
		timer.Stop()
		enabled, gen := a.effectiveDNSObservationMode()
		if !enabled {
			continue
		}
		filtered := batch[:0]
		for _, e := range batch {
			if e.Generation == gen {
				filtered = append(filtered, e)
			}
		}
		if len(filtered) > 0 {
			if _, err := dnsCall(a.ctx, a.base, true, dnsMessage{Action: "events", Observations: filtered}, time.Second); err != nil {
				w.dropped.Add(uint64(len(filtered)))
			}
		}
	}
}
