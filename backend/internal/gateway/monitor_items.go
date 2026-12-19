package gateway

import "errors"

var monitorItems = map[string][]string{
	"host":      {"load", "cpu", "memory", "network", "disk", "connections"},
	"xray":      {"traffic", "latency", "connections", "connection_details"},
	"warp":      {"traffic", "latency", "connections", "connection_details"},
	"wireguard": {"traffic", "latency", "connections", "connection_details"},
}

func defaultMonitorItems() M {
	result := M{}
	for module, keys := range monitorItems {
		item := M{}
		for _, key := range keys {
			item[key] = key != "connection_details"
		}
		if module == "host" {
			item["root"] = true
			item["layout"] = "single"
		}
		result[module] = item
	}
	return result
}
func (a *App) monitorItemsSnapshot() M {
	a.monitorMu.RLock()
	defer a.monitorMu.RUnlock()
	return clone(a.monitoringItems)
}
func (a *App) publicMonitorItems() M {
	out := a.monitorItemsSnapshot()
	// The chart needs the mode, not the private probe URLs or speed policy.
	out["_warp_health_only"] = yes(obj(out["_warp_probe"])["health_only"])
	delete(out, "_warp_probe")
	return out
}
func (a *App) monitorEnabled(module, item string) bool {
	a.monitorMu.RLock()
	defer a.monitorMu.RUnlock()
	if enabled, exists := obj(a.monitoringItems["_modules"])[module].(bool); exists && !enabled {
		return false
	}
	value, exists := obj(a.monitoringItems[module])[item].(bool)
	if item == "connection_details" {
		return exists && value && obj(a.monitoringItems[module])["connections"] != false
	}
	return !exists || value
}

func (a *App) monitorModuleEnabled(module string) bool {
	a.monitorMu.RLock()
	defer a.monitorMu.RUnlock()
	value, exists := obj(a.monitoringItems["_modules"])[module].(bool)
	return !exists || value
}
func (a *App) monitorModules() M {
	a.monitorMu.RLock()
	defer a.monitorMu.RUnlock()
	values := M{}
	for module := range monitorItems {
		value, exists := obj(a.monitoringItems["_modules"])[module].(bool)
		values[module] = !exists || value
	}
	values["live_topology"] = obj(a.monitoringItems["_modules"])["live_topology"] != false
	return values
}
func (a *App) saveMonitorModules(input M) error {
	a.monitorWriteMu.Lock()
	defer a.monitorWriteMu.Unlock()
	next := a.monitorItemsSnapshot()
	modules := obj(next["_modules"])
	wasEnabled := modules["live_topology"] != false
	for module := range monitorItems {
		if _, ok := input[module].(bool); !ok {
			return errors.New("监控总开关必须是开关值")
		}
	}
	// A legacy client submits just the four original modules.
	for key, value := range input {
		if key == "_expected_live_topology" {
			if value != wasEnabled {
				return errTopologyConflict
			}
			continue
		}
		if _, ok := value.(bool); !ok || (key != "live_topology" && monitorItems[key] == nil) {
			return errors.New("监控总开关无效")
		}
		modules[key] = value
	}
	next["_modules"] = modules
	return a.commitMonitorSettings(next, true)
}

// Accept an old client's retired partition field without restoring it.
func canonicalHostMonitorItems(input M) M {
	out := clone(input)
	delete(out, "partition")
	if order, ok := out["order"].([]any); ok {
		next := []any{}
		for _, value := range order {
			if str(value) != "partition" {
				next = append(next, value)
			}
		}
		out["order"] = next
	}
	return out
}
func (a *App) saveMonitorItems(module string, input M) error {
	a.monitorWriteMu.Lock()
	defer a.monitorWriteMu.Unlock()
	next := a.monitorItemsSnapshot()
	keys, ok := monitorItems[module]
	if !ok {
		return errors.New("监控模块无效")
	}
	if module == "host" {
		input = canonicalHostMonitorItems(input)
		if input["root"] == nil {
			input["root"] = a.monitorEnabled("host", "root")
		}
	}
	if module != "host" {
		input = clone(input)
		// The shared probe card owns latency. Older clients still send the switch.
		if _, exists := input["latency"]; !exists && (module == "xray" || module == "warp") {
			input["latency"] = obj(next[module])["latency"] != false
		}
		if _, exists := input["connection_details"]; !exists {
			input["connection_details"] = yes(obj(next[module])["connection_details"])
		}
		completeDetailOrder(input, keys)
	}
	expected := len(keys)
	if module == "host" {
		expected++
		if _, ok := input["root"].(bool); !ok {
			return errors.New("根分区使用率必须为开关值")
		}
	}
	if input["runtime_order"] != nil {
		expected++
		if module != "host" || !validOrder(input["runtime_order"], []string{"load", "cpu", "memory", "root"}, true) {
			return errors.New("运行状态顺序须包含负载、CPU、内存、根分区且不能重复")
		}
	}
	if input["layout"] != nil {
		expected++
		if module != "host" || (str(input["layout"]) != "single" && str(input["layout"]) != "double") {
			return errors.New("服务器布局须为单排或双排")
		}
	}
	if input["order"] != nil {
		expected++
		if !validOrder(input["order"], keys, true) {
			return errors.New("监控项顺序须包含每个指标且不能重复")
		}
	}
	if len(input) != expected {
		return errors.New("请提交完整监控项开关")
	}
	for _, key := range keys {
		if _, ok := input[key].(bool); !ok {
			return errors.New("监控项必须是开关值：" + key)
		}
	}
	saved := clone(input)
	if module == "host" && saved["runtime_order"] == nil && obj(next[module])["runtime_order"] != nil {
		saved["runtime_order"] = clone(obj(next[module])["runtime_order"])
	}
	next[module] = saved
	return a.commitMonitorSettings(next, true)
}

func completeDetailOrder(item M, keys []string) {
	if item["order"] != nil && validOrder(item["order"], keys[:len(keys)-1], true) {
		item["order"] = append(arr(item["order"]), "connection_details")
	}
}
