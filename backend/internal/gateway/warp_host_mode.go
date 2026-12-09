package gateway

import (
	"context"
	"errors"
	"strings"
	"time"
)

const warpHostTable = "foxray_warp_host"
const warpHostRules = `table ip foxray_warp_host {
 chain output {
  type route hook output priority -125; policy accept;
  meta mark != 0 return
  socket mark != 0 return
  ct direction reply return
  fib daddr type { local, broadcast, multicast } return
  ip daddr { 0.0.0.0/8, 10.0.0.0/8, 100.64.0.0/10, 127.0.0.0/8, 169.254.0.0/16, 172.16.0.0/12, 192.168.0.0/16, 198.18.0.0/15, 224.0.0.0/3 } return
  tcp sport { 22, 18880, 18443, 18444 } return
  tcp dport { 80, 443 } meta mark set 0x40000000
  udp dport 443 meta mark set 0x40000000
 }
 chain dns_output {
  type nat hook output priority -100; policy accept;
  meta mark != 0 return
  socket mark != 0 return
  oifname "CloudflareWARP" return
  meta l4proto { tcp, udp } th dport 53 redirect to :1054
 }
 chain postrouting {
  type nat hook postrouting priority srcnat; policy accept;
  oifname "CloudflareWARP" meta mark 0x40000000 masquerade
 }
}
`

func (a *App) warpHostTableExists() (bool, error) {
	rows, err := a.command(4, "", "nft", "list", "tables")
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(rows, "\n") {
		if strings.TrimSpace(line) == "table ip "+warpHostTable {
			return true, nil
		}
	}
	return false, nil
}

func (n *Network) planWarpHost(p *NetworkPlan, data M) error {
	a := n.app
	op := str(data["operation"])
	if op != "enable" && op != "disable" && op != "replace" {
		return errors.New("WARP 接管操作无效")
	}
	enable := op != "disable"
	upgrade := op == "replace"
	priority := []string{"pref", "16077", "fwmark", "0x40000000/0xffffffff", "lookup", "65743"}
	command := func(op string) Step { return Step{Args: append([]string{"ip", "-4", "rule", op}, priority...)} }
	add := Step{Args: []string{"nft", "-f", "-"}, Input: warpHostRules}
	remove := Step{Args: []string{"nft", "delete", "table", "ip", warpHostTable}}
	check := func() error {
		present, err := a.warpHostTableExists()
		if err != nil {
			return err
		}
		if present != (upgrade || !enable) {
			return errors.New("WARP 接管状态已变化，请重新预览")
		}
		raw, err := a.command(4, "", "ip", "-4", "rule", "show", "pref", "16077")
		if err != nil {
			return err
		}
		expected := "16077: from all fwmark 0x40000000 lookup 65743"
		if enable && !upgrade && strings.TrimSpace(raw) != "" || (upgrade || !enable) && strings.Join(strings.Fields(raw), " ") != expected {
			return errors.New("WARP 接管策略优先级冲突或规则已变化")
		}
		if !enable {
			return nil
		}
		a.mu.RLock()
		applied := a.applied
		a.mu.RUnlock()
		if applied {
			return errors.New("请先关闭 Xray 代理并保存，再启用仅 WARP 接管")
		}
		if !a.moduleEnabled("warp") || !yes(a.warp()["connected"]) {
			return errors.New("请先连接 WARP 隧道")
		}
		table, err := a.command(4, "", "ip", "-4", "route", "show", "table", "65743", "default")
		if err != nil || !strings.Contains(table, "via 10.254.253.2 dev CloudflareWARP") {
			return errors.New("WARP 专用路由不可用")
		}
		rules := warpHostRules
		if upgrade {
			rules = "delete table ip " + warpHostTable + "\n" + rules
		}
		_, err = a.command(5, rules, "nft", "-c", "-f", "-")
		return err
	}
	if err := check(); err != nil {
		return err
	}
	p.precondition = check
	p.Warnings = []string{"仅接管本机公网 IPv4 网页流量；内网、SSH、LAN 转发、IPv6 保留原路由；公网 DNS 走 WARP，内网 DNS 保留原解析器。应用后请在 120 秒内验证并确认；重启主机后需重新启用。"}
	if enable {
		p.Summary = "启用仅 WARP 接管主机"
		p.applyFiles = a.warpHostDNS.start
		p.steps = []Step{command("add"), add}
		p.undo = []Step{command("del"), remove}
		if upgrade {
			old, err := a.command(4, "", "nft", "list", "table", "ip", warpHostTable)
			if err != nil {
				return err
			}
			prefix := "delete table ip " + warpHostTable + "\n"
			p.steps = []Step{{Args: add.Args, Input: prefix + warpHostRules}}
			p.undo = []Step{{Args: add.Args, Input: prefix + old + "\n"}}
		}
		p.postcondition = func() error {
			out, err := a.command(4, "", "ip", "-4", "route", "get", "1.1.1.1", "mark", "0x40000000")
			if err != nil || !strings.Contains(out, "dev CloudflareWARP") {
				return errors.New("WARP 接管路由核验失败，已触发回退")
			}
			ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
			defer cancel()
			if _, err := measureDiagnosticDNS(ctx, "127.0.0.1", 1054, "www.cloudflare.com", false); err != nil {
				return errors.New("WARP 公网 DNS 验证失败，已触发回退")
			}
			return nil
		}
	} else {
		p.Summary = "关闭仅 WARP 接管主机"
		p.steps = []Step{remove, command("del")}
		old, err := a.command(4, "", "nft", "list", "table", "ip", warpHostTable)
		if err != nil {
			return err
		}
		p.applyFiles = a.warpHostDNS.start
		p.undo = []Step{{Args: add.Args, Input: old + "\n"}, command("add")}
	}
	return nil
}
