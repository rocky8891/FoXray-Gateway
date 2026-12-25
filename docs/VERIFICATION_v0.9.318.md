# v0.9.318 验收

## 本地验证

- 前端 `npm run build`：通过（半径规范、TypeScript、Vite 正式构建）。
- `node frontend/scripts/check_config_sync_v0.9.318.mjs`：通过。
- `python -m unittest discover -s tests`：239 项运行，119 项通过、120 项按环境跳过，无失败。
- `git diff --check`：通过。
- Go `TestWarpPruneSelection`、`TestWarpPruneProtectsEvidence`：通过（Go 1.27.5 便携工具链）。
- Go 全量 `go test ./...`：在 Windows 工作机长时间无输出后停止，未标记为通过；Linux 全量回归未在本轮执行。
- Playwright 模拟：失败且无有效数据端点可勾选，清理菜单启用；候选表末页按实际 3 行收缩，无分页满页高度预留。

## 环境 1 验收

2026-12-25 北京时间 13:09:47 完成升级。健康接口返回 `ok:true`、`version:0.9.318`、`dns_ready:true`。运行二进制 SHA256：`3a231b649c38d2042510f50e4af9cf64899b07f37f7bcb0b985c7d4dcb5e48e4`；前端资源 178 个，页面包含「失败且无有效数据」和 `reservePageHeight` 修复标记。

- 服务：FoXray、独立 DNS、Xray、WARP、dnsmasq 均 active；Xray、WARP、dnsmasq PID 未变化。
- DNS：1057 和 53 的 UDP/TCP 检查 8/8 成功，升级记录中的 1053 检查 4/4 成功；合计 12/12。
- 业务：百度和 Cloudflare 的 DNS 检查全部有答案；普通 HTTPS 检查通过；`https://192.168.1.8:18443/api/health` 返回 200。
- 数据：两份 SQLite `PRAGMA quick_check` 均为 `ok`。升级后 `latency-history.sqlite3` 的 WAL 继续写入；未执行清理、复测、优选或端点切换。
- 安全与回退：`/api/warp/scout`、`/api/warp/quality` 未认证访问返回 401；两个升级保护定时器均 inactive；错误级日志 0。

## 变更边界

本轮没有在生产真实触发端点清理，因此清理资格的保护逻辑以本地 Go 单测、前端浏览器模拟和正式资源核对为证据；当前端点、成功官方记录、成功历史和有效指标仍受保护。环境 2 未部署。
