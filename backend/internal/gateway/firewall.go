package gateway

import (
	"errors"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

var firewallZoneName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,31}$`)
var richSource = regexp.MustCompile(`source address="?([^" ]+)"?`)
var richPort = regexp.MustCompile(`(?:^| )port port="?([0-9-]+)"? protocol="?(tcp|udp)"?`)
var richForward = regexp.MustCompile(`forward-port port="?([0-9-]+)"? protocol="?(tcp|udp)"? (?:to-port="?([0-9-]*)"? ?)?(?:to-addr="?([^" ]+)"?)?`)

// The persisted list is canonical. Drivers expand it only at their boundary.
func portRange(value any) (string, error) {
	s := str(value)
	if s == "" {
		if num(value) != float64(int(num(value))) {
			return "", errors.New("端口必须是整数")
		}
		s = intstr(value)
	}
	s = strings.TrimSpace(s)
	if strings.Trim(s, "0123456789-") != "" {
		return "", errors.New("端口须为 1 至 65535 的整数或范围，例如 443、8000-8100")
	}
	a, b, valid := firewallPortBounds(s)
	if !valid || s == "" {
		return "", errors.New("端口须在 1 至 65535 之间，结束端口不能小于起始端口")
	}
	if a == b {
		return strconv.Itoa(a), nil
	}
	return strconv.Itoa(a) + "-" + strconv.Itoa(b), nil
}

func firewallPorts(value any) (string, error) {
	raw := strings.ReplaceAll(str(value), "，", ",")
	if !strings.Contains(raw, ",") {
		return portRange(value)
	}
	if len(raw) > 1024 || strings.Count(raw, ",") >= 16 {
		return "", errors.New("一条规则最多填写 16 个端口或范围")
	}
	type span struct{ lo, hi int }
	var spans []span
	for _, part := range strings.Split(raw, ",") {
		if strings.TrimSpace(part) == "" {
			return "", errors.New("端口列表不能有空项，例如 22,443,8000-8010")
		}
		p, err := portRange(part)
		if err != nil {
			return "", err
		}
		a, b, _ := firewallPortBounds(p)
		spans = append(spans, span{a, b})
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].lo < spans[j].lo })
	merged := spans[:0]
	for _, next := range spans {
		if i := len(merged) - 1; i >= 0 && next.lo <= merged[i].hi+1 {
			merged[i].hi = max(merged[i].hi, next.hi)
		} else {
			merged = append(merged, next)
		}
	}
	var out []string
	for _, v := range merged {
		p := strconv.Itoa(v.lo)
		if v.lo != v.hi {
			p += "-" + strconv.Itoa(v.hi)
		}
		out = append(out, p)
	}
	return strings.Join(out, ","), nil
}

func splitFirewallPorts(rule M) []M {
	ports := str(rule["port"])
	if !strings.Contains(ports, ",") {
		return nil
	}
	var out []M
	for _, port := range strings.Split(ports, ",") {
		child := clone(rule)
		child["port"] = port
		out = append(out, child)
	}
	return out
}

func normalizeFirewall(item M) (M, error) {
	if str(item["kind"]) == "cross-zone" {
		return normalizeCrossZone(item)
	}
	r := M{}
	for _, key := range []string{"id", "driver", "name", "kind", "zone", "port", "protocol", "source", "destination", "action", "target_ip", "target_port", "enabled", "family", "storage", "priority", "hook_priority", "logging", "log_rate", "audit", "action_rate", "service", "to_source", "out_interface", "rich_match"} {
		if value, ok := item[key]; ok {
			r[key] = value
		}
	}
	zone := str(r["zone"])
	if !firewallZoneName.MatchString(zone) {
		return nil, errors.New("防火墙区域无效")
	}
	kind := firstNonempty(str(r["kind"]), "port")
	r["kind"] = kind
	destination := str(r["destination"])
	if destination != "" {
		if (firewallDriver(r) != "firewalld" && kind != "forward") || kind == "service-rule" || (kind == "masquerade" && strings.EqualFold(str(r["action"]), "snat")) {
			return nil, errors.New("此规则类型不支持匹配目标地址")
		}
		address, prefix, err := canonicalSource(destination)
		if err != nil || prefix.Addr().Zone() != "" {
			return nil, errors.New("匹配目标地址须为有效 IPv4／IPv6 地址或网段")
		}
		family := "ipv4"
		if prefix.Addr().Is6() {
			family = "ipv6"
		}
		if existing := str(r["family"]); existing != "" && existing != family {
			return nil, errors.New("目标与地址族不匹配")
		}
		r["destination"], r["family"] = address, family
	} else {
		delete(r, "destination")
	}
	priority, e := integer(first(r["priority"], 0), -32768, 32767)
	if e != nil {
		return nil, e
	}
	r["priority"] = priority
	if firewallDriver(r) == "nftables" && r["hook_priority"] != nil {
		hookPriority, err := integer(r["hook_priority"], -32768, 32767)
		if err != nil {
			return nil, errors.New("nftables 链优先级无效")
		}
		r["hook_priority"] = hookPriority
	}
	if yes(r["logging"]) {
		rate := firstNonempty(str(r["log_rate"]), "5/m")
		if !regexp.MustCompile(`^[1-9][0-9]{0,4}/[smhd]$`).MatchString(rate) {
			return nil, errors.New("日志频率格式为 5/m、10/s 等")
		}
		r["log_rate"] = rate
	}
	if yes(r["audit"]) || str(r["action_rate"]) != "" {
		if firewallDriver(r) != "firewalld" || (kind != "rich" && kind != "ip" && kind != "port") {
			return nil, errors.New("仅 firewalld 富规则支持审计与动作限流")
		}
		if rate := str(r["action_rate"]); rate != "" && !regexp.MustCompile(`^[1-9][0-9]{0,4}/[smhd]$`).MatchString(rate) {
			return nil, errors.New("动作速率格式为 5/m 或 10/s")
		}
	}
	if kind == "service-rule" {
		if !firewallZoneName.MatchString(str(r["service"])) {
			return nil, errors.New("服务名称无效")
		}
		if r["enabled"] == nil {
			r["enabled"] = true
		}
		return r, nil
	}

	if r["enabled"] == nil {
		r["enabled"] = true
	}
	if source := str(r["source"]); strings.Contains(source, ",") {
		if kind != "masquerade" || !slices.Contains([]string{"nftables", "iptables", "firewalld"}, firewallDriver(r)) {
			return nil, errors.New("当前规则类型只支持单个来源 IP／CIDR")
		}
		if family := str(r["family"]); family != "" && family != "ipv4" {
			return nil, errors.New("SNAT 规则目前仅支持 IPv4")
		}
		prefixes := make([]netip.Prefix, 0)
		for _, entry := range strings.Split(source, ",") {
			_, prefix, err := canonicalSource(strings.TrimSpace(entry))
			if err != nil || !prefix.Addr().Is4() {
				return nil, errors.New("来源 IP／CIDR 列表须包含有效的 IPv4 地址或网段")
			}
			prefixes = append(prefixes, prefix.Masked())
		}
		sort.Slice(prefixes, func(i, j int) bool {
			if prefixes[i].Bits() != prefixes[j].Bits() {
				return prefixes[i].Bits() < prefixes[j].Bits()
			}
			return prefixes[i].Addr().Less(prefixes[j].Addr())
		})
		kept := make([]netip.Prefix, 0, len(prefixes))
		values := make([]string, 0, len(prefixes))
		for _, prefix := range prefixes {
			covered := false
			for _, previous := range kept {
				if previous.Contains(prefix.Addr()) {
					covered = true
					break
				}
			}
			if !covered {
				kept = append(kept, prefix)
				values = append(values, prefix.String())
			}
		}
		r["source"] = strings.Join(values, ", ")
	} else if source != "" {
		ip, subnet, e := net.ParseCIDR(source)
		if e != nil {
			ip = net.ParseIP(source)
			if ip == nil {
				return nil, errors.New("来源 IP／CIDR 无效")
			}
			bits := 128
			if ip.To4() != nil {
				bits = 32
			}
			subnet = &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)}
		}
		r["source"] = subnet.String()
	}
	if family := str(r["family"]); family != "" && family != "ipv4" && family != "ipv6" {
		return nil, errors.New("地址族无效")
	}
	if str(r["source"]) != "" {
		family := "ipv4"
		if strings.Contains(str(r["source"]), ":") {
			family = "ipv6"
		}
		if str(r["family"]) != "" && str(r["family"]) != family {
			return nil, errors.New("来源与地址族不匹配")
		}
		r["family"] = family
	}
	if kind == "masquerade" {
		action := strings.ToLower(firstNonempty(str(r["action"]), "masquerade"))
		if action == "accept" {
			action = "masquerade"
		} // Existing saved rules used accept.
		if action != "masquerade" && action != "snat" {
			return nil, errors.New("SNAT 动作须为 MASQUERADE 或 SNAT")
		}
		if str(r["family"]) == "ipv6" {
			return nil, errors.New("SNAT 规则目前仅支持 IPv4")
		}
		r["action"], r["family"] = action, "ipv4"
		if action == "snat" {
			ip := net.ParseIP(str(r["to_source"]))
			if ip == nil || ip.To4() == nil || !ip.IsGlobalUnicast() {
				return nil, errors.New("SNAT 须指定有效的转换后源 IPv4 地址")
			}
			r["to_source"] = ip.To4().String()
		} else {
			delete(r, "to_source")
		}
		if action == "snat" || firewallDriver(r) != "firewalld" {
			if str(r["source"]) == "" {
				return nil, errors.New("请指定需要源地址转换的来源 IPv4／网段")
			}
			if !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,14}$`).MatchString(str(r["out_interface"])) {
				return nil, errors.New("请指定有效出接口")
			}
		} else {
			delete(r, "out_interface")
		}
		return r, nil
	}
	action := firstNonempty(str(r["action"]), "accept")
	if action != "accept" && action != "drop" && action != "reject" {
		return nil, errors.New("规则策略无效")
	}
	r["action"] = action
	if kind == "rich" {
		if firewallDriver(r) != "firewalld" {
			return nil, errors.New("高级规则仅支持firewalld视图")
		}
		r["storage"] = "rich-rule"
		match := str(r["rich_match"])
		if match != "port" && match != "service" && match != "all" {
			return nil, errors.New("高级规则匹配类型无效")
		}
		if str(r["family"]) == "" {
			return nil, errors.New("高级规则须明确IPv4或IPv6地址族")
		}
		if match == "service" && !firewallZoneName.MatchString(str(r["service"])) {
			return nil, errors.New("服务名称无效")
		}
		if match != "service" {
			delete(r, "service")
		}
		if match != "port" {
			delete(r, "port")
			delete(r, "protocol")
		}
		if match == "port" {
			proto := str(r["protocol"])
			if proto != "tcp" && proto != "udp" && proto != "tcpudp" {
				return nil, errors.New("协议须为TCP、UDP或TCP+UDP")
			}
			port, e := firewallPorts(r["port"])
			if e != nil {
				return nil, e
			}
			r["port"] = port
		}
		return r, nil
	}
	if kind == "ip" {
		if str(r["source"]) == "" && destination == "" {
			return nil, errors.New("IP 规则须填写来源或目标 IP／网段")
		}
		return r, nil
	}
	if kind != "port" && kind != "forward" {
		return nil, errors.New("防火墙规则类型无效")
	}
	proto := str(r["protocol"])
	if kind == "forward" && firewallDriver(r) != "firewalld" && proto == "all" {
		address := net.ParseIP(str(r["destination"]))
		if address == nil || address.To4() == nil || net.ParseIP(str(r["target_ip"])) == nil || net.ParseIP(str(r["target_ip"])).To4() == nil || str(r["port"]) != "" || str(r["target_port"]) != "" {
			return nil, errors.New("整地址 DNAT 须填写原目标 IPv4 与转换后的 IPv4，端口留空")
		}
		return r, nil
	}
	if proto != "tcp" && proto != "udp" && proto != "tcpudp" {
		return nil, errors.New("协议须为 TCP、UDP 或 TCP+UDP")
	}
	p, e := firewallPorts(r["port"])
	if e != nil {
		return nil, e
	}
	r["port"] = p
	if kind == "forward" {
		if str(r["family"]) == "ipv6" {
			return nil, errors.New("端口转发目前仅支持 IPv4")
		}
		if str(r["target_port"]) != "" || str(r["target_ip"]) == "" {
			if strings.ContainsAny(str(r["target_port"]), ",，") || (strings.ContainsAny(str(item["port"]), ",，") && strings.Contains(str(r["target_port"]), "-")) {
				return nil, errors.New("多端口转发只支持一个共同目标端口，或指定目标 IP 并留空以保留原端口")
			}
			to, e := portRange(r["target_port"])
			if e != nil {
				return nil, e
			}
			r["target_port"] = to
		} else {
			r["target_port"] = ""
		}
		if target := str(r["target_ip"]); target != "" {
			ip := net.ParseIP(target)
			if ip == nil || ip.To4() == nil {
				return nil, errors.New("端口转发的目标须为 IPv4 地址")
			}
		}
	}
	return r, nil
}
func firewallSpecs(item M) [][2]string {
	if str(item["kind"]) == "port" || str(item["kind"]) == "rich" || str(item["kind"]) == "forward" {
		if children := splitFirewallPorts(item); len(children) > 0 {
			var out [][2]string
			for _, child := range children {
				out = append(out, firewallSpecs(child)...)
			}
			return out
		}
	}
	if str(item["kind"]) == "masquerade" && strings.Contains(str(item["source"]), ",") {
		out := [][2]string{}
		for _, source := range strings.Split(str(item["source"]), ",") {
			child := clone(item)
			child["source"] = strings.TrimSpace(source)
			out = append(out, firewallSpecs(child)...)
		}
		return out
	}
	kind := str(item["kind"])
	if kind == "service-rule" {
		return [][2]string{{"service", str(item["service"])}}
	}
	if kind == "masquerade" && str(item["action"]) == "snat" {
		spec := "ipv4 nat POSTROUTING " + intstr(item["priority"]) + " -s " + str(item["source"]) + " -o " + str(item["out_interface"]) + " -j SNAT --to-source " + str(item["to_source"])
		return [][2]string{{"direct-rule", spec}}
	}
	source := str(item["source"])
	destination := str(item["destination"])
	family := str(item["family"])
	prefix := "rule"
	if num(item["priority"]) != 0 {
		prefix += " priority=\"" + intstr(item["priority"]) + "\""
	}
	if family != "" {
		prefix += " family=\"" + family + "\""
	}
	if source != "" {
		prefix += " source address=\"" + source + "\""
	}
	if destination != "" {
		prefix += " destination address=\"" + destination + "\""
	}
	logging := ""
	if yes(item["logging"]) {
		logging = " log prefix=\"foxray \" level=\"warning\" limit value=\"" + str(item["log_rate"]) + "\""
	}
	if yes(item["audit"]) {
		logging += " audit"
	}
	action := str(item["action"])
	if rate := str(item["action_rate"]); rate != "" {
		action += " limit value=\"" + rate + "\""
	}
	if kind == "masquerade" {
		if source == "" && destination == "" && num(item["priority"]) == 0 {
			return [][2]string{{"masquerade", ""}}
		}
		return [][2]string{{"rich-rule", prefix + " masquerade"}}
	}
	if kind == "ip" {
		return [][2]string{{"rich-rule", prefix + logging + " " + action}}
	}
	if kind == "rich" && str(item["rich_match"]) == "all" {
		return [][2]string{{"rich-rule", prefix + logging + " " + action}}
	}
	if kind == "rich" && str(item["rich_match"]) == "service" {
		return [][2]string{{"rich-rule", prefix + " service name=\"" + str(item["service"]) + "\"" + logging + " " + action}}
	}
	protocols := []string{str(item["protocol"])}
	if protocols[0] == "tcpudp" {
		protocols = []string{"tcp", "udp"}
	}
	out := [][2]string{}
	for _, proto := range protocols {
		port := str(item["port"])
		if kind == "port" && source == "" && destination == "" && str(item["action"]) == "accept" && str(item["storage"]) != "rich-rule" && str(item["family"]) == "" && num(item["priority"]) == 0 && logging == "" && str(item["action_rate"]) == "" {
			out = append(out, [2]string{"port", port + "/" + proto})
		} else if kind == "port" || kind == "rich" {
			out = append(out, [2]string{"rich-rule", prefix + " port port=\"" + port + "\" protocol=\"" + proto + "\"" + logging + " " + action})
		} else {
			value := "port=" + port + ":proto=" + proto + ":toport=" + str(item["target_port"])
			if target := str(item["target_ip"]); target != "" {
				value += ":toaddr=" + target
			}
			if source == "" && destination == "" && str(item["storage"]) != "rich-rule" && num(item["priority"]) == 0 && str(item["family"]) == "" {
				out = append(out, [2]string{"forward-port", value})
			} else {
				rule := prefix + " forward-port port=\"" + port + "\" protocol=\"" + proto + "\""
				if targetPort := str(item["target_port"]); targetPort != "" {
					rule += " to-port=\"" + targetPort + "\""
				}
				if target := str(item["target_ip"]); target != "" {
					rule += " to-addr=\"" + target + "\""
				}
				out = append(out, [2]string{"rich-rule", rule})
			}
		}
	}
	return out
}
func firewallOption(verb string, spec [2]string) string {
	value := "--" + verb + "-" + spec[0]
	if spec[1] != "" {
		value += "=" + spec[1]
	}
	return value
}
func firewallCommand(zone, verb string, spec [2]string, permanent bool) []string {
	args := []string{"firewall-cmd"}
	if spec[0] != "direct-rule" {
		args = append(args, "--zone="+zone)
	}
	if permanent {
		args = append(args, "--permanent")
	}
	if spec[0] == "direct-rule" {
		args = append(args, "--direct", "--"+verb+"-rule")
		return append(args, strings.Fields(spec[1])...)
	}
	return append(args, firewallOption(verb, spec))
}
func (n *Network) queryFirewall(zone string, spec [2]string, permanent bool) (bool, error) {
	args := firewallCommand(zone, "query", spec, permanent)
	output, e := n.app.command(6, "", args...)
	value := strings.TrimSpace(output)
	if value == "yes" {
		return true, nil
	}
	if value == "no" {
		return false, nil
	}
	if e != nil {
		return false, errors.New("无法确认现有防火墙规则")
	}
	return false, nil
}
func (n *Network) planFirewall(p *NetworkPlan, d M) error {
	if firewallDriver(obj(d["item"])) != "firewalld" {
		return n.planNativeFirewall(p, d)
	}
	raw := obj(d["item"])
	if str(raw["kind"]) == "cross-zone" {
		return n.planCrossZone(p, d)
	}
	if str(raw["kind"]) == "zone-interface" {
		return n.planZoneInterface(p, d)
	}
	if str(raw["kind"]) == "zone-default" {
		return n.planDefaultZone(p, d)
	}
	if str(raw["kind"]) == "zone-source" || str(raw["kind"]) == "zone-policy" {
		if str(n.app.service("firewalld")["state"]) != "active" {
			return errors.New("firewalld未运行，不能变更区域配置")
		}
		if str(raw["kind"]) == "zone-source" {
			return n.planZoneSource(p, d)
		}
		return n.planZonePolicy(p, d)
	}
	op := str(d["operation"])
	if str(raw["kind"]) == "service" {
		if !yes(d["allow_protected"]) {
			return errors.New("防火墙服务操作需要明确确认入站连接风险")
		}
		if op != "start" && op != "stop" && op != "restart" && op != "enable" && op != "disable" {
			return errors.New("服务操作无效")
		}
		state := n.app.service("firewalld")
		undo := "stop"
		if str(state["state"]) == "active" {
			undo = "start"
		}
		if op == "enable" || op == "disable" {
			undo = "disable"
			if yes(state["autostart"]) {
				undo = "enable"
			}
		}
		p.steps = []Step{{Args: []string{"systemctl", op, "firewalld"}}}
		p.undo = []Step{{Args: []string{"systemctl", undo, "firewalld"}}}
		p.Summary = "firewalld 服务 · " + op
		p.Warnings = append(p.Warnings, "请确认管理端口已放行；未在期限内确认将恢复原服务状态")
		return nil
	}
	if str(n.app.service("firewalld")["state"]) != "active" {
		return errors.New("firewalld 未运行，请先查看永久规则并启动服务")
	}
	item, e := normalizeFirewall(raw)
	if e != nil {
		return e
	}
	if str(item["kind"]) == "masquerade" && !yes(d["allow_protected"]) {
		return errors.New("SNAT 会影响转发流量，需要确认本次变更")
	}
	if str(item["action"]) == "snat" && op != "delete" && yes(item["enabled"]) {
		zone, err := n.app.command(6, "", "firewall-cmd", "--get-zone-of-interface="+str(item["out_interface"]))
		if err != nil || strings.TrimSpace(zone) != str(item["zone"]) {
			return errors.New("SNAT 出接口必须属于所选 firewalld 区域")
		}
	}
	identity := str(item["id"])
	if identity == "" {
		identity = id()
	}
	item["id"] = identity
	old := n.ownedItem("firewall", identity)
	if op == "adopt" {
		item["id"] = id()
		found := false
		for _, spec := range firewallSpecs(item) {
			for _, perm := range []bool{false, true} {
				present, err := n.queryFirewall(str(item["zone"]), spec, perm)
				if err != nil {
					return err
				}
				found = found || present
			}
		}
		if !found {
			return errors.New("当前系统中未找到此规则")
		}
		p.Summary = "纳入管理 · " + str(item["kind"]) + " · " + str(item["zone"])
		p.persist = M{"operation": "add", "item": item}
		p.Warnings = append(p.Warnings, "不重复添加规则；确认后才允许 FoXray 编辑该规则")
		return nil
	}
	if op != "add" && op != "replace" && op != "delete" {
		return errors.New("规则操作无效")
	}
	if op != "add" && old == nil {
		return errors.New("请先将外部规则纳入管理")
	}
	if old != nil {
		old, e = normalizeFirewall(old)
		if e != nil {
			return e
		}
	}
	type desiredSpec struct {
		zone string
		spec [2]string
	}
	oldSpecs, newSpecs := map[string]desiredSpec{}, map[string]desiredSpec{}
	collect := func(rule M, dst map[string]desiredSpec) {
		for _, spec := range firewallSpecs(rule) {
			key := str(rule["zone"]) + "|" + spec[0] + "|" + compactRule(spec[1])
			dst[key] = desiredSpec{str(rule["zone"]), spec}
		}
	}
	if old != nil && yes(old["enabled"]) {
		collect(old, oldSpecs)
	}
	if op != "delete" && yes(item["enabled"]) {
		collect(item, newSpecs)
	}
	change := func(entry desiredSpec, adding bool) error {
		for _, perm := range []bool{false, true} {
			present, err := n.queryFirewall(entry.zone, entry.spec, perm)
			if err != nil {
				return err
			}
			if adding && present {
				key := entry.zone + "|" + entry.spec[0] + "|" + compactRule(entry.spec[1])
				if _, owned := oldSpecs[key]; op == "add" || !owned {
					return errors.New("目标规则已存在，请查看或纳入管理")
				}
				continue
			}
			if !adding && !present {
				continue
			}
			verb, reverse := "add", "remove"
			if !adding {
				verb, reverse = reverse, verb
			}
			p.steps = append(p.steps, Step{Args: firewallCommand(entry.zone, verb, entry.spec, perm)})
			p.undo = append(p.undo, Step{Args: firewallCommand(entry.zone, reverse, entry.spec, perm)})
		}
		return nil
	}
	// Reconcile only differences: preserve overlapping rules and repair missing copies.
	for key, entry := range oldSpecs {
		if _, keep := newSpecs[key]; !keep {
			if e = change(entry, false); e != nil {
				return e
			}
		}
	}
	for _, entry := range newSpecs {
		if e = change(entry, true); e != nil {
			return e
		}
	}

	p.persist = M{"operation": op, "item": item}
	p.Summary = "防火墙 " + op + " · " + str(item["kind"]) + " · " + str(item["zone"]) + " · " + firstNonempty(str(item["port"]), str(item["source"]))
	p.Warnings = append(p.Warnings, "运行与永久规则同时处理；不清空其他规则，不执行全局 reload")
	if str(item["kind"]) == "forward" {
		p.Warnings = append(p.Warnings, "目标主机须具备正确回程路由；区域地址伪装需单独明确配置")
	}
	return nil
}
