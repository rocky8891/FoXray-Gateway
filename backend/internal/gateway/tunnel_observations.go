package gateway

import (
	"context"
	"strconv"
	"time"
)

// A later sample may strengthen an observation, never weaken it.
const (
	proofAddress = iota + 1
	proofDirection
	proofSocket
	proofDirect
	proofFinal
)

// INPUT also sees broadcasts and transparently intercepted packets. Match
// the original destination against assigned addresses once per batch.
func (m *ConnectionMonitor) confirmWireGuardInputs(ctx context.Context, rows []M, warp *warpAttributionContext) {
	var addresses map[string]bool
	if warp != nil {
		addresses = warp.hostLocalIPs
		if addresses == nil {
			return
		}
	}
	for _, r := range rows {
		if r["module"] != "wireguard" || yes(r["_deferred"]) || !yes(r["_tunnel_input"]) {
			continue
		}
		if addresses == nil {
			raw, err := m.command(ctx, "ip", "-j", "addr", "show")
			if err != nil {
				return
			}
			addresses = parseIPAddrJSON(raw)
		}
		r["_local_destination"] = addresses[extractAddrIP(str(r["destination"]))]
	}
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
		obs.FlowClass = "客户端转发"
		obs.evidence = proofFinal
		obs.Basis += "已通过内核转发链，最终出口和分流规则仍需独立证据。"
	} else if input && yes(r["_local_destination"]) {
		obs.FlowClass, obs.Exit, obs.ExitExpected = "访问本机", proxyNoExit, false
		obs.Rule, obs.Outbound, obs.evidence = "不适用", "本机服务", proofFinal
		obs.Basis = "原始报文从 " + iface + " 进入本机 INPUT 链，目标为网关本机地址，未发生目标地址转换。仅确认本机接收路径，服务是否响应需另行核实。"
	}
}

// Return true only if a separate, unique core event absorbed the observation.
func (s *proxyObservationStore) classifyWarpLocked(obs *proxyObservation, r M, attr *warpAttributionContext, key string, first float64, at time.Time, ambiguous bool) bool {
	src, dst, proto, iface := obs.Source, obs.Destination, obs.Protocol, obs.Exit
	if yes(r["system_probe"]) {
		obs.FlowClass, obs.Entry, obs.Rule, obs.evidence = "系统检测", "FoXray / 检测", "不适用", proofFinal
		obs.Basis = "已匹配 WARP 检测的套接字和时间窗口。"
		return false
	}
	local, forwarded := yes(r["_tunnel_local"]), yes(r["_tunnel_forwarded"])
	if local && forwarded {
		obs.Basis = "同时观测到隧道内发起与转发报文，归属待确认。"
		return false
	}
	if local {
		obs.FlowClass, obs.Entry, obs.Rule, obs.evidence = "隧道自身", "WARP / 隧道自身", "不适用", proofDirection
		obs.Basis = "原始方向报文由 WARP 网络空间本地发出，不据此推断具体进程。"
		return false
	}
	flowKey := socketMetadataKey(proto, normalizeAddrHostPort(src), normalizeAddrHostPort(dst))
	if attr != nil && attr.warpHostActive {
		if snatRec, ok := attr.warpHostSNAT[flowKey]; ok {
			obs.Source = snatRec.origSrc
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
