package gateway

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

type hostProcess struct {
	PID     int     `json:"pid"`
	Name    string  `json:"name"`
	Bytes   uint64  `json:"bytes"`
	Percent float64 `json:"percent"`
	start   uint64
	ticks   uint64
}

var hostProcessSlot = make(chan struct{}, 1)

func hostProcessSnapshot(ctx context.Context) ([]hostProcess, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	rows := make([]hostProcess, 0, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid < 1 || !entry.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "stat"))
		if err != nil {
			continue
		}
		stat := string(raw)
		start, end := strings.IndexByte(stat, '('), strings.LastIndexByte(stat, ')')
		if start < 0 || end <= start {
			continue
		}
		fields := strings.Fields(stat[end+1:])
		if len(fields) < 22 {
			continue
		}
		user, e1 := strconv.ParseUint(fields[11], 10, 64)
		system, e2 := strconv.ParseUint(fields[12], 10, 64)
		started, e3 := strconv.ParseUint(fields[19], 10, 64)
		rss, e4 := strconv.ParseUint(fields[21], 10, 64)
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil {
			continue
		}
		rows = append(rows, hostProcess{PID: pid, Name: stat[start+1 : end], Bytes: rss * uint64(os.Getpagesize()), start: started, ticks: user + system})
	}
	return rows, nil
}

func hostCPUClock() (float64, float64, error) {
	data, err := os.ReadFile("/proc/self/auxv")
	if err != nil {
		return 0, 0, err
	}
	readWord := func(value []byte) uint64 {
		if strconv.IntSize == 32 {
			return uint64(binary.NativeEndian.Uint32(value))
		}
		return binary.NativeEndian.Uint64(value)
	}
	word := strconv.IntSize / 8
	var ticks uint64
	for len(data) >= 2*word {
		if readWord(data) == 17 { // Linux AT_CLKTCK.
			ticks = readWord(data[word:])
			break
		}
		data = data[2*word:]
	}
	uptime, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0, 0, err
	}
	fields := strings.Fields(string(uptime))
	if len(fields) == 0 || ticks == 0 {
		return 0, 0, errors.New("CPU 时钟不可用")
	}
	seconds, err := strconv.ParseFloat(fields[0], 64)
	return seconds, float64(ticks), err
}

func hostTopProcesses(ctx context.Context, metric string) ([]hostProcess, error) {
	if runtime.GOOS != "linux" {
		return nil, errors.New("当前系统不支持进程统计")
	}
	select {
	case hostProcessSlot <- struct{}{}:
		defer func() { <-hostProcessSlot }()
	default:
		return nil, errors.New("正在读取进程统计，请稍后重试")
	}
	rows, err := hostProcessSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	if metric == "cpu" {
		uptime, ticksPerSecond, err := hostCPUClock()
		if err != nil {
			return nil, err
		}
		rows = hostCPUProcessRows(rows, uptime, ticksPerSecond)
	} else {
		raw, err := os.ReadFile("/proc/meminfo")
		if err != nil {
			return nil, err
		}
		var memory uint64
		for _, line := range strings.Split(string(raw), "\n") {
			fields := strings.Fields(line)
			if len(fields) < 2 || fields[0] != "MemTotal:" {
				continue
			}
			memory, _ = strconv.ParseUint(fields[1], 10, 64)
			break
		}
		if memory == 0 {
			return nil, errors.New("内存总量不可用")
		}
		for i := range rows {
			rows[i].Percent = 100 * float64(rows[i].Bytes) / (float64(memory) * 1024)
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Percent == rows[j].Percent {
			return rows[i].PID < rows[j].PID
		}
		return rows[i].Percent > rows[j].Percent
	})
	return rows[:min(len(rows), 5)], nil
}

// CPU percent is the average since process start, in units of one CPU core.
func hostCPUProcessRows(snapshot []hostProcess, uptime, ticksPerSecond float64) []hostProcess {
	rows := snapshot[:0]
	for _, row := range snapshot {
		elapsedTicks := uptime*ticksPerSecond - float64(row.start)
		if elapsedTicks <= 0 {
			continue
		}
		row.Percent = 100 * float64(row.ticks) / elapsedTicks
		if math.Round(row.Percent*100) > 0 {
			rows = append(rows, row)
		}
	}
	return rows
}
