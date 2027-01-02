package gateway

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var errTopologyConflict = errors.New("实时拓扑配置已变更，请刷新后重试")

type topologyLane struct {
	enabled                    bool
	refresh, minutes, capacity int
}

func (p topologyLane) values() M {
	return M{"enabled": p.enabled, "refresh_seconds": p.refresh, "retention_minutes": p.minutes, "capacity": p.capacity}
}

func (p *topologyLane) patch(values M) error {
	for k, v := range values {
		var err error
		switch k {
		case "enabled":
			b, ok := v.(bool)
			if !ok {
				return errors.New("实时拓扑开关必须为布尔值")
			}
			p.enabled = b
		case "refresh_seconds":
			p.refresh, err = integer(v, 1, 3600)
		case "retention_minutes":
			p.minutes, err = integer(v, 1, 60)
		case "capacity":
			p.capacity, err = integer(v, 1, 100000)
		default:
			return errors.New("实时拓扑设置包含未知参数")
		}
		if err != nil {
			return fmt.Errorf("实时拓扑 %s %w", k, err)
		}
	}
	return nil
}

func topologyConfig(items M, name string) topologyLane {
	lane := topologyLane{true, 5, 10, dnsObservationCapacity}
	_ = lane.patch(obj(obj(items["_topology"])[name]))
	if obj(items["_modules"])["live_topology"] == false {
		lane.enabled = false
	}
	return lane
}

func topologyView(items M) M {
	lanes := obj(items["_topology"])
	data := M{"enabled": obj(items["_modules"])["live_topology"] != false, "dns": lanes["dns"], "proxy": lanes["proxy"]}
	data["revision"] = fingerprint(data)
	return data
}

func (a *App) initLiveTopology() {
	if a.monitoringItems == nil {
		a.monitoringItems = defaultMonitorItems()
	}
	for _, module := range []string{"xray", "warp", "wireguard"} {
		item := obj(a.monitoringItems[module])
		item["connection_details"] = yes(item["connection_details"])
		completeDetailOrder(item, monitorItems[module])
		a.monitoringItems[module] = item
	}
	refresh, err := integer(a.settings["live_refresh_seconds"], 1, 3600)
	if err != nil {
		refresh = 5
	}
	lanes := obj(a.monitoringItems["_topology"])
	for _, name := range []string{"dns", "proxy"} {
		lane := topologyLane{true, refresh, 10, dnsObservationCapacity}
		if err := lane.patch(obj(lanes[name])); err != nil {
			// A malformed saved policy must never silently start collecting.
			lane = topologyLane{false, refresh, 10, dnsObservationCapacity}
		}
		lanes[name] = lane.values()
	}
	a.monitoringItems["_topology"] = lanes
	a.configureObservationStores(a.monitoringItems, uint64(time.Now().UnixNano()))
}

// Freeze the migrated per-lane refresh intervals before a later global
// interval change. Startup and read-only status requests never write settings.
func (a *App) preserveTopologyIntervals() error {
	a.monitorWriteMu.Lock()
	defer a.monitorWriteMu.Unlock()
	path := filepath.Join(a.base, "monitoring-items.json")
	var old M
	if err := readJSON(path, &old); err != nil && !os.IsNotExist(err) {
		return err
	}
	lanes := obj(old["_topology"])
	if obj(lanes["dns"])["refresh_seconds"] != nil && obj(lanes["proxy"])["refresh_seconds"] != nil {
		return nil
	}
	return writeJSON(path, a.monitorItemsSnapshot())
}

func (a *App) saveLiveTopology(input M) (M, error) {
	a.monitorWriteMu.Lock()
	defer a.monitorWriteMu.Unlock()
	next := a.monitorItemsSnapshot()
	if revision, ok := input["revision"]; ok && revision != topologyView(next)["revision"] {
		return nil, errTopologyConflict
	}
	if len(input) == 0 || (len(input) == 1 && input["revision"] != nil) {
		return nil, errors.New("请提交实时拓扑设置")
	}
	for key, value := range input {
		switch key {
		case "revision":
			continue
		case "enabled":
			if _, ok := value.(bool); !ok {
				return nil, errors.New("实时拓扑总开关必须为布尔值")
			}
			modules := obj(next["_modules"])
			modules["live_topology"] = value
			next["_modules"] = modules
		case "dns", "proxy":
			if len(obj(value)) == 0 {
				return nil, errors.New("请提交有效的实时拓扑参数")
			}
			lanes := obj(next["_topology"])
			p := topologyLane{}
			if err := p.patch(obj(lanes[key])); err != nil {
				return nil, err
			}
			if err := p.patch(obj(value)); err != nil {
				return nil, err
			}
			lanes[key] = p.values()
			next["_topology"] = lanes
		default:
			return nil, errors.New("实时拓扑设置包含未知字段")
		}
	}
	if err := a.commitMonitorSettings(next, false); err != nil {
		return nil, err
	}
	return topologyView(next), nil
}

// Only monitorWriteMu is held across disk I/O and worker acknowledgement.
// Publish the immutable settings after the write succeeds. A failed DNS handoff
// restores the old worker generation, leaving the two settings entry points aligned.
func (a *App) commitMonitorSettings(next M, details bool) error {
	oldEnabled, generation := a.dnsObservationMode()
	enabled := topologyConfig(next, "dns").enabled
	previousGeneration := generation
	if oldEnabled != enabled {
		generation = max(generation+1, uint64(time.Now().UnixNano()))
		if err := a.syncDNSObservation(enabled, generation); err != nil {
			restore := a.syncDNSObservation(oldEnabled, previousGeneration)
			return errors.Join(err, restore)
		}
	}
	if err := writeJSON(filepath.Join(a.base, "monitoring-items.json"), next); err != nil {
		if oldEnabled != enabled {
			return errors.Join(err, a.syncDNSObservation(oldEnabled, previousGeneration))
		}
		return err
	}
	if details {
		a.detailGate.Lock()
	}
	a.configureObservationStores(next, generation)
	masterChanged := a.monitorModuleEnabled("xray") != (obj(next["_modules"])["xray"] != false)
	a.monitorMu.Lock()
	a.monitoringItems = next
	a.updateWarpMonitorContextLocked()
	a.monitorMu.Unlock()
	if masterChanged {
		a.mu.Lock()
		a.resetXrayProbeLocked()
		a.mu.Unlock()
	}
	if details {
		a.detailGate.Unlock()
	}
	a.refreshSnapshot()
	return nil
}

func (a *App) configureObservationStores(items M, generation uint64) {
	d := &a.dnsObservations
	d.mu.Lock()
	d.configureLocked(topologyConfig(items, "dns"), generation)
	d.mu.Unlock()
	p := &a.proxyObservations
	p.mu.Lock()
	pc := topologyConfig(items, "proxy")
	pg := p.generation
	if pc.enabled == p.disabled || pg == 0 {
		pg = max(pg+1, uint64(time.Now().UnixNano()))
	}
	p.configureLocked(pc, pg)
	if !pc.enabled {
		p.kernelSeen = nil
		p.warpDNSFlows = nil
		p.warpSessions.reset()
		p.engine = proxyEngineSnapshot{}
	}
	p.mu.Unlock()
}

func (a *App) dnsObservationMode() (bool, uint64) {
	s := &a.dnsObservations
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.disabled, s.generation
}

func (a *App) receiveDNSObservation(row *dnsQueryObservation, generation uint64) {
	if row == nil || row.Completed <= 0 {
		return
	}
	s := &a.dnsObservations
	if row.RuleSnapshot == nil && row.PolicyVersion != "" && row.RuleID != "" {
		s.mu.Lock()
		snap := s.lookupRuleSnapshotLocked(row.PolicyVersion, row.RuleID)
		hasVersion := s.ruleVersions != nil && s.ruleVersions[row.PolicyVersion] != nil
		s.mu.Unlock()
		if snap == nil && !hasVersion && a.base != "" {
			if stored, err := loadDNSPolicy(a.base); err == nil {
				a.registerDNSRuntimeSnapshots(stored)
			}
			s.mu.Lock()
			snap = s.lookupRuleSnapshotLocked(row.PolicyVersion, row.RuleID)
			s.mu.Unlock()
		}
		if snap != nil {
			row.RuleSnapshot = snap
		}
	}
	s.mu.Lock()
	if s.disabled || s.generation != generation {
		s.mu.Unlock()
		return
	}
	completed := time.UnixMilli(int64(row.Completed*1000 + 0.5))
	if completed.Before(time.Now().Add(-s.policyLocked().ttl())) {
		s.mu.Unlock()
		return
	}
	s.addLocked(row, completed)
	s.mu.Unlock()
	for _, att := range row.Attempts {
		if att.LocalAddr == "" || (att.Action != "warp" && att.Action != "proxy") {
			continue
		}
		proto := "udp"
		if strings.HasPrefix(att.Transport, "tcp") {
			proto = "tcp"
		}
		a.proxyObservations.recordWarpDNSFlow(proto, att.LocalAddr, att.Server, row.Completed)
	}
}

func (p topologyLane) ttl() time.Duration { return time.Duration(p.minutes) * time.Minute }

// Epochs are transient, only exposed on the state stream so a paused browser
// can discard a frozen snapshot even after a complete off/on cycle.
func (a *App) monitorStateSnapshot() M {
	out := a.publicMonitorItems()
	_, dns := a.dnsObservationMode()
	p := &a.proxyObservations
	p.mu.Lock()
	proxy := p.generation
	p.mu.Unlock()
	out["_topology_epochs"] = M{"dns": strconv.FormatUint(dns, 36), "proxy": strconv.FormatUint(proxy, 36)}
	return out
}
