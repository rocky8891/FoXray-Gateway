# v0.9.322 验收

## 本地

- 前端 `npm --prefix frontend run build`。
- Go `vet`、Linux amd64 构建和 gateway 针对性测试。
- `git diff --check`。
- 质量口径、窗口按需扩容、临时排障自动恢复测试。

## 环境 1

- `/api/health` 返回 `version: 0.9.322` 且 `dns_ready=true`。
- 管理 HTTPS、DNS 53/1053/1057 UDP/TCP、代理、WARP、WireGuard、dnsmasq、Komari 均通过。
- Xray、WARP、WireGuard、dnsmasq、Komari 原进程不因管理升级被重启，除非升级记录明确说明。
- DNS 与代理拓扑质量统计排除非业务记录；域名回填和关闭状态正确；IPv6 来源展示不截断。
- 15/30/60 分钟临时排障采集能开启，结束后恢复原拓扑设置并生成只含统计状态的报告。
- `service_memory_samples` 继续每 5 分钟写入，长期观测以同一 `(pid, started_us)` 代次的 API/SQLite 数据为准。

未覆盖：10 万条高峰同时浏览器渲染、所有浏览器内核像素差异及环境 2 现场验收。
