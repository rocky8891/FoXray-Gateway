# 变更记录

## [v1.0.6](release-notes/v1.0.6.md) · 2027-01-02

智能 DNS 自动缓存公网直连的 A、AAAA 和带有效 SOA 的否定应答。DNS分流拓扑按当前窗口显示命中次数，查询详情区分缓存与上游应答。

## [v1.0.5](release-notes/v1.0.5.md) · 2026-12-29

统一 DNS、代理、WARP 及分流模拟的规则显示名。自动派生的 QUIC 阻断使用红色「优先级 · 规则名（QUIC）」，悬停说明原因。

## [v1.0.4](release-notes/v1.0.4.md) · 2026-12-29

代理分流按命中时的配置显示真实规则名，派生 QUIC 阻断保留父规则名称。仅改名也会刷新快照，先前的记录仍可按原名筛选。

## [v1.0.3](release-notes/v1.0.3.md) · 2026-12-29

优先显示 DNS 和代理实时拓扑，缩减背景和全局状态传输；统一查询与连接详情，识别 WireGuard 广播和组播系统服务。

## [v1.0.2](release-notes/v1.0.2.md) · 2026-12-29

精简 DNS 与代理实时拓扑，优化路径筛选和刷新。访问本机归入系统流量，连接记录按真实动作区分同名规则。

## [v1.0.1](release-notes/v1.0.1.md) · 2026-12-29

代理实时拓扑区分业务和系统流量，补充 WireGuard 局域网出口及 WARP 检测证据，区分配置绑定与实际出口。

## [v1.0.0](release-notes/v1.0.0.md) · 2026-12-28

首个 1.0 正式版沿用现有网关功能，统一在线安装、源码交付、升级校验和文档。当前维护版本以 [GitHub Releases](https://github.com/rocky8891/FoXray-Gateway/releases/latest) 为准。历史设计依据见[架构检查记录](docs/ARCHITECTURE_REVIEWS.md)。
