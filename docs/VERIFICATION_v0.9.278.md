# FoXray Gateway v0.9.278 验证记录

监控用例与合成数据结果见[架构检查记录](ARCHITECTURE_REVIEWS.md)。安装验收步骤见[部署记录](DEPLOYMENT_v0.9.278.md)。

2026 年 12 月 17 日。v0.9.278 的 Windows Go 全包测试、Go vet、Linux amd64 网关测试通过。Python 测试共 60 项，通过 57 项，跳过 3 项。安装脚本语法和 --plan 通过。

正式前端构建、圆角和配置同步检查、Playwright 全套界面回归通过。额外使用模拟数据在 1440px 和 390px 验证 WARP 流量与探测筛选、Xray 连接质量、WireGuard 流量，共 8 项通过。模拟验证不代表已测量生产环境全天资源变化。
