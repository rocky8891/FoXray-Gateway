package gateway

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

type dnsManager struct {
	mu       sync.Mutex
	status   atomic.Pointer[dnsStatus]
	expected atomic.Pointer[dnsExpectation]
	dirty    chan struct{}
}

type dnsExpectation struct {
	pid       int
	policy    string
	lan, warp bool
}

func (m *dnsManager) matches(s *dnsStatus) bool {
	want := m.expected.Load()
	return want != nil && s != nil && s.PID == want.pid && s.Policy == want.policy &&
		yes(s.Listeners[1057]["ready"]) && (!want.lan || yes(s.Listeners[1053]["ready"])) &&
		(!want.warp || yes(s.Listeners[1054]["ready"]))
}

func (m *dnsManager) ready() bool {
	s := m.status.Load()
	return m.matches(s) && s.lanReady() && time.Since(s.checked) < 12*time.Second
}

func (m *dnsManager) statusAt(port int) M {
	s := m.status.Load()
	if s == nil {
		return M{"ready": false, "error": "独立 DNS 状态不可用"}
	}
	out := M{"worker_pid": s.PID, "observation_drops": s.Dropped}
	for k, v := range s.Listeners[port] {
		out[k] = v
	}
	return out
}
func (a *App) markDNSDirty() {
	if m := a.dnsControl; m != nil {
		select {
		case m.dirty <- struct{}{}:
		default:
		}
	}
}
func (a *App) syncDNSObservation(enabled bool, generation uint64) error {
	if a.dnsControl == nil {
		return nil
	}
	_, err := dnsCall(a.ctx, a.base, false, dnsMessage{Action: "observation", Mode: dnsMode{enabled, generation}}, time.Second)
	return err
}
func (a *App) prepareDNSListener(port int) error {
	_, err := dnsCall(a.ctx, a.base, false, dnsMessage{Action: "listener", Port: port}, 2*time.Second)
	return err
}
func (a *App) syncDNSPolicy() error {
	m := a.dnsControl
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	warp, err := a.warpHostTableExists()
	if err != nil {
		return errors.New("无法确认 WARP 接管状态")
	}
	p, err := a.dnsWireSnapshot(warp)
	if err != nil {
		return err
	}
	digest := fingerprint(p)
	status, err := dnsCall(a.ctx, a.base, false, dnsMessage{Action: "status"}, time.Second)
	if err != nil || status.Status == nil {
		return errors.New("无法读取独立 DNS 状态")
	}
	previous := status.Status.Policy
	if previous != digest {
		if _, err = dnsCall(a.ctx, a.base, false, dnsMessage{Action: "prepare", Policy: p, Previous: previous, Digest: digest}, 10*time.Second); err != nil {
			return err
		}
		status, err = dnsCall(a.ctx, a.base, false, dnsMessage{Action: "commit", Previous: previous, Digest: digest}, 11*time.Second)
		if err != nil {
			_, _ = dnsCall(a.ctx, a.base, false, dnsMessage{Action: "abort", Digest: digest}, time.Second)
			return err
		}
	} else {
		status, err = dnsCall(a.ctx, a.base, false, dnsMessage{Action: "refresh"}, 11*time.Second)
		if err != nil {
			return err
		}
	}
	if status.Status == nil || status.Status.Policy != digest || !yes(status.Status.Listeners[1057]["ready"]) || p.LAN && !yes(status.Status.Listeners[1053]["ready"]) || warp && !yes(status.Status.Listeners[1054]["ready"]) {
		return errors.New("独立 DNS 服务监听核验失败")
	}
	a.registerDNSWireSnapshots(p)
	m.expected.Store(&dnsExpectation{pid: status.Status.PID, policy: digest, lan: p.LAN, warp: warp})
	status.Status.checked = time.Now()
	m.status.Store(status.Status)
	return nil
}
func (a *App) handleDNSEvent(msg dnsMessage) dnsResult {
	switch msg.Action {
	case "events":
		if len(msg.Observations) > 64 {
			return dnsResult{}
		}
		for _, e := range msg.Observations {
			a.receiveDNSObservation(e.Row, e.Generation)
		}
	case "expect":
		if a.routes != nil {
			a.routes.expectProbe(msg.Network, msg.Source, msg.Target)
		}
	default:
		return dnsResult{}
	}
	return dnsResult{OK: true}
}

// ConnectDNSWorker is only called by the management entry point. A requested
// isolated deployment must never silently fall back to a second socket owner.
func (a *App) ConnectDNSWorker() error {
	if a.readonly {
		return nil
	}
	path := filepath.Join(a.base, "private", "dns-worker.enabled")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() || !securePlan(info) || info.Size() > 2 {
		return errors.New("独立 DNS 服务标记不可用，拒绝接管监听")
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "1\n" && string(raw) != "1" {
		return errors.New("独立 DNS 服务标记无效，拒绝接管监听")
	}
	a.dnsControl = &dnsManager{dirty: make(chan struct{}, 1)}
	l, err := listenDNSIPC(a.ctx, a.base, true, a.handleDNSEvent)
	if err != nil {
		return err
	}
	deadline := time.Now().Add(12 * time.Second)
	for {
		_, err = dnsCall(a.ctx, a.base, false, dnsMessage{Action: "status"}, time.Second)
		if err == nil {
			break
		}
		if time.Now().After(deadline) || a.ctx.Err() != nil {
			l.Close()
			return err
		}
		time.Sleep(150 * time.Millisecond)
	}
	a.restoreWarpRoutingPolicy()
	if err = a.syncDNSPolicy(); err != nil {
		l.Close()
		return err
	}
	if err = a.syncDNSObservation(a.dnsObservationMode()); err != nil {
		l.Close()
		return err
	}
	go a.maintainDNSWorker()
	return nil
}
func (a *App) maintainDNSWorker() {
	m := a.dnsControl
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	retry := false
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-m.dirty:
			retry = true
		case <-tick.C:
			status, e := dnsCall(a.ctx, a.base, false, dnsMessage{Action: "status"}, time.Second)
			if e != nil || status.Status == nil {
				m.status.Store(nil)
				retry = true
				continue
			}
			status.Status.checked = time.Now()
			prev := m.status.Swap(status.Status)
			if prev == nil || !m.matches(status.Status) {
				retry = true
			}
		}
		if retry && a.mutate.TryLock() {
			retry = a.syncDNSPolicy() != nil
			a.mutate.Unlock()
			if !retry {
				a.monitorWriteMu.Lock()
				retry = a.syncDNSObservation(a.dnsObservationMode()) != nil
				a.monitorWriteMu.Unlock()
			}
		}
	}
}

type dnsLookup struct {
	Source, Target string
	Start          int64
}

func (a *App) lookupDNSDomains(rows []M, enabled bool, stamp float64) map[string]string {
	if a.dnsControl == nil || !enabled {
		return nil
	}
	ctx, cancel := context.WithTimeout(a.ctx, 300*time.Millisecond)
	defer cancel()
	var q []dnsLookup
	var ids []string
	result := map[string]string{}
	send := func() bool {
		res, err := dnsCall(ctx, a.base, false, dnsMessage{Action: "lookup", Lookup: q}, 200*time.Millisecond)
		if err != nil || len(res.Domains) != len(q) {
			return false
		}
		for i, name := range res.Domains {
			if name != "" {
				result[ids[i]] = name
			}
		}
		q = q[:0]
		ids = ids[:0]
		return true
	}
	for _, r := range rows {
		if r["module"] != "xray" || yes(r["_deferred"]) || str(r["domain"]) != "" {
			continue
		}
		q = append(q, dnsLookup{str(r["source"]), str(r["destination"]), int64(min(stamp, num(r["last_packet"])) * 1000)})
		ids = append(ids, str(r["id"]))
		if len(q) == 1024 && !send() {
			return result
		}
	}
	if len(q) > 0 {
		send()
	}
	return result
}

// Keep the managed v1 unit byte-for-byte compatible with old installers.
const dnsUnitText = `# FoXray managed DNS v1
[Unit]
Description=FoXray policy DNS
After=network.target
Before=foxray.service
[Service]
Type=simple
WorkingDirectory=/opt/foxray
ExecStart=/opt/foxray/foxray --base /opt/foxray --dns-worker
Restart=always
RestartSec=1
UMask=0077
NoNewPrivileges=true
PrivateTmp=true
ProtectHome=true
ProtectSystem=full
CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW
[Install]
WantedBy=multi-user.target
`

func DNSWorkerUnit(base, op string) error {
	if base != "/opt/foxray" || os.Geteuid() != 0 {
		return errors.New("仅支持标准安装位置的 DNS 服务")
	}
	if resolved, err := filepath.EvalSymlinks(base); err != nil || resolved != base {
		return errors.New("安装目录无效")
	}
	flag := filepath.Join(base, "private", "dns-worker.enabled")
	if info, e := os.Lstat(filepath.Dir(flag)); e != nil || !info.IsDir() || !securePlan(info) {
		return errors.New("安装私有目录权限无效")
	}
	return manageDNSUnits("/etc/systemd/system", flag, op)
}
