package gateway

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
)

// This table only observes packets. It never changes marks, verdicts or routes.
const businessTable = "foxray_business_v1"
const businessOwner = "FoXray passive business monitor v1"
const businessTimeout = 600

type businessTarget struct{ module, namespace, device string }

func (t businessTarget) prefix() string { return "f" + fingerprint(t.module + "|" + t.device)[:12] }
func (t businessTarget) args(args ...string) []string {
	if t.namespace != "" {
		return append([]string{"ip", "netns", "exec", t.namespace}, args...)
	}
	return args
}

// Direction evidence is separate from byte counters: replies must not turn
// an incoming client into a tunnel egress. Never install a mark or verdict.
type tunnelHook struct{ role, hook, device string }

func (t businessTarget) hooks() []tunnelHook {
	switch t.module {
	case "wireguard":
		return []tunnelHook{
			{"ingress", "prerouting", "iifname"}, {"egress", "postrouting", "oifname"},
			{"forwarded", "forward", "iifname"}, {"input", "input", "iifname"},
		}
	case "warp":
		return []tunnelHook{{"local", "output", "oifname"}, {"forwarded", "forward", "oifname"}}
	}
	return nil
}

func tunnelRules(targets []businessTarget, existing map[string]bool) string {
	var s strings.Builder
	added := map[string]bool{}
	for _, t := range targets {
		for _, h := range t.hooks() {
			guard := ""
			if h.hook == "input" {
				// A redirect can reach INPUT even though the original service
				// was elsewhere. Check the original address separately as well.
				guard = "ct status & dnat == 0 "
			}
			for _, family := range []string{"ip", "ip6"} {
				addr, nf := "ipv4_addr", "ipv4"
				if family == "ip6" {
					addr, nf = "ipv6_addr", "ipv6"
				}
				for _, proto := range []string{"tcp", "udp"} {
					name := t.prefix() + "_" + family + "_" + proto + "_" + h.role
					if existing[name] {
						continue
					}
					if h.hook != "prerouting" && h.hook != "postrouting" && !added[h.hook] {
						fmt.Fprintf(&s, "add chain inet %s %s { type filter hook %s priority 150; policy accept; }\n", businessTable, h.hook, h.hook)
						added[h.hook] = true
					}
					fmt.Fprintf(&s, "add set inet %s %s { type %s . inet_service . %s . inet_service; flags dynamic,timeout; timeout 60s; size 4096; }\n", businessTable, name, addr, addr)
					fmt.Fprintf(&s, "add rule inet %s %s meta nfproto %s meta l4proto %s %s %q ct direction original %supdate @%s { ct original %s saddr . ct original proto-src . ct original %s daddr . ct original proto-dst }\n", businessTable, h.hook, nf, proto, h.device, t.device, guard, name, family, family)
				}
			}
		}
	}
	return s.String()
}

// Keep the postrouting observation optional and independent of the counters.
// Only tuples seen on this WireGuard interface in FORWARD are eligible.
func wireGuardExitRules(targets []businessTarget, existing map[string]bool) string {
	var s strings.Builder
	for _, t := range targets {
		if t.module != "wireguard" {
			continue
		}
		for _, proto := range []string{"tcp", "udp"} {
			prefix := t.prefix() + "_ip_" + proto
			name := prefix + "_lanexit"
			if existing[name] {
				continue
			}
			tuple := "ct original ip saddr . ct original proto-src . ct original ip daddr . ct original proto-dst"
			fmt.Fprintf(&s, "add set inet %s %s { type ipv4_addr . inet_service . ipv4_addr . inet_service . ifname; flags dynamic,timeout; timeout 60s; size 4096; }\n", businessTable, name)
			fmt.Fprintf(&s, "add rule inet %s postrouting meta nfproto ipv4 meta l4proto %s ct direction original ct status & dnat == 0 %s @%s_forwarded update @%s { %s . meta oifname }\n", businessTable, proto, tuple, prefix, name, tuple)
		}
	}
	return s.String()
}

func businessRules(targets []businessTarget, existing map[string]bool, create bool) string {
	var s strings.Builder
	if create {
		fmt.Fprintf(&s, "add table inet %s { comment %q; }\n", businessTable, businessOwner)
		for _, hook := range []string{"prerouting", "postrouting"} {
			fmt.Fprintf(&s, "add chain inet %s %s { type filter hook %s priority 150; policy accept; }\n", businessTable, hook, hook)
		}
	}
	for _, t := range targets {
		for _, family := range []string{"ip", "ip6"} {
			addressType, nfproto := "ipv4_addr", "ipv4"
			if family == "ip6" {
				addressType, nfproto = "ipv6_addr", "ipv6"
			}
			for _, proto := range []string{"tcp", "udp"} {
				for _, direction := range []string{"up", "down"} {
					name := t.prefix() + "_" + family + "_" + proto + "_" + direction
					if existing[name] {
						continue
					}
					fmt.Fprintf(&s, "add set inet %s %s { type %s . inet_service . %s . inet_service; flags dynamic,timeout; timeout 600s; size 4096; }\n", businessTable, name, addressType, addressType)
					hook, dev := "postrouting", "oifname"
					if direction == "down" {
						hook, dev = "prerouting", "iifname"
					}
					fmt.Fprintf(&s, "add rule inet %s %s meta nfproto %s meta l4proto %s %s %q update @%s { ct original %s saddr . ct original proto-src . ct original %s daddr . ct original proto-dst counter }\n", businessTable, hook, nfproto, proto, dev, t.device, name, family, family)
				}
			}
		}
	}
	return s.String()
}

func parseBusinessMeters(raw string, targets []businessTarget, stamp float64) ([]M, error) {
	var doc struct {
		NFTables []M `json:"nftables"`
	}
	if err := jsonDecode(raw, &doc); err != nil {
		return nil, err
	}
	return parseBusinessMeterItems(doc.NFTables, targets, stamp)
}
func parseBusinessMeterItems(items []M, targets []businessTarget, stamp float64) ([]M, error) {
	sets := map[string]struct {
		target           businessTarget
		proto, direction string
	}{}
	for _, t := range targets {
		for _, family := range []string{"ip", "ip6"} {
			for _, proto := range []string{"tcp", "udp"} {
				dirs := []string{"up", "down"}
				if t.module == "wireguard" && family == "ip" {
					dirs = append(dirs, "lanexit")
				}
				for _, h := range t.hooks() {
					dirs = append(dirs, h.role)
				}
				for _, dir := range dirs {
					sets[t.prefix()+"_"+family+"_"+proto+"_"+dir] = struct {
						target           businessTarget
						proto, direction string
					}{t, proto, dir}
				}
			}
		}
	}
	flows := map[string]M{}
	evidence := map[string][]string{}
	exits := map[string]string{}
	for _, item := range items {
		set := obj(item["set"])
		meta, ok := sets[str(set["name"])]
		if !ok {
			continue
		}
		for _, value := range arr(set["elem"]) {
			e := obj(obj(value)["elem"])
			tuple := arr(obj(e["val"])["concat"])
			exit := ""
			if meta.direction == "lanexit" {
				if len(tuple) != 5 || iface(str(tuple[4])) != nil {
					continue
				}
				exit = str(tuple[4])
				tuple = tuple[:4]
				if net.ParseIP(str(tuple[0])) == nil || net.ParseIP(str(tuple[2])) == nil {
					continue
				}
			}
			if len(tuple) != 4 || net.ParseIP(str(tuple[0])) == nil || net.ParseIP(str(tuple[2])) == nil {
				return nil, fmt.Errorf("业务连接计数元组无效，已停止展示错误数据")
			}
			port := func(v any) (string, bool) { n, err := integer(v, 0, 65535); return strconv.Itoa(n), err == nil }
			sp, a := port(tuple[1])
			dp, b := port(tuple[3])
			if (!a || !b) && exit != "" {
				continue
			}
			if !a || !b {
				return nil, fmt.Errorf("业务连接端口无效")
			}
			src, dst := net.JoinHostPort(str(tuple[0]), sp), net.JoinHostPort(str(tuple[2]), dp)
			t := meta.target
			id := fingerprint("business|" + t.module + "|" + t.device + "|" + meta.proto + "|" + src + "|" + dst)
			if exit != "" {
				if prior, seen := exits[id]; seen && prior != exit {
					exit = ""
				}
				exits[id] = exit
				continue
			}
			if meta.direction != "up" && meta.direction != "down" {
				evidence[id] = append(evidence[id], "_tunnel_"+meta.direction)
				continue
			}
			r := flows[id]
			if r == nil {
				node := ""
				if t.module == "warp" {
					node = "warp"
				}
				if t.module == "wireguard" {
					node = "wg:" + t.device
				}
				r = M{"id": id, "module": t.module, "node_id": node, "protocol": meta.proto, "source": src, "destination": dst, "interface": t.device, "kind": "业务连接", "state": "近期有流量", "counter_scope": "独立被动计数器观测到的IP字节（不含隧道封装）；上传为发往隧道，下载为隧道返回", "attribution": "实际经过隧道接口；Xray无法可靠识别具体出站节点", "last_packet": 0.}
				flows[id] = r
			}
			direction := "upload"
			if meta.direction == "down" {
				direction = "download"
			}
			if e["counter"] == nil {
				return nil, fmt.Errorf("业务连接计数器不可读取")
			}
			r[direction] = num(obj(e["counter"])["bytes"])
			r["_observed_"+direction] = true
			r["last_packet"] = max(num(r["last_packet"]), stamp-float64(businessTimeout)+num(e["expires"]))
			if len(arr(set["elem"])) >= 4096 {
				r["partial"] = true
			}
		}
	}
	rows := []M{}
	for id, r := range flows {
		if dev := exits[id]; dev != "" {
			r["_wg_exit"] = dev
		}
		for _, role := range evidence[id] {
			r[role] = true
		}
		// Missing opposite-direction elements mean no packets observed in that
		// direction, not missing kernel accounting.
		if r["upload"] == nil {
			r["upload"] = 0.
		}
		if r["download"] == nil {
			r["download"] = 0.
		}
		rows = append(rows, r)
	}
	return rows, nil
}

func (m *ConnectionMonitor) businessCollect(ctx context.Context, targets []businessTarget) ([]M, M) {
	rows, summaries := []M{}, M{}
	groups := map[string][]businessTarget{}
	for _, t := range targets {
		if iface(t.device) != nil {
			continue
		}
		raw, err := m.command(ctx, t.args("ip", "-j", "link", "show", "dev", t.device)...)
		var links []M
		if err != nil || jsonDecode(raw, &links) != nil || len(links) != 1 {
			summaries[t.module] = M{"available": false, "error": "未发现可观测的隧道接口：" + t.device}
			continue
		}
		groups[t.namespace] = append(groups[t.namespace], t)
	}
	m.app.proxyObservations.mu.Lock()
	topologyEnabled := !m.app.proxyObservations.disabled
	m.app.proxyObservations.mu.Unlock()
	for _, group := range groups {
		directionIssue := false
		t := group[0]
		raw, err := m.command(ctx, t.args("nft", "-j", "list", "table", "inet", businessTable)...)
		create, existing := err != nil, map[string]bool{}
		var meterItems []M
		if err == nil {
			var doc struct {
				NFTables []M `json:"nftables"`
			}
			if jsonDecode(raw, &doc) != nil {
				err = fmt.Errorf("业务连接计数表无法解析")
			} else {
				meterItems = doc.NFTables
				owned := false
				for _, v := range doc.NFTables {
					if str(obj(v["table"])["comment"]) == businessOwner {
						owned = true
					}
					if v["set"] != nil {
						existing[str(obj(v["set"])["name"])] = true
					}
				}
				if !owned {
					err = fmt.Errorf("同名计数表不属于FoXray，已保留原表")
				}
			}
		}
		if create || err == nil {
			script := businessRules(group, existing, create)
			if script != "" {
				if m.app.readonly {
					err = fmt.Errorf("只读模式不安装业务连接计数器")
				} else {
					_, err = m.app.runner.Run(ctx, t.args("nft", "-f", "-"), script)
				}
			}
			// Optional metadata is installed separately so unsupported hooks can
			// never interrupt byte accounting. New packets supply direction evidence.
			if err == nil && !m.app.readonly && topologyEnabled {
				if extra := tunnelRules(group, existing); extra != "" {
					_, hookErr := m.app.runner.Run(ctx, t.args("nft", "-f", "-"), extra)
					directionIssue = hookErr != nil
				}
				if extra := wireGuardExitRules(group, existing); extra != "" && !directionIssue {
					_, hookErr := m.app.runner.Run(ctx, t.args("nft", "-f", "-"), extra)
					directionIssue = hookErr != nil
				}
			}
			if err == nil && script != "" {
				raw, err = m.command(ctx, t.args("nft", "-j", "list", "table", "inet", businessTable)...)
				var fresh struct {
					NFTables []M `json:"nftables"`
				}
				if err == nil {
					err = jsonDecode(raw, &fresh)
					meterItems = fresh.NFTables
				}
			}
		}
		part := []M{}
		if err == nil {
			part, err = parseBusinessMeterItems(meterItems, group, now())
		}
		for _, target := range group {
			sum := obj(summaries[target.module])
			if summaries[target.module] == nil {
				sum = M{"available": true, "note": "实际经过隧道的业务IP连接；只统计安装计数器后的字节。近期流量保留60秒，已关闭TCP不计入；Xray不猜测出站节点。"}
				summaries[target.module] = sum
			}
			if directionIssue && len(target.hooks()) > 0 {
				sum["direction_issue"] = "隧道方向观测不可用，保留已有连接统计"
			}
			if err != nil {
				sum["available"] = false
				sum["error"] = "业务连接采集不可用：" + err.Error()
			}
		}
		if err == nil {
			rows = append(rows, part...)
		}
	}
	return rows, summaries
}

type trackedState struct {
	state, id, snat string
	conflict        bool
}

func businessStates(raw string) map[string]trackedState {
	out := map[string]trackedState{}
	for _, line := range textLines(raw) {
		fields, proto, state := map[string][]string{}, "", "近期有流量"
		for _, word := range strings.Fields(line) {
			if word == "tcp" || word == "udp" {
				proto = word
			}
			if strings.Contains("|ESTABLISHED|SYN_SENT|SYN_RECV|FIN_WAIT|CLOSE_WAIT|LAST_ACK|TIME_WAIT|CLOSE|", "|"+word+"|") {
				state = word
			}
			pair := strings.SplitN(word, "=", 2)
			if len(pair) == 2 {
				fields[pair[0]] = append(fields[pair[0]], pair[1])
			}
		}
		if len(fields["src"]) < 1 || len(fields["dst"]) < 1 || len(fields["sport"]) < 1 || len(fields["dport"]) < 1 {
			continue
		}
		src, dst := net.JoinHostPort(fields["src"][0], fields["sport"][0]), net.JoinHostPort(fields["dst"][0], fields["dport"][0])
		key := socketMetadataKey(proto, src, dst)
		id := ""
		if len(fields["id"]) == 1 && fields["id"][0] != "" {
			id = strings.Join(fields["zone"], ",") + "/" + fields["id"][0]
		}
		track := trackedState{state: state, id: id}
		if _, dup := out[key]; dup {
			track = trackedState{state: "近期有流量", conflict: true}
		} else if len(fields["src"]) == 2 && len(fields["dst"]) == 2 && len(fields["sport"]) == 2 && len(fields["dport"]) == 2 {
			replySrc := net.JoinHostPort(fields["src"][1], fields["sport"][1])
			replyDst := net.JoinHostPort(fields["dst"][1], fields["dport"][1])
			track.conflict = replySrc != dst
			if !track.conflict && replyDst != src && net.ParseIP(fields["dst"][1]) != nil {
				track.snat = replyDst
			}
		}
		out[key] = track
	}
	return out
}

// Keep each direction cumulative while its opposite-direction set is idle or
// expires. Raw nft counters may restart independently; never emit negative rates.
func updateBusinessRates(row, old M, stamp float64) {
	first := min(stamp, num(row["last_packet"]))
	if old != nil {
		first = num(old["first_seen"])
	}
	elapsed := stamp - num(old["time"])
	for _, direction := range []string{"upload", "download"} {
		raw := num(row[direction])
		previousRaw := num(old["_raw_"+direction])
		if old != nil && elapsed > 0 {
			delta := raw - previousRaw
			if delta < 0 {
				delta = raw
			}
			if !yes(row["_observed_"+direction]) {
				delta = 0
				raw = previousRaw
			}
			row[direction] = num(old[direction]) + delta
			row[direction+"_bps"] = delta / elapsed
		}
		row["_raw_"+direction] = raw
	}
	row["first_seen"], row["time"] = first, stamp
}
func publicBusinessRow(row M) M {
	result := clone(row)
	if proto := str(row["protocol"]); proto == "tcp" || proto == "udp" {
		if _, port, err := net.SplitHostPort(str(row["destination"])); err == nil {
			if n, err := strconv.Atoi(port); err == nil && n >= 1 && n <= 65535 {
				result["destination_port"] = n
			}
		}
	}
	for key := range result {
		if strings.HasPrefix(key, "_") {
			delete(result, key)
		}
	}
	return result
}

func serverConnectionSummary(raw string, err error) M {
	protocols := M{"tcp": 0, "udp": 0, "icmp": 0, "icmpv6": 0, "other": 0}
	count := 0
	if err != nil {
		return M{"available": false, "error": "无法读取主机连接跟踪，请检查conntrack及权限"}
	}
	for _, line := range textLines(raw) {
		fields := strings.Fields(line)
		if len(fields) < 4 || !strings.Contains(line, "src=") || !strings.Contains(line, "dst=") {
			continue
		}
		proto := "other"
		for _, word := range fields {
			if _, ok := protocols[word]; ok {
				proto = word
				break
			}
		}
		protocols[proto] = num(protocols[proto]) + 1
		count++
	}
	return M{"available": true, "count": count, "protocols": protocols, "note": "主机内核连接跟踪项；包含尚未过期的空闲流，不等于HTTP请求数或正在传输的套接字数。"}
}
