package gateway

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Wants starts a missing resolver without tying its lifetime to the UI.
// ConnectDNSWorker remains the readiness barrier (including protocol version).
const dnsNetworkOrder = "# FoXray managed DNS network v1\n[Unit]\nWants=network-online.target\nAfter=network-online.target\n"
const dnsManagerOrder = "# FoXray managed DNS startup v1\n[Unit]\nWants=foxray-dns.service\nAfter=foxray-dns.service\n"

// Previous web updaters invoke the candidate's lifecycle installer before
// switching binaries. Never migrate an embedded resolver via that path.
func installExistingDNSOrder(base string) error {
	if base != "/opt/foxray" {
		return nil
	}
	if _, err := os.Lstat(filepath.Join(base, "private", "dns-worker.enabled")); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	return DNSWorkerUnit(base, "install")
}

func verifyDNSOrder() error {
	for _, link := range [][2]string{{"foxray.service", "foxray-dns.service"}, {"foxray-dns.service", "network-online.target"}} {
		out, err := adminRun([]string{"systemctl", "show", link[0], "-p", "Wants", "-p", "After"}, "")
		if err != nil {
			return fmt.Errorf("无法检查 %s 的 DNS 启动依赖: %w", link[0], err)
		}
		for _, key := range []string{"Wants", "After"} {
			found := false
			for line := range strings.Lines(out) {
				if value, ok := strings.CutPrefix(line, key+"="); ok && slices.Contains(strings.Fields(value), link[1]) {
					found = true
				}
			}
			if !found {
				return fmt.Errorf("%s 缺少 %s=%s", link[0], key, link[1])
			}
		}
	}
	return nil
}

func manageDNSUnits(root, flag, op string) error {
	if op != "install" && op != "remove" && op != "check" {
		return errors.New("DNS 单元操作无效")
	}
	files := []struct {
		path, body string
		mode       os.FileMode
	}{
		{filepath.Join(root, "foxray-dns.service"), dnsUnitText, 0644},
		{filepath.Join(root, "foxray-dns.service.d/50-foxray-dns-network.conf"), dnsNetworkOrder, 0644},
		{filepath.Join(root, "foxray.service.d/50-foxray-dns.conf"), dnsManagerOrder, 0644},
		{flag, "1\n", 0600},
	}
	// Validate the complete set before changing anything. Never adopt a
	// foreign file, follow a drop-in symlink, or remove a local override.
	var missing []int
	for i, f := range files {
		dir := filepath.Dir(f.path)
		if info, err := os.Lstat(dir); err == nil {
			if !info.IsDir() || info.Mode().Perm()&0022 != 0 {
				return fmt.Errorf("DNS 单元目录无效: %s", dir)
			}
		} else if !os.IsNotExist(err) {
			return err
		}
		info, err := os.Lstat(f.path)
		if os.IsNotExist(err) {
			missing = append(missing, i)
			continue
		}
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || info.Size() > int64(len(f.body)) || (f.path == flag && !securePlan(info)) {
			return fmt.Errorf("DNS 单元文件或权限异常: %s", f.path)
		}
		raw, err := os.ReadFile(f.path)
		if err != nil || string(raw) != f.body && !(f.path == flag && string(raw) == "1") {
			return fmt.Errorf("已有非受管 DNS 配置，未覆盖: %s", f.path)
		}
	}
	if op == "check" {
		return nil
	}
	if op == "remove" {
		for i := len(files) - 1; i >= 0; i-- {
			if err := os.Remove(files[i].path); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
		return nil
	}
	var created []string
	for _, i := range missing {
		f := files[i]
		err := os.MkdirAll(filepath.Dir(f.path), 0755)
		if err == nil {
			err = atomicFile(f.path, []byte(f.body), f.mode)
		}
		if err != nil {
			for _, path := range created {
				err = errors.Join(err, os.Remove(path))
			}
			return err
		}
		created = append(created, f.path)
	}
	return nil
}
