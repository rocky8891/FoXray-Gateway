# FoXray Gateway v0.9.274 验证记录

- Windows Go 1.27 全包测试与 go vet 通过。Linux amd64 无 CGO 构建通过。Linux 普通用户执行回退测试出现计划权限校验失败，按 CI 要求在隔离的 WSL 中以 root 执行完整 gateway 测试通过。
- Python unittest 发现 64 项，61 项通过、3 项跳过。安装器 --plan 通过。
- 实际 Xray 只做合成配置校验，72/72 通过。覆盖范围与局限见[架构检查记录](ARCHITECTURE_REVIEWS.md)。
- 正式前端构建、圆角检查和 TypeScript 编译通过。Playwright 使用模拟 API 检查 1440 px 暗色和 390 px 亮色，用户名、长账号、键盘导航、Esc、操作日志、全局设置、修改密码弹窗、外链目标均通过。在 Xray、WARP、WireGuard 三个监控页面核对趋势卡片移除了记录间隔入口，汇总窗口仍可选 60 秒。未操作真实账户或提交生产规则。
