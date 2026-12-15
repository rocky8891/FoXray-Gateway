# FoXray Gateway v0.9.268 验证记录

## 验证范围

1. **列筛选延迟提交（Playwright，`frontend/dist`）**：
   - 「连接记录 → 命中规则筛选」逐字输入 `warp` 期间 0 次查询；按 `Enter` 关闭弹窗并发起 1 次 `f_rule=warp`。
   - 输入 `xyz` 后按 `Esc`：弹窗关闭、0 次查询，重新打开仍为已提交值 `warp`。
   - 点「清除此列筛选」：发起 1 次空筛选查询。
   - 输入 `直连` 点「完成」：弹窗关闭并发起 1 次 `f_rule=直连`。
2. **命中规则优先级 Go 单测**（`proxy_rule_snapshot_test.go`、`warp_proxy_attribution_test.go`）：
   - 新配置 `ruleTag`：`P2 · 域名WARP`、`P4 · 域名代理`（跳过停用规则的槽位保持不变）、`default · 默认直连`；QUIC 阻断规则继承同一优先级；`smartdns-proxy` 不标 `default`；`ruleTag` 不触发「含未展示条件」。
   - 旧 `engine.json`（无 `ruleTag`）在配置一致时精确还原；配置漂移后不推测 `P<n>`。
   - WARP 直接接管快照名称带 UI 优先级前缀；入口文案为 `WARP / 本机`、`WARP / enp1s0`。
3. **构建与全量校验**：前端 `npm run build`（`check_radius_v0.9.268.mjs`、`check_config_sync_v0.9.268.mjs`）、WSL `install_v0.9.268.sh --plan`、Python 单测与 `go vet ./...`。
4. **双机顺序升级与现场验收**：先升级并验收环境 2（`172.20.18.96`），通过后再升级并验收环境 1（`192.168.1.8`）。

## 已知事项

- WSL 环境运行全量 Go 测试时，依赖 Linux 严格文件属主/权限检查的回退计划单测（如 `TestWarpApplyDNSResponseCanSynchronizePolicy/true` 等 `回退计划权限无效`）受 WSL 本地测试环境限制，与 `v0.9.267` 基线行为一致；本版涉及的规则快照、WARP 归因、DNS 策略及前端筛选回归用例全部通过。
