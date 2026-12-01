package gateway

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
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

func hostProcessSnapshot(ctx context.Context) ([]hostProcess, uint64, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, 0, err
	}
	rows := make([]hostProcess, 0, len(entries))
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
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
	raw, err := os.ReadFile("/proc/stat")
	if err != nil {
		return nil, 0, err
	}
	fields := strings.Fields(strings.SplitN(string(raw), "\n", 2)[0])
	if len(fields) < 9 || fields[0] != "cpu" {
		return nil, 0, errors.New("CPU 统计不可用")
	}
	var total uint64
	for _, field := range fields[1:9] {
		ticks, err := strconv.ParseUint(field, 10, 64)
		if err != nil {
			return nil, 0, err
		}
		total += ticks
	}
	return rows, total, nil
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
	rows, total, err := hostProcessSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	if metric == "cpu" {
		before := make(map[int]hostProcess, len(rows))
		for _, row := range rows {
			before[row.PID] = row
		}
		timer := time.NewTimer(350 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
		}
		after, nowTotal, err := hostProcessSnapshot(ctx)
		if err != nil {
			return nil, err
		}
		if nowTotal <= total {
			return nil, errors.New("CPU 采样间隔内没有有效计数")
		}
		rows = rows[:0]
		for _, row := range after {
			old, ok := before[row.PID]
			if !ok || old.start != row.start || row.ticks <= old.ticks {
				continue
			}
			row.Percent = 100 * float64(row.ticks-old.ticks) / float64(nowTotal-total)
			rows = append(rows, row)
		}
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
