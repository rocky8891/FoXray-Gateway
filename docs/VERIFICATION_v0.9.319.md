# v0.9.319 验收

## 本地验证

- `go test ./...`（backend，Go 1.27 工具链）：通过。
- `npm run build`（frontend）：通过，包含半径规范、TypeScript 和 Vite 正式构建。
- `node frontend/scripts/check_config_sync_v0.9.319.mjs`：通过。
- `python -m unittest discover -s tests`：239 项运行，119 项通过，120 项按环境跳过，无失败。
- `git diff --check`：通过。

覆盖重点：可靠域名、IP 回退、DNS 唯一映射、无映射原因、域名状态筛选、实时拓扑容量边界、节点/连线响应上限和参数组合。

## 环境 1 验收

### 环境 1（192.168.1.8）

- 2026-12-26 12:43:05（北京时间）从 v0.9.318 升级到 v0.9.319；在线包 SHA256：`1b8fdb5733125363bc32a84483584fe2eb4c287f43c05e74ac3bf51c050d7e17`。
- 健康接口返回 `ok:true`、`version:0.9.319`、`dns_ready:true`；管理、独立 DNS、Xray、WARP、dnsmasq、Komari 均 active 且 enabled。
- 1053/1057 DNS worker 端口及 53 端口保持监听，管理 HTTPS 18443 返回 200；未登录观测接口返回 401。
- 两份 SQLite `PRAGMA quick_check` 均为 `ok`；升级定时器已解除；v0.9.318 回退记录和监控/DNS 备份已生成。
- `/opt/foxray/web` 指向 v0.9.319 release，共 178 个前端资源；静态资源包含本版域名展示、快捷筛选和容量上限实现。
- 未修改 Xray、WARP、WireGuard、规则、节点和 DNS 策略，环境 2 未操作。