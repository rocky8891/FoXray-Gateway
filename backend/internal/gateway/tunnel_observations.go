package gateway

import (
	"context"
	"net"
	"strconv"
	"strings"
	"time"
)

// A later sample may strengthen an observation, never weaken it.
const (
	proofAddress = iota + 1
	proofDirection
	proofDiscovery
	proofDiscoveryInput
	proofForward
	proofSocket
	proofDirect
	proofFinal
)

type broadcastKey struct{ iface, destination string }
type interfaceBroadcasts map[broadcastKey]*net.IPNet

const systemService = "系统服务"

// Only identify link-local discovery on the original WireGuard ingress.
// A port number alone is not evidence of a broadcast or a service.
func discoveryService(dst string, directed bool) (string, string) {
	switch dst {
	case "224.0.0.251:5353", "[ff02::fb]:5353":
		return "mDNS 名称解析", "链路组播"
	case "224.0.0.252:5355", "[ff02::1:3]:5355":
		return "LLMNR 名称解析", "链路组播"
	case "239.255.255.250:1900", "[ff02::c]:1900":
		return "SSDP 设备发现", "局域网组播"
	}
	if directed || strings.HasPrefix(dst, "255.255.255.255:") {
		switch {
		case strings.HasSuffix(dst, ":137"):
			return "NBNS 名称服务", "局域网广播"
		case strings.HasSuffix(dst, ":138"):
			return "NetBIOS 数据报", "局域网广播"
		}
	}
	return "", ""
}

// INPUT also sees broadcasts and transparently intercepted packets. Match
// the original destination against assigned addresses once per batch.
func (m *ConnectionMonitor) confirmWireGuardInputs(ctx context.Context, rows []M, warp *warpAttributionContext) {
	// A live interface prefix corroborates the observed exit. A route lookup
	// or an RFC1918 target alone does not establish where a packet went.
	var networks []net.Addr
	var topo Topology
	checked := false
	for _, r := range rows {
		if r["module"] != "wireguard" || yes(r["_deferred"]) {
			continue
		}
		delete(r, "_wg_broadcast")
		delete(r, "_local_destination")
		delete(r, "_wg_lan")
		if !yes(r["_tunnel_forwarded"]) || str(r["_wg_exit"]) == "" {
			continue
		}
		if !checked {
			checked = true
			topo = currentTopology()
			if dev, err := net.InterfaceByName(topo.Interface); err == nil {
				networks, _ = dev.Addrs()
			}
		}
		r["_wg_lan"] = wireGuardLAN(r, topo, networks)
	}
	var addresses map[string]bool
	var broadcasts interfaceBroadcasts
	if warp != nil {
		addresses, broadcasts = warp.hostLocalIPs, warp.hostBroadcasts
		if addresses == nil {
			return
		}
	}
	for _, r := range rows {
		if r["module"] != "wireguard" || yes(r["_deferred"]) {
			continue
		}
		dst := str(r["destination"])
		checkBroadcast := yes(r["_tunnel_ingress"]) && str(r["protocol"]) == "udp" &&
			!yes(r["_tunnel_forwarded"]) && !yes(r["_tunnel_egress"]) && !strings.HasPrefix(dst, "255.255.255.255:") &&
			(strings.HasSuffix(dst, ":137") || strings.HasSuffix(dst, ":138"))
		if !yes(r["_tunnel_input"]) && !checkBroadcast {
			continue
		}
		if addresses == nil {
			raw, err := m.command(ctx, "ip", "-j", "addr", "show")
			if err != nil {
				return
			}
			broadcasts = make(interfaceBroadcasts)
			addresses = parseLinkAddresses(raw, broadcasts)
		}
		ip := extractAddrIP(dst)
		r["_local_destination"] = addresses[ip]
		if subnet := broadcasts[broadcastKey{str(r["interface"]), ip}]; subnet != nil && !addresses[ip] {
			src := net.ParseIP(extractAddrIP(str(r["source"])))
			r["_wg_broadcast"] = src.IsGlobalUnicast() && subnet.Contains(src) && !src.Equal(subnet.IP) && src.String() != ip
		}
	}
}

func wireGuardLAN(r M, topology Topology, networks []net.Addr) bool {
	dev := str(r["_wg_exit"])
	ip := net.ParseIP(extractAddrIP(str(r["destination"])))
	_, lan, err := net.ParseCIDR(topology.LAN)
	if err != nil || dev == "" || dev != topology.Interface || dev == str(r["interface"]) || !ip.IsGlobalUnicast() || !lan.Contains(ip) || yes(r["_wg_conflict"]) || yes(r["_tunnel_input"]) || yes(r["_tunnel_egress"]) || !yes(r["_tunnel_forwarded"]) {
		return false
	}
	connected := false
	for _, addr := range networks {
		if subnet, ok := addr.(*net.IPNet); ok && subnet.Contains(ip) {
			if subnet.IP.Equal(ip) {
				return false
			}
			connected = true
		}
	}
	return connected
}

func classifyWireGuard(obs *proxyObservation, r M, iface string) {
	input, forwarded := yes(r["_tunnel_input"]), yes(r["_tunnel_forwarded"])
	in, out := yes(r["_tunnel_ingress"]) || forwarded || input, yes(r["_tunnel_egress"])
	obs.Outbound, obs.Exit, obs.ExitExpected = "未确认", "未确认", true
	obs.Basis = "仅观测到 WireGuard 接口 " + iface + " 的流量，缺少原始方向证据。"
	if in == out {
		if in {
			obs.Basis = "接口 " + iface + " 同时出现原始方向入站和出站证据，无法唯一确定方向。"
		}
		return
	}
	obs.evidence = proofDirection
	if out {
		obs.FlowClass, obs.Outbound, obs.Exit, obs.ExitExpected = "隧道出站", "WireGuard", iface, false
		obs.Basis = "原始方向报文经 WireGuard 接口 " + iface + " 发出，未获取上游接管规则。"
		return
	}
	obs.Entry, obs.FlowClass = "WireGuard / "+iface, "隧道入站"
	obs.Basis = "原始方向报文从 " + iface + " 进入。回包不作为实际出口。"
	if forwarded {
		obs.FlowClass, obs.evidence = "客户端转发", proofForward
		if yes(r["_wg_lan"]) && !input && str(r["_wg_exit"]) != "" {
			obs.FlowClass, obs.Rule, obs.Outbound, obs.Exit, obs.ExitExpected = "局域网转发", "局域网直连", "直连", str(r["_wg_exit"]), false
			obs.TranslatedSource = str(r["_wg_snat"])
			obs.Basis += "原始方向经 FORWARD 和 POSTROUTING，实际出口 " + obs.Exit + "，目标属于该接口直连的 LAN 网段，已排除 DNAT。"
			obs.evidence = proofDirect
			if obs.TranslatedSource != "" {
				obs.evidence = proofFinal
			}
			return
		}
		obs.Basis += "已通过内核转发链，最终出口和分流规则仍需独立证据。"
	} else if input && yes(r["_local_destination"]) {
		obs.FlowClass, obs.Exit, obs.ExitExpected = "访问本机", proxyNoExit, false
		obs.Rule, obs.Outbound, obs.evidence = "不适用", "本机服务", proofFinal
		obs.Basis = "原始报文从 " + iface + " 进入本机 INPUT 链，目标为网关本机地址，未发生目标地址转换。仅确认本机接收路径，服务是否响应需另行核实。"
	} else if obs.Protocol == "udp" && !yes(r["_wg_conflict"]) && str(r["_wg_exit"]) == "" {
		if service, target := discoveryService(obs.Destination, yes(r["_wg_broadcast"])); service != "" {
			obs.FlowClass, obs.Rule, obs.Outbound, obs.evidence = systemService, service, target, proofDiscovery
			obs.Basis += "依据 UDP 目标地址、端口和广播或组播范围推断为" + service + "，未检查报文内容或客户端进程。"
			if input {
				obs.Exit, obs.ExitExpected, obs.evidence = proxyNoExit, false, proofDiscoveryInput
				obs.Basis += "已观测无 DNAT 的本机 INPUT 路径，无外部传输出口。"
			}
		}
	}
}

// Return true only if a separate, unique core event absorbed the observation.
func (s *proxyObservationStore) classifyWarpLocked(obs *proxyObservation, r M, attr *warpAttributionContext, key string, first float64, at time.Time, ambiguous bool) bool {
	src, dst, proto, iface := obs.Source, obs.Destination, obs.Protocol, obs.Exit
	if yes(r["system_probe"]) {
		obs.FlowClass, obs.Entry, obs.Rule, obs.evidence = "系统检测", "FoXray / 检测", "不适用", proofFinal
		obs.FlowClass = firstNonempty(str(r["probe_kind"]), "系统检测")
		obs.Basis = "已匹配 FoXray 在 WARP 网络空间内的检测套接字、协议和时间窗口。"
		return false
	}
	local, forwarded := yes(r["_tunnel_local"]), yes(r["_tunnel_forwarded"])
	if local && forwarded {
		obs.Basis = "同时观测到隧道内发起与转发报文，归属待确认。"
		return false
	}
	if local {
		obs.FlowClass, obs.Entry, obs.Rule, obs.evidence = "后台通信", "WARP / 本地", "不适用", proofDirection
		obs.Basis = "原始方向报文由 WARP 网络空间本地发出，不据此推断具体进程。"
		if proto == "udp" && strings.HasSuffix(dst, ":123") {
			obs.FlowClass = "时间同步"
			obs.Basis += "根据本地发起方向与 UDP 123 推断为时间同步，未验证应用载荷。"
		}
		return false
	}
	flowKey := socketMetadataKey(proto, normalizeAddrHostPort(src), normalizeAddrHostPort(dst))
	if attr != nil && attr.warpHostActive {
		if snatRec, ok := attr.warpHostSNAT[flowKey]; ok {
			obs.Source = snatRec.origSrc
			if src != obs.Source {
				obs.TranslatedSource = src
			}
			obs.OutboundTag = "out-warp"
			if snatRec.entryCode == warpEntryLANCode {
				if snatRec.lanIface != "" {
					obs.Entry = "WARP / " + snatRec.lanIface
				} else {
					obs.Entry = "WARP / LAN"
				}
			} else {
				obs.Entry = "WARP / 本机"
			}
			origKey := socketMetadataKey(proto, snatRec.origSrc, snatRec.origDst)
			if code, hasRule := attr.warpHostRules[origKey]; hasRule {
				ruleID := "rule-" + strconv.FormatUint(uint64(code), 10)
				if code == warpRuleDefaultCode {
					ruleID = "default-proxy"
				}
				obs.RuleID = ruleID
				obs.PolicyVersion = attr.warpHostVersion
				if snap := attr.warpRuleSnapshots[attr.warpHostVersion+"/"+ruleID]; snap != nil {
					obs.RuleSnapshot = snap
					obs.Rule = snap.Name
					obs.Basis = "已通过 foxray_warp_host 逐连接记录还原原始客户端来源、接管入口与命中规则（策略版本 " + attr.warpHostVersion + "）。"
				} else {
					obs.Rule = "WARP 规则 " + ruleID
					obs.Basis = "已通过 foxray_warp_host 逐连接记录还原原始来源、入口与规则标识（策略版本 " + firstNonempty(attr.warpHostVersion, "未确认") + "）；未匹配到同版本规则快照，不使用当前配置补算。"
				}
			} else if snatRec.fromConntrack {
				obs.Basis = "已通过主机 conntrack（mark 0x40000000）还原原始来源与接管入口；当前 foxray_warp_host 表尚未启用逐连接规则记录，不使用当前配置推测规则。"
			} else {
				obs.Basis = "已通过 foxray_warp_host 还原原始来源与接管入口；未在内核规则集合中匹配到逐连接规则记录，不使用当前配置推测规则。"
			}
			obs.FlowClass = "本机接管"
			if snatRec.entryCode == warpEntryLANCode {
				obs.FlowClass = "客户端转发"
			}
			obs.evidence = proofDirect
			if obs.RuleID != "" {
				obs.evidence = proofFinal
			}
			return false
		}
	}

	if attr != nil && attr.xraySockets[flowKey] {
		conflict := ambiguous
		if !conflict {
			var upgraded bool
			upgraded, _, conflict = s.correlateXrayWarpLocked(key, proto, src, dst, iface, first, num(r["last_packet"]), at)
			if upgraded {
				return true
			}
		}
		obs.Entry, obs.FlowClass, obs.OutboundTag, obs.evidence = "Xray / 出站", "Xray 接管", "out-warp", proofSocket
		if conflict {
			obs.Rule = "多个候选，未确认"
			obs.Basis = "同目标在观测窗口内有多个候选连接，无法唯一关联入口和规则。"
		} else {
			obs.pendingXrayKey = key
			obs.Basis = "主机套接字确认连接由 Xray 发起，尚未取得唯一对应的核心回调。"
		}
	} else if forwarded {
		obs.FlowClass, obs.Entry, obs.evidence = "隧道转发", "WARP / 转发", proofDirection
		obs.Basis = "WARP 网络空间观测到原始方向转发报文。原始客户端和分流规则待确认。"
	} else if attr != nil && (attr.warpLocalIPs[extractAddrIP(src)] || attr.warpLocalIPs[extractAddrIP(dst)]) {
		obs.FlowClass, obs.Entry, obs.Rule, obs.OutboundTag, obs.evidence = "隧道自身", warpInternalEntry, warpInternalRule, "out-warp", proofAddress
		obs.Basis = "仅匹配 WARP 网络空间地址，无法确定具体进程、客户端或规则。"
	}
	return false
}
