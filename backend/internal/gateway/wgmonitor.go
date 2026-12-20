package gateway

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (a *App) wgMonitorPolicy() M {
	a.mu.RLock()
	defer a.mu.RUnlock()
	p := M{"enabled": false, "interval": 60, "count": 3, "size": 56, "timeout": 2, "peer_targets": M{}}
	for k, v := range obj(a.settings["wireguard_monitor"]) {
		p[k] = v
	}
	return p
}
func (a *App) saveWGMonitor(p M) error {
	for k := range p {
		if k != "enabled" && k != "interval" && k != "count" && k != "size" && k != "timeout" && k != "targets" && k != "auto_targets" && k != "peer_targets" {
			return errors.New("探测参数包含未知字段")
		}
	}
	if err := resolveWGMonitorTargets(obj(p["peer_targets"]), wgICMPTarget); err != nil {
		return err
	}
	if _, ok := p["enabled"].(bool); !ok {
		return errors.New("启用参数无效")
	}
	for _, f := range []struct {
		k        string
		min, max int
	}{{"interval", 10, 3600}, {"count", 1, 10}, {"size", 0, 1400}, {"timeout", 1, 5}} {
		if _, err := integer(p[f.k], f.min, f.max); err != nil {
			return err
		}
	}
	for name, v := range obj(p["targets"]) {
		if err := iface(name); err != nil {
			return err
		}
		if str(v) == "" {
			continue
		}
		ip := net.ParseIP(str(v))
		if ip == nil || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLoopback() {
			return errors.New("探测目标须为对端隧道 IP")
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	old := a.settings["wireguard_monitor"]
	a.settings["wireguard_monitor"] = clone(p)
	if err := writeJSON(filepath.Join(a.base, "manager-settings.json"), a.settings); err != nil {
		a.settings["wireguard_monitor"] = old
		return err
	}
	return nil
}

func resolveWGMonitorTargets(targets M, resolve func(string, string, M) (netip.Addr, error)) error {
	for key, value := range targets {
		name, publicKey, ok := strings.Cut(key, "|")
		cfg := obj(value)
		enabled, valid := cfg["enabled"].(bool)
		if !ok || iface(name) != nil || !wgKey(publicKey) || !valid {
			return errors.New("Peer ICMP 探测配置无效")
		}
		delete(cfg, "recognition_error")
		if !enabled {
			continue
		}
		target, err := resolve(name, publicKey, cfg)
		if err != nil {
			if str(cfg["mode"]) != "auto" {
				return err
			}
			cfg["target"] = ""
			cfg["recognition_error"] = err.Error()
			continue
		}
		cfg["target"] = target.String()
	}
	return nil
}
func (a *App) wgMonitorLoop() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	next := time.Time{}
	lastInterval := -1.
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-ticker.C:
			if !a.moduleEnabled("wireguard") {
				continue
			}
			p := a.wgMonitorPolicy()
			interval := num(p["interval"])
			if lastInterval >= 0 && lastInterval != interval {
				next = time.Now().Add(time.Duration(max(1., interval)) * time.Second)
			}
			lastInterval = interval
			if !yes(p["enabled"]) || time.Now().Before(next) {
				continue
			}
			next = nextMonitorSlot(next, time.Now(), time.Duration(num(p["interval"]))*time.Second)
			if a.monitorModuleEnabled("wireguard") {
				a.collectWGPeerICMP(p, readWG)
			}
		}
	}
}

func wgICMPTarget(name, publicKey string, cfg M) (netip.Addr, error) {
	profile, err := readWG(name)
	if err != nil {
		return netip.Addr{}, errors.New("无法读取 WireGuard 接口配置")
	}
	return wgProfileICMPTarget(profile, publicKey, cfg)
}

func wgProfileICMPTarget(profile *WGProfile, publicKey string, cfg M) (netip.Addr, error) {
	for _, peer := range profile.Peers {
		if peer.PublicKey != publicKey {
			continue
		}
		if str(cfg["mode"]) == "auto" {
			return wgUniqueProbeTarget(profile, peer)
		}
		if str(cfg["mode"]) != "manual" {
			return netip.Addr{}, errors.New("请选择 Peer ICMP 目标识别方式")
		}
		peer.Probe.Target = str(cfg["target"])
		target, err := wgProbeTarget(profile, peer)
		if err != nil || wgProbePeerOwner(profile, target) != publicKey {
			return netip.Addr{}, errors.New("请输入归属此 Peer 的对端隧道 IP")
		}
		for _, address := range profile.Addresses {
			if prefix, err := netip.ParsePrefix(address); err == nil && prefix.Contains(target) {
				return target, nil
			}
		}
		if slicesContain(wgProbeCandidates(peer.AllowedIPs, profile.Addresses), target.String()) {
			return target, nil
		}
		return netip.Addr{}, errors.New("ICMP 目标须为隧道网段地址或此 Peer 的独立主机地址")
	}
	return netip.Addr{}, errors.New("未找到此 Peer")
}

func (a *App) collectWGPeerICMP(policy M, readProfile func(string) (*WGProfile, error)) {
	// Match the interface page's runtime inventory. A missing interface or a
	// failed inventory read is not an ICMP timeout. Never gate on handshake age.
	var running []string
	profiles := make(map[string]*WGProfile)
	for key, value := range obj(policy["peer_targets"]) {
		cfg := obj(value)
		if !yes(policy["enabled"]) || !yes(cfg["enabled"]) || str(cfg["target"]) == "" {
			continue
		}
		name, publicKey, _ := strings.Cut(key, "|")
		if running == nil {
			raw, err := a.command(5, "", "wg", "show", "interfaces")
			running = strings.Fields(raw)
			if err != nil || len(running) == 0 {
				return
			}
		}
		if !slices.Contains(running, name) {
			continue
		}
		profile, loaded := profiles[name]
		if !loaded {
			var err error
			profile, err = readProfile(name)
			if err != nil {
				profile = nil
			}
			profiles[name] = profile
		}
		if profile == nil {
			continue
		}
		// Keep the saved address stable until the user reapplies the ICMP policy.
		target, err := wgProfileICMPTarget(profile, publicKey, M{"mode": "manual", "target": cfg["target"]})
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(a.ctx, time.Duration(num(policy["count"])*num(policy["timeout"])+5)*time.Second)
		sample := M{"packet_loss_at": now(), "icmp_average_ms": -1, "icmp_sent": 0, "icmp_received": 0, "packet_loss_status": "unavailable"}
		if wgVerifyProbePath(ctx, a.runner, name, publicKey, target) == nil {
			args := []string{"ping", wgFamily(target), "-n", "-I", name, "-c", strOrNumber(policy["count"]), "-W", strOrNumber(policy["timeout"]), "-s", strOrNumber(policy["size"]), "--", target.String()}
			raw, _ := a.runner.Run(ctx, args, "")
			if match := pingCount.FindStringSubmatch(raw); len(match) == 3 {
				sent, _ := strconv.Atoi(match[1])
				received, _ := strconv.Atoi(match[2])
				if sent > 0 {
					sample["icmp_sent"], sample["icmp_received"] = sent, received
					sample["icmp_success_pct"] = 100 * float64(received) / float64(sent)
					sample["packet_loss_status"] = "measured"
				}
				if match := pingAverage.FindStringSubmatch(raw); len(match) == 2 && received > 0 {
					sample["icmp_average_ms"], _ = strconv.ParseFloat(match[1], 64)
				}
			}
		}
		cancel()
		// A stop or a policy change can race a slow ping.
		if num(sample["icmp_average_ms"]) < 0 {
			raw, err := a.command(5, "", "wg", "show", "interfaces")
			if err != nil || !slices.Contains(strings.Fields(raw), name) {
				continue
			}
		}
		latest := a.wgMonitorPolicy()
		current := obj(obj(latest["peer_targets"])[key])
		if !yes(latest["enabled"]) || !yes(current["enabled"]) || str(current["target"]) != str(cfg["target"]) {
			continue
		}
		sample["packet_loss_at"] = now()
		_ = a.storeMeasurement("wg:"+key+"|"+target.String()+"|icmp", true, sample)
	}
}

// Only peer host routes identify a specific tunnel address. Network prefixes are never guessed.
func wgProbeCandidates(allowed, local []string) []string {
	own := map[string]bool{}
	for _, v := range local {
		if ip, _, e := net.ParseCIDR(v); e == nil {
			own[ip.String()] = true
		} else if ip := net.ParseIP(v); ip != nil {
			own[ip.String()] = true
		}
	}
	out := []string{}
	for _, v := range allowed {
		v = strings.Trim(v, ", ")
		ip, network, e := net.ParseCIDR(v)
		if e != nil {
			ip = net.ParseIP(v)
			if ip == nil {
				continue
			}
		} else {
			bits, total := network.Mask.Size()
			if bits != total {
				continue
			}
		}
		if !ip.IsUnspecified() && !ip.IsMulticast() && !ip.IsLoopback() && !own[ip.String()] {
			out = append(out, ip.String())
		}
	}
	return uniq(out)
}
