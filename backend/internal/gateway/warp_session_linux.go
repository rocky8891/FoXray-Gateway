package gateway

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const warpSessionOverlay = "/etc/systemd/system/foxray-engine.service.d/96-foxray-session.json"

// Only attach to our engine's anonymous self-pipe, never a file, terminal,
// journal stream or another service. The engine retains its own read end.
func (a *App) openWarpPipe() int {
	if _, err := os.Stat(warpSessionOverlay); err != nil {
		return -1
	}
	v, err := a.command(3, "", "systemctl", "show", "-p", "MainPID", "--value", "foxray-engine.service")
	pid, parseErr := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || parseErr != nil || pid < 2 {
		return -1
	}
	proc := "/proc/" + strconv.Itoa(pid)
	engine, e := os.Stat(filepath.Join(a.base, "xray"))
	actual, err := os.Stat(proc + "/exe")
	if err != nil || e != nil || !os.SameFile(engine, actual) {
		return -1
	}
	cmdline, err := os.ReadFile(proc + "/cmdline")
	if err != nil || !bytes.HasSuffix(cmdline, []byte("\x00-c\x00"+warpSessionOverlay+"\x00")) {
		return -1
	}
	pipe, _ := os.Readlink(proc + "/fd/0")
	output, _ := os.Readlink(proc + "/fd/1")
	if !strings.HasPrefix(pipe, "pipe:[") || output != pipe {
		return -1
	}
	fd, err := unix.Open(proc+"/fd/0", unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return -1
	}
	if name, _ := os.Readlink("/proc/self/fd/" + strconv.Itoa(fd)); name != pipe {
		unix.Close(fd)
		return -1
	}
	return fd
}

func (a *App) runWarpSessions() {
	if a.readonly || a.base != "/opt/foxray" {
		return
	}
	for a.ctx.Err() == nil {
		if fd := a.openWarpPipe(); fd >= 0 {
			a.drainWarpPipe(fd)
		}
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
	}
}

func (a *App) drainWarpPipe(fd int) {
	defer unix.Close(fd)
	s := &a.proxyObservations
	s.mu.Lock()
	s.warpSessions.connected = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.warpSessions.connected = false
		s.warpSessions.partial = nil
		s.mu.Unlock()
	}()
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	buf := make([]byte, 16384)
	var fragment []byte
	var skip bool
	for a.ctx.Err() == nil {
		n, err := unix.Poll(fds, 1000)
		if err == unix.EINTR {
			continue
		}
		if err != nil {
			return
		}
		if n == 0 {
			s.mu.Lock()
			s.warpSessions.prune(now())
			s.mu.Unlock()
			continue
		}
		n, err = unix.Read(fd, buf)
		if err == unix.EINTR || err == unix.EAGAIN {
			continue
		}
		if err != nil || n == 0 {
			return
		}
		enabled := a.monitorEnabled("xray", "connections") && a.monitorEnabled("warp", "connections")
		s.mu.Lock()
		if !enabled || s.disabled {
			s.warpSessions.reset()
			fragment = nil
			skip = buf[n-1] != '\n'
			s.mu.Unlock()
			continue
		}
		stamp := now()
		s.warpSessions.prune(stamp)
		for data := buf[:n]; len(data) > 0; {
			part, rest, complete := bytes.Cut(data, []byte{'\n'})
			if len(fragment)+len(part) > 2048 {
				skip = true
			}
			if !skip {
				if !complete || len(fragment) > 0 {
					fragment = append(fragment, part...)
					part = fragment
				}
				if complete {
					s.warpSessions.consume(string(part), stamp, s.generation)
				}
			}
			if complete {
				fragment = fragment[:0]
				skip = false
			}
			data = rest
		}
		s.mu.Unlock()
	}
}
