# FoXray Gateway 产品架构

适用 v0.9.277。这里维护当前实现。历次检查的证据、适用范围和遗留问题见[架构检查记录](ARCHITECTURE_REVIEWS.md)。版本对应的功能说明见[产品手册](PRODUCT_v0.9.277.md)。

## 进程与数据路径

```mermaid
flowchart LR
    UI[React 控制台] <-->|管理 API| M[foxray.service]
    M --> P[分流规则编译和草稿模拟]
    P -->|核心预检| X
    P -->|DNS 策略投影| D[foxray-engine.service / Xray]
    M -->|策略准备和提交| D[foxray-dns.service]
    M -->|配置接管| K[内核策略路由与 nftables]
    L[客户端和本机] --> F[dnsmasq]
    F -->|系统入口 1057| D
    L -->|接管的 DNS| D
    D -->|代理或指定节点| X
    D -->|直连或私有上游| R[DNS 上游]
    D --> W[WARP]
    K --> X
    K --> W
    K --> G[WireGuard]
    X --> W
    X -->|决策回调| M
    D -->|解析观测| M
    M --> H[(监控历史库)]
    M --> O[(操作与已读状态库)]
```

管理服务提供页面、认证、策略、任务、采集和查询。Xray、独立 DNS、WARP 各自运行。WireGuard 主要在内核处理。Komari 独立部署，管理端提供接入。独立 DNS 未启用时仍有进程内解析路径。具体服务启用状态需在目标环境核对。

## 保存分流策略

1. [管理端](../backend/internal/gateway/xray_settings.go)串行处理变更，合并已有配置，检查节点、规则集和 Geo 标签。[规则集](../backend/internal/gateway/rule_sets.go)确定启用顺序、显示优先级和默认动作。[分流编译器](../backend/internal/gateway/routing_plan.go)统一规则顺序、排除、优先级与默认动作。DNS、Xray 与仅 WARP 模式按各自能力投影。
2. [核心生成器](../backend/internal/gateway/proxy.go)插入探测及智能 DNS 入口，解析规则出口，在对应代理规则前插入更窄的 QUIC 阻断条件。主体使用 P 编号，派生标识加 `.quic`。旧版 IPv4 兜底用 `legacy.default.<序号>` 保留原范围。最终默认动作由生成器决定。IPIfNonMatch 要保留解析后二次匹配，解析失败时首出站与默认动作一致。
3. [回调](../backend/internal/gateway/routing_webhook.go)仅附加观测信息。策略摘要和规则指纹标识当次配置下的事件。显示顺序变化后，历史归因使用决策当时的快照。预检检查标识和出站引用，再运行真实 Xray 配置测试。通过后准备 DNS 监听、旁路和核心。核心重启或 TUN 检查失败会尝试恢复旧文件和运行状态。
4. 启用接管、保存配置并同步 DNS。已通过代理控制流程提交的配置无需外层再次提交。[DNS 控制器](../backend/internal/gateway/dns_manager.go)按策略摘要 prepare、commit 或 refresh，失败时尝试 abort，核验摘要与监听。各服务分别生效，排障需要检查实际核心、接管和 DNS 三者。

## DNS 选择与业务流量

| 路径 | 输入与边界 | 代码 |
| --- | --- | --- |
| 系统 DNS 1057 | 依据主机路由和接管状态转至对应解析器，未接管时使用私有或系统直连上游 | [system_dns.go](../backend/internal/gateway/system_dns.go) |
| 智能 DNS 1053 | 域名指定上游优先。私有域名和有效的显式规则先于强制代理。通用 GeoIP 不参与域名判断，针对原 DNS 地址的 IP 规则须限定 53。指定节点通过本机探测入口连接，失效时拒绝请求。自定义 VPN 排除域名直连且不跨组。默认直连和兼容直连清单通过 dns_direct_fallback 控制是否允许代理组备用，缺省开启，组内冷却不改变组间顺序 | [lan_dns.go](../backend/internal/gateway/lan_dns.go)、[策略投影](../backend/internal/gateway/dns_runtime_policy.go) |
| WARP 局域网 | 原始端口 53 按智能或强制模式重定向到 1055 或 1056，直接访问内部监听会被丢弃 | [warp_host_mode.go](../backend/internal/gateway/warp_host_mode.go) |
| 仅 WARP 1054 | 使用活动策略和 DNS 应答维护的地址集。端口条件与 ICMP 专用规则不选择 DNS 上游。仅 WARP 无法指定 Xray 节点或识别应用协议 | [warp_host_dns.go](../backend/internal/gateway/warp_host_dns.go)、[内核策略](../backend/internal/gateway/warp_routing_policy.go) |
| Xray 业务 | 按实际网络、端口、协议和目标匹配。代理 QUIC 阻断与覆盖 UDP 443 的普通规则分别受原匹配条件和顺序约束 | [custom_rules.go](../backend/internal/gateway/custom_rules.go) |

## 监控、存储和界面

- 管理服务读主机计数器、服务统计及连接信息。监控库 `latency-history.sqlite3` 保存主机、流量、延迟和连接历史。[主机图](../backend/internal/gateway/host_chart_history.go)使用数值派生表。[流量记录](../backend/internal/gateway/traffic.go)按对象存储时间、上下行量和采样时长。历史写入间隔在监控设置调整。趋势卡片的汇总窗口只控制曲线。每日样本规模取决于活动对象数和实际记录间隔，文件增量还受索引、保留期、WAL、空闲页等影响。
- [日志已读状态](../backend/internal/gateway/log_read.go)使用 `operation-history.sqlite3` 中的 `log_read_cutoffs` 和 `log_read_entries`，在同一安装的管理用户之间共享。操作日志自动已读。
- DNS 观测和代理拓扑使用有界内存窗口。暂停页面冻结展示，关闭对应采集开关后清空窗口。核心出站选择、隧道实测流量和业务访问成功分别判定。[WARP 关联](../backend/internal/gateway/proxy_observations.go)遇到多个未关联候选时不按时间最近强行配对。仅凭隧道地址无法还原客户端。优先匹配 DNS 流、NAT 记录及 Xray 套接字。每条核心事件只匹配一次。
- [顶栏用户菜单](../frontend/src/management_security.tsx)读取管理会话已有用户名，复用[操作菜单](../frontend/src/action_menu.tsx)与页面导航。外部主页和反馈链接固定指向公开项目，不携带会话或配置。关闭认证时隐藏菜单。

## 分流模拟

控制台通过 POST /api/rulesets/simulate 提交目标和白名单中的规则草稿字段。[模拟入口](../backend/internal/gateway/routing_simulation.go)复用规则引用还原、Geo 展开、智能 DNS 决策、核心 TUN 规则与 WARP 地址集匹配。只读取本地规则和已生效的节点端口。相同条件与本次目标命中冲突用于提醒，不能穷举正则交集。结果只描述给定条件，不写入观测和配置。实际出口需以核心回调或隧道证据核实。

## DNS 入口的验收边界

[局域网 DNS 接管](../backend/internal/gateway/lan_dns.go)受接口和来源范围限制。VPN 客户端访问网关局域网地址时可能首先进入 dnsmasq。跨接口 TCP 接收依赖实际监听范围，按入口分别检查 TCP、UDP，详见[现场复验](DEPLOYMENT_v0.9.276.md)。

## 维护

每次深度检查先读本文和检查记录，对照当前工作副本与对应环境。新增结论附代码入口、证据、适用版本和验证边界。架构变化在同一改动中更新本文、受影响图表和版本手册，再追加检查记录。历史证据保留原时间与版本。

## v0.9.276 诊断联动
代理页持有草稿，分流模拟通过 React 回调传递查询参数。诊断入口不提交草稿或自动发包。网关测试沿用诊断 API。客户端选择下载[探针](../frontend/src/dns_probe_v0.9.277.py)，从终端向指定服务器发出 UDP/TCP A 查询。[报告导入](../frontend/src/dns_client_probe.tsx)只在浏览器校验格式、域名与地址。网关不保存或认证此报告。

## v0.9.277 弹窗组件

管理端通过 [Modal 和 Confirm](../frontend/src/ui.tsx) 共用原生对话框。标题、说明、内容和底部操作的布局由 [modal.css](../frontend/src/modal.css) 统一管理。常显说明由 intro 或 ModalNote 渲染。应用内离开草稿及日志批量标读由 Confirm 处理，刷新与关闭页面保留浏览器的 beforeunload 确认。
