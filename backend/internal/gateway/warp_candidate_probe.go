package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"time"
)

const scoutMASQUESNI = "consumer-masque.cloudflareclient.com"
const scoutProbeProfile = "official-sni-reuse-v3"

// The host capture chain runs at -130 and sets both mark and DSCP for
// table 16080. A packet mark alone is not a socket mark and cannot bypass
// that chain. Reroute only the dedicated scout's IPv4 traffic after capture.
func scoutRouteRules(table, uid string) string {
	return "create table inet " + table + "\n" +
		"add chain inet " + table + " output { type route hook output priority -120; policy accept; }\n" +
		"add rule inet " + table + " output meta nfproto ipv4 meta skuid " + uid + " meta mark set 0x100cf ct mark set 0x100cf ip dscp set 0\n"
}

type scoutProbeEnvironment struct {
	binary, account, uid, gid string
	jsonReport                bool
}

func scoutMASQUEArgs(protocol string) []string {
	if protocol == "masque-h2" || protocol == "masque" {
		return []string{"--masque-sni", scoutMASQUESNI}
	}
	return nil
}
func (a *App) prepareScoutProbe() (scoutProbeEnvironment, func(), error) {
	env := scoutProbeEnvironment{binary: filepath.Join(a.base, "probe-tools", "warpscout"), account: "/var/lib/foxray-scout/account.json"}
	if !regular(env.binary) {
		return env, nil, errors.New("WARPSCOUT 未安装，无法进行独立隧道预检")
	}
	version, err := a.command(4, "", env.binary, "version")
	if err != nil {
		return env, nil, errors.New("无法确认 WarpScout 版本")
	}
	switch strings.TrimPrefix(strings.TrimSpace(version), "v") {
	case "0.16.1":
	case "0.19.0":
		env.jsonReport = true
	default:
		return env, nil, errors.New("WarpScout 版本不受支持，请安装 0.19.0")
	}
	u, err := user.Lookup("foxray-scout")
	if err != nil {
		return env, nil, errors.New("独立扫描用户未配置")
	}
	env.uid, env.gid = u.Uid, u.Gid
	if !regular(env.account) {
		return env, nil, errors.New("独立扫描账号未初始化，保留官方 WARP 注册不变")
	}
	table := "foxray_scout_probe"
	if _, err = a.command(3, "", "nft", "list", "table", "inet", table); err == nil {
		return env, nil, errors.New("已有独立候选检测，请等待完成")
	}
	rules := scoutRouteRules(table, u.Uid)
	if _, err = a.command(5, rules, "nft", "-f", "-"); err != nil {
		return env, nil, errors.New("无法准备独立候选检测规则")
	}
	cleanup := func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = a.runner.Run(cleanupCtx, []string{"nft", "delete", "table", "inet", table}, "")
	}
	return env, cleanup, nil
}
func scoutScanArgs(env scoutProbeEnvironment, protocol, target, report string, latency bool) []string {
	host, port, _ := net.SplitHostPort(target)
	args := []string{"setpriv", "--reuid", env.uid, "--regid", env.gid, "--clear-groups", "--inh-caps=+net_raw", "--ambient-caps=+net_raw", env.binary, "scan", "--proto", protocol, "--target", host, "--port", port, "--interface", uplink(), "--account", env.account, "--tunnel-jobs", "1", "--timeout", "2", "--plain", "--output", report}
	if env.jsonReport {
		args = append(args[:len(args)-3], "--json", "--no-report")
	}
	if latency {
		args = append(args, "--tun-ping-count", "10")
	}
	return append(args, scoutMASQUEArgs(protocol)...)
}
func (a *App) probeScoutCandidate(ctx context.Context, env scoutProbeEnvironment, protocol, target string, latency bool) M {
	if isWarpV6(target) && (!env.jsonReport || !a.warpV6Route(ctx, target, false)) {
		return M{"endpoint": target, "protocol": protocol, "tested": true, "tested_at": now(), "durable": false, "probe_profile": scoutProbeProfile, "probe_error": "缺少 IPv6 上联路由或探测工具不支持"}
	}
	report := filepath.Join("/var/lib/foxray-scout", "go-report-"+id()+".txt")
	defer os.Remove(report)
	child, cancel := context.WithTimeout(ctx, 65*time.Second)
	defer cancel()
	stdout, runErr := a.runner.Run(child, scoutScanArgs(env, protocol, target, report, latency), "")
	var result M
	var readErr error
	if env.jsonReport {
		result = parseScoutJSON(stdout, protocol, target)
	} else {
		var raw []byte
		raw, readErr = os.ReadFile(report)
		result = parseScoutReport(string(raw), protocol, target)
	}
	if latency && (result["loss_pct"] == nil || result["rtt_ms"] == nil || num(result["loss_pct"]) >= 100) {
		result["durable"] = false
	}
	result["probe_profile"], result["probe_sni"] = scoutProbeProfile, scoutMASQUESNI
	if runErr != nil || readErr != nil || child.Err() != nil {
		result["durable"] = false
		if errors.Is(child.Err(), context.DeadlineExceeded) {
			result["probe_timeout"] = true
			result["probe_error"] = "独立候选隧道检测超时"
		} else {
			result["probe_error"] = "独立候选隧道检测未完成或未获得报告"
		}
	} else if !yes(result["durable"]) {
		result["probe_error"] = "候选隧道未通过认证或连通性检测"
	}
	return result
}
func parseScoutJSON(raw, protocol, target string) M {
	r := M{"endpoint": target, "protocol": protocol, "tested": true, "tested_at": now(), "durable": false}
	var doc struct {
		Version int
		Proto   string
		Working []struct {
			Endpoint string
			Torn     bool
			RTT      *float64 `json:"tun_ping_ms"`
			Loss     *float64 `json:"loss_pct"`
			Node     string
		}
	}
	if json.Unmarshal([]byte(raw), &doc) != nil || doc.Version != 1 || doc.Proto != protocol {
		return r
	}
	for _, row := range doc.Working {
		if row.Endpoint != target || row.Torn {
			continue
		}
		r["handshake"], r["durable"] = true, true
		if row.RTT != nil && row.Loss != nil && *row.RTT >= 0 && *row.Loss >= 0 && *row.Loss <= 100 {
			r["rtt_ms"], r["loss_pct"] = *row.RTT, *row.Loss
		}
		if colo := warpColo(row.Node); colo != "" {
			r["colo"] = colo
		}
		break
	}
	return r
}

func (a *App) preflightWarpCandidate(ctx context.Context, protocol, endpoint string) error {
	if !a.scoutOperate.TryLock() {
		return errors.New("已有候选检测进行中，原隧道未更改")
	}
	defer a.scoutOperate.Unlock()
	env, cleanup, err := a.prepareScoutProbe()
	if err != nil {
		return err
	}
	defer cleanup()
	child, stop := context.WithTimeout(ctx, 20*time.Second)
	r := a.probeScoutCandidate(child, env, protocol, endpoint, true)
	stop()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if !yes(r["durable"]) {
		return errors.New("切换前独立建隧或隧道探测失败，原隧道未更改")
	}
	if r["loss_pct"] == nil || num(r["loss_pct"]) > 20 {
		return errors.New("切换前独立隧道丢包检查未通过，原隧道未更改")
	}
	// Recreate the independent tunnel for actual requests, not just ping.
	child, stop = context.WithTimeout(ctx, 24*time.Second)
	defer stop()
	applyScoutTrueLatency(r, a.scoutTrueLatency(child, protocol, endpoint, env))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return verifyWarpPreflightHTTPS(r, child.Err())
}
func verifyWarpPreflightHTTPS(r M, probeErr error) error {
	if !fullWarpHTTPS(r) || probeErr != nil {
		return fmt.Errorf("切换前独立隧道连通性检查未通过（HTTPS 成功 %d/3），原隧道未更改", int(num(r["https_samples"])))
	}
	return nil
}
func mergeScoutMetrics(old, measured M, metrics []string) M {
	// A partial retest must not promote the old, possibly proxied measurements.
	if str(measured["probe_profile"]) == scoutProbeProfile && str(old["probe_profile"]) != scoutProbeProfile {
		old = M{"current": old["current"], "pinned": old["pinned"]}
	}
	result := clone(old)
	if result == nil {
		result = M{}
	}
	for _, key := range []string{"endpoint", "protocol", "tested", "tested_at", "handshake", "durable", "probe_profile", "probe_sni"} {
		result[key] = measured[key]
	}
	delete(result, "probe_error")
	delete(result, "colo")
	if colo := warpColo(str(measured["colo"])); colo != "" && yes(measured["durable"]) {
		result["colo"] = colo
	}
	if yes(measured["durable"]) {
		delete(result, "discovery_unconfirmed")
	}
	if measured["probe_error"] != nil {
		result["probe_error"] = measured["probe_error"]
	}
	for _, metric := range metrics {
		if metric == "speed" || metric == "true_latency" {
			continue
		}
		value, stamp := "rtt_ms", "rtt_at"
		if metric == "loss" {
			value, stamp = "loss_pct", "loss_at"
		}
		result[metric+"_attempt_at"] = now()
		ok := yes(measured["durable"]) && measured[value] != nil
		result[metric+"_attempt_ok"] = ok
		if ok {
			result[value], result[stamp] = measured[value], measured["tested_at"]
		}
	}
	return result
}
func applyScoutBandwidth(result, measured M) {
	result["speed_attempt_at"], result["speed_attempt_ok"] = now(), yes(measured["ok"])
	if yes(measured["ok"]) {
		result["speed_kib_s"], result["speed_at"], result["speed_source"] = measured["speed"], measured["time"], measured["source"]
		delete(result, "speed_error")
	} else {
		result["speed_error"] = firstNonempty(str(measured["error"]), "下载测速未通过，保留上次成功带宽")
	}
}
func scoutResultSummary(target string, r M, metrics []string) string {
	parts := []string{target}
	for _, m := range metrics {
		switch m {
		case "latency":
			if yes(r["latency_attempt_ok"]) {
				parts = append(parts, fmt.Sprintf("RTT %v ms", r["rtt_ms"]))
			} else {
				parts = append(parts, "RTT检测未通过")
			}
		case "loss":
			if yes(r["loss_attempt_ok"]) {
				parts = append(parts, fmt.Sprintf("丢包 %v%%", r["loss_pct"]))
			} else {
				parts = append(parts, "丢包检测未通过")
			}
		case "true_latency":
			if yes(r["true_latency_attempt_ok"]) {
				parts = append(parts, fmt.Sprintf("真延迟 %v ms", r["true_latency_ms"]))
			} else {
				parts = append(parts, "真延迟检测失败："+str(r["true_latency_error"]))
			}
		case "speed":
			if yes(r["speed_attempt_ok"]) {
				parts = append(parts, fmt.Sprintf("下载 %.1f KB/s", num(r["speed_kib_s"])*1024/1000))
			} else {
				parts = append(parts, "下载测速失败："+str(r["speed_error"]))
			}
		}
	}
	return strings.Join(parts, " · ")
}
