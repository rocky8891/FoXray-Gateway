# FoXray Gateway v0.9.267 验证记录

## 验证范围

1. **WARP 逐连接归因 Go 单测**（`warp_proxy_attribution_test.go`）：
   - 隧道内部流量（NTP/探测/迟到回包）归因为 `WARP 隧道内部` + `隧道内部连接，接管规则不适用`，拓扑连线为实线。
   - Xray `out-warp` 正序/逆序核心事件关联、重复抑制、规则快照挂载与 DNS worker 上游流排除全部通过。
   - WARP 直接接管 `foxray_warp_host` 的 `obs_snat`/`obs_rule` JSON 解析、版本化规则快照及旧表 `conntrack` 回退全部通过。
   - 无证据连接仍诚实返回 `未确认` / `未采集`，不编造归因。
2. **构建与全量校验**：
   - 前端 `npm run build`、`check_radius_v0.9.267.mjs`、`check_config_sync_v0.9.267.mjs`，WSL `install_v0.9.267.sh --plan`、60 项 Python 单测及 `go vet ./...` 全部通过。
3. **双机顺序升级与现场验收**：
   - 先升级并验收环境 2（`172.20.18.96`），验收通过后再升级并验收环境 1（`192.168.1.8`），并抽查实时观测状态确认归因生效。
