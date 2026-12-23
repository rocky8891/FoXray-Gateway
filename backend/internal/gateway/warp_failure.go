package gateway

import (
	"context"
	"errors"
	"strings"
	"time"
)

// Only query the current attempt, on failure. Journal access is optional;
// never pass raw daemon output to the job or the official results file.
const warpFailureFilter = "PerformingHappyEyeballs|EstablishingConnection|PerformingConnectivityChecks|Tunnel trace failed|AllChecksTimedOut|BrokenPipe|Tunnel in/out loop|StatusChanged\\(Connected"

func (a *App) warpFailureReason(ctx context.Context, started time.Time, target string, fallback error) error {
	if target == "" {
		return fallback
	}
	child, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	raw, err := a.runner.Run(child, []string{"journalctl", "-u", "warp-svc", "--no-pager", "-o", "cat", "--since", started.UTC().Format("2006-01-02 15:04:05.000000 UTC"), "--grep", warpFailureFilter, "-n", "+160"}, "")
	if err != nil {
		return fallback
	}
	return classifyWarpFailure(raw, target, fallback)
}

func classifyWarpFailure(raw, target string, fallback error) error {
	matched, checks, trace, closed, handshake, connected := false, false, false, false, false, false
	for _, l := range strings.Split(raw, "\n") {
		if strings.Contains(l, "PerformingHappyEyeballs(") || strings.Contains(l, "EstablishingConnection(") {
			if !strings.Contains(l, "PerformingHappyEyeballs("+target+",") && !strings.Contains(l, "EstablishingConnection("+target+")") {
				return fallback
			}
			matched = true
		}
		if !matched {
			continue
		}
		checks = checks || strings.Contains(l, "PerformingConnectivityChecks")
		trace = trace || checks && strings.Contains(l, "Tunnel trace failed")
		closed = closed || strings.Contains(l, "BrokenPipe") || strings.Contains(l, "Tunnel in/out loop") && strings.Contains(l, "error")
		handshake = handshake || strings.Contains(l, "AllChecksTimedOut")
		connected = connected || strings.Contains(l, "StatusChanged(Connected")
	}
	switch {
	case connected && closed:
		return errors.New("WARP 官方隧道连接后中断")
	case trace && closed:
		return errors.New("WARP 官方隧道连通性检查失败，随后连接中断")
	case trace:
		return errors.New("WARP 官方隧道连通性检查失败")
	case closed:
		return errors.New("WARP 官方隧道建连期间连接中断")
	case checks:
		return errors.New("WARP 官方客户端在隧道连通性检查阶段超时")
	case handshake:
		return errors.New("WARP 官方客户端握手失败（Happy Eyeballs 探测超时）")
	default:
		return fallback
	}
}
