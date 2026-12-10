package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type dnsSetupFile struct {
	Path   string `json:"path"`
	Link   string `json:"link,omitempty"`
	Data   []byte `json:"data,omitempty"`
	Mode   uint32 `json:"mode"`
	Exists bool   `json:"exists"`
}

func snapshotDNSSetupFile(path string) (dnsSetupFile, error) {
	row := dnsSetupFile{Path: path}
	info, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return row, nil
	}
	if e != nil {
		return row, e
	}
	row.Exists = true
	row.Mode = uint32(info.Mode().Perm())
	if info.Mode()&os.ModeSymlink != 0 {
		if path != "/etc/resolv.conf" {
			return row, errors.New("DNS 配置存在非标准符号链接，未修改")
		}
		row.Link, e = os.Readlink(path)
		return row, e
	}
	if !info.Mode().IsRegular() {
		return row, errors.New("DNS 配置不是普通文件")
	}
	row.Data, e = os.ReadFile(path)
	return row, e
}
func restoreDNSSetupFile(row dnsSetupFile) error {
	if row.Link != "" {
		temp := row.Path + ".foxray-restore"
		if _, e := os.Lstat(temp); !os.IsNotExist(e) {
			return errors.New("DNS 恢复临时路径已存在")
		}
		if e := os.Symlink(row.Link, temp); e != nil {
			return e
		}
		return os.Rename(temp, row.Path)
	}
	if !row.Exists {
		e := os.Remove(row.Path)
		if os.IsNotExist(e) {
			return nil
		}
		return e
	}
	return atomicFile(row.Path, row.Data, os.FileMode(row.Mode))
}
func dnsSetupCommand(ctx context.Context, args ...string) error {
	child, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if _, e := (SystemRunner{}).Run(child, args, ""); e != nil {
		return fmt.Errorf("DNS 设置步骤失败：%s %s", args[0], strings.Join(args[1:], " "))
	}
	return nil
}
func dnsSetupActive(ctx context.Context, args ...string) bool {
	_, e := (SystemRunner{}).Run(ctx, args, "")
	return e == nil
}

// SetupDNSMasq is an explicit installer operation, never an automatic boot-time
// package installation. Existing running resolvers and their domain lists stay
// in place; a new managed installation uses only the local policy adapter.
func SetupDNSMasq(base string) (result M, err error) {
	if os.Geteuid() != 0 {
		return nil, errors.New("配置 dnsmasq 需要 root")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	_, lookupErr := exec.LookPath("dnsmasq")
	fresh := lookupErr != nil || os.Getenv("FOXRAY_DNS_NEW_INSTALL") == "1"
	if lookupErr != nil {
		args := []string{"dnf", "install", "-y", "dnsmasq"}
		if _, e := exec.LookPath("dnf"); e != nil {
			args = []string{"apt-get", "install", "-y", "dnsmasq"}
		}
		if _, e := (SystemRunner{}).Run(ctx, args, ""); e != nil {
			return nil, errors.New("自动安装 dnsmasq 失败")
		}
	}
	if e := ensureWarpDNSProtection(ctx); e != nil {
		return nil, e
	}
	active := dnsSetupActive(ctx, "systemctl", "is-active", "--quiet", "dnsmasq")
	enabled := dnsSetupActive(ctx, "systemctl", "is-enabled", "--quiet", "dnsmasq")
	if active && !managedDNSMasq() && !fresh {
		if e := dnsSetupCommand(ctx, "systemctl", "enable", "--now", "dnsmasq"); e != nil {
			return nil, e
		}
		if _, e := installDNSMasqCaptureExemptions(ctx); e != nil {
			return nil, e
		}
		return M{"ok": true, "managed": false, "existing_preserved": true, "autostart": true, "note": "已保留现有运行中的 dnsmasq 与域名转发清单"}, nil
	}
	if active && managedDNSMasq() {
		resolver, _ := os.ReadFile("/etc/resolv.conf")
		servers := parseResolver(string(resolver))["servers"].([]string)
		if len(servers) == 1 && servers[0] == "127.0.0.1" {
			if e := dnsSetupCommand(ctx, "systemctl", "enable", "--now", "dnsmasq"); e != nil {
				return nil, e
			}
			if e := verifyLocalDNS(ctx, 53); e != nil {
				return nil, e
			}
			return M{"ok": true, "managed": true, "already_configured": true, "autostart": true}, nil
		}
	}
	if !managedDNSMasq() {
		files, issues := dnsmasqConfigFiles()
		if len(issues) > 0 {
			return nil, errors.New("dnsmasq include 未完整识别，未自动接管")
		}
		for _, path := range files {
			raw, e := readDNSConfig(path)
			if e != nil {
				return nil, e
			}
			if len(dnsmasqGroups(path, raw)) > 0 {
				return nil, errors.New("存在未启用的自定义 DNS 转发规则，未自动覆盖")
			}
		}
	}
	// A real, validated DNS response is required before changing system DNS.
	var policyErr error
	for attempt := 0; attempt < 3; attempt++ {
		policyErr = verifyLocalDNS(ctx, systemDNSPort)
		if policyErr == nil {
			break
		}
		if ctx.Err() != nil {
			break
		}
		time.Sleep(time.Second)
	}
	if policyErr != nil {
		return nil, policyErr
	}
	paths := []string{"/etc/dnsmasq.conf", managedDNSMasqFile, "/etc/NetworkManager/conf.d/90-foxray-local-dns.conf", "/etc/resolv.conf"}
	snapshots := []dnsSetupFile{}
	for _, path := range paths {
		row, e := snapshotDNSSetupFile(path)
		if e != nil {
			return nil, e
		}
		snapshots = append(snapshots, row)
	}
	backup := filepath.Join(base, "private", "dns-bootstrap", time.Now().UTC().Format("20060102T150405.000000000")+".json")
	if e := os.MkdirAll(filepath.Dir(backup), 0700); e != nil {
		return nil, e
	}
	if e := writeJSON(backup, M{"files": snapshots, "active": active, "enabled": enabled}); e != nil {
		return nil, e
	}
	addedRules := []Step{}
	defer func() {
		if err == nil {
			return
		}
		rollbackCtx, rollbackCancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer rollbackCancel()
		for _, step := range addedRules {
			_, _ = (SystemRunner{}).Run(rollbackCtx, step.Args, "")
		}
		for i := len(snapshots) - 1; i >= 0; i-- {
			_ = restoreDNSSetupFile(snapshots[i])
		}
		_ = dnsSetupCommand(rollbackCtx, "nmcli", "general", "reload", "conf")
		if active {
			_ = dnsSetupCommand(rollbackCtx, "systemctl", "restart", "dnsmasq")
		} else {
			_ = dnsSetupCommand(rollbackCtx, "systemctl", "stop", "dnsmasq")
		}
		if !enabled {
			_ = dnsSetupCommand(rollbackCtx, "systemctl", "disable", "dnsmasq")
		}
	}()
	if e := os.MkdirAll("/etc/dnsmasq.d", 0755); e != nil {
		return nil, e
	}
	main := string(snapshots[0].Data)
	if !strings.Contains(main, "conf-dir=/etc/dnsmasq.d") {
		main += "\nconf-dir=/etc/dnsmasq.d,.rpmnew,.rpmsave,.rpmorig\n"
	}
	if e := atomicFile("/etc/dnsmasq.conf", []byte(main), os.FileMode(firstNonzeroMode(snapshots[0].Mode))); e != nil {
		return nil, e
	}
	config := managedDNSMasqMarker + "\nno-resolv\nno-poll\nlisten-address=127.0.0.1\nbind-interfaces\ncache-size=1000\nserver=127.0.0.1#1057\n"
	if strings.Contains(main, "bind-interfaces") {
		config = strings.ReplaceAll(config, "bind-interfaces\n", "")
	}
	if e := atomicFile(managedDNSMasqFile, []byte(config), 0644); e != nil {
		return nil, e
	}
	if e := dnsSetupCommand(ctx, "dnsmasq", "--test"); e != nil {
		return nil, e
	}
	if e := dnsSetupCommand(ctx, "systemctl", "enable", "dnsmasq"); e != nil {
		return nil, e
	}
	if e := dnsSetupCommand(ctx, "systemctl", "restart", "dnsmasq"); e != nil {
		return nil, e
	}
	if e := verifyLocalDNS(ctx, 53); e != nil {
		return nil, e
	}
	addedRules, err = installDNSMasqCaptureExemptions(ctx)
	if err != nil {
		return nil, err
	}
	if _, e := exec.LookPath("nmcli"); e == nil {
		if e = os.MkdirAll(filepath.Dir(paths[2]), 0755); e != nil {
			return nil, e
		}
		if e = atomicFile(paths[2], []byte("# FoXray owns the host resolver; upstreams are managed in Proxy / DNS.\n[main]\ndns=none\nrc-manager=unmanaged\n"), 0644); e != nil {
			return nil, e
		}
		if e = dnsSetupCommand(ctx, "nmcli", "general", "reload", "conf"); e != nil {
			return nil, e
		}
	}
	oldResolver, _ := os.ReadFile("/etc/resolv.conf")
	resolver := replaceResolverServers(oldResolver, []string{"127.0.0.1"})
	if e := atomicFile("/etc/resolv.conf", resolver, 0644); e != nil {
		return nil, e
	}
	if e := verifyLocalDNS(ctx, 53); e != nil {
		return nil, e
	}
	return M{"ok": true, "managed": true, "resolver": "127.0.0.1", "policy_port": systemDNSPort, "backup": backup, "autostart": true}, nil
}

func verifyLocalDNS(ctx context.Context, port int) error {
	_, e := measureDiagnosticDNSUsing(ctx, "127.0.0.1", port, "www.cloudflare.com", false, func(ctx context.Context, network string) (net.Conn, error) {
		return originalDNSDialer().DialContext(ctx, network, fmt.Sprintf("127.0.0.1:%d", port))
	})
	if e != nil {
		return fmt.Errorf("本地 DNS %d 未获得有效应答，保留原解析配置", port)
	}
	return nil
}

func firstNonzeroMode(mode uint32) uint32 {
	if mode == 0 {
		return 0644
	}
	return mode
}

func installDNSMasqCaptureExemptions(ctx context.Context) (addedRules []Step, err error) {
	defer func() {
		if err != nil {
			rollbackCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			for _, step := range addedRules {
				_, _ = (SystemRunner{}).Run(rollbackCtx, step.Args, "")
			}
		}
	}()
	for _, table := range []struct{ family, name string }{{"inet", "vpm"}, {"ip", warpHostTable}} {
		listArgs := []string{"nft", "-j", "list", "chain", table.family, table.name, "dns_output"}
		raw, e := (SystemRunner{}).Run(ctx, listArgs, "")
		if e != nil {
			continue
		}
		specs := []struct {
			comment string
			args    []string
		}{{"foxray-dnsmasq-local", []string{"ip", "daddr", "127.0.0.1", "return"}}}
		if uid := dnsmasqUID(); uid != "" {
			specs = append(specs, struct {
				comment string
				args    []string
			}{"foxray-dnsmasq-forward", []string{"meta", "skuid", uid, "return"}})
		}
		for _, spec := range specs {
			if strings.Contains(raw, spec.comment) {
				continue
			}
			args := append([]string{"nft", "insert", "rule", table.family, table.name, "dns_output"}, spec.args...)
			args = append(args, "comment", spec.comment)
			if e = dnsSetupCommand(ctx, args...); e != nil {
				return addedRules, e
			}
			updated, e := (SystemRunner{}).Run(ctx, listArgs, "")
			if e != nil {
				return addedRules, errors.New("无法记录 DNS 规则回退标识")
			}
			var rules struct {
				NFTables []M `json:"nftables"`
			}
			if json.Unmarshal([]byte(updated), &rules) != nil {
				return addedRules, errors.New("无法解析 DNS 接管规则")
			}
			recorded := false
			for _, v := range rules.NFTables {
				r := obj(v["rule"])
				if str(r["comment"]) == spec.comment {
					addedRules = append(addedRules, Step{Args: []string{"nft", "delete", "rule", table.family, table.name, "dns_output", "handle", fmt.Sprint(r["handle"])}})
					recorded = true
				}
			}
			if !recorded {
				return addedRules, errors.New("DNS 规则回退标识缺失")
			}
		}
	}
	return addedRules, nil
}
