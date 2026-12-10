package gateway

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const warpDNSProtection = "[Service]\nProtectSystem=full\nCapabilityBoundingSet=~CAP_SYS_ADMIN\nReadWritePaths=/etc/resolv.conf /etc/netns/foxray-warp\n"

// WARP must not unmount its private resolver and rename a new resolv.conf into
// the shared host /etc. Network administration remains available in the
// namespace; mount administration is performed by systemd before exec.
func ensureWarpDNSProtection(ctx context.Context) (err error) {
	raw, e := (SystemRunner{}).Run(ctx, []string{"systemctl", "show", "warp-svc.service", "-p", "NetworkNamespacePath", "-p", "MainPID", "-p", "ActiveState"}, "")
	if e != nil {
		return nil
	}
	props := parseKV(raw)
	if str(props["NetworkNamespacePath"]) != "/run/netns/foxray-warp" {
		return nil
	}
	active := str(props["ActiveState"]) == "active"
	target := "/etc/systemd/system/warp-svc.service.d/90-foxray-dns-protection.conf"
	old, e := snapshotDNSSetupFile(target)
	if e != nil {
		return e
	}
	if old.Exists && string(old.Data) != warpDNSProtection {
		return errors.New("WARP DNS 保护配置已被修改，未覆盖自定义设置")
	}
	changed := !old.Exists
	if changed {
		if e = os.MkdirAll(filepath.Dir(target), 0755); e != nil {
			return e
		}
		if e = atomicFile(target, []byte(warpDNSProtection), 0644); e != nil {
			return e
		}
		if e = dnsSetupCommand(ctx, "systemctl", "daemon-reload"); e != nil {
			_ = restoreDNSSetupFile(old)
			return e
		}
	}
	needsRestart := active && (changed || !warpProcessDNSIsolated(str(props["MainPID"])))
	if !needsRestart {
		return nil
	}
	defer func() {
		if err != nil && changed {
			_ = restoreDNSSetupFile(old)
			_ = dnsSetupCommand(context.Background(), "systemctl", "daemon-reload")
			_ = dnsSetupCommand(context.Background(), "systemctl", "restart", "warp-svc.service")
		}
	}()
	if e = dnsSetupCommand(ctx, "systemctl", "restart", "warp-svc.service"); e != nil {
		return e
	}
	pid, e := (SystemRunner{}).Run(ctx, []string{"systemctl", "show", "warp-svc.service", "-p", "MainPID", "--value"}, "")
	if e != nil || !warpProcessDNSIsolated(strings.TrimSpace(pid)) {
		return errors.New("WARP DNS 挂载隔离未通过，未切换宿主机 DNS")
	}
	return nil
}

func warpProcessDNSIsolated(pid string) bool {
	if pid == "" || pid == "0" || strings.IndexFunc(pid, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return false
	}
	host, e1 := os.Stat("/etc/resolv.conf")
	private, e2 := os.Stat("/proc/" + pid + "/root/etc/resolv.conf")
	return e1 == nil && e2 == nil && !os.SameFile(host, private)
}
