package gateway

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func engineUsesCaptureTUN(engine M) bool {
	for _, value := range arr(engine["inbounds"]) {
		in := obj(value)
		if in["protocol"] == "tun" && obj(in["settings"])["name"] == "vpm-tun" {
			return true
		}
	}
	return false
}

func configureCaptureTUN(ctx context.Context, runner Runner, engine M) error {
	if !engineUsesCaptureTUN(engine) {
		return nil
	}
	run := func(args ...string) (string, error) { return runner.Run(ctx, args, "") }
	const key = "net.ipv4.conf.vpm-tun.rp_filter"
	var identity string
	for i := 0; i < 30; i++ {
		value, err := run("cat", "/sys/class/net/vpm-tun/ifindex")
		if err == nil && strings.TrimSpace(value) != "" {
			identity = strings.TrimSpace(value)
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	if identity == "" {
		return errors.New("核心 TUN 接口未就绪")
	}
	old, err := run("sysctl", "-n", key)
	if err != nil {
		return errors.New("无法读取 TUN 反向路径校验")
	}
	if strings.TrimSpace(old) != "2" {
		if _, err = run("sysctl", "-qw", key+"=2"); err != nil {
			return errors.New("无法设置 TUN 宽松反向路径校验")
		}
	}
	value, err := run("sysctl", "-n", key)
	current, idErr := run("cat", "/sys/class/net/vpm-tun/ifindex")
	if err != nil || strings.TrimSpace(value) != "2" || idErr != nil || strings.TrimSpace(current) != identity {
		// Restore only the same interface, never a replacement with the same name.
		if idErr == nil && strings.TrimSpace(current) == identity && strings.TrimSpace(old) != "2" {
			_, _ = run("sysctl", "-qw", key+"="+strings.TrimSpace(old))
		}
		return errors.New("TUN 参数读回失败或接口在校验期间重建")
	}
	return nil
}
func (a *App) ensureCaptureTUN(engine M) error {
	ctx, cancel := context.WithTimeout(a.ctx, 8*time.Second)
	defer cancel()
	return configureCaptureTUN(ctx, a.runner, engine)
}
func (a *App) verifyStartedCaptureTUN(engine M) error {
	if err := a.ensureCaptureTUN(engine); err != nil {
		return err
	}
	if !a.readonly {
		pid, err := a.command(3, "", "systemctl", "show", "foxray-engine", "-p", "MainPID", "--value")
		if err != nil {
			return err
		}
		if err = a.verifyCaptureCore(strings.TrimSpace(pid)); err != nil {
			return err
		}
		a.mu.Lock()
		a.verifiedCorePID = strings.TrimSpace(pid)
		a.mu.Unlock()
	}
	return nil
}

func SetupCaptureTUN(base string, install bool) error {
	if os.Geteuid() != 0 {
		return errors.New("TUN 维护仅允许 root")
	}
	engine := M{}
	if err := readJSON(filepath.Join(base, "engine.json"), &engine); err != nil && !(install && os.IsNotExist(err)) {
		return errors.New("无法读取核心配置")
	}
	if install {
		executable, err := os.Executable()
		if err != nil {
			return err
		}
		executable, err = filepath.EvalSymlinks(executable)
		if err != nil {
			return err
		}
		dir := "/etc/systemd/system/foxray-engine.service.d"
		if err = os.MkdirAll(dir, 0755); err != nil {
			return err
		}
		if _, err = ensureTimeSyncDropIn("foxray-engine.service"); err != nil {
			return err
		}
		// Order only already scheduled jobs. Do not pull in a disabled core.
		managerDir := "/etc/systemd/system/foxray.service.d"
		if err = installExistingDNSOrder(base); err != nil {
			return err
		}
		if err = os.MkdirAll(managerDir, 0755); err != nil {
			return err
		}
		if err = atomicFile(filepath.Join(managerDir, "foxray-capture-order.conf"), []byte("[Unit]\nAfter=foxray-engine.service\n"), 0644); err != nil {
			return err
		}
		// '+' runs only this parameter helper as root, preserving the core's User.
		body := fmt.Sprintf("[Service]\nExecStartPost=+%s --base %s --setup-capture-tun\n", systemdQuote(executable), systemdQuote(base))
		if err = atomicFile(filepath.Join(dir, "foxray-capture-tun.conf"), []byte(body), 0644); err != nil {
			return err
		}
		if err = atomicFile("/etc/sysctl.d/99-foxray-capture-tun.conf", []byte("# FoXray: only the dynamically created capture TUN.\n-net/ipv4/conf/vpm-tun/rp_filter = 2\n"), 0644); err != nil {
			return err
		}
		if _, err = adminRun([]string{"systemctl", "daemon-reload"}, ""); err != nil {
			return err
		}
		// On first install the core has not created its TUN yet. ExecStartPost
		// performs the mandatory write and readback after creation.
		if _, err := os.Stat("/sys/class/net/vpm-tun"); os.IsNotExist(err) {
			return nil
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	return configureCaptureTUN(ctx, SystemRunner{}, engine)
}
func systemdQuote(s string) string {
	return "\"" + strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "%", "%%").Replace(s) + "\""
}
