//go:build linux

package gateway

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

func collectSystemdServiceMemory(ctx context.Context, services []string) []serviceMemorySample {
	stamp := now()
	out := make([]serviceMemorySample, 0, len(services))
	for _, name := range services {
		if ctx.Err() != nil {
			break
		}
		sample, ok := sampleOneSystemdService(ctx, name, stamp)
		if ok {
			out = append(out, sample)
		}
	}
	return out
}

func sampleOneSystemdService(ctx context.Context, service string, stamp float64) (serviceMemorySample, bool) {
	cmd := exec.CommandContext(ctx, "systemctl", "show", service+".service",
		"-p", "MainPID", "-p", "ActiveState", "-p", "ControlGroup", "-p", "ExecMainStartTimestampMonotonic")
	raw, err := cmd.Output()
	if err != nil {
		return serviceMemorySample{}, false
	}
	props := parseKV(string(raw))
	if str(props["ActiveState"]) != "active" {
		return serviceMemorySample{}, false
	}
	pid, err := strconv.Atoi(str(props["MainPID"]))
	if err != nil || pid <= 0 {
		return serviceMemorySample{}, false
	}
	startedUS, _ := strconv.ParseInt(str(props["ExecMainStartTimestampMonotonic"]), 10, 64)
	pidStr := strconv.Itoa(pid)

	rollupRaw, err := os.ReadFile(filepath.Join("/proc", pidStr, "smaps_rollup"))
	if err != nil {
		return serviceMemorySample{}, false
	}
	rss, pss, anon, thp := parseSmapsRollupBytes(string(rollupRaw))
	statusRaw, _ := os.ReadFile(filepath.Join("/proc", pidStr, "status"))
	hwm := parseProcStatusHWMBytes(string(statusRaw))
	mapsRaw, _ := os.ReadFile(filepath.Join("/proc", pidStr, "maps"))
	arenas := count64MAnonArenasFromMaps(string(mapsRaw))

	var cgCur, cgPeak int64
	if cg := str(props["ControlGroup"]); strings.HasPrefix(cg, "/") {
		base := filepath.Join("/sys/fs/cgroup", strings.TrimPrefix(cg, "/"))
		if b, e := os.ReadFile(filepath.Join(base, "memory.current")); e == nil {
			cgCur, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		}
		if b, e := os.ReadFile(filepath.Join(base, "memory.peak")); e == nil {
			cgPeak, _ = strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		}
	}

	udpCount := countOwnedUDPSockets(pidStr)
	return serviceMemorySample{
		Time:            stamp,
		Service:         service,
		PID:             pid,
		StartedUS:       startedUS,
		RSSBytes:        rss,
		PSSBytes:        pss,
		AnonBytes:       anon,
		THPBytes:        thp,
		HWMBytes:        hwm,
		CgroupBytes:     cgCur,
		CgroupPeakBytes: cgPeak,
		UDPSockets:      udpCount,
		Arena64MCount:   arenas,
	}, true
}

func countOwnedUDPSockets(pid string) int {
	fdDir := filepath.Join("/proc", pid, "fd")
	entries, err := os.ReadDir(fdDir)
	if err != nil {
		return 0
	}
	owned := map[string]bool{}
	for _, entry := range entries {
		link, err := os.Readlink(filepath.Join(fdDir, entry.Name()))
		if err != nil {
			continue
		}
		if strings.HasPrefix(link, "socket:[") && strings.HasSuffix(link, "]") {
			owned[link[8:len(link)-1]] = true
		}
	}
	if len(owned) == 0 {
		return 0
	}
	count := 0
	for _, proto := range []string{"udp", "udp6"} {
		raw, err := os.ReadFile(filepath.Join("/proc", pid, "net", proto))
		if err != nil {
			continue
		}
		lines := strings.Split(string(raw), "\n")
		for i := 1; i < len(lines); i++ {
			fields := strings.Fields(lines[i])
			if len(fields) >= 10 && owned[fields[9]] {
				count++
			}
		}
	}
	return count
}
