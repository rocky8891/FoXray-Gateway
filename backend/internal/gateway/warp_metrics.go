package gateway

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func validateWarpMetrics(data M, policy M) ([]string, error) {
	metrics := []string{}
	seen := map[string]bool{}
	for _, value := range arr(data["metrics"]) {
		metric := str(value)
		if metric != "latency" && metric != "loss" && metric != "true_latency" && metric != "speed" {
			return nil, errors.New("检测指标无效")
		}
		if metric == "speed" && !yes(policy["speed_enabled"]) {
			return nil, errors.New("WARP 速度检测已关闭")
		}
		if !seen[metric] {
			metrics = append(metrics, metric)
			seen[metric] = true
		}
	}
	if len(metrics) == 0 {
		return nil, errors.New("至少选择一个检测指标")
	}
	return metrics, nil
}

func applyScoutTrueLatency(result, measured M) {
	if colo := warpColo(str(measured["colo"])); colo != "" {
		result["colo"] = colo
	}
	warpLatencyStats(result, measured)
	result["true_latency_attempt_at"], result["true_latency_attempt_ok"] = now(), yes(measured["ok"])
	if yes(measured["ok"]) {
		result["true_latency_ms"], result["true_latency_at"] = measured["latency"], measured["time"]
		if count := num(measured["probe_count"]); count > 0 {
			result["true_latency_success_pct"] = num(measured["probe_successes"]) / count * 100
		}
		if result["median_ms"] != nil {
			result["true_latency_ms"] = result["median_ms"]
		}
		delete(result, "true_latency_error")
	} else {
		result["true_latency_error"] = firstNonempty(str(measured["error"]), "真连接检测未通过，保留上次成功结果")
	}
}

func (a *App) scoutTrueLatency(ctx context.Context, protocol, target string, env scoutProbeEnvironment) M {
	policy := a.warpMonitorPolicy()
	return a.scoutSOCKS(ctx, protocol, target, env.binary, env.account, env.uid, env.gid, num(policy["timeout"])*3+2, func(child context.Context, port int) M {
		proxy, _ := url.Parse(fmt.Sprintf("socks5://127.0.0.1:%d", port))
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.Proxy = http.ProxyURL(proxy)
		defer transport.CloseIdleConnections()
		client := &http.Client{Transport: transport, Timeout: time.Duration(num(policy["timeout"])) * time.Second}
		measured := latencyWithClient(child, client, str(policy["latency_url"]))
		if yes(measured["ok"]) && protocol != "wg" {
			// A trace through this same tunnel observes its actual exit; do not
			// infer the colo from an anycast IP or include it in the three samples.
			if colo := warpTraceColo(child, transport); colo != "" {
				measured["colo"] = colo
			}
		}
		return measured
	})
}

func parseWarpPing(output string) M {
	result := M{}
	if match := regexp.MustCompile(`([0-9.]+)% packet loss`).FindStringSubmatch(output); len(match) > 1 {
		if value, err := strconv.ParseFloat(match[1], 64); err == nil && value >= 0 && value <= 100 {
			result["loss_pct"] = value
		}
	}
	if match := regexp.MustCompile(`(?:rtt|round-trip)[^=]*=\s*[0-9.]+/([0-9.]+)/`).FindStringSubmatch(output); len(match) > 1 {
		if value, err := strconv.ParseFloat(match[1], 64); err == nil && value >= 0 {
			result["rtt_ms"] = value
		}
	}
	return result
}

// A configured target is usable for switch/rollback only when its IP agrees
// with the live tunnel. Measurements require an observed port, not a guess.
func warpCandidateAddress(current M) string {
	if !yes(current["connected"]) {
		return ""
	}
	if address := str(current["endpoint_address"]); endpointValid(address) {
		return address
	}
	if target := str(current["override"]); endpointValid(target) && warpEndpointConfirmed(current, target) {
		return target
	}
	return ""
}

// A unique live peer is a baseline for a confirmed comparison, never an
// override, a target confirmation or a key for persisted measurements.
func warpComparisonAddress(current M) string {
	if target := warpCandidateAddress(current); target != "" {
		return target
	}
	if !yes(current["connected"]) || str(current["override"]) != "" || str(current["endpoint_address"]) != "" {
		return ""
	}
	// We must also know how to restore the original automatic settings.
	switch str(current["protocol"]) {
	case "MASQUE":
		switch str(current["masque_options"]) {
		case "h3-only":
			if str(current["transport"]) != "MASQUE UDP" {
				return ""
			}
		case "h2-only", "h3-with-h2-fallback":
		default:
			return ""
		}
	case "WireGuard":
	default:
		return ""
	}
	peer := str(current["observed_endpoint_address"])
	host, _, err := net.SplitHostPort(peer)
	if err != nil || host != str(current["endpoint"]) || !endpointValid(peer) ||
		str(current["transport"]) != warpProtocolTransport(scoutProtocol(current)) {
		return ""
	}
	return peer
}

func warpMetricKey(current M) (string, string) {
	if !yes(current["connected"]) {
		return "", ""
	}
	if addr := str(current["endpoint_address"]); endpointValid(addr) {
		return addr, addr
	}
	ip := net.ParseIP(str(current["endpoint"]))
	if ip == nil || ip.IsUnspecified() {
		return "", ""
	}
	label := ip.String() + "（当前隧道，端口未知）"
	if peer := str(current["observed_endpoint_address"]); peer != "" {
		label = peer + "（当前隧道，观测端口）"
	}
	return "tunnel:" + scoutProtocol(current) + ":" + ip.String(), label
}

func (a *App) testCurrentWarp(ctx context.Context, job *Job, metrics []string) error {
	origin := a.warpBackground()
	a.warpOperate.Lock()
	defer a.warpOperate.Unlock()
	a.invalidateWarp()
	current := a.warp()
	if !yes(current["connected"]) {
		return errors.New("当前 WARP 隧道未连接")
	}
	endpoint, label := warpMetricKey(current)
	if endpoint == "" {
		return errors.New("实际端点未确认，未执行检测")
	}
	records := M{}
	_ = readJSON(filepath.Join(a.base, "warp-endpoint-results.json"), &records)
	result := clone(obj(records[endpoint]))
	if p := str(result["measured_protocol"]); p != "" && p != scoutProtocol(current) {
		result = M{}
	}
	if result == nil {
		result = M{}
	}
	var ping, latencyResult, speedResult M
	passed := 0
	for _, metric := range metrics {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		a.stage(job, "检测当前隧道 · "+map[string]string{"latency": "RTT", "loss": "丢包", "true_latency": "真延迟", "speed": "速度"}[metric])
		switch metric {
		case "latency", "loss":
			if ping == nil {
				child, cancel := context.WithTimeout(ctx, 12*time.Second)
				output, _ := a.runner.Run(child, []string{"ip", "netns", "exec", "foxray-warp", "ping", "-n", "-I", "CloudflareWARP", "-c", "5", "-W", "2", "-w", "10", "1.1.1.1"}, "")
				cancel()
				ping = parseWarpPing(output)
			}
			value, stamp := "rtt_ms", "rtt_at"
			if metric == "loss" {
				value, stamp = "loss_pct", "loss_at"
			}
			result[metric+"_attempt_at"], result[metric+"_attempt_ok"] = now(), ping[value] != nil
			if ping[value] != nil {
				result[value], result[stamp] = ping[value], now()
			}
		case "true_latency":
			latencyResult = a.warpLatency(ctx)
			applyScoutTrueLatency(result, latencyResult)
		case "speed":
			speedResult = a.warpBandwidth(ctx)
			applyScoutBandwidth(result, speedResult)
		}
		if yes(result[metric+"_attempt_ok"]) {
			passed++
		}
		a.jobDetail(job, scoutResultSummary(label, result, []string{metric}))
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	a.invalidateWarp()
	after := a.warp()
	key, _ := warpMetricKey(after)
	if key != endpoint || scoutProtocol(after) != scoutProtocol(current) || num(after["connected_since"]) != num(current["connected_since"]) {
		return errors.New("检测期间隧道或端点发生变化，已丢弃本次结果")
	}
	result["origin"], result["measured_protocol"] = "official", scoutProtocol(current)
	records[endpoint] = result
	if err := writeJSON(filepath.Join(a.base, "warp-endpoint-results.json"), records); err != nil {
		return errors.New("当前隧道检测结果保存失败")
	}
	a.recordWarpMetrics(origin, latencyResult, speedResult)
	message := fmt.Sprintf("当前隧道检测完成，成功%d项，失败%d项", passed, len(metrics)-passed)
	a.stage(job, message)
	return taskCompletionError(passed, len(metrics), message)
}

func (a *App) recordWarpMetrics(origin context.Context, latencyResult, speedResult M) {
	a.monitorWriteMu.Lock()
	defer a.monitorWriteMu.Unlock()
	if !a.warpRecordingActive(origin) {
		latencyResult = nil // The manual result belongs to this endpoint only.
	}
	if latencyResult == nil && speedResult == nil {
		return
	}
	a.mu.Lock()
	existing := a.results["warp"]
	if existing == nil {
		existing = M{}
	}
	if latencyResult != nil {
		failures := num(existing["failures"])
		for key, value := range latencyResult {
			existing[key] = value
		}
		existing["failures"] = 0
		if !yes(latencyResult["ok"]) {
			existing["failures"] = failures + 1
		}
		history := append(a.history["warp"], M{"time": latencyResult["time"], "ok": latencyResult["ok"], "latency": latencyResult["latency"], "probe_count": latencyResult["probe_count"], "probe_successes": latencyResult["probe_successes"]})
		if len(history) > 120 {
			history = history[len(history)-120:]
		}
		a.history["warp"] = history
	}
	if speedResult != nil {
		existing["speed_time"], existing["speed_ok"], existing["speed_error"] = speedResult["time"], speedResult["ok"], speedResult["error"]
		if yes(speedResult["ok"]) {
			existing["last_speed"], existing["last_speed_time"], existing["last_speed_source"] = speedResult["speed"], speedResult["time"], speedResult["source"]
		}
	}
	a.results["warp"] = existing
	a.mu.Unlock()
	if latencyResult != nil {
		_ = a.storeMeasurement("warp", false, latencyResult)
	}
	a.saveMetrics()
}

func warpColo(raw string) string {
	v := strings.ToUpper(strings.TrimSpace(raw))
	if len(v) != 3 {
		return ""
	}
	for _, c := range v {
		if c < 'A' || c > 'Z' {
			return ""
		}
	}
	return v
}

func warpTraceColo(ctx context.Context, transport http.RoundTripper) string {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "https://www.cloudflare.com/cdn-cgi/trace", nil)
	if err != nil {
		return ""
	}
	res, err := transport.RoundTrip(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return ""
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 4097))
	if err != nil || len(raw) > 4096 {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if value, ok := strings.CutPrefix(line, "colo="); ok {
			return warpColo(value)
		}
	}
	return ""
}
