# FoXray Gateway v0.9.276 验证记录

2026-12-17。Windows Go 全包测试与 vet 通过，Linux amd64 gateway 测试通过。Linux 安装器语法和 --plan 通过，Python 回归通过 57 项，跳过 3 项。前端正式构建和配置同步检查通过。

Playwright 以合成会话和 API 运行 1440、390 像素专项回归，检查双向带参、域名变化、草稿保持、禁用错误输入、下载内容与源码一致、客户端报告校验与独立展示。客户端脚本在 Windows GoHome 上对原网关和 VPN 接口各做过 UDP 与 TCP A 记录查询。未覆盖浏览器加密 DNS 或所有客户端系统。
