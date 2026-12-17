# FoXray 架构检查记录

按检查日期追加。当前行为以[产品架构](ARCHITECTURE.md)为入口。每次记录版本、问题、源码与实测依据、结论、未验证范围和复验方法。只记录脱敏证据。

## 2026-12-16 · v0.9.273 分流保存失败

环境 1 的 137 条候选规则出现 63 组重复标识。62 组来自 QUIC 复制父规则标识，一组来自回调层重复生成 default。撤回指定节点仍报重复 P2。真实核心对脱敏投影同时修正两处后校验通过。现用配置可用，两个 DNS 入口的三域名双协议检查共 12 次获得应答。不能由此证明候选出口已经生效。

- 分流入口见 [proxy.go](../backend/internal/gateway/proxy.go) 和 [routing_webhook.go](../backend/internal/gateway/routing_webhook.go)。旧版 fallback 只覆盖 IPv4，兼容时保留其语义。
- 独立 DNS 规则集投影缺少 profile，特定全局模式会显示错误的优先级。仅 WARP 的 ICMP 规则会误影响 DNS。不同客户端访问同一目标时，最近时间不足以证明连接归属。
- 旧版自定义 VPN 域名排除可能只使业务直连，DNS 仍走显式节点。默认直连允许 DNS 跨组回退。排查时分别核对解析路径、入口、核心选择与真实隧道事件。

## 2026-12-16 · v0.9.274 生成器与观测复验

[回归用例](../backend/internal/gateway/routing_validation_test.go)组合三个模式、三个解析策略、两个默认动作、QUIC 两种状态以及两个节点。72 组均通过 Linux 测试。用合成目标、合成节点和临时回调地址对环境 1 的实际 Xray 执行配置校验，72 组均通过。另验证了仅 WARP 的 ICMP 隔离、预检失败保护和并发候选冲突。尚未对生产业务主动切换指定节点。

新检查时先复核当前版本和启用模式。使用同一测试时可用环境变量 `FOXRAY_XRAY_BINARY` 指向隔离环境的核心。DNS 测试分别覆盖系统入口和实际接管入口，规则顺序、策略版本、入口、实际出口分别取证。

## 2026-12-17 · v0.9.274 双环境入口复核

[仅 WARP 接管规则](../backend/internal/gateway/warp_host_mode.go)把局域网原目标端口 53 的请求重定向到智能模式 1055 或强制模式 1056，拒绝其他直接访问。检查[独立 DNS 监听](../backend/internal/gateway/dns_worker.go)后，按实际模式选取回环探测入口。局域网从受管客户端查询 53 验证。环境 2 观察到接近 3 秒的应答，短超时测试和服务失败要分别记录。详细结果见[部署验收](DEPLOYMENT_v0.9.274.md)。

## 2026-12-17 · v0.9.275 分流编译、DNS 与 WARP

- [共用规则](../backend/internal/gateway/routing_plan.go)向核心、历史推断、DNS 和 WARP 输出同一活动规则顺序。旧版 IPv4 兜底不再当作任意 DNS 域名。私有上游最长后缀优先。DNS 进程收到排除域名和禁止跨组回退标志。省略新字段的旧版策略仍可加载。
- [连接归因](../backend/internal/gateway/proxy_observations.go)优先核对 DNS 流、原始 NAT 记录与套接字。发现曾经将已匹配回调复用到另一个同目标连接。现在只允许未关联事件参与，缺失时间戳不扩大搜索范围。隧道地址只作为地址证据。缺少进程、原始元组或回调仍可能无法确认入口。
- [草稿推演](../backend/internal/gateway/routing_simulation.go)只处理分流字段，不读取节点密钥，不调用系统维护。冲突检查覆盖相同选择条件和当前输入的优先级遮蔽，不穷举正则、不同网段交集或连接复用。
- [专项回归](../backend/internal/gateway/routing_policy_unified_test.go)覆盖排除域名、上下游优先级、回退、冷却、重复归因、草稿推演、只读与普通 HTTP 入口。两环境的实际 Xray 对 72 组合成配置分别通过校验。复验可用 TestCheckRouteMatrix 和 FOXRAY_XRAY_BINARY。未把合成配置应用到现场。

## 2026-12-17 · v0.9.275 升级与 DNS 入口

[部署验收](DEPLOYMENT_v0.9.275.md)核实了两个环境实际监听、进程和两类客户端请求。检查 VPN 客户端问题时，先确认入接口及其是否命中 lanDNSCaptureRules。没有命中接管时，需分开验证 dnsmasq 监听、TCP 握手、TCP DNS 应答、UDP DNS 应答。目标网关回环测试通过不能验证跨接口路径。隔离复现使用两个临时网络命名空间和静态测试域名，结论只适用于现场版本和所测拓扑。

## 2026-12-17 · v0.9.276 DNS 入口与实测
[模拟](../frontend/src/route_simulation.tsx)经 XrayPage 向 [DNS 诊断](../frontend/src/dns_diagnostic.tsx)带入查询，反向复用弹窗。切换目标域名清空旧业务 IP。用 ui_regression_v0.9.276.cjs 验证草稿、网关代测、下载与导入。报告不能证明加密 DNS 和浏览器行为。
环境 1 的 vpm 会重定向部分本机和 LAN 访问，拒绝测试须在重定向前核对规则，不能用网关自身查询代表非 VPN 来源。现场验证及回退见[部署记录](DEPLOYMENT_v0.9.276.md)。
