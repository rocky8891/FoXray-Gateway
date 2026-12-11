package gateway

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Only the system configuration and ordinary files directly in its include
// directory are eligible for editing. Never follow a configuration symlink.
func dnsmasqManagedPath(path string) bool {
	if path != filepath.Clean(path) || (path != "/etc/dnsmasq.conf" && filepath.Dir(path) != "/etc/dnsmasq.d") {
		return false
	}
	resolved, err := filepath.EvalSymlinks(path)
	info, statErr := os.Lstat(path)
	return err == nil && statErr == nil && resolved == path && info.Mode().IsRegular()
}

func readDNSConfig(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 32<<20 {
		return nil, errors.New("DNS 配置不是普通文件或超过读取上限")
	}
	return os.ReadFile(path)
}

// Follow only includes the editor can safely understand; report other includes
// instead of labelling a partial inventory complete.
func dnsmasqConfigFiles() ([]string, []string) {
	files, issues := []string{}, []string{}
	seen := map[string]bool{}
	var walk func(string)
	walk = func(path string) {
		if seen[path] {
			return
		}
		seen[path] = true
		if len(seen) > 256 {
			issues = append(issues, "配置文件数量超过 256，清单不完整")
			return
		}
		if !dnsmasqManagedPath(path) {
			issues = append(issues, "存在受保护或非标准 include，保持只读")
			return
		}
		raw, err := readDNSConfig(path)
		if err != nil {
			issues = append(issues, "无法读取 "+path)
			return
		}
		files = append(files, path)
		for _, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
			if value, ok := strings.CutPrefix(line, "conf-file="); ok {
				if value != "" {
					walk(strings.TrimSpace(value))
				}
				continue
			}
			value, ok := strings.CutPrefix(line, "conf-dir=")
			if !ok {
				continue
			}
			parts := strings.Split(value, ",")
			if parts[0] != "/etc/dnsmasq.d" {
				issues = append(issues, "非标准 conf-dir 未展开")
				continue
			}
			entries, err := os.ReadDir(parts[0])
			if err != nil {
				issues = append(issues, "无法读取 dnsmasq 配置目录")
				continue
			}
			for _, entry := range entries {
				name := entry.Name()
				accept := !entry.IsDir() && !strings.HasPrefix(name, ".") && !strings.HasSuffix(name, "~")
				for _, suffix := range parts[1:] {
					if strings.HasPrefix(suffix, "*") {
						accept = accept && strings.HasSuffix(name, strings.TrimPrefix(suffix, "*"))
					} else if suffix != "" && strings.HasSuffix(name, suffix) {
						accept = false
					}
				}
				if accept {
					walk(filepath.Join(parts[0], name))
				}
			}
		}
	}
	if _, err := os.Stat("/etc/dnsmasq.conf"); err == nil {
		walk("/etc/dnsmasq.conf")
	}
	sort.Strings(files)
	return files, uniq(issues)
}

type dnsmasqServerLine struct {
	Prefix, Upstream string
	Domains          []string
}

func parseDNSMasqServer(line string) (dnsmasqServerLine, bool) {
	value, ok := strings.CutPrefix(strings.TrimSpace(line), "server=")
	if !ok {
		return dnsmasqServerLine{}, false
	}
	row := dnsmasqServerLine{}
	if strings.HasPrefix(value, "/") {
		end := strings.LastIndex(value, "/")
		if end < 1 {
			return row, false
		}
		row.Prefix = value[:end+1]
		row.Domains = strings.Split(strings.Trim(row.Prefix, "/"), "/")
		value = value[end+1:]
	}
	row.Upstream = strings.TrimSpace(value)
	return row, true
}

func dnsmasqUpstreamValid(value string) bool {
	parts := strings.Split(value, "#")
	if len(parts) > 2 {
		return false
	}
	ip := net.ParseIP(parts[0])
	if ip == nil || ip.IsUnspecified() || ip.IsMulticast() {
		return false
	}
	if len(parts) == 2 {
		p, e := strconv.Atoi(parts[1])
		if e != nil || p < 1 || p > 65535 {
			return false
		}
	}
	return true
}

func dnsmasqGroups(path string, raw []byte) []M {
	groups := map[string]M{}
	for _, line := range strings.Split(string(raw), "\n") {
		row, ok := parseDNSMasqServer(line)
		if !ok {
			continue
		}
		// Plain IP[#port] only. Interface/source selectors and local-only directives
		// remain read-only; no loss of those semantics on save.
		key := row.Upstream
		group := groups[key]
		if group == nil {
			group = M{"id": fingerprint([]string{path, key}), "source": path, "upstream": key, "domain_count": 0, "default_count": 0, "samples": []string{}, "editable": dnsmasqUpstreamValid(key) && !(path == managedDNSMasqFile && key == "127.0.0.1#1057")}
			groups[key] = group
		}
		group["domain_count"] = group["domain_count"].(int) + len(row.Domains)
		if len(row.Domains) == 0 {
			group["default_count"] = group["default_count"].(int) + 1
		}
		samples := group["samples"].([]string)
		for _, domain := range row.Domains {
			if len(samples) < 5 {
				samples = append(samples, domain)
			}
		}
		group["samples"] = samples
	}
	keys := []string{}
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := []M{}
	for _, key := range keys {
		out = append(out, groups[key])
	}
	return out
}

func replaceDNSMasqUpstream(raw []byte, old, fresh string) ([]byte, int) {
	lines := strings.Split(string(raw), "\n")
	count := 0
	for i, line := range lines {
		row, ok := parseDNSMasqServer(line)
		if !ok || row.Upstream != old {
			continue
		}
		indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		lines[i] = indent + "server=" + row.Prefix + fresh
		count++
	}
	return []byte(strings.Join(lines, "\n")), count
}

func (n *Network) DNSUpstreams() M {
	files, issues := dnsmasqConfigFiles()
	groups := []M{}
	for _, path := range files {
		raw, e := readDNSConfig(path)
		if e != nil {
			issues = append(issues, "读取配置失败")
			continue
		}
		for _, group := range dnsmasqGroups(path, raw) {
			group["editable"] = yes(group["editable"]) && len(issues) == 0
			groups = append(groups, group)
		}
	}
	if len(issues) > 0 {
		for _, group := range groups {
			group["editable"] = false
		}
	}
	active, _ := n.app.command(3, "", "systemctl", "is-active", "dnsmasq")
	enabled, _ := n.app.command(3, "", "systemctl", "is-enabled", "dnsmasq")
	n.app.mu.RLock()
	config := clone(n.app.cfg)
	n.app.mu.RUnlock()
	direct, _ := directDNSServers(config)
	proxy, _ := resolverServers(config, "dns_proxy_servers", defaultProxyDNSServers())
	systemPolicy := M{"ready": false}
	if n.app.systemDNS != nil {
		systemPolicy = n.app.systemDNS.status()
	}
	policyMode := "direct"
	warp, routeErr := n.app.warpHostTableExists()
	if routeErr != nil {
		policyMode = "unknown"
	} else if warp {
		policyMode = "warp"
	} else {
		n.app.mu.RLock()
		if n.app.applied && (yes(config["capture_host"]) || yes(config["capture_lan"])) && yes(config["lan_dns_intercept"]) {
			policyMode = "xray"
		}
		n.app.mu.RUnlock()
	}
	systemPolicy["mode"] = policyMode
	systemPolicy["listener"] = "127.0.0.1:1057"
	return M{"managed_forwarder": managedDNSMasq(), "system_policy": systemPolicy, "groups": groups, "issues": uniq(issues), "complete": len(issues) == 0, "dnsmasq_active": strings.TrimSpace(active) == "active", "dnsmasq_enabled": strings.TrimSpace(enabled) == "enabled", "direct": direct, "proxy": proxy, "updated": now()}
}

func (n *Network) planDNSMasq(p *NetworkPlan, item M) error {
	files, issues := dnsmasqConfigFiles()
	if len(issues) > 0 {
		return errors.New("配置 include 未完整识别，保持只读")
	}
	target, upstream := "", ""
	var old []byte
	for _, path := range files {
		raw, e := readDNSConfig(path)
		if e != nil {
			return e
		}
		for _, group := range dnsmasqGroups(path, raw) {
			if group["id"] == str(item["id"]) && yes(group["editable"]) {
				target = path
				upstream = str(group["upstream"])
				old = raw
			}
		}
	}
	fresh := strings.TrimSpace(str(item["upstream"]))
	if target == "" || !dnsmasqUpstreamValid(fresh) {
		return errors.New("请选择可编辑的上游并填写 IP 或 IP#端口")
	}
	payload, count := replaceDNSMasqUpstream(old, upstream, fresh)
	if count == 0 || upstream == fresh {
		return errors.New("没有上游变更")
	}
	// Validate the complete, unchanged configuration before proposing a rewrite.
	if _, e := n.app.command(8, "", "dnsmasq", "--test"); e != nil {
		return errors.New("现有 dnsmasq 配置校验失败，请先修复")
	}
	active, _ := n.app.command(3, "", "systemctl", "is-active", "dnsmasq")
	running := strings.TrimSpace(active) == "active"
	backup := filepath.Join(n.app.base, "private", "dns-backups", p.ID+".conf")
	if e := os.MkdirAll(filepath.Dir(backup), 0700); e != nil {
		return e
	}
	if e := atomicFile(backup, old, 0600); e != nil {
		return e
	}
	info, e := os.Stat(target)
	if e != nil {
		return e
	}
	fileMode := info.Mode().Perm()
	p.restoreFile = &FileRestore{Mode: uint32(fileMode), Target: target, Backup: backup, Existed: true, OldHash: fingerprint(string(old)), ExpectedHash: fingerprint(string(payload))}
	revision := fingerprint(files)
	hashes := map[string]string{}
	for _, path := range files {
		raw, _ := readDNSConfig(path)
		hashes[path] = fingerprint(string(raw))
	}
	p.precondition = func() error {
		current, issues := dnsmasqConfigFiles()
		if len(issues) > 0 || fingerprint(current) != revision {
			return errors.New("DNS 配置来源已变化，请重新预览")
		}
		for _, path := range current {
			raw, e := readDNSConfig(path)
			if e != nil || fingerprint(string(raw)) != hashes[path] {
				return errors.New("DNS 配置已变化，请重新预览")
			}
		}
		state, _ := n.app.command(3, "", "systemctl", "is-active", "dnsmasq")
		if (strings.TrimSpace(state) == "active") != running {
			return errors.New("dnsmasq 运行状态已变化，请重新预览")
		}
		return nil
	}
	p.applyFiles = func() error {
		if !dnsmasqManagedPath(target) {
			return errors.New("DNS 文件路径已变化")
		}
		return atomicFile(target, payload, fileMode)
	}
	p.steps = []Step{{Args: []string{"dnsmasq", "--test"}}}
	if running {
		p.steps = append(p.steps, Step{Args: []string{"systemctl", "restart", "dnsmasq"}})
		p.afterRestore = []Step{{Args: []string{"systemctl", "restart", "dnsmasq"}}}
	}
	p.Summary = fmt.Sprintf("dnsmasq 上游 %s → %s（%d 条转发项）", upstream, fresh, count)
	p.Preview = []string{target, p.Summary, "保留所有域名条件及其他配置"}
	p.Warnings = append(p.Warnings, "仅替换所选来源中使用此上游的 server 项；120 秒内确认，否则恢复原文件。若服务正在运行，将重启 dnsmasq。")
	return nil
}

func (a *App) testDNSUpstream(ctx context.Context, d M) (M, error) {
	mode, domain, server := str(d["mode"]), str(d["domain"]), str(d["server"])
	port := int(num(d["port"]))
	if port == 0 {
		port = 53
	}
	if port < 1 || port > 65535 {
		return nil, errors.New("DNS 端口无效")
	}
	if !safeHostname(domain) {
		return nil, errors.New("请填写有效查询域名")
	}
	ip := net.ParseIP(server)
	if ip == nil || ip.IsUnspecified() || ip.IsMulticast() {
		return nil, errors.New("请填写有效 DNS IP")
	}
	if mode == "policy" || mode == "policy-lan" {
		resolver := a.lanDNS
		active, e := a.warpHostTableExists()
		if e != nil {
			return nil, errors.New("无法确认 DNS 接管状态")
		}
		if active {
			resolver = a.warpHostDNS
			if mode == "policy-lan" {
				lanMode, e := a.activeWarpLANDNSMode()
				if e != nil || lanMode == "client" || lanMode == "" {
					return nil, errors.New("LAN DNS 未被 WARP 接管")
				}
				resolver = newLANResolver(a)
				resolver.warpHost = true
				resolver.warpLANMode = lanMode
			}
		} else {
			a.mu.RLock()
			enabled := a.applied && yes(a.cfg["lan_dns_intercept"])
			scope := yes(a.cfg["capture_host"])
			if mode == "policy-lan" {
				scope = yes(a.cfg["capture_lan"])
			}
			a.mu.RUnlock()
			if !enabled || !scope {
				return nil, errors.New("所选范围未开启智能 DNS 接管")
			}
		}
		result, err := a.measureResolverDNS(ctx, ip.String(), port, domain, d["transport"] == "tcp", resolver)
		result["path"] = "当前 DNS 接管规则模拟（实际查询上游）"
		result["tested_at"] = now()
		result["ok"] = err == nil
		if err != nil {
			result["error"] = "规则查询失败或未获得 A 记录"
		}
		return result, nil
	}
	dialer := &net.Dialer{}
	label := "系统当前路径（可能被接管）"
	switch mode {
	case "system":
	case "direct":
		dialer = directDialer()
		label = "绑定物理出口直连"
	case "vpn":
		dialer = originalDNSDialer()
		label = "系统路由，绕过代理接管"
	case "warp":
		dialer = warpDialer()
		label = "经 WARP"
	default:
		return nil, errors.New("DNS 测试路径无效")
	}
	result, err := measureDiagnosticDNSUsing(ctx, ip.String(), port, domain, d["transport"] == "tcp", func(ctx context.Context, network string) (net.Conn, error) {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), strconv.Itoa(port)))
		if err == nil {
			if trace, ok := ctx.Value(dnsDiagnosticTraceKey{}).(*dnsDiagnosticTrace); ok {
				a.registerDNSProbe(network, conn.LocalAddr().String(), domain, trace)
				if a.routes != nil {
					a.routes.expectProbe(network, conn.LocalAddr().String(), net.JoinHostPort(ip.String(), strconv.Itoa(port)))
				}
			}
		}
		return conn, err
	})
	result["path"] = label
	result["tested_at"] = now()
	result["ok"] = err == nil
	if err != nil {
		result["error"] = "DNS 查询失败或未获得 A 记录"
	}
	// Failed probes are results, not changes to the saved configuration.
	return result, nil
}
