# v0.9.319 验收

## 本地验证

- `go test ./...`（backend，Go 1.27 工具链）：通过。
- `npm run build`（frontend）：通过，包含半径规范、TypeScript 和 Vite 正式构建。
- `node frontend/scripts/check_config_sync_v0.9.319.mjs`：通过。
- `python -m unittest discover -s tests`：239 项运行，119 项通过，120 项按环境跳过，无失败。
- `git diff --check`：通过。

覆盖重点：可靠域名、IP 回退、DNS 唯一映射、无映射原因、域名状态筛选、实时拓扑容量边界、节点/连线响应上限和参数组合。

## 环境 1 验收

部署完成后补录版本、包摘要、健康接口、五个关键服务、DNS UDP/TCP、管理 HTTPS、监控写入、数据库 quick_check、回退记录和未覆盖项。环境 2 本轮不操作。