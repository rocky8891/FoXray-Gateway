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

[仅 WARP 接管规则](../backend/internal/gateway/warp_host_mode.go)把局域网原目标端口 53 的请求重定向到智能模式 1055 或强制模式 1056，拒绝其他直接访问。检查[独立 DNS 监听](../backend/internal/gateway/dns_worker.go)后，按实际模式选取回环探测入口。局域网从受管客户端查询 53 验证。环境 2 观察到接近 3 秒的应答，短超时测试和服务失败要分别记录。详细结果见部署验收（历史文件 `DEPLOYMENT_v0.9.274.md`）。

## 2026-12-17 · v0.9.275 分流编译、DNS 与 WARP

- [共用规则](../backend/internal/gateway/routing_plan.go)向核心、历史推断、DNS 和 WARP 输出同一活动规则顺序。旧版 IPv4 兜底不再当作任意 DNS 域名。私有上游最长后缀优先。DNS 进程收到排除域名和禁止跨组回退标志。省略新字段的旧版策略仍可加载。
- [连接归因](../backend/internal/gateway/proxy_observations.go)优先核对 DNS 流、原始 NAT 记录与套接字。发现曾经将已匹配回调复用到另一个同目标连接。现在只允许未关联事件参与，缺失时间戳不扩大搜索范围。隧道地址只作为地址证据。缺少进程、原始元组或回调仍可能无法确认入口。
- [草稿推演](../backend/internal/gateway/routing_simulation.go)只处理分流字段，不读取节点密钥，不调用系统维护。冲突检查覆盖相同选择条件和当前输入的优先级遮蔽，不穷举正则、不同网段交集或连接复用。
- [专项回归](../backend/internal/gateway/routing_policy_unified_test.go)覆盖排除域名、上下游优先级、回退、冷却、重复归因、草稿推演、只读与普通 HTTP 入口。两环境的实际 Xray 对 72 组合成配置分别通过校验。复验可用 TestCheckRouteMatrix 和 FOXRAY_XRAY_BINARY。未把合成配置应用到现场。

## 2026-12-17 · v0.9.275 升级与 DNS 入口

部署验收（历史提交 `c893379:docs/DEPLOYMENT_v0.9.275.md`）核实了两个环境实际监听、进程和两类客户端请求。检查 VPN 客户端问题时，先确认入接口及其是否命中 lanDNSCaptureRules。没有命中接管时，需分开验证 dnsmasq 监听、TCP 握手、TCP DNS 应答、UDP DNS 应答。目标网关回环测试通过不能验证跨接口路径。隔离复现使用两个临时网络命名空间和静态测试域名，结论只适用于现场版本和所测拓扑。

## 2026-12-17 · v0.9.276 DNS 入口与实测
[模拟](../frontend/src/route_simulation.tsx)经 XrayPage 向 [DNS 诊断](../frontend/src/dns_diagnostic.tsx)带入查询，反向复用弹窗。切换目标域名清空旧业务 IP。用 ui_regression_v0.9.276.cjs 验证草稿、网关代测、下载与导入。报告不能证明加密 DNS 和浏览器行为。
环境 1 的 vpm 会重定向部分本机和 LAN 访问，拒绝测试须在重定向前核对规则，不能用网关自身查询代表非 VPN 来源。现场验证及回退见Git 历史 a98311d:docs/DEPLOYMENT_v0.9.276.md。

## 2026-12-17 · v0.9.277 活动连接和流量趋势的零值

- 北京时间，环境 1。两图按峰值、波形和流量总量匹配。连接图取 10:32 后至 16:32 的整分钟点，流量图取 10:34 至 16:34。截图没有显示范围边界秒数。现场均为 10 秒采集、60 秒历史记录。界面所选 30 秒是请求窗口，6 小时范围还受 600 点及历史间隔约束，实际 60 秒。环境 2 的连接历史间隔为 30 秒，不能直接套用环境 1 的统计。
- [业务计数](../backend/internal/gateway/connections_business.go)从 nft 读取 TCP/UDP 最近报文。[活动判断](../backend/internal/gateway/connections.go)要求 60 秒内有包，排除 CLOSE、TIME_WAIT 和 LAST_ACK。[业务历史](../backend/internal/gateway/connections_history.go)对健康空轮记录零，跳过不可用或延期的轮次。[连接峰值](../backend/internal/gateway/connections_peaks.go)先按同轮合计，再取区间最大。连接卡片标题的历史范围条数和字节来自[明细与当前快照](../backend/internal/gateway/connection_history_page.go)，与分钟曲线及接口计数口径不同。
- 查 business_peaks 的空 device、protocol、node，按模块各 360 个点，每点 5 至 7 轮。WireGuard 有 198 个零，峰值 12。按协议复核 15:12 至 16:25 的 7 组间隔 12 分钟的单连接尖峰均为 UDP，每组占两个分钟点。历史明细表在该时段无记录，无法确认发起程序。WARP 无零点。xray-proxy-v2 仅计[确认代理出站](../backend/internal/gateway/connection_routing.go)，全部 360 点标记 partial。12:00、12:01 和 14:11 至 14:13 共 5 个零点均有出口字节，不能据此判定无流量或断线。历史 partial 标记没有细分原因。
- [流量采集](../backend/internal/gateway/traffic.go)读 Xray 出口、WARP 与 WireGuard 接口计数，以增量和实际秒数计算速率。按写入时间将 traffic_samples 以 60 秒[分组](../backend/internal/gateway/traffic_rollup.go)，求 SUM(up/down)、MAX(up_peak/down_peak)，多目标按方向取单目标最高采样速率。[图表](../frontend/src/flow_chart.tsx)遇缺桶留空，标题取实时速率。小于 50 B/s 显示为 0.0 KB/s。WARP 360 条原始记录合并为 359 点，无双向零点，10 点双向均低于 50 B/s。11:24 无落点与管理服务切换吻合。11:59:20 的 10 秒全零记录和同分钟正常记录合并。15:24:37 前约 60 秒仅各 76 字节，峰值各 7.6 B/s。
- [WARP 探测器](../backend/internal/gateway/warp_monitor.go)每 5 秒检查是否到期，按实际触发时刻加 60 秒计算下次到期时间。latency_stats 完整落入窗口的 68 组共 340 轮，首末时间计算平均间隔 62.94 秒，1020 次尝试成功。16:39:03 至 16:39:09 只读比对探测进程、相关 TCP 套接字与隧道接口增量，确认探测形成突发。另见 UDP 123 双向各 76 字节。周期错开可解释多数谷底，不能逐点反推历史流量来源。复核时比较真实字节、采样秒数、峰值、partial、observations、服务切换时间和探测轮次。生产环境仅只读检查。

## 2026-12-17 · v0.9.277 Xray 活动连接 partial 复核

- [采集器](../backend/internal/gateway/connections.go)在[单个内核计数集合](../backend/internal/gateway/connections_business.go)达到 4096 条，或[未确认出站的活动连接](../backend/internal/gateway/connection_routing.go)数量大于零时标记 partial。只有确认的代理连接进入计数。[分钟聚合](../backend/internal/gateway/connections_peaks.go)对 partial 取逻辑或，连接数另取同轮总数的峰值。[页面](../frontend/src/connections.tsx)只要范围内有一个这样的点即提示。不可用和延期的采集轮次另行跳过。历史表未保留每轮原因或未确认数。
- 环境 1 北京时间 10:32 后至 16:32 的 360 个分钟点共 2136 轮，355 个分钟点有已确认代理连接。16:47:45 至 16:48:55 每 10 秒读取 nft 的 vpm-tun 各集合大小和 routing.sock 的 /status，单集合最大 36 条，received 和 identified 同步从 772 增到 774，规则快照 missing 为 0。16:47 及 16:48 的 business_peaks 模块合计均为 6 轮、峰值 1、partial=1。现场支持有活跃连接未能确认出口的解释，无法据此逐项还原早先 360 点。
- [回调](../backend/internal/gateway/routing_webhook.go)的 identified 表示收到的事件带有规则和策略标识，不能证明每条内核连接都有匹配。回调证据限最近 600 秒，[访问日志](../backend/internal/gateway/connection_routing.go)限 60 秒，按协议和源、目的 IP 与端口关联。过期、键不一致或冲突是可能原因，未锁定具体连接。

## 2026-12-17 · v0.9.277 出口证据有效期与连接复用复现

- 环境 1 只读运行 conntrack -L -o extended,id，并与 vpm-tun 最近 60 秒 nft 记录在现场匹配，仅返回汇总。18:45:41 抽样 5 条均有对应内核 ID。单次抽样不能证明所有连接可获得稳定的 ID。
- 在 Go 临时 overlay 中使用 routeTestRow、routeTestEngine 和真实 [routeObserver.hints](../backend/internal/gateway/routing_webhook.go) 与 [classifyXrayRoute](../backend/internal/gateway/connection_routing.go)。只有 601 秒前的代理回调时，仍活跃的行返回未确认。模拟同五元组新连接，只有 30 秒前旧连接的代理回调时会被判为代理。再加当前直连回调后返回未确认。三种机制已复现，原分钟数据不能判定各自占比。
- 建议在连接首次获得有效证据时记录出口，按协议、源和目标地址端口、连接跟踪 ID 及连续观测区间判断能否沿用。连接关闭、观测中断、身份改变或证据冲突时停止继承。新连接只接受本次生命周期内的证据。代理数、尚未确认出口的活跃数、计数集合饱和及采集失败分开记录，保留旧历史的不确定性。
- 对照模型使用合成连接代次和事件时间，覆盖长连接、关闭、观测中断、无 ID、端口复用、新连接直连、证据冲突及回调迟到共 8 项。原有 3 项路由测试通过。此模型仅验证判断规则，尚未接入生产采集器或验证真实连接代次识别。

## 2026-12-17 · v0.9.277 监控历史兼容性及查询预算复核

- [建表](../backend/internal/gateway/connections_history.go)中的 business_peaks 为 10 列，[写入](../backend/internal/gateway/connections_peaks.go)使用无列名的 10 值 INSERT。提取当前源码这两条 SQL，在 Python 内存 SQLite 分别创建原表、添一个带默认值的普通列、保持原表另建独立表。对同一键执行两次写入，原表和独立表对照均为 count=3、observations=2。直接加列后旧 SQL 报 11 列只提供 10 个值。该实验仅验证 SQL 兼容性，完整升级及回退仍待产品集成验证。
- [分桶](../backend/internal/gateway/monitor_runtime.go)按单序列约 600 桶规划。[响应](../backend/internal/gateway/history_response.go)保护为总点数 12000 和压缩前 8 MiB。[入口](../backend/internal/gateway/http.go)结合 [App 初始化](../backend/internal/gateway/app.go)对历史重查询使用 2 个并发名额、1.5 秒排队和 5 秒上下文。[页面](../frontend/src/ui.tsx)已检查历史版本并复用部分流量区间。预算不等于实际性能，未进行生产压力测试。
- 后续工作见[监控优化实施顺序](MONITORING_OPTIMIZATION_PLAN.md)。本轮只完成方案和隔离 SQL 核验，未变更应用架构或部署。

## 2026-12-17 · v0.9.278 开发稿 监控采集与图表本地验证

- [采集入口](../backend/internal/gateway/connections.go)复用主机 conntrack 扫描，优先 extended,id，失败后兼容 extended。[连接归属](../backend/internal/gateway/connection_lifecycle.go)按连续观测和本代证据判断。隔离回放覆盖跨 600 秒、换代、直连、冲突、关闭、中断、无 ID 和迟到。缺少 ID 时只用新证据。快速复用、无实际创建时间或同秒事件仍可能无法区分。
- [WARP 探测](../backend/internal/gateway/warp_monitor.go)将已建立套接字信息传给管理端，临时字段不会进入测量结果。结合报文时间与五元组标记匹配行。筛选改变的是连接详情、条数及匹配字节，活动连接曲线和流量总量不扣减。未给普通 UDP、ICMP、Xray 独立入口和客户端后台连接按地址打标。
- [历史扩展表](../backend/internal/gateway/connections_peaks.go)与原峰值同事务落库。失败轮保留空值，旧数据仅提供可证明的统计。均值按采样周期加权，sample_seconds 是采样权重。仅模块汇总记录异常轮次，筛选维度不能用于反推模块级出口确认率。[测试](../backend/internal/gateway/monitor_accuracy_test.go)覆盖 SQLite 旧字段插入、失败空桶、留存清理、检测标记及筛选前后对账。
- 本机合成 43200 个一分钟窗口，单模块单查询，含原业务样本、峰值和质量记录。调用 businessHistory 各 5 次，6 小时耗时 3～29 ms，24 小时 5～12 ms，7 天 46～66 ms，30 天 276～299 ms。仅测查询函数。未覆盖现场接口网络时间、多用户写入压力与 24 小时资源增长。
- Windows Go 全包、Linux amd64 网关回归、Go vet、正式前端构建、配置同步检查和 Playwright 回归通过。Linux 需从网关包目录以有权创建 root 所有回退计划的测试身份运行。路由回调测试首次出现空快照，单项连续 5 次和全量重跑通过，原因未稳定复现。Linux Python 回归 60 项，57 通过，3 跳过。另以合成数据在 1440 和 390 像素验证低速、零值、缺测、峰值切换、连接统计与 WARP 检测筛选。
- 仍需真实 Xray、隧道、升级回退与双环境观测验收。本次没有发布、部署或修改线上配置。旧版正式发行入口保持 v0.9.277。

## 2026-12-17 · v0.9.278 双环境监控上线

- [主机采集](../backend/internal/gateway/connections.go)调用 [hostTracks](../backend/internal/gateway/connection_lifecycle.go)，依赖系统 conntrack 命令。环境 2 原有内核跟踪项、缺少用户态命令，旧版主机峰值为空。新表记录 9 轮失败。补齐 conntrack-tools 后 extended,id 和空维度主机汇总恢复。现有安装器（历史文件 `install_v0.9.278.sh`）未显式安装此依赖。新部署需核对工具及权限，主机采集不要求启动 conntrackd。
- [路由回调](../backend/internal/gateway/routing_webhook.go)的 /status 仅统计已收事件。环境 1 收到并识别 450 个事件，仍有 29 轮存在出口待确认。[DNS 进程](../backend/internal/gateway/dns_worker.go)的 dropped 统计队列或投递丢弃，随进程重启清零。复核要同时看解析应答和事件投递。
- 复验时按模块对照 business_quality、business_peaks 和 traffic_samples，检查实际运行文件、DNS 双协议和管理网页资源。详见部署记录（历史文件 `DEPLOYMENT_v0.9.278.md`）和验证记录（历史文件 `VERIFICATION_v0.9.278.md`）。长时负载与全部出口归因未验证。

## 2026-12-17 · v0.9.279 监控卡片与图表

- 服务器、流量、活动连接经 [MonitorActions](../frontend/src/monitor_actions.tsx) 复用 [ActionMenu](../frontend/src/action_menu.tsx)。单选返回图表，多选继续编辑。汇总窗口在弹窗确认后应用，复用原查询。设置表单保留独立设备选择。
- [HostChart](../frontend/src/host.tsx) 使用 linear 和 connectNulls=false。合成样本的活动连接路径有斜线，缺测两侧是分开的路径段。检查时比较统计项、标题与按钮的纵坐标中点。见验证记录（历史文件 `VERIFICATION_v0.9.279.md`）。界面回归使用模拟数据，无法据此判断采集质量。

## 2026-12-17 · v0.9.280 卡片标题与监控工具栏

- PageHeader 和 SettingInfo 共用卡片标题中线。HostStatus 提供时间范围、刷新、导出和布局，useMonitorSections 直接提供布局按钮。图表选项沿用 MonitorActions，连接质量和采样覆盖沿用原查询。此次未修改采集和存储。
- 用本地正式前端和模拟数据核对 43 个页面及视图，覆盖 1440、768、390 px。复验见界面回归（历史文件 `ui_regression_v0.9.280_README.md`）。服务端静态文件与在线检查见部署记录（历史文件 `DEPLOYMENT_v0.9.280.md`）。

## 2026-12-17 · v0.9.280 隧道入口与规则证据复核

- 路径为 [连接采集](../backend/internal/gateway/connections.go) → [双向计数](../backend/internal/gateway/connections_business.go) → [拓扑归因及连线](../backend/internal/gateway/proxy_observations.go) → [连接观测详情](../frontend/src/proxy_live.tsx)。WireGuard 的入包和出包均可产生接口记录。WARP 的入口未确认且规则未采集表示本轮未取得可关联的接管记录、Xray 套接字或隧道地址。
- 环境 1 只读复查，WireGuard 对端有近期握手，间隔 128 秒两方向收发计数均增加。两个命名空间均有双向观测规则。北京时间 22:08:39 核心回调收到和识别各 209 条，只说明回调总体情况。22:09:37 按未确认入口筛选时原 WARP 记录已不在结果中，无法确认单条记录的原始客户端、进程和具体未匹配原因。
- 复验可运行 TestWarpAttribution 和 TestProxyObservation 系列测试。另用隔离合成数据向 observeProxyConnectionsWithAttribution 传入 30 条 WireGuard 和 1 条无归因的 WARP 记录，得到 31 条入口未确认、规则未采集，模块到接口连线为实线。下一轮只补本地地址，同一连接仍被去重，新连接才显示「WARP / 隧道地址」。线上复查需在保留窗口内按入口筛选，在下方记录中查看对应行的「详情 → 依据与限制」。

## 2026-12-17 · v0.9.280 基线的本地界面修订

- [SettingInfo](../frontend/src/ui.tsx)测量相邻文字或控件，使用[全局定位样式](../frontend/src/info_spacing.css)对齐主体右上角。移除了卡片标题居中覆盖，取代上条标题中线约定中关于 ⓘ 的部分。服务器时间范围按普通下拉显示。复验见界面回归（历史文件 `ui_regression_v0.9.280_README.md`）。本次未改动采集、代理或隧道逻辑。

## 2026-12-17 · v0.9.281 原始方向与迟到证据

- 从 connections.go 到 connections_business.go、tunnel_observations.go、proxy_observations.go，再由 proxy_live.tsx 展示。发现 first_seen 原先在拓扑归因之后才由 updateBusinessRates 写入。现按首次采集可用报文时间处理。连续采样可补全，缺测轮保留身份，内核连接 ID 变化视为另一次连接。
- 使用隔离网络空间执行 TestKernelBusinessMetersCountRealTCPUDPBothDirections，验证双栈 TCP、UDP 双向计数与原始方向。TestWireGuardDirectionAndForwarding、TestWarpDelayedProofAndReuse、TestWarpLateSocketMergesExistingCoreOnce 覆盖转发、迟到探测与 DNS、连接复用、冲突和单次合并。复验线上时查看受限路由状态的 rule_snapshots.flow_classes 和被动集合计数。原始事件过期后不能追溯，单独的接口证据不能证明访问成功。

## 2026-12-17 · v0.9.281 WireGuard 访问本机的归因边界

- connections_business.go 的 businessTarget.hooks 对 WireGuard 记录原始方向的 prerouting、forward 和 postrouting，未单独记录 input 本机交付。proxy_observations.go 初始化规则为「未采集」。tunnel_observations.go 的 classifyWireGuard 对仅有入站证据的连接只填写入口和「隧道入站」，出站和出口保留「未确认」。回包不计为原始方向出站。
- 环境 1 只读复验时，用 ip route get 携带来源和入接口区分 local 与 broadcast，用 ss 核对监听进程及已建立套接字，按原始五元组交叉核对双向计数集合。本机管理连接样本均有双向报文，另有网段广播。双向报文不能证明应用请求成功，仅凭缺少转发记录也不能判定本机接收。

## 2026-12-17 · v0.9.281 进程内存排行与 WARP 占用

- [进程排行](../frontend/src/metric_hover.tsx)展示时每轮请求结束 5 秒后再请求 /api/system/processes。[hostTopProcesses](../backend/internal/gateway/host_processes.go) 读取进程 stat 的 RSS 页数，乘系统页大小后除以 MemTotal 换算百分比。此处只展示实时前五名。host_chart_samples 和 host_quality 记录主机内存及采样质量，不能据此还原单个进程的内存曲线。
- 环境 1 北京时间 22:54:52 至 22:57:10 对同一 warp-svc 进程多次采样。RSS 为 500.28 MiB，PSS 约 497.53 MiB，匿名内存 476.64 MiB，其中透明大页 440 MiB。进程峰值 577.84 MiB。主机近 24 小时采样最低可用约 1.62 GiB，1457 个桶中 24 个带缺测标志。
- 复验时用 systemctl show 取 MainPID，核对 /proc 下的 status、smaps_rollup 及服务 cgroup 的 memory.stat、memory.events。透明大页已包含在匿名内存中。服务组和进程内存不能相加。现有数据无法区分业务对象与分配器保留空间，长期趋势需按进程启动时间分段采样。

## 2026-12-17 · v0.9.282 · WireGuard 访问本机

- connections_business.go 为 WireGuard 添加原始方向 input 证据。connections.go 在拓扑锁外调用 confirmWireGuardInputs，复用 warp_proxy_attribution.go 的主机地址或按需读取。在 tunnel_observations.go 中判定本机访问，proxy_observations.go 沿用原有记录和拓扑路径，proxy_live.tsx 增加筛选与说明。
- 隔离测试发现仅比较完整连接状态与 dnat 仍可能纳入重定向报文。按位检查 DNAT 后，TestKernelBusinessMetersCountRealTCPUDPBothDirections 在两个网络命名空间验证 IPv4、IPv6 的 TCP、UDP 收发与 UDP 端口重定向，均符合预期。
- TestWireGuardLocalInputRequiresAssignedAddressAndUpdatesTopology 覆盖地址单独出现、广播、组播、转发与出站冲突、迟到证据补全和筛选缓存。正式构建在 1440 和 390 px 验证拓扑、列表、筛选和详情。只有采集到新证据的连接可判定，无法追补已过期记录。

## 2026-12-17 · v0.9.282 上线复验

- 核验 connections_business.go 安装的 inet foxray_business_v1 集合，与 routing_webhook.go 通过 routing.sock 提供的 rule_snapshots.flow_classes 比对。两机各有 4 个 input 集合。环境 1 走 GoHome 请求管理页时，input 元组与「访问本机」均由 1 增至 2。环境 2 未观察到 WireGuard 业务报文。集合按超时淘汰，拓扑按展示保留窗口统计，两者不保证数量一致。
- 复验监控写入时，按迁移记录核验时间选择新桶，查询 business_quality 对应服务无维度合计及 traffic_samples。主机与三项服务均有新样本。图表采用 flow_chart.tsx、views.tsx、host.tsx 共享的趋势边距与样式，实际汇总粒度随查询结果显示在标题 ⓘ。实测视口、样本和限制见验证记录（历史文件 `VERIFICATION_v0.9.282.md`）。

## 2026-12-18 · v0.9.283 · 无传输出口

proxy_observations.go 和 tunnel_observations.go 对阻断与本机接收使用同一个出口值。proxyObservationPath 使用该值生成节点 ID，view 按节点汇总并保留两条出站连线。proxy_live.tsx 的路径选择、记录和详情使用同一个字段。以合成观测复验，阻断 80 条和本机服务 14 条合为「无」94 条，另有 1 条「未确认」。选择该节点并按「访问本机」筛选返回 14 条。正式前端构建在 1440、390 px 通过验证。部署验证见部署记录（历史文件 `DEPLOYMENT_v0.9.283.md`）。

两机部署后核对运行中程序与网页摘要。环境 1 通过 GoHome 请求管理页后，routing.sock 的 flow_classes 中「访问本机」计数从 1 增至 2。该接口只提供流量类型汇总，无法单独证明出口节点计数。环境 2 检查窗口未观测到该分类。页面计数、筛选和详情验证见本版验证记录（历史文件 `VERIFICATION_v0.9.283.md`）。

## 2026-12-18 · v0.9.283 运行参数与本地监控组合修订

两台仍运行 v0.9.283。以下组合下拉和新装默认值为基于该版本的本地开发改动。monitor_intervals.tsx 按卡片提供组合，data_policy.tsx 读取有效的采集、历史和汇总数值，probe_interval_settings.tsx 使用服务探测参数。monitor_data_policy.go、history_intervals.go 和 refresh_policy.go 分别控制采集与留存、历史和浏览器显示。沿用原来的三个接口与存储结构。

下表单位均为秒。服务器指标与三服务流量使用前两列间隔，活动连接和全局数据使用采集及写入。延迟使用探测和延迟历史。页面刷新按状态、实时指标、历史图排列，曲线汇总独立于页面刷新。

| 参数组合 | 采集 / 历史写入 | 流量汇总 | 主动探测 / 延迟历史 | 页面刷新 |
| --- | --- | --- | --- | --- |
| 高精度排查 | 5 / 15 | 15 | 15 / 60 | 2 / 2 / 5 |
| 日常运行 | 10 / 60 | 60 | 60 / 300 | 5 / 5 / 15 |
| 低资源占用 | 30 / 300 | 300 | 300 / 900 | 15 / 15 / 60 |
| 长期趋势分析 | 60 / 600 | 600 | 600 / 3600 | 30 / 60 / 300 |

- 两环境仅修订 manager-settings.json 与 monitor-data-policy.json 中的目标间隔。环境 1 改动 3 项，环境 2 改动 13 项。保留检测与监控开关、保留天数和容量。环境 2 的 WireGuard 主动探测由 10 秒改为 60 秒。两机依次重启管理服务，健康接口成功，独立 DNS、Xray、WARP 和 dnsmasq 的进程号保持不变。未连续测量重启瞬间的可用性。
- 复验时按序列读取两机近 20 分钟的 host_samples、traffic_samples、business_quality 无维度汇总与 samples，按相邻时间戳差值取整秒。环境 1 前三项分别有 20、100、80 条，环境 2 分别有 20、40、80 条，各序列相邻时间差均为 60 秒。延迟分别有 14、3 条，相邻时间差分别为 300～360、355～361 秒。storeMeasurement 在距离上一代表点达到间隔后，按下一次实际结果建点，间隔内仍更新 latency_stats。记录间隔不能证明每次探测均成功。
- 正式前端构建、配置同步检查、浏览器回归通过。合成接口复验两个入口、三个服务、服务器、主页和全局设置，覆盖选择、单项手改、异常提醒、继承、保留、0 秒暂停、放弃、恢复、单卡与整页保存。1440、768、390 px 下流量卡均为 42 px 控件，分别 4、2、1 列。Go 监控专项通过。Windows 全包命令在测试子进程结束后未退出，终止外层进程。单独执行同次编译的 gateway.test.exe 通过 638 项，跳过 15 项。未在生产环境安装本轮界面。

## 2026-12-18 · v0.9.284 双环境复验

监控参数组合已部署。通过管理入口与发布包比对前端脚本，复验原配置文件摘要、host_samples、traffic_samples 和 business_quality 新记录。两机的日常运行设置保留。覆盖范围见验收记录（历史文件 `VERIFICATION_v0.9.284.md`），回退位置见部署记录（历史文件 `DEPLOYMENT_v0.9.284.md`）。

## 2026-12-18 · v0.9.286 规则订阅与优先级
分流配置 → RuleSubscriptions → previewFeed / updateList → mergeFeed → saveXraySettingsLocked。旧顺序受 layer 控制，切换到手工顺序后来源独立。Geo 定时更新走 installGeoFeed，和手工预览隔离。回退重新合并目标，不恢复旧节点或动作。见 [Go 回归](../backend/internal/gateway/rule_subscriptions_test.go)、浏览器脚本（历史文件 `ui_regression_v0.9.286.cjs`）。复验重点：JSON 乱序、分组策略冲突、旧草稿、Geo 缺标签与手机菜单。线上只校验升级前后规则摘要和服务状态，不实改来源或等待定时下载。

## 2026-12-18 · v0.9.287 固定服务监控分区

MonitoringHub → TrafficPage / History / ConnectionsPage 按固定顺序渲染趋势与明细，MonitorSearchRow 统一放置重置、排序和时间范围。去掉 useMonitorSections 及其 15 秒展示策略轮询。启动时 normalizeRetiredOverview 忽略三服务九视图的旧布局和分区键；展示策略白名单不再接受这些键，旧客户端混合提交时整次拒绝。首页、服务器监控和采集配置仍走原路径。活动连接沿用 useConnectionTableControls：业务明细在分页前按服务端字段排序，默认结束时间降序；隧道诊断只对当前列表排序，默认源地址升序。
复验：[布局迁移回归](../backend/internal/gateway/monitor_layout_test.go)检查旧配置、写入拒绝及无关设置保存；前端回归（历史文件 `ui_regression_v0.9.287.cjs`）的三服务监控及连接用例检查 1440、768、390、320 px 下的单列顺序、控件位置和查询方向。另在合成数据上核验隧道列表、Tab 顺序、自定义范围和服务器布局入口。两台已核对运行程序、网页资源和三类监控写入，见部署验收（历史文件 `VERIFICATION_v0.9.287.md`）。

## 2026-12-18 · v0.9.287 环境 1 主机内存及连接缺测复核

- hostRaw → aggregateHostFields → host_samples / host_quality：主机按 MemTotal − MemAvailable 计算；按 memory_percent_s 加权，限制在相邻时间边界内，避免短桶重复计时。复验时同时取 memory_percent_peak、memory_available_min 和 missing。北京时间 12 月 17 日 20:47 至 18 日 20:47 共 1457 桶，28 桶标记缺测；19:15:49 桶采样峰值 93.37%，最低可用 241.8 MiB，在当晚两次升级之前。
- businessCollect → stageBusinessPeaks → persistBusinessPeaks → business_quality：按模块取 device、protocol、node 均为空的汇总，接口不可观测或计数器读取失败的轮次记入 failed，不是零连接。WARP 在 12:43 至 19:15 共 393 个连续分钟桶 samples=0，failed 合计 2357。同期抽查服务日志见超时与重试；恢复采集和内存回落相近，不能确定因果。
- 当前主机历史不能还原单进程峰值时间。复现时同步取各服务 smaps_rollup 的 PSS、cgroup memory.current、memory.stat 的 anon/file/sock 及内核回收增量；VmHWM 与 memory.peak 为本轮运行高水位，不能按主机历史峰值时刻归因。现场只读，未改变采集策略。

## 2026-12-18 · v0.9.287 环境 1 断网与恢复后的资源复核

- 用户确认 12:42–19:25 外网中断。19:16 是 WARP 连接采集重新出现有效值的时间，不能当成整网恢复。只读查询 host_samples：12:12–12:42 平均可用 1873 MiB，20:21–21:03 平均 1096 MiB；中间有版本切换，差值不能直接归为泄漏。
- proxy.go 的 engineTelemetry → traffic.go 读取本机回环 /debug/vars。仅摘取 memstats 数值，21:02 两次 HeapAlloc 约 75–77 MiB、Sys − HeapReleased 约 185 MiB，与 /proc 的 Xray PSS 约 601 MiB、AnonHugePages 404 MiB 分开看。THP 为 always，max_ptes_none=511。优先隔离复测单进程 THP 策略对驻留、吞吐与时延的影响，不能按大页总量估算节省量。
- 21:03:30/55 按 warp-svc 自身 /proc/PID/fd 与同命名空间 net/udp 的 inode 交集核验：同批 2785 个 UDP 套接字集中到一个目标的 7 个 MASQUE 端口，队列合计约 49 KiB，PSS 约 523 MiB。无断网前句柄基线，无法证明创建时间、用户态占用或泄漏。
- periodic → detect 有批次锁、并发门限；latencyWithClient 正常每轮尝试三次。warpMonitorLoop → isolatedWarpProbeMode 有锁与超时，未连接时跳过独立延迟探测；warpAutomatic 在未连接时跳过自动评估。管理端任务退避与外部核心自身重连是两层。复验应在隔离环境分别模拟单隧道故障、整网静默丢包和恢复，记录每服务内存、套接字、重试数量并核对分流、DNS 和管理可达性。

## 2026-12-18 · v0.9.287 环境 1 冷启动前核对

- system.go 的 SetupWarpNetwork 准备隔离网络，不启动客户端。services.go 的 start / connect 不会设置开机自启；warp_capture_restore.go 在已有接管记录时等待连通。现场隔离网络单元已启用，warp-svc 为 active + disabled，不在 multi-user.target 依赖树。操作日志 12 月 6 日停用自启，12 月 12 日启动、连接。客户端自启与隧道连通须分别验收。
- app.go 初始化 → reconcile.go 的 adoptControl 需要运行中的核心，且冷启动时可能需重建接管表。capture_maintenance.go 的 refreshCaptureAdoption 要求原记录的 PID 匹配且快照校验成功；capture_tun.go 的 ExecStartPost 仅处理 TUN。现场持久摘要符合，管理端和核心均自启但无先后依赖。此为时序风险，未确认复现。
- 复验：systemctl is-enabled、show、list-dependencies 与 systemd-analyze verify 交叉确认；重启后检查管理端健康、接管状态、隔离出口、wg-home 和真实 VPN 客户端 DNS 双协议。旧分流、网关防火墙、WireGuard 旁路单元仍有独立 nft 表，变更前需核对功能重叠。仅做重启前检查，未调整服务或网络。

## 2026-12-18 · v0.9.288 开机接管与端口展开

- SetupCaptureTUN 新增管理服务排序。App.Start 仅为开机失败的可信快照启动有限重试，互斥检查后才可重建规则；维护后轮询单独只读。复验 TestStartupCaptureDelayedCore、TestStartupCaptureFences，真实冷启动及网络就绪时序待用户重启复测。
- normalizeFirewall / normalizeCrossZone → firewallSpecs、crossZoneRules、nativeIPSpecs 和 nativeNFTScript；mergeManagedZoneRows 汇总缺失，firewallMatchedSpan 避免匹配空隙。复验 TestFirewallPortsAndDiagnostics、TestFirewallPortLifecycle。浏览器以合成 API 检查编辑弹窗与变更预览，未在生产新增或删改防火墙规则。

## 2026-12-18 · 环境 1 v0.9.288 重启前对照

- 北京时间 21:38:17，/proc/meminfo 的 MemAvailable 1245 MiB，按 systemd MainPID 读取 /proc/PID/smaps_rollup：PSS / AnonHugePages（MiB）管理 199.7 / 30、独立 DNS 16.8 / 4、Xray 661 / 452、WARP 522.3 / 458、dnsmasq 2 / 0。管理和 DNS 刚升级，Xray、WARP 和 dnsmasq PID 未变。两列存在重叠，不可相加。单次采样不能判定泄漏。
- systemd 已核验隔离网络、WARP、核心、管理服务的顺序，WARP 已加入 multi-user.target 且当前实测出口有效。重启后复查真实启动顺序、接管、DNS、各服务 PSS、THP、WARP UDP 句柄及断网恢复。部署与回退见 记录（历史文件 `DEPLOYMENT_v0.9.288.md`）。

## 2026-12-18 · v0.9.288 环境 1 冷启动后 LAN DNS 失效及 WireGuard 自启失败

- 北京时间 22:08:20 用户重启。隔离网络、warp-svc、核心分别在开机后约 17.57、17.58、23.83 秒启动，管理随后启动；接管记录与核心 PID 一致，IPv4 转发开启。PC 可达管理端，LAN 地址 53 和 1053 的 UDP 超时、TCP 提前关闭；网关经 LAN 地址也失败，回环 53 和 1053 正常。网关自身 HTTPS 和独立 WARP 出口正常。
- DNS 在第 9.84 秒启动，ens16 在第 15.50 秒激活，network-online.target 在第 17.11 秒完成。未配置 topology.json 覆盖。topology.go 的 topologyCache 使用 sync.OnceValues；首次探测无默认路由或 IPv4 时，空 LAN 可能一直保留。lan_dns.go 的 lanDNSClientAllowed → serveUDP / serveTCP 对不被允许的来源分别丢弃请求和关闭连接。仅重启独立 DNS 后 LAN 查询即恢复，符合此时序问题；未直接读取旧进程缓存。已在本机增加启动排序。产品仍需考虑空拓扑的有限重试、旧受管单元兼容及真实 LAN 就绪探测。
- 独立故障：systemd-tmpfiles-setup 退出 73，AVC 拒绝 systemd_tmpfiles_t 创建 foxray_wireguard_runtime_t 目录。两个 wg-quick 的 PostUp → wgnetwork.go:WireGuardNetwork 均因 mkdir 权限不足回退接口。恢复运行目录和两个服务后，另以独立挂载命名空间给 /run 绑定空目录，运行原 tmpfiles 规则。新增目录权限前可重现拒绝，之后成功，属主、模式与标签正确，未清空生产 /run。后续安装预检应覆盖空目录初始化。
- 复验：核对本次启动的单调时间日志、systemctl show 的 Wants/After、服务和接管 PID、SELinux AVC 及目录标签。22:35–22:37 两轮 LAN 侧指定网关 53 端口，四域名各 UDP/TCP，均为 8/8；管理 HTTPS、网关国内外及 WARP 出口通过。22:38:11 另有 1 台 LAN 设备至公网 TCP 443 的 18 条 ESTABLISHED、ASSURED 记录，不能据此判断具体网页结果。工作机仍以原上游为默认网关，两个 VPN 接口近 200 秒无握手。受影响 PC 经网关实际访问、VPN 客户端与加固后的下一次冷启动仍待验证。详见部署与回退（历史文件 `DEPLOYMENT_v0.9.288.md`）。

### 同日重启前后内存对照（MiB）

| 指标 | 21:38:17 | 22:35:55 |
| --- | ---: | ---: |
| MemAvailable | 1245 | 2573 |
| Xray PSS / AnonHugePages | 661 / 452 | 76 / 44 |
| warp-svc PSS / AnonHugePages | 522.3 / 458 | 108.2 / 30 |
| 管理 PSS / AnonHugePages | 199.7 / 30 | 209.1 / 184 |
| 独立 DNS PSS | 16.8 | 18.6 |
| dnsmasq PSS | 2.0 | 2.2 |

按同一 MainPID 取数方法逐服务采样，PSS 与大页不相加。21:03 发现的 warp-svc 大量同目标 UDP 句柄在重启后两次复查均未再出现，进程仅持有 2 个 UDP 套接字。运行时长与流量不同；不能归因于 DNS 修复，也不能证明泄漏或内存导致本次 PC 故障。下次断网对照应随时间同步记录 PSS、大页、套接字、连接和重试，区分高水位与持续增长。

## 2026-12-18 · v0.9.289 候选版 DNS 生命周期联动

- 安装器、upgrade_v0.9.289.py → DNSWorkerUnit，现有网页升级 → 候选程序 SetupCaptureTUN → installExistingDNSOrder。受管 v1 主单元保持兼容，两个专属 drop-in 确保 network-online.target、独立 DNS 和管理服务依次启动；管理停止或重启时保持 DNS 进程。回退嵌入式模式时移除独立单元和受管片段。
- topology.go 的 cachedTopology 遇空接口或网段时最多每秒重试一次，完整快照仍在本进程内复用。workerStatus → dnsLANAddress 复用实际来源检查，maintainDNSWorker → /api/health 报告最近的已确认状态。CheckDNSWorker 读回 systemd 依赖，并在适用时用空问题报文验证本机 LAN UDP 与 TCP 回包，不向上游发送自检请求。
- 复验 TestDNSLifecycleMigrationAndRollback、TestDNSReadinessHealth、独立网络命名空间 TestIsolatedDNSWorkerLifecycle。真实 WSL systemd 用临时单元验证启动顺序和管理独立重启。详见验证记录（历史文件 `VERIFICATION_v0.9.289.md`）。实际主机升级、真实客户端、冷启动尚未验证；显式排除本机地址时必须从受信客户端测。
- 安装验收复核：ServeDNSWorker 能在管理端启动前从磁盘恢复旧策略，仅靠独立 DNS 自检不能确认管理已接入。安装脚本 verify_foxray_dns 在配置 dnsmasq 前还需核对管理端 ok、dns_ready、两端版本及 DNS MainPID；模拟管理不可用、版本错配及 PID 不一致均未通过验收。

### 同日环境 1 部署复核

23:15:30 v0.9.289 实机升级通过。旧网络排序片段与新受管依赖共存。脚本通过 CheckDNSWorker 比对管理单独重启前后的独立 DNS 进程号，LAN PC 双协议连续采样均收到有效应答。dns_worker.go 中队列满或 forwardDNSEvents 向管理端转交失败都会增加 dropped；本次为 8，不能用它推算 DNS 查询失败数，也无法只凭此值区分两条路径。复验可对照同一进程的计数差值、服务日志和客户端探针。详见现场验收（历史文件 `VERIFICATION_v0.9.289.md`）。自然冷启动及真实 VPN 客户端仍待验证。

## 2026-12-19 · v0.9.289 环境 1 内存优化调研

- host_chart_samples 与 host_quality 按 t 关联。12 月 18 日 12:42–19:16，394 桶可用内存斜率 −236.57 MiB/小时。WARP 服务日志与 business_quality 均在 19:16 附近变化。systemd 记录的管理服务重启在 19:25:32，晚于主机内存回升。无服务级同期曲线，不能定位泄漏。
- periodic → detect → latencyWithClient 和 warpMonitorLoop → isolatedWarpProbeMode 分别控制主动检测，不能控制外部守护进程内部重试。23:58:50 起 37 次同进程采样，管理 PSS 均值 210.8 MiB，Xray 76.3，WARP 110.6；现场没有注入故障。
- observationWindow.prepare → copyLocked → 两侧 view → 路径构建。隔离重复 BenchmarkTopologyViewCold、临时改变装填条数并用 pprof alloc_space 归因。结果、复验口径、限制及试验顺序见内存调研（历史文件 `MEMORY_OPTIMIZATION_v0.9.289.md`）。未更改架构、产品或部署。

## 2026-12-19 · v0.9.289 环境 1 定向断网和自然恢复实测

- 00:21:29–00:51:29，仅阻断 warp-svc 隔离上联和 foxray-engine 服务组的公网 TCP/UDP；未断物理网卡。丢包前后合计 260 个 10 秒样本，核对 MainPID、进程启动时间与 cgroup；服务无重启。恢复后两轮代理、隧道及客户端 UDP/TCP DNS 均正常，已撤销并清理实验。
- warpMonitorLoop 的主动探测与 WARP 守护进程内重连独立。按进程 FD 和 netns UDP inode 求交，2→151→150，恢复约 10 分钟仍有 147 个在断网期已存在；connections.go → filterXrayBusiness → connections_peaks.go 的业务量及缺测不表示进程的套接字数量。
- Xray 的 memstats 与 smaps_rollup 对照：恢复后曾归还 11.62 MiB，随后 20 秒内 Go 运行时估计不变，PSS +14.13 MiB，同期 Xray 大页 +16 MiB、全机合并 +8 次。支持隔离验证单进程 THP；未证明原长断网内存增长全部来源。方法、口径、限制和复验见内存报告第 5 节（历史文件 `MEMORY_OPTIMIZATION_v0.9.289.md`）。未改应用架构。

## 2026-12-19 · v0.9.289 环境 1 出口路由中断：DNS 拨号等待与透明大页

- 部署 b00c1e2，仓库 8eac413。以 09:25:36–10:25:06 为故障观测窗，区别于凌晨网关定向丢包。LANResolver.resolve → 候选组内冷却 → exchangeLANQuery → 16954 HTTP CONNECT → Xray 26.11.9 HTTP 入口 → Hysteria 共享拨号客户端。DNS 超时会关闭本地连接，不能保证核心立即取消等待。334 个 TCP 快照中智能 DNS 入口占 CLOSE_WAIT 至少 98.35%，10:24:55 共 18,924 个 HTTP → Hysteria 等待协程；恢复后 3 秒内 FD 从 19,057 回落至 51。
- 内存回收分层复验：Go memstats 对照 smaps_rollup、cgroup v2 及就地页归属聚合。10:31:23 Xray 部分映射大页内未映射容量 192.8 MiB，与服务组分项差额一致；10:35:23–10:37:03 PSS +139.68 MiB，服务组基本不变，Go 运行时估计不变，服务组大页合并 +76。不能按 PSS 单独判断恢复、泄漏或容量收益。
- WARP 进程自有 UDP 与业务图分开。物理口和隔离上联同窗先均只见发包、后均双向；10:31:28 自动重连。重连后仍见 492 个 UDP 套接字，未定位用户态保留机制。没有上游观测，不能把未收到回包归咎于特定设备。
- 用相同二进制在本机回环模拟 Hysteria 无响应，600 次请求机会，不限流 / 单并发 / 单并发加退避的残留分别为 574 / 94 / 0。优先验证按出口限制新请求、失败退避与有效 DNS 响应恢复，再隔离比较单进程 THP。未据此判定前一天长中断的全部原因。版本、证据、实验和验收边界见内存调研第 6 节（历史文件 `MEMORY_OPTIMIZATION_v0.9.289.md`）。本轮未改变产品架构。

## 2026-12-19 · v0.9.289 环境 1：WireGuard 运行时防火墙规则

- 只读比对 public 区的运行时和永久 rich rules。四条差异均与 /run/foxray-wireguard/wg-zstack.json 中同区的撤销动作逐条匹配；主路由表对应 WireGuard 接口。北京时间 12 月 18 日 22:32:11 的 wg-quick 服务日志确认调用 FoXray 的接口 up 钩子，接口服务已启用自启。未读取隧道密钥，未重载或改写防火墙。
- [WireGuard 配置生成](../backend/internal/gateway/wireguard.go) → PostUp / PreDown → [WireGuardNetwork](../backend/internal/gateway/wgnetwork.go) → wgDirectionFlows → 按入口区域、来源和显式目标或已启用 Peer 的 AllowedIPs 动态放行。仅记录本次新增的规则，停止时逆序撤销。永久配置应保留在接口转发策略；不要把动态放行另存为永久规则。
- [防火墙列表](../frontend/src/firewall.tsx)按 managed 判定归属，按 runtime / permanent 判定状态。系统／外部配置不等同于非 FoXray 创建。独立执行 firewalld 重载与接口自启不同，不保证触发 PostUp；[跨区策略重载](../backend/internal/gateway/firewall_cross_reload.go)仅在符合条件时临时保护差异。未通过线上重载做破坏性验证。

## 2026-12-19 · v0.9.290 开发候选：DNS、Hysteria 断网联测

- 系统 DNS → LANResolver.resolve → 按真实代理端口共享额度 → exchangeLANQuery → HTTP CONNECT → Hysteria。系统入口的外层 7 秒预算有独立原因，避免与调用方中止混淆；已耗尽本地预算的长候选组可以计入熔断。通过旧投影兼容、同出口合并、独立出口及直连、全局并发、错误回包、CNAME、取消与策略更换测试。WSL Ubuntu 24.04、Go 1.27.4，root 后端全量测试 142.092 秒、独立 netns 生命周期 3.981 秒、DNS 专项竞态 17.047 秒、go vet 和 Linux 构建通过。普通账号运行回退用例因 securePlan 需要 root 属主而失败，未放宽权限。
- 回环脚本与复验步骤（历史文件 `loopback_v0.9.290_README.md`），本次记录位于 output/memory-route-20261219/{gateway,burst,healthy}-final.txt。每秒 5 次共 600 次，两个候选入口的拨号终止中位数 851.5 / 851.4 毫秒，结束后 CLOSE_WAIT 0 / 0，FD 7 / 7；同源无补丁对照 575、584。两个候选入口接通后间隔 11 秒同流仍可收发。在正常分组中每入口 300 次、其中一半半关闭写方向，全部通过。
- 真实解析器与候选核心联测：每秒 5 次共 600 次，590 次快速拒绝，22 次上游尝试含 5 次探测；仅恢复模拟服务，客户端静默约 29.95 秒自动恢复，随后业务解析通过。每秒 50 次、600 次指定节点故障用例共 19 次上游尝试，第二次探测恢复。测试地址只在回环，不能据此承诺真实链路恢复耗时。
- Linux 进程 THP_enabled 候选 0、继承对照 1，WSL 默认为 madvise，尚未验证现场 always 下的物理内存收益。独立核心为修改构建，默认官方安装与升级无此补丁。未部署。
- 现场 WARP 单独复查：10:31:28 自动重连，11:31:43（+60 分 15 秒）PID 1253 自有 UDP 492，双向空队列 490，FD 798 / 524288，PSS 160.43 MiB，服务组 218.00 MiB。11:31:45 隔离出口 trace 仍为 WARP。11:17:33、11:28:43、11:31:08 开始的 40、90、35 秒窗口各自保留 492/492；跨窗口只比较总数，未连续追踪同一批一小时。就地扫描留存日志，10:32 后未匹配到 MASQUE retry 或握手超时。见 output/memory-route-20261219/warp-recheck-1131.jsonl 与脚本说明（历史文件 `warp_reclaim_v0.9.290_README.md`）。未强关套接字，未确认第三方进程内部原因。

### 2026-12-19 · v0.9.290 同编译参数复验与 WARP 一小时复查

- 断网保护与恢复实测（历史文件 `OUTAGE_GUARD_v0.9.290.md`）补充 matched-* 对照：统一 CGO_ENABLED=0，600 次无响应后原版 CLOSE_WAIT 569、候选两个入口均为 0；正常和半关闭请求每组 600 次均通过。最终以相同构建参数对照为准。Go 全量、DNS 竞态、go vet 和 Linux 候选构建通过。
- 现场 v0.9.289 的 WARP 由外部进程重连，FoXray 只读交叉核验进程 FD 与 UDP 表。11:31:40 距 10:31:28 重连已超过一小时，仍有 492 个 UDP，末段 105 秒内起点集合无减少。11:31:45 实际隧道出口通过；未证明永久泄漏，未强制回收。

### 2026-12-19 · v0.9.290 候选：防火墙规则状态口径

- [域内清单](../backend/internal/gateway/firewall_inventory.go)按出现的配置写标记，外部规则未出现的一侧可能省略字段。仅在完整清单内判断临时规则；[受管规则](../backend/internal/gateway/firewall_all_zones.go)还要检查多端口的 partial_runtime、partial_permanent 和 drift。停用后 FoXray 仍可保留定义。
- [域间清单](../backend/internal/gateway/firewall_cross_zone.go)的受管策略以指纹匹配期望状态，停用策略无子规则，runtime=true 也可能表示已正确停用。外部同名策略两份都存在时仍可能不同。[模块快照](../backend/internal/gateway/firewall_origins.go)只读到内核规则时不推断配置已保存或仅临时存在。
- [状态展示](../frontend/src/firewall_rule_status.tsx)供列表、详情和筛选共用。正式构建配合合成 API，Chromium 1600 / 390 像素复验域内、域间、SNAT、DNAT，另测读取不完整。截图见 output/playwright/fw-status-290-*.png。未改变后端接口、规则归属、保存或恢复机制，未在现场执行写操作或重载。

### 2026-12-19 · v0.9.290 双环境部署复核

- 部署与回退（历史文件 `DEPLOYMENT_v0.9.290.md`）、验收记录（历史文件 `VERIFICATION_v0.9.290.md`）。管理 → 独立 DNS 的启动依赖、单独管理重启时 DNS 继续运行、双协议解析、原网络基线均已核验。环境 1 通过 1053 暴露 proxy_guard；环境 2 使用 WARP 1054/1055，不以缺少该字段判定异常。未在生产模拟断网，独立 Xray 拨号及 THP 补丁未切换。

### 2026-12-19 · v0.9.290 环境 1 出口断网 1 小时复核

- 现场、同源对照与复验（历史文件 `OUTAGE_FIELD_v0.9.290.md`）。1057 → 1053 → LANResolver.resolve/admitProxy/finishProxy → probeProxy → 原版 Xray 26.11.9。12:23:02–13:23:02 比较窗口内连续主样 346 个；1053 保护拒绝 +12,040、探测 +111，Xray CLOSE_WAIT 峰值 1。第 118 次探测已恢复，13:23 和 13:34 两轮 DNS、HTTPS 与 WARP 实际出口通过。同期 WARP 仍每分钟新增约 4.76 个自有 UDP，留存并不等于进程堆泄漏。
- 复验用只读 DNS status、进程与网络命名空间套接字交集、页计费、历史采集质量和实际协议测试。回环首批报文增加 860/880 ms 延迟后，850 ms 候选损失部分原本可成功的查询。900 ms 临时实验版释放等待但未通过旧的提前关闭断言。两种均未切换；精确路由操作时刻、长时回收与单进程 THP 收益未确定。未改变产品架构。

### 2026-12-19 · v0.9.290 WARP 端点发现、评估和切换复核

- 环境 1 只读，部署基线 d1fbfbc 与本地 a8b9b30 的相关代码一致，探测工具 warpscout 0.16.1。管理进程 [warpAutomatic](../backend/internal/gateway/automatic.go) 只在策略开启、隧道已连接时复测当前协议已有候选（最多 10 个），不自动重新发现。现场为手动模式。后台检测、候选发现与切换是不同操作。
- [候选来源](../backend/internal/gateway/warp_discovery_sources.go) → [discoverWarp](../backend/internal/gateway/warp_discovery.go) → [独立隧道](../backend/internal/gateway/warp_candidate_probe.go) → [真连接](../backend/internal/gateway/warp_metrics.go)。内置 MASQUE TCP 和 UDP 共用网段，每轮指定一个端口，最多取 64 个目标；仅 TCP 先按建连时间预筛。含保留对照在内最多验证 10 个，测速开启时最多给前 3 个做下载测试。对照 [WarpScout 协议池](https://github.com/vernette/warpscout/blob/master/docs/en/masque.md) 与 [Cloudflare One 入口说明](https://developers.cloudflare.com/cloudflare-one/team-and-resources/devices/cloudflare-one-client/deployment/firewall/)，不同传输和客户端类型不可直接套用同一网段。12 月 19 日所查 MASQUE 网段内 warp-svc UDP 关联 1 个目标 IP、7 个端口，11 月 19 日的 10 个 UDP 候选全部超时且未包含该 IP；时间和版本不同，不能断言超时原因或认定各端口均有业务。
- 北京时间 12 月 12 日 17:16:55 保存的 MASQUE TCP 发现结果：64 个目标、63 个 TCP 可达、10 个隧道尝试、7 个通过，5 个 HTTPS 成功；3 个下载尝试均无有效结果（2 个 HTTP 429、1 个独立隧道启动失败）。按 [延迟曲线](../backend/internal/gateway/score.go) 和 scoutQuality 重算，0–150 ms 同分，5 个 90 分、2 个 80 分。[HTTPS](../backend/internal/gateway/probe.go) 三次只取成功最小值，不代表稳定性。自动策略按所选指标算分，[界面](../frontend/src/warp.tsx) 标为改善百分比，实际比较分差；[官方验证](../backend/internal/gateway/warp_verify_best.go) 只取 30 分钟内同协议最多 3 个候选，临时切换，最终复测仍需提高至少 5 分。
- 复验：读取工具版本及帮助，按协议聚合 warp-scout-results.json 的时间、成功数和错误类别，区分 warp-official-results.json 的实际验证；用隔离命名空间的套接字按进程和目的去重核对。参考 [上游结构化报告](https://github.com/vernette/warpscout/releases/tag/v0.17.0)、[Hiddify 分网络历史](https://github.com/hiddify/hiddify-sing-box/blob/v5/docs/hiddify/features/protocols/warp-scanner.en.md) 和 [Cloudflare 测速方法](https://github.com/cloudflare/speedtest)。未主动扫描、切换或调整部署；当前最佳端点、长期稳定性、独立隧道启动失败原因仍需隔离对照。未改变产品架构。

### 2026-12-19 · v0.9.291 管理端内存与 WARP 智能优选

- [管理启动](../backend/cmd/foxray/main.go) → tuneManagerMemory；[状态](../backend/internal/gateway/app.go) → buildSnapshot → stateJSON。独立 DNS、命令助手先分流，后台接管检查和主动刷新保留。warp-svc 经独立受管片段设置进程 THP 标志再 exec，检查 /proc/PID/status、smaps_rollup、命名空间出口和进程号；进程重启后的下降不能等同长期节省。
- [发现](../backend/internal/gateway/warp_discovery.go) → WarpScout JSON → SOCKS 真连接 → [质量](../backend/internal/gateway/warp_quality.go) → SQLite → /api/warp/quality。按协议存储；无完整 3/3 样本的一轮不记入稳定率，缺带宽不填虚构测值。日预算按北京时间预留，手动单项测速除外。只在明确开启自动选择时由 [调度](../backend/internal/gateway/automatic.go) 触发重新发现、复测和连续确认；应用前后经 [官方验证](../backend/internal/gateway/warp_verify_best.go) 再比较，基线不足或策略变更不保留新端点。
- 复验：后端全量回归、隔离 TestWarpQualityIsolatedLive、浏览器桌面和窄屏。环境 1 独立 MASQUE TCP 成功，环境 2 首轮 UDP 两端均仅 1/3，不进入推荐。通过预检不代表真实业务更快。未在生产强制切换或注入故障，长期 UDP 留存和运行内存需继续同负载对照。

### 2026-12-19 · v0.9.291 部署复核与 MASQUE UDP 结果边界

- 部署（历史文件 `DEPLOYMENT_v0.9.291.md`）与验收（历史文件 `VERIFICATION_v0.9.291.md`）。两个环境进程级 THP 禁用均已生效，独立 DNS、Xray 与全局设置不变。复核 /proc/PID/status 与 smaps_rollup，进程启动后的禁用标志不代表存量匿名大页为零，管理进程分别仍有 6、2 MiB。监控活动连接按 business_quality 与 business_samples 核验，不能用早期 connection_samples 表判断。
- 环境 1 生产发现 14 组 UDP 全部未通过，旧候选保留；同一出口再次用独立账号测 2 个 UDP 目标，WarpScout 0.19.0 均返回 JSON v1、working=0，TCP 对照 working=1。外层 probe_timeout 只表示子进程上下文截止；工具内部未获得工作隧道时即使超时计数为 0 也不代表成功。环境 2 单独复测 .2:500 可用。无法从一次检测确定 UDP 失败的网络层次，不能跨环境复用排名。

### 2026-12-19 · v0.9.291 环境 1 手动优选、切换与回退后检测

- 北京时间 15:26:15、15:33:33，两次手动 warp.discover 分别为 MASQUE UDP（2 个 IP × 7 端口）和 MASQUE TCP（清单自带 443 / 8443 端口的 10 个地址端口组合），均无完整结果。第二轮进入了 TCP 初筛之后的独立隧道检测。[discoverWarp](../backend/internal/gateway/warp_discovery.go) → [probeScoutCandidate](../backend/internal/gateway/warp_candidate_probe.go) → [saveWarpQuality](../backend/internal/gateway/warp_quality.go)：超时只计子进程上下文截止，整轮无完整样本保留原列表、不写质量历史；任务摘要未保存失败的内部握手细节。15:35:12 内置 MASQUE TCP 443 采样 64 个，TCP 可达 64 个，独立验证 10 个通过，10 个均有完整 HTTPS 样本。
- 15:36:42 的操作是手动 warp.activate，不是自动切换或 warp.verify。被推荐的 TCP 目标独立 HTTPS 3/3、中位数 149 ms、P95 1202 ms，切换前再次独立预检通过。[activateWarpLocked](../backend/internal/gateway/warp.go) 对 H2 用独立账号、主机上联与同一 SNI 预检，随后在隔离网络中用正式 warp-svc 强制 H2。15:36:07 和 15:36:29 两轮官方 H2（PQ / 非 PQ）均报 AllChecksFailed，期间同目标 trace 超时，回退开始后的另一条 trace 报拒绝连接。不能将后者直接认作握手失败原因。[waitWarpState](../backend/internal/gateway/services.go) 连续两次读到明确失败即退出；15:36:33 取消端点覆盖，[回退](../backend/internal/gateway/warp_restore.go)恢复原自动端点设置，15:36:40 已连接。最近 8 次手动切换均在 H2 同阶段失败，涉及 7 个地址；[失败冷却](../backend/internal/gateway/warp_official_results.go)按协议和地址保留 900 秒的推荐排除期，手动行菜单未使用该门槛。
- 15:37:03、10、24 连续三次 warp.current-test 被 [testCurrentWarp](../backend/internal/gateway/warp_metrics.go) 的地址检查挡住，未执行检测。自动模式下官方统计只给 IP，无指定覆盖端点；后续观测同 IP 同时有 443 和 500 两个 warp-svc UDP 套接字，不能任选其一写入排名。15:50:48 仍为 MASQUE UDP、Connected，网络健康标记有波动。后续可将仅有 IP 的当前隧道测量与指定端口的排名分开，保留按协议累计的官方失败证据。
- 复验：只读对照 operation-history.sqlite3 的 operations 手动任务及结果、warp-scout-results.json、warp-official-results.json、latency-history.sqlite3 的 warp_quality 与 warp-svc 日志；核对 CLI 的协议、覆盖、隧道统计和隔离空间 UDP 对端。无同一时刻两条路径的握手细节，无法区分中间网络、远端拒绝或客户端差异。未重试生产切换。离线 Go 回归覆盖预检、失败冷却、握手失败快速退出、端点确认与回退。
- 界面：[WARP 标题状态](../frontend/src/warp.tsx)与[任务列表](../frontend/src/task_center.tsx)沿用现有任务和阅读接口。正式构建在 Chromium 合成任务中验证标题、长报错、分页、阅读、详情和窄屏；未改变后端、接口、存储或恢复流程。

### 2026-12-19 · v0.9.292 WARP 官方失败隔离与无端口检测

- [候选状态](../backend/internal/gateway/warp.go) → [正式记录](../backend/internal/gateway/warp_official_results.go) → [评分](../backend/internal/gateway/warp_quality.go) → [验证](../backend/internal/gateway/warp_verify_best.go)。同协议先按上次成功时间界定不同失败目标，再计算冷却。上次成功的同一目标后来失败仍保留成功时间界线。手动指定、计划和验证均在正式操作前复核。发现和预检不清除官方失败。对照旧版，回退自动设置后不再宣称恢复同一地址。
- 两台 v0.9.291 升级前均为手动模式，官方 MASQUE UDP 在线、只返回 IP。环境 1 近 30 天上次成功后有 7 个不同 H2 目标失败，环境 2 无该记录。[当前检测](../backend/internal/gateway/warp_metrics.go)独立记录无端口测量，检测期间协议、端点或观测连接起点变化即丢弃；[页面](../frontend/src/warp.tsx)缺少可比较原端点时禁用验证。
- 复验：TestWarpIPOnlyMetricsAndReconnect、TestWarpFailureHistoryAndManualGuard、TestWarpColdCandidateAndGuardReset 和竞态回归；浏览器合成数据复验暂停、基线缺失、状态标题、任务阅读和窄屏。真实 H2 失败的网络层原因未确定；部署检查不主动切换正式隧道。详见验收（历史文件 `VERIFICATION_v0.9.292.md`）。
- 生产复验：两台按 v0.9.292 记录（历史文件 `DEPLOYMENT_v0.9.292.md`）逐一升级。管理、独立 DNS 与静态网页版本一致。环境 1 读取升级前后保留的失败时间，按 6 小时窗口推算 H2 暂停至北京时间 21:36:33.683；两台未触发 WARP 或 Xray 进程重启，绑定 WARP 出口检测正常。环境 1 切换期 LAN DNS 一次 UDP 重置，稳定后 UDP 与 TCP 各 60/60；环境 2 回环各 90/90。无远程客户端体验或正式 H2 恢复证据。
- [storeLatencyStats](../backend/internal/gateway/latency_rollup.go) 同桶冲突时更新 last 和 rounds，t 仍为原桶起点。环境 2 迁移后按 t 计 0 桶、按 last 有 1 桶更新。后续验收应以 last 判断延迟写入，不能由 t 的间隔推断真实探测频率。

### 2026-12-19 · v0.9.292 环境 1 管理网页按 IP 访问的 TLS 错误

- [管理 HTTPS](../backend/internal/gateway/management_tls.go) handlePlainHTTP 对跳转端口 GET/HEAD 优先使用请求主机名，合法 IP 保持原值，307 转向该 IP 和 HTTPS 端口。证书域名不是默认跳转替换值；证书握手失败早于页面登录。指定域名上游并不等同于写入该域名的静态 A 记录。
- 北京时间 16:58:03–16:59:14 对应客户端有 6 条 remote error: tls: unknown certificate。现场只读复核 systemctl、ss、firewalld 生效规则、journalctl，openssl x509 -checkip 确认现有证书仍在有效期且 SAN 为域名、不覆盖管理 IP。另一台 LAN PC 严格校验证书：按 IP 报 SEC_E_WRONG_PRINCIPAL；按证书域名并用 curl --resolve 指到内网管理 IP 返回 200。Resolve-DnsName 指向网关得到公网地址，该 PC 默认解析未连通管理端口。不能由此证明公网回流失败的具体原因。
- 建议仅在内网为管理域名设置静态 A 记录并使用匹配域名。未改部署、DNS、证书或防火墙，原客户端修正后的实际访问待验。
- 续查（北京时间 17:14）：原客户端在 17:06:02–17:06:05 又有 6 次相同告警，16:50 起合计 12 次。对照机 Chrome 与管理端口有已建立连接；同机 curl 以 IP 严格校验失败，服务端也记为 unknown certificate，而以证书域名指定同一内网地址严格校验返回 200。该日志能定位到客户端证书校验阶段，不能单独区分名称、信任链或浏览器策略。仍需原客户端按域名指定内网地址复验。
- 17:19 现场更正：两组来源是同一台 PC 切换 Wi-Fi，.119 为直连地址，.252 为另一台路由器 SNAT 后的地址。PC 在 192.168.13.0/24 时，Find-NetRoute 对管理 IP 选择 VONE-Wintun 的 192.168.0.0/16 而非 WLAN 默认网关；此时无需为跨网段目标建立 PC 本地 ARP。默认 ping 0/3，22、18443、18880 均超时。仅为测试指定 WLAN 源地址和接口后，ping 3/3、SSH-2.0、按证书域名严格校验 TLS 后 HTTP 200、明文 HTTP 307。区分 VPN 选路超时与已到达服务端的 IP 证书名称不符；后者不能解释 ICMP/SSH。ens18 对本机地址冲突探测有应答，无证据与本次超时相关。未修改系统路由、VPN 或服务配置。

### 2026-12-19 · v0.9.292 环境 1 第三轮出口中断与自动恢复

**保留代理 DNS 保护。** Xray 持续积压没有复现。故障时直连域名失败返回慢，恢复后仍有代理 DNS 并发拒绝，WARP 的 UDP 套接字停止增长后仍长期可见。仅观察环境 1，用户控制网络。未改配置、服务、路由、端点或核心。

**时间和口径**（北京时间，构建 4feefe8）

- 以 warp-svc 首次断连与超时 17:25:48 为参照，取至 18:25:48 的固定一小时，前一小时为基线。[主机采集](../backend/internal/gateway/host.go) → [质量聚合](../backend/internal/gateway/host_quality.go) → host_chart_samples 与 host_quality。按桶结束时间纳入 60 桶、360 个有效样本、缺测标记 0。按 cpu_percent_s 和相邻时间差较小值算覆盖，边缘按重叠秒数折算桶均值，基线与故障各覆盖 3600 秒。整机 CPU 均值 7.40% → 6.45%，故障期完整桶内 CPU 样本峰值 18.37%，MemAvailable 样本最低 2291.97 MiB，约占 62.8%。18:06 起观察到的换入换出和 OOM 计数无新增。
- business_quality 按分钟起点计，WARP 有效 0/360，Xray、WireGuard 及主机各 360/360。[真连接统计](../backend/internal/gateway/latency_rollup.go) 按 kind=samples 且 t、last 均在窗口内，前一小时 653/654 次成功，故障期 43 桶 232 轮，56 轮未知，实际探测 0/528 成功。采集状态与实际可达性分开判断。
- 进程详采覆盖 17:43:38–18:24:31 共 218 个时点，首段缺失，采样最长间隔 270 秒。以 /proc 进程 FD 与该命名空间 TCP、UDP 双栈表取交集，按 PID 和启动时刻识别代次。服务 CPU 来自 cgroup cpu.stat 增量除以两逻辑 CPU 总时长，独立 DNS 1.62%、管理 1.25%、WARP 0.47%、Xray 0.09%。PSS 与服务组内存分开看，采样最大值不代表全时峰值。

**三轮对齐比较**。参照 v0.9.289（历史文件 `MEMORY_OPTIMIZATION_v0.9.289.md`） 和 v0.9.290（历史文件 `OUTAGE_FIELD_v0.9.290.md`）。按各轮首次超时后的相对时间约第 18–59 分钟，每 10 秒取最近且不复用的 ±5 秒样本，三轮共同匹配 177 组。内存单位 MiB。

| 指标 | v0.9.289 | v0.9.290 | v0.9.292 |
|---|---:|---:|---:|
| Xray CLOSE_WAIT 采样最高 | 10539 | 1 | 1 |
| Xray FD 采样最高 | 18819 | 252 | 69 |
| Xray 服务组首 → 末 | 202.57 → 450.68 | 306.73 → 306.77 | 307.30 → 307.29 |
| 管理进程 PSS 均值 | 257.82 | 228.74 | 217.17 |
| WARP 进程 PSS 均值 | 144.17 | 157.59 | 117.95 |
| WARP UDP 拟合增速（个/分钟） | 5.17 | 5.00 | 5.32 |

- Xray 仍运行官方 26.11.9，未替换 850 ms 试验核心。此次 PSS 均值 300.78，已有内存基线未明显下降。v0.9.291（历史文件 `DEPLOYMENT_v0.9.291.md`） 调整管理与 WARP 内存策略后，两者匿名大页均值分别从 133.29、77.64 降至 4、0。WARP 已在该版重启，各轮初始状态和负载不同，PSS 差值不作为单一优化的净收益。
- [LAN 解析](../backend/internal/gateway/lan_dns.go) → [admitProxy、finishProxy、probeProxy](../backend/internal/gateway/dns_proxy_guard.go)。代理组每出口 8、共 32 个并发位，连续 3 组传输失败触发保护，单链路按 8、16、30 秒退避探测。故障详采中 open=1，inflight 最高 1，rejected 4091 → 10434，probes 36 → 115。拒绝数包含限流和熔断，不代表独立客户请求数。状态检查可带本机入口空问题自检，不经上游。
- 18:29 在回环 1053、1057 以 TCP、UDP 各测两个公开 A 记录，单次等待 9 秒，不重试。8 项均 SERVFAIL，www.baidu.com 为 4542–4566 ms，www.google.com 为 44–57 ms，含命令开销。直连候选冷却 30 秒仅调整顺序，逐个等待，单次默认 900 ms，直连 TCP 优先 1500 ms，总预算 7 秒。时延与多次串行超时相符，未从个别域名反推全部路由、上游数或耗时分布。

**恢复验收与新发现**

- 18:32:56 直连、代理、WARP 和 12 项 DNS 尚未通过。18:33:43 代理保护仍打开。WARP 在 18:34 这一分钟由失败转为 4 次有效、2 次失败。18:35:32 已见 open=0、trips=1、recovered=1，18:35:38 首次复测三条业务路径及回环 DNS 全过。物理出口恢复时刻未知，无法从采样间隔算出软件重连耗时。
- 18:35:38–18:46:50 共 5 轮，指定 ens16 直连 HTTPS 200、127.0.0.1:16954 代理 HTTPS 204、WARP 命名空间绑定隧道验证出口均各 5/5。回环 53、1053、1057 × TCP、UDP × 两域名合计 60/60 有正常答案。18:42:30、18:46:52 局域网 PC 直查网关 53，独立校验两域名、双协议的事务 ID、问题和 A 或别名链，8/8 通过。18:35–18:45 按上文统计口径，四类采集各 60/60，窗口内真连接 24 轮 72/72 成功。六个服务 active，启动代次保持，NRestarts 均为 0。
- 18:35:32–18:46:49 共 65 个进程样本，Xray CLOSE_WAIT 最高 2，结束为 0。代理保护未再次打开，18:39:16–18:39:26 的 rejected 从 12114 增至 12130。按同一进程内 trips 未变且 open 始终为 0 及当前代码，符合并发限流，无法区分单出口和总额度，也无法确认受影响的独立客户端数。
- WARP 在一小时详采首末 UDP 94 → 306，PSS 116.49 → 119.08 MiB。延长观察到 18:33:34 曾达 356，恢复后 65 个样本均为 353，352 个收发队列为空。独立对照 18:36:49–18:49:34 各采样点均见相同的 353 个套接字，末次 FD 653，进程软限 524288。只保留集合统计，未逐一关联断网前的套接字，尚不能判定永久泄漏。[官方切换冷却](../backend/internal/gateway/warp_official_results.go) 约束 FoXray 的候选操作，无法据此判断厂商进程内部的重连回收。

**建议和复验顺序**

1. 公网直连 DNS 按策略代次、出口、上游组及等价请求合并在途查询，设置独立并发上限。只在整组传输失败时短暂熔断，以单个成功探测恢复。覆盖主故备好、慢响应、私有解析、授权回退、全断和恢复，核对失败等待 P95 及正常成功率，不能跨策略复用或绕开分流。
2. 将代理拒绝分为单出口、总量、熔断三类，增加峰值并发、探测耗时和恢复时刻。先取 24 小时正常流量及突发回放验证，再决定是否调整并发上限。
3. 在隔离环境分别固定 WARP 版本或协议，重复中断，恢复后 10、30、60 分钟跟踪同批 UDP、FD、内存和出口验证。避免单看 FD 自动重启。Xray 存量内存可单独对照进程大页策略与握手延迟，保留慢握手兼容性。

本机复算材料在 output/outage-292-20261219-1725，包含 samples.jsonl、matched.json、history.jsonl、weighted.jsonl、transition.jsonl、checks.jsonl、lan-strict.jsonl、warp-followup.jsonl、log-counts.jsonl。前两轮对照取自 output/memory-route-20261219/samples.csv、output/memory-route-290-20261219/main.jsonl。日志关键字只用于对齐时刻，行数不能当作重连次数。


### 2026-12-19 · v0.9.293 断网复核与故障保护

对照本页第三轮中断。LANResolver.resolve / resolveWarpHost → queryDirect → directRound / probeDirect；代理 admitProxy → finishProxy → probeProxy。五个无响应上游在虚拟时钟的首次失败由 4.5 秒缩为 2.7 秒，连续两组后 600 次直连没有新增业务拨号。探测收到 SERVFAIL 保持暂停，轮换成功后恢复。覆盖事务 ID、不同问题类型、取消隔离、慢备、策略失效、并发拒绝和授权回退。复验 go test -race ./internal/gateway -run 'Test(DirectGuard|ProxyGuard|ProxyDNS)'。实际网络 RTT、WARP 长期留存与内存收益另见同版验收，不能从短时重启数据推算。


v0.9.293 升级保护：首次环境 1 自动回退后，以相同字段重算接口摘要，仅将 vpm-tun 从索引 10 移回 7 即匹配升级前摘要。protected_snapshot 改为按接口名排序再核对，保留数量、名称、flags、MTU、operstate、地址及独立路由与接管核验。复验见 test_dns_unification_v293.py。


双环境实际运行 v0.9.293。第一次升级因接口顺序保护自动回退，后续两台复核管理、DNS、接管、程序和页面摘要、三类出口及监控写入通过。环境 1 代理 DNS 的 15 次拒绝均为熔断暂停；WARP 显式一次回收 UDP 353 → 1；两台 Xray 独立进程禁用 THP，仍需同工况长时对照。详见验收记录（历史文件 `VERIFICATION_v0.9.293.md`）与回退命令（历史文件 `DEPLOYMENT_v0.9.293.md`）。

### 2026-12-19 · v0.9.293 环境 1 第四轮出口中断与自动恢复复核

仅环境 1，构建 a1a9635，用户控制出口。现场只读检查、合成公开域名和 HTTPS 连通验证；未切路由、重启、回收、调参或替换核心。北京时间 19:56:19 首见 WARP 超时重试，19:56:24 首次断连并进入可达性检查。后者与分钟质量由成功转失败一致，取作比较起点，非路由器操作时间。

**路径与口径**：[智能 DNS](../backend/internal/gateway/lan_dns.go) 在分流后先检查 [直连保护](../backend/internal/gateway/dns_direct_guard.go)，组暂停且授权回退时还会检查 [代理保护](../backend/internal/gateway/dns_proxy_guard.go)。同一查询可同时命中两处暂停，计数不相加；1057 可转 1053，也不相加。用 [DNS worker](../backend/internal/gateway/dns_worker.go) 的 status 读取进程内统计。19:52:53 代理已有 1 次熔断、1 次恢复、1 次探测、15 次暂停；直连未打开；均按增量。dropped 为观测丢弃。探测间隔上限直连 12 秒、代理 30 秒，另加实际探测耗时。熔断后测得的失败时间不代表首次冷失败延迟；2.7 秒来自五上游隔离测试。

19:58:59 首次补测，19:59:57 起按约 10 秒详采；20:02:07 至 20:02:28 改为直接请求只读状态，新增监听器计数及 SYN_SENT 同批核对，避免反复入口自检。前段未采到的进程时点不插值。按 PID 和启动时刻识别代次，进程 FD 与同网络命名空间 TCP/UDP 双栈表按 inode 取交集，保留聚合和本地必要标识；队列为零不代表套接字失效。进程 PSS、cgroup memory.current 不相加；服务 CPU 为 cpu.stat usage_usec 增量除以两逻辑 CPU 墙钟总时间。

**观察窗口**：至直连 DNS 首次记恢复 20:55:04，共 3,520 秒。前推等长基线含上线及回退，CPU 覆盖 3,468.42 秒、7 个缺测标记，均值 6.11%，不能直接做版本 A/B。按 [主机历史](../backend/internal/gateway/host_quality.go) 的有效秒数与相邻时间差取较小值，边缘按重叠比例折算。故障窗 CPU 覆盖 3,520 秒，按桶结束时间 59 桶 354 个有效样本、缺测标记 0，整机 CPU 均值 7.17%，完整桶采样峰值 29.43%，MemAvailable 均值 2,623.04 MiB，完整桶最低 2,600.55 MiB。固定 60 分钟含恢复后 80 秒，360 个有效样本、均值 7.13%，不作全断。58 个完整自然分钟内 WARP 业务采集 0/348 有效，主机、Xray、WireGuard 均 348/348；latency_stats 中 kind=samples 且 t、last 落窗，218 轮、54 轮未知，实际探测 0/492 成功。

**进程详采**：19:59:57–20:54:58 共 330 组，最长间隔 21.04 秒。管理、独立 DNS、Xray、WARP 的整机 CPU 分别 1.24%、2.89%、0.19%、0.35%，平均 PSS 201.33、25.87、68.77、110.17 MiB。管理 PSS 199.08 → 201.30 MiB、峰值 227.61 MiB，服务组 259.24 → 296.16 MiB，其中 file 67.93 → 102.50 MiB。Xray 早段 FD 峰值 232、SYN_SENT 峰值 170，20:03:28 已见归零；全段 CLOSE_WAIT 最高 1。20:20:29 起只取本机 Xray /debug/vars 堆计数，故障窗 HeapAlloc 22.69–26.69 MiB。未见换页、OOM 或持续积压。

**四轮共同样本**：分别从 09:25:36、12:23:02、17:25:48、19:56:24 起算，按第 1,070–3,510 秒每 10 秒最近 ±5 秒且不重复，取交集 174 组。均为采样统计，不含早段峰值；进程代次、负载不同，不能把重启差值归功于禁用大页。

| 指标 | v0.9.289 | v0.9.290 | v0.9.292 | v0.9.293 |
|---|---:|---:|---:|---:|
| Xray CLOSE_WAIT 最高 | 10523 | 1 | 1 | 1 |
| Xray FD 最高 | 18756 | 252 | 69 | 60 |
| Xray 服务组首 → 末 MiB | 202.57 → 450.15 | 306.73 → 306.73 | 307.30 → 307.26 | 38.93 → 39.20 |
| 管理 PSS 均值 MiB | 258.06 | 228.57 | 217.25 | 203.52 |
| WARP PSS 均值 MiB | 144.18 | 157.59 | 117.93 | 110.43 |
| WARP UDP 拟合增速，个/分钟 | 5.16 | 5.00 | 5.32 | 0 |

**故障响应与恢复**：回环 53、1053、1057 × UDP/TCP × 两个公开 A 查询，校验事务 ID、问题、返回码与 A 或 CNAME 链。20:00:47–20:54:33 共 10 轮，120/120 返回 SERVFAIL，均值 9.83 ms，P95 24.89 ms，最大 34.02 ms。20:11:35 局域网 PC 直查网关 53，4/4 返回 SERVFAIL，4.81–40.73 ms。对照上轮 1053/1057 的单组直连域名约 4.56 秒（含工具开销），只能比较量级。回环 53 可能命中缓存。另测绑定 ens16 的公网 UDP/53，恢复后仍超时，同一请求不绑定约 21 ms 成功；[本机 DNS 重定向](../backend/internal/gateway/lan_dns.go) 可能干扰此法，edge 系列不能作为独立物理出口证据。

20:54:33 开始的业务探测全部失败；20:55:04、20:55:07 直连和代理先后记恢复，最近成功探测约 9、418 ms，各新增 1 次熔断和 1 次恢复。与 19:52:53 计数比，恢复初期直连暂停 +23,934、代理暂停 +27,613，探测 +274、+115；单出口、代理总额度、直连并发超限均 +0。20:55:09 开始普通 HTTPS 200、指定 ens16 HTTPS 200、127.0.0.1:16954 代理 HTTPS 204、foxray-warp 命名空间绑定隧道确认 warp=on 或 plus，12 项回环 DNS 同轮通过。20:55:48 PC 4/4 通过。两 DNS 计数相差 3 秒，不是从路由放通到自愈的耗时。

**WARP**：故障期间进程持有同一批 3 个 UDP，采样时队列均空。按 journalctl -u warp-svc 同时命中 MASQUE 与 retry 的行数，同长 3,520 秒 v0.9.292 有 313 条，此次只 4 条，最后一条在断连后 37 秒左右；此后仍有网络和门户检测超时。最有力的解释是两次重试行为不同，不能据此认定 WARP 已修复套接字留存，也不能视为完全相同的故障注入。20:55:08 初次恢复样本有 5 个，故障期 3 个全部仍在。

**复验**：以 journalctl -u warp-svc -o short-unix 的断连时间与业务采集分钟质量对齐。读取 /proc、服务组 memory.current、memory.stat、cpu.stat、memory.events 和独立 DNS 状态；历史库用 mode=ro 只读查询。按上述口径复查，不能把网关代测当作真实客户端。恢复后分开记录 DNS、出口、同一批 UDP 和内存变化。现场证据仅保存在本机 output/outage-293-20261219-1956/，包括 samples.jsonl、history.jsonl、checks.jsonl、lan.jsonl、comparelogs.jsonl、heap.jsonl、cw.jsonl、outage.jsonl、followup.jsonl 和 outage-293.png。

**恢复后的可达性与质量要分开**：[WARP 命名空间探测](../backend/internal/gateway/warp_monitor.go) → [latencyWithClient](../backend/internal/gateway/probe.go) 每轮最多 3 次 GET，返回最快的成功值。任一成功即可判该轮成功；[写历史](../backend/internal/gateway/history_intervals.go) → [storeLatencyStats](../backend/internal/gateway/latency_rollup.go) 逐次累加 attempts 和 successes，无可用值才累加 failed。按 node 为 warp、wg: 前缀、其余分别归类。故障窗口上文 0/492 全为 Xray 三节点；WARP 54 轮未知，实际尝试 0，不能当作 162 次失败。恢复后按整桶落窗统计，滚动查询时桶可能还会补入新轮次。

21:34:18 尚未暂停，21:34:28 与 21:34:38 代理 DNS 再次 open=1，第一次恢复探测约 901 ms，21:34:46 第二次探测约 146 ms 成功。期间未新增暂停拒绝或并发拒绝，无法定位到具体出口。峰值并发达到 8 不等于触发限流。

21:38:54–21:47:05 六轮低频分段对照（phases.jsonl），WARP 绑定隧道访问 www.gstatic.com/generate_204 有 1 次解析约 17 ms 后在 10 秒内未完成 TCP 建连；另 5 次 204 耗时 2.96–5.37 秒，慢在 TCP、TLS 和等待首字节，而非解析。同期 Xray 代理同网址 6/6 返回 204，276–356 ms；WARP Cloudflare trace 6/6 返回 200，0.96–2.02 秒。代理本机建连和隧道直连口径不同，仅比端到端，未确认两出口解析到相同地址。50 个重叠样本 WARP UDP 恒 5，PSS 112.19–112.35 MiB，无新增 DNS 熔断；不支持将长尾归因于内存压力或早先短时暂停。不可把独立目标等同现场配置目标，未定位至具体端点。

**恢复后 60 分钟验收（北京时间 20:55:04–21:55:04）**：主机时间加权覆盖 3,600 秒、360 个有效采样，CPU 均值 4.12%、采样峰值 12.74%，MemAvailable 最低 2,595.06 MiB。独立进程详采至 21:55:07 共 354 组，最大间隔 87.94 秒，不能排除间隙内的尖峰。WARP PSS 首末 110.89 → 112.51 MiB，原 3 个 UDP 一直留存且采样时队列为空，总数通常 5，两个采样点为 6；不能据此认定泄漏。Xray PSS 68.18 → 70.24 MiB，CLOSE_WAIT 峰值 6、末值 0。管理服务 PSS 204.36 → 228.12 MiB，需更长基线区分缓存和持续增长。独立 DNS 25.41 → 28.67 MiB，直连新增合并 119、无熔断；代理新增熔断和恢复各 1、无新增拒绝。网关 13 轮各 16 项、PC 5 轮各 4 项均通过，末次 21:55:09。按 21:55:27 查询时落窗的完整桶，WARP 60 轮均有成功，但仅 176/180 次成功；Xray 三节点共 504/504。尾桶仍可能更新。

**后续建议**：保留现有 DNS 限额、官方核心和进程级大页策略。先将网关可用、隧道可用、不同目标可用性分开展示；按实际尝试数展示部分失败与最大成功延迟，不能由历史桶还原真实 P95。分开记录 TCP/TLS/首字节与探测失败阶段。DNS 优先补充按出口的失败组、暂停起止及恢复原因，按匿名聚合判断是否有同请求重试放大；直连熔断时仍需尊重私有路径、策略代次和授权回退。WARP 在隔离环境固定版本与协议，对比全网不可达和仅握手失败，至少三轮追踪同一批套接字、FD 与内存；本次不支持按 FD 自动重启或直接换端点。

## 2026-12-19 · v0.9.293 环境 1 WARP 真连接延迟、开关和单位

- [监控视图](../frontend/src/hubs.tsx)判断单项显示；[warpMonitorLoop](../backend/internal/gateway/warp_monitor.go)只按功能模块、隧道检测策略、时间和运行状态调度。关闭 WARP 模块监控总开关时，[storeMeasurement](../backend/internal/gateway/history_intervals.go)跳过 SQLite 延迟历史，但结果与最多 120 轮近期记录仍由 [writeMetrics](../backend/internal/gateway/app.go)保存到 measurements.json。关闭隧道真连接检测后不再调度新一轮，也阻止新自动端点评估；未取消已在途检测。专用当前隧道和候选测试检查 [validateWarpMetrics](../backend/internal/gateway/warp_metrics.go)，通用手动 /api/probe 显式指定 warp 时 [detect](../backend/internal/gateway/probe.go) 未校验该策略，仍可能探测和记录。常规批量未指定节点时跳过 warp；[配置快照](../backend/internal/gateway/monitor_snapshots.go)当前未复制 mode，不能依据 ordered 分支认定周期任务重复检测。现场未切换任何开关，以上为源码核验。
- 现场 WARP 显示、模块监控和真连接检测均开启，周期 60 秒、单次超时 10 秒。历史库只读筛选 latency_stats 的 kind=samples、node=warp，图示 21:36:00 对应实际记录 21:36:02–21:40:54。6 轮 18 次，成功 15 次，337–9,073 ms，22,963 ÷ 15 = 1,530.87 ms，去掉最慢一次约 992.14 ms。仅提取近期 WARP 各轮时间、代表值和耗时数组核验：每轮首请求 3 次失败，另 3 次耗时 2,040、9,073、2,252 ms；末次 337–471 ms。详见 warpdetails.jsonl。
- 21:55:27 及 21:56:06 起使用同一实际目标 Google 204，curl 绑定隧道的 4 次 IPv4 请求均未在 10 秒内完成 TCP 建连；同期经 Xray 均返回 204。但 curl 系统解析路径与隧道探测程序不同。21:57:10、21:57:52 在 foxray-warp 内绑定 CloudflareWARP，按专用拨号器使用相同标记及隧道内 1.1.1.1 解析 A 记录，建立校验证书的 HTTPS 连接，首次 1,555 / 2,223 ms（DNS 241 / 309、TCP 357 / 415、TLS 367 / 755、响应 591 / 743 ms），复用后 350–432 ms。21:58:52 单次 DNS 超时。此为独立 IPv4、HTTP/1.1 分段探测，与 Go 地址选择、重试、协议协商有别。同期实际程序 21:55:54–21:58:53 四轮首请求 1,574–3,050 ms，后两次均 324–427 ms。证明新连接开销和路径波动，原始历史没有分段信息，不能确定 9,073 ms 发生在哪个阶段，也不能锁定特定端点。证据见同目录 google.jsonl、google3.jsonl、google-tunnel.jsonl。
- [延迟图和近期点](../frontend/src/views.tsx)本地修复单位与精度，补充[显示开关说明](../frontend/src/monitor_items.tsx)。正式构建以模拟 API 在 Chromium 实测 WARP 1440 / 390 px、Xray 和 WireGuard，悬停显示 1.53 s，零值、失败、缺测、微小值、单位切换及开关说明键盘操作通过。截图 output/playwright/latency-293-*、warp-help-293-*。未更改探测或历史逻辑，未部署。

## 2026-12-19 · v0.9.293 环境 1 Xray 低延迟复核，WARP 首访及统一开关（本地待发布）

- 北京时间 22:11:42–43，Xray 与 WARP 均以 Google generate_204 为目标，每 60 秒一轮，单次超时 10 秒，约 300 秒建点。按匿名节点顺序，Xray 的三次耗时为 1779/257/269、1654/263/272、327/145/143 ms；实时最快 257、263、143 ms；单轮均值 768.33、729.67、205 ms。22:12 只读查询时最新存储窗口分别为 768.33（1 轮）、717.08（4 轮）、204.17 ms（2 轮）；窗口尚可能继续更新。证据：output/outage-293-20261219-1956/xraylatency.jsonl。
- 复核 [periodic → detect → probePortLocked → measureLatency → latencyWithClient](../backend/internal/gateway/probe.go)，Xray 自身代理入口转发 HTTPS 请求，2xx 成功；同轮可复用连接。独立请求复测同目标约 302/144/145 ms，后两次新建连接数为 0。首访与复用请求混合会压低均值，但不能由三次耗时确定具体慢在哪一段，也不能代表所有客户端与站点。[storeMeasurement](../backend/internal/gateway/history_intervals.go) → [storeLatencyStats](../backend/internal/gateway/latency_rollup.go) → [queryLatencyHistory](../backend/internal/gateway/recent_latency.go) 按成功尝试累计；Xray 最近检测取各窗口建点轮代表值。没有更改 Xray 探测、历史均值或评分。
- 用户选择 WARP 延迟关闭也暂停自动优选，仅允许手动。新版 [initWarpMonitoring](../backend/internal/gateway/warp_monitor.go) → commitMonitorSettings → warpMonitorLoop / [warpAutomatic](../backend/internal/gateway/automatic.go) 共用可取消上下文。旧显示或旧检测任一关闭即迁移为关闭。通用批量只在明确指定时包含 WARP；关闭时手动结果限于任务和端点，不补写延迟历史；速度设置独立。停用期间不清除存量历史。
- 首访聚合（当时的 `warp_first_latency.go`）从原始数组下标 0 取值，不取首个成功。21:36 桶回放均值为 (2040+9073+2252)/3 = 4455 ms，成功 3/6，最慢 9073 ms；旧 15 次成功均值 1530.87 ms。没有数组的旧历史无法回算。图表虚线标识旧口径；同桶重复时间戳不重复计数。
- 本地 WSL 后端 go test ./... -count=1 -timeout 300s 通过，重点复验 [首访、迁移及快速启停](../backend/internal/gateway/warp_first_latency_test.go)。前端 npm run build 通过，Chromium 用模拟 API 验证 1440、390 px：关闭后改参数、恢复默认、单独保存测速均不重开延迟，暂停提示、首访/旧口径/全失败/无样本、Xray 与 WireGuard 单位通过。图见 output/playwright/warp-first-*、warp-param-*。未部署，未在线验证自动优选运行中取消、实际升级或长周期存储增量。

## 2026-12-19 · v0.9.294 Xray 与 WARP 延迟分项

[探测](../backend/internal/gateway/probe.go)逐请求附加 GotConn 并保留现有 WARP 流归因钩子。首笔失败仍占首访尝试，后续必须全部观察到 Reused 才归入复用，混合重试及未取得连接单列在总体。沿用 3 次预算，不能推断客户端应用或整条上游隧道复用。原有实时最快值与优选不变。[分项窗口](../backend/internal/gateway/latency_phases.go)取代未部署的单独 WARP 首访草稿；升级遇旧窗口新建记录，不推算旧历史。历史读取同快照、同查询预算；[前端](../frontend/src/latency_phases.tsx)按实际成功数加权。复验见本地验证（历史文件 `VERIFICATION_v0.9.294.md`）与部署记录（历史文件 `DEPLOYMENT_v0.9.294.md`）。长期高频写入的额外数据库增量未实测。

## 2026-12-19 · v0.9.294 延迟分项存储成本与 Xray 开关边界

- [探测及选路](../backend/internal/gateway/probe.go) periodic → detect → latencyWithClient 沿用每轮至多三次主动尝试。recordProbeResult 保留每节点最近 120 轮摘要并调度 measurements.json；[storeMeasurement](../backend/internal/gateway/history_intervals.go) → storeLatencyStats → [storeLatencyPhases](../backend/internal/gateway/latency_phases.go) 在同一事务内给 HTTP 的 samples、latency_stats 每窗口各一行增加两行分项，每轮更新，窗口内复用已有行，不补算旧数据。ICMP 不走分项。删除原窗口触发清理。[容量估算](../backend/internal/gateway/retention.go)仍按 samples 和 icmp_samples 总行数 × 256 字节，非文件硬限；[周期清理](../backend/internal/gateway/history_usage.go)每 5 分钟按保留期、估算上限分批处理。
- 北京时间 23:10:39 两环境只读核对：周期 60 秒、历史 300 秒、延迟保留 30 天及 256 MiB。环境 1 Xray 手动、3 个启用节点、ICMP 关闭。新分项连接 latency_stats（kind=samples，按 node、t，轮数与尝试只计 phase=0）：23:03:15–23:10:17，Xray 24 轮 72 次、6 窗口 12 分项；WARP 8 轮 24 次、2 窗口 4 分项。环境 2 仅 WARP，5 轮 15 次、1 窗口 2 分项。23:11 分按节点索引复查环境 1 近 24 小时原始窗口 Xray 783、WARP 261，跨升级。Xray 计数 1,048,579，比策略估算阈值多 3；升级以来仅 6 个新原始窗口。最早 1,000 条跨 11 月 20 日 16:47:37–16:56:04、涉及 7 个节点，不能将旧存量归因于双曲线。
- 复验：使用当前 latency_phases DDL、本地内存 SQLite 4 KiB 页、三组 17 字节匿名标识与 WARP，按每组 288 个窗口/天 × 30 天、每窗 5 轮两行插入。整数毫秒与按浮点宽度模拟的分项表净分配分别约 3.48 和 5.21 MiB。属于量级估算，不含 WAL、其他表、空闲页等；线上短样本仅 1 页，长期文件增长和写入开销尚未实测。
- [Xray 延迟单项](../frontend/src/hubs.tsx)控制展示。模块监控总开关控制历史、流量和连接监控，周期探测取决于组件及检测策略，独立于模块监控。关闭真连接延迟检测或将间隔置 0，暂停新周期和 autoSelect（含[顺序选路](../backend/internal/gateway/exit_order.go)、全部失败时的 WARP 兜底和恢复判断）；手动检测可用，模块监控开时可写入历史。[评分](../backend/internal/gateway/score.go)要求最近检测不超过 max(120, 3 × 间隔 + 超时) 秒。[独立 ICMP](../backend/internal/gateway/automatic.go)仍按自身策略执行。开关影响根据 v0.9.294 源码核对，未在线切换。

## 2026-12-19 · v0.9.295 连接复用、稳定性与共享检测配置

- [统一设置卡](../frontend/src/monitoring_settings.tsx) → [增量提交](../frontend/src/probe_interval_settings.tsx) → [校验和保存](../backend/internal/gateway/true_probe.go)。服务与监控入口共用同一后端状态；单改探测不提交保留策略。历史间隔另行保存并校验旧值，第二步失败时第一步可能已生效。保留 Xray 原零间隔暂停语义。模块总开关关闭时不再启动 Xray 周期真连接，取消旧批次；自动切换重新检查有效状态。WARP 停用沿用原上下文取消。
- periodic → detectBatch / WARP 独立周期 → 健康缓存 → storeMeasurement。仅健康模式仍维护健康和近轮摘要，跳过 HTTP 历史写入。原三次预算、分项表和健康评分口径不变。监控曲线按节点或隧道独立，查询复用时不使用实时最快值；[最近检测](../backend/internal/gateway/recent_latency.go)联查分项与请求计数。
- 复验：相同窗口给三个节点不同的复用耗时，以 8/10 与 10/10 成功交替验证加权，5 桶以下不算 P95，旧点无复用，全部失败保留 0% 成功率。浏览器用模拟 API 分别从服务、全局与监控入口回读；后端覆盖旧值冲突、零间隔、三种模式与写入边界。P95 只描述有效时间桶均值的高位，无法复原单次请求分布或代表整条客户端链路。见验收（历史文件 `VERIFICATION_v0.9.295.md`）。
- 升级前基线（北京时间 2026-12-19 23:26:11 至 23:56:11，环境 2 晚 1 秒），按原始窗口建点时间落窗，只读联查 latency_stats 和 latency_phases。环境 1 三个匿名节点复用均值 139.83、291.65、333.48 ms，成功请求 87/87、78/78、90/90；环境 2 WARP 全请求 82/87，确认复用 53/53，另 5 次失败不能单凭总量归为首访。验收跨北京时间午夜完成，详见部署记录（历史文件 `DEPLOYMENT_v0.9.295.md`）。

## 2026-12-20 · v0.9.295 Xray 延迟时间点和悬浮范围复核

- [detectBatch → latencyWithClient](../backend/internal/gateway/probe.go) 限并发，每节点正常完成一轮后取时间。请求有先后，但 [storeMeasurement](../backend/internal/gateway/history_intervals.go) 按节点上一窗口起点和历史间隔判断是否新建，窗口内各轮共用起点；[首访和确认复用](../backend/internal/gateway/latency_phases.go) 共用 node、t，分 phase。没有复用样本时不能拿首访填补。
- [历史接口](../backend/internal/gateway/recent_latency.go) 对同一查询统一分桶，返回时间为桶左边界（首桶裁到查询起点），不是单次请求时刻。[曲线](../frontend/src/views.tsx) 各画各的序列，悬浮内容按 atTime 精确取键；[提示与统计](../frontend/src/latency_phases.tsx) 分别取对应时间的行及该节点所选范围内的数据。即使选首访，下方也固定为复用均值、复用桶均值 P95、全请求成功率。
- 复验方法：按 [historyBucketWidth](../backend/internal/gateway/monitor_runtime.go) 对 3 个节点、整 1 小时计算，查询桶宽 6 秒。两节点窗口起点若分别为整分钟后 11、12 秒，分到 06、12 秒，后者精确查询不会列出前者。对比同一行的 first、reuse 和 time，再核对节点筛选或长时间范围改变桶宽后的统计。基于源码和截图，未读取当时生产逐轮数据，不能据悬浮缺项断言漏采，也不能将相邻窗口当成同轮。

## 2026-12-20 · v0.9.296 Xray 时间轴和节点对比

- [批次](../backend/internal/gateway/probe.go)起点在并发排队前确定，[写入](../backend/internal/gateway/history_intervals.go)按固定间隔比较批次所在时段，同一事务的延迟统计和分项仍共用窗口。真实完成时间保留在 last；[查询](../backend/internal/gateway/recent_latency.go)按记录间隔整数倍归组，将末窗口完成时间作为 last_probe_at。没有新增探测、迁移或回填。历史旧窗口内部的实际每次耗时和时刻不能还原。
- [节点图](../frontend/src/node_latency_chart.tsx)按统一时间网格在当前时段内选曲线，空位只用于定位和断线。可选 1–5 个节点；同一节点整段统计使用相同的统计函数，不跨节点合并。无复用样本不代表请求失败。长时段的 P95 仍随展示粒度变化。
- [回归](../backend/internal/gateway/latency_alignment_test.go)：同批 1198 秒开始，1199 与 1203 秒完成，均归到 900 秒起始的窗口；相同完成记录重放不重复计数。复验和限制见验收（历史文件 `VERIFICATION_v0.9.296.md`）。

## 2026-12-20 · v0.9.297 · 延迟图提示与 WARP 默认曲线

- 原 [Xray 节点图](../frontend/src/node_latency_chart.tsx)按时间轴中点决定反向贴边，提示框到选点距离随图宽变化。改由 PointerLayer 的同一组坐标绘制时间线、高亮点、定位提示框；高度随内容变化，容器窄于 720 px 时移至图下。
- [History](../frontend/src/views.tsx) 对 [latencySeries](../frontend/src/latency_phases.tsx) 已有的分项数据只切换可见曲线；默认与重置同时显示复用和首访，旧口径单独保留，不新增请求或记录。
- 正式前端构建配合模拟 API 在 Chromium 复验：移动光标至左、中、右、缺测及零值，固定后改变窗口宽度，时间线与提示框横向间距约 12 px、未越界；390 px 触屏点按后在图下显示。WARP 核对新旧混合、仅新、仅旧三种数据的图例选中状态、实际曲线数量和重置。仅验证本地展示，未在生产环境复验。

- 部署后补验：两套管理入口实际返回的脚本、样式均与正式构建匹配，首访及复用历史继续更新；交互检查使用同一构建和模拟数据。见验收记录（历史文件 `VERIFICATION_v0.9.297.md`）。

## 2026-12-20 · v0.9.298 监控项与检测偏好

- 路径：monitoring_settings.tsx → useProbeIntervals → MonitorItemsSettings / DataPolicyCard → /api/monitoring/probe-intervals → trueProbeView / saveTrueProbe。Xray 和 WARP 将启停、模式偏好、模块状态分开，旧客户端 mode=off 只暂停。WireGuard 保留 items 显示与主动 ICMP 两套语义。
- 证据：true_probe_test.go 核验两种模式、关闭和旧零秒恢复。浏览器拦截请求验证 Xray/WARP 修改流量时不发送 latency；重新启用旧零秒并全部保存间隔时，第二卡按自身刚恢复的 60 秒校验，保留用户新值。
- 复验：运行网关测试、前端构建和配置同步检查。分别从服务与监控设置保存、刷新，核对模式和开关，模块总开关关闭后检查实际 enabled。浏览器使用模拟接口，未在线强制切换检测；历史间隔与监控项仍是分步写入，不能推断为跨文件原子操作。

## 2026-12-20 · v0.9.299 服务监控名称和吸顶栏

- 路径：monitor_labels.ts → monitor_items.tsx / hubs.tsx / monitoring_settings.tsx → views.tsx、traffic.tsx、connections.tsx。名称和默认顺序在前端定义，沿用原视图键、延迟接口和保存路径。WireGuard 的检测设置卡片移至流量前，历史连接明细只作为开关。
- 证据与复验：正式构建通过 Chromium 模拟接口检查四项开关、视图切换、两种保存入口。分别测量 .section-shortcuts 和 .lane-actions 的首个按钮与下方标题图标的位置；滚动 .page-scroll[data-scroll-page] 确认 is-stuck。结果见本版验收记录。未在现场改写监控偏好。

## 2026-12-20 · v0.9.299 环境 1 GFW 手工顺序与全站卡片间距评估

- 路径：[规则编辑器](../frontend/src/custom_rules.tsx) → [setRules](../backend/internal/gateway/rule_subscriptions.go) → [compileRoutingPlan](../backend/internal/gateway/routing_plan.go) → [Xray 与代理 QUIC](../backend/internal/gateway/proxy.go) / [智能 DNS](../backend/internal/gateway/lan_dns.go)。手工排序后编号会变，跟踪规则用来源、条件和动作；恢复默认从预设和订阅重建草稿，不等于重读现场顺序。当前预设含 UDP 443 阻断，管理端与新建界面默认不开启代理 QUIC 屏蔽。
- 北京时间 09:40:36 保存的活动规则集：私网排除在接管前，核心基础标签按 P2 至 P68 排列，最后 default 直连。62 条 .quic 均在相应父规则前，未见全局 UDP 443 阻断。公共代理列表的 55 个分片归一化后与核心一致，含 26,527 个后缀、772 个精确域名、151 个正则。31 个直连例外均会匹配代理列表后缀，25 个也会匹配 Google 后缀；GFW / GreatFire 去重后的 4,471 个后缀本次均被公共列表覆盖。数据源更新后需重算。智能 DNS 不用通用 GeoIP 或未限端口的 IP 规则决定查询域名的上游。
- 复验：只读比对活动规则及生成文件的顺序、标签、选择器和末条动作，核对服务启动参数。按域名逐级比较父域后缀，精确和正则另计。上述为静态覆盖关系，未发业务请求，未验证每个客户端的嗅探或出口。
- 版式：[card_spacing.css](../frontend/src/card_spacing.css) 的 42 px 标题栏居中放置 28 px 行，已有 7 px 上部留白。正式构建、模拟接口、Chromium 在 1920 / 1440 / 390 px 测 30 个页面状态，共 432 个卡片及工具栏实例。统一四边 padding 16 px 时，273 个可测标题上距 23 px；保留补偿时为 16 px，桌面工具栏 60 px。两种样式均无新增横向溢出。复验用标题边界减卡片内框顶边并对比吸顶栏首按钮与标题的横坐标。临时试样位于 output/playwright/strict16.cjs、strict16.json。非全量数据或所有交互状态测试，未变更设计标准、应用和部署。

## 2026-12-20 · v0.9.300 GFW 预设与全站间距

- 新增与恢复 GFW 复用 restoreRules → update-preview → templateRules；在前端预设的两个订阅位置展开直连例外和公共列表，手工顺序由 setRules 读取。publicGroups 只折叠连续同策略行。查看、搜索、选中、导出不改变后端规则结构。管理端配置初值和恢复设置均打开 block_proxy_quic，读取已有布尔值优先。原有的非 GFW 预设不变。
- 复验：前端正式构建模拟一次例外源失败，随后成功添加 55 个分片，整组停用、搜索并启用末片、折叠为不同策略组、插入可选自定义规则再恢复。Go 核验模板、QUIC 阻断、直连例外和默认动作。真实环境用升级前后策略和核心路由摘要比对，不触发恢复或下载新规则。订阅变化和真实域名可识别性仍取决于运行环境。
- 主卡片和吸顶栏共享 16 px 变量，标题采用行高补偿。按 1920、1440、390 px 检查卡片及工具栏。总览预览在改变视口后需等容器重新布局再测。

## 2026-12-20 · v0.9.304 WireGuard ICMP 目标范围

- v0.9.303 的 History 将配置、最近记录和时段记录合并，默认选择全部，导致未启用 Peer 占用图例，启用图标与失败记录冲突。采集端接口消失时，路径验证无法通过仍可能产生不可用记录。
- wgMonitorLoop → collectWGPeerICMP 先按 wg show interfaces 精确匹配，按轮次缓存接口配置；保留运行中目标的真实失败。wireGuardTargets → History 将当前目标与时段内有数据的历史目标分开。/api/latency-history 的 recent=1 不跟随图表时间范围。监控展示开关和独立 ICMP 探测策略语义未合并。
- 复验：TestWGMonitorOnlyRecordsLiveTargetsAndResumes 模拟接口停止和恢复，检查 ping 与 SQLite；正式构建在 1440、390 px 使用模拟接口检查 5 个 Peer、筛选、历史地址、空态及实测零值。生产不启停隧道，不据 ICMP 失败判断业务中断。

## 2026-12-23 · v0.9.304 Cloudflare 入口与 Xray 节点统计

- 静态核对 4f97b4f。[节点编辑](../frontend/src/nodes.tsx) → [buildEngine → resolveEntry → canonicalOutbound](../backend/internal/gateway/proxy.go)：原生节点的 server 为域名时，生成配置时取直连解析的首个 IPv4，失败时尝试已有缓存。运行配置写入 IP，外部 DNS 轮换本身不更新该配置。WS + TLS 可显式保留原 tls.server_name、transport.headers.Host 与路径；缺省值可能随 server 改变。此结论不直接套用到 gRPC authority。
- [FindPing](https://www.findping.com/ip-data/cloudflare-ips) 提供按运营商筛选的边缘地址、动态域名和 CSV。与 [WARP 候选来源](../backend/internal/gateway/warp_discovery_sources.go) 分开看：清单能解析不代表支持所选隧道协议，需验证实际握手和隧道内请求。参见 [Cloudflare 客户端入口](https://developers.cloudflare.com/cloudflare-one/team-and-resources/devices/cloudflare-one-client/deployment/firewall/)。
- [traffic.go](../backend/internal/gateway/traffic.go) 从核心 outbound 计数按 out- 前缀匹配节点，计算字节差与速率。[活动连接](../backend/internal/gateway/connections.go) 另走业务接口计量 → bindRoutes → filterXrayBusiness，核心回调或完整元组日志可确认出站标签，但未映射为业务 node_id；汇总将 Xray 节点标为不可用。[连接筛选](../frontend/src/connections.tsx) 禁用业务节点选择，隧道传输诊断仅对入口可唯一匹配的套接字归属节点。
- 复验方法：用隔离的 WS + TLS 样例比较生成地址、证书名称和 Host，再对照同一流的 outbound_tag、node_id 和节点筛选状态，含共用入口、冲突与未确认事件。此次仅核对源码与公开资料，未测线上节点兼容性、实际收益或可归属比例。

### 同日补核：FindPing 用于 WARP 候选端点

- [自定义发现](../frontend/src/warp.tsx) → [listTargets](../backend/internal/gateway/warp_discovery_sources.go) → [discoverWarp](../backend/internal/gateway/warp_discovery.go)。非内置来源切换后默认使用清单端口，裸 IPv4 此时会跳过；明确指定端口后接受首列公网 IPv4，网段留空可接受内置范围外的公网地址，按地址与端口去重。网页或动态域名本身不是清单。一键智能优选固定走内置来源。
- 独立隧道通过后另测隧道内 HTTPS。成功发现会备份并替换同协议候选列表，不直接切换官方客户端；当前端点可作为对照，不能把整轮成功当作外部来源通过。官方验证另走 [verify-best](../backend/internal/gateway/warp_verify_best.go)。
- 离线运行 gateway 包的 TestWarpDiscoverySourceFilters、TestWarpDiscoveryListAcceptsPublicAddressesOutsideBuiltInRanges、TestWarpFeedQueryAndPerEntryPorts、TestScoutPreflightFailureDoesNotTouchOfficialTunnel、TestScoutReportRejectsMissingAndTornTunnel，5 项通过。未对候选 IP 发起网络测试，未验证现场握手、性能和官方切换。

### 2026-12-23 · 环境 1 独立隧道实测（v0.9.304 工作副本）

- 北京时间 10:02:55–10:05:24。取 FindPing 09:38:50 快照，9 个不同公网 IPv4。按 warp_candidate_probe.go 的独立用户、临时路由标记和官方 SNI，以 WarpScout 0.19.0 串行指定单个端点，MASQUE TCP 和 UDP 均测 443，隧道内请求 10 次 ping，读取 JSON working 结果。未调用会更新候选列表的 discoverWarp。逐项结果在本地 output/warp-findping-20261223-1002.csv。
- FindPing 两组均为 0/9，无可用隧道；未对失败样本计算 RTT、丢包或 HTTPS 延迟。对照为官方当前 IP 162.159.198.2 固定测 443，不能据此认定官方正在使用该端口。TCP 对照隧道 RTT 137.216 ms、丢包 0%；重新建立独立 SOCKS 隧道核对 Cloudflare trace 为 warp=on、LAX，Google 204 三次成功，首次 599.05 ms、复用 144.62 和 150.20 ms。UDP 对照同 IP 两次及 162.159.198.1 一次均无可用隧道，无法区分候选不支持和独立 UDP 新建链路问题。
- 10:02:20、10:05:39 两次核验：官方 MASQUE UDP 已连接，同一入口，握手计时连续；管理服务、Xray 和 warp-svc PID 及候选与官方结果文件摘要未变。最终无独立探测进程或临时标记表残留。复验需同一入口同一协议对照，并记录清单快照与网络状态；本次未验证官方切换或其他端口。

### 2026-12-23 · 环境 1 WARP P0/P1 复核（运行 v0.9.304；修复为本地候选）

- 北京时间 10:12:47–10:27:35。官方客户端在独立网络空间内保持 MASQUE UDP，6 个套接字关联多个端口。10:13:27–30 在 fw-uplink 按外层元组观测两次 trace（均 warp=on、LAX），活动期 44 出、47 入均为 162.159.198.2:500/UDP。此结论限于观测窗口，不修改未知端口的推断逻辑。
- **更正上一轮 TCP 对照的含义**：[原独立探测](../backend/internal/gateway/warp_candidate_probe.go)在 −170 写报文及连接标记，但 [vpm output](../backend/internal/gateway/proxy.go) 在 −130 检查 socket mark，仍写入 DSCP 1。环境 1 用 mark 0x100cf、TOS 0x04 查路由命中表 16080/vpm-tun，清 TOS 后走 ens16。旧 TCP 成功不证明直连可用。10:22:41 起同地址 A/B，旧规则 UDP 500 失败，TCP 443 成功且 vpm-tun 63 出 62 入；改为 −120 仅对独立账号 IPv4 恢复标记并清 DSCP 后，UDP 500 通过（ens16 63 出 68 入），TCP 443 失败（ens16 11 出 12 入，另有 vpm-tun 1 出）。不能推断其他流量绝不经过代理。
- 10:15:34–10:27:32，WarpScout 0.19.0、官方 SNI、单目标串行、每次 10 次隧道 ping。建隧通过后重建独立 SOCKS，核对 trace 和 3 次 Google 204（超时 6 秒）。本地 output/warp-p0-p1-20261223.csv 保存 51 条独立组合，重合来源共用测试结果。内置 UDP 两地址七端口 14/14 建隧、13/14 三次均成功；162.159.198.1:4443 首次超时。BestCF 默认 WARP-MINI-443 清单 SHA256 690c244d7bc440aef3372d589fe7ca6822e3280542b521168e2e2aa191ce33d0，10 个 IPv4 端点，另有域名不参与。UDP 3/10 三次均成功，其中 2 个与内置重合，新增 162.159.199.1:443 复用 296.02、295.98 ms，当前地址独立复测 359.75、358.29 ms；TCP 0/10。内置 TCP 只对照两个 443，均失败。原 FindPing 九地址的 UDP 和 TCP 443 复测均 0/9。单轮结果不能证明持续性、其他端口或正式客户端切换成功。
- [复测池](../backend/internal/gateway/warp_rechecks.go) → [发现](../backend/internal/gateway/warp_discovery.go)及[自动复测](../backend/internal/gateway/automatic.go) → [独立探测与评分](../backend/internal/gateway/warp_quality.go)。复验以同目标不同账号的隔离内核路由、历史列表替换、失败冷却、整轮全失败、同小时新旧口径及局部指标复测为准；官方切换另行验证。结束时官方连接和入口未变，握手计时 107642 → 108530 秒，管理、Xray、warp-svc PID 及候选与官方记录文件摘要未变。无测试进程、临时表残留；未写入现场质量库、切换端点或部署。

### 2026-12-23 · FindPing 失败分层复核（环境 1 v0.9.304）

- [FindPing](https://www.findping.com/ip-data/cloudflare-ips)发布 Cloudflare Anycast 低延迟地址，不提供 WARP 建隧证明。[Cloudflare One 公布的 MASQUE 入站范围](https://developers.cloudflare.com/cloudflare-one/team-and-resources/devices/cloudflare-one-client/deployment/firewall/)为 162.159.197.0/24，不能将它当作消费端的允许清单。核对 [探测实现](../backend/internal/gateway/warp_candidate_probe.go) 与前述 CSV：同一 UDP 443、同一官方 SNI，09:38:50 快照九地址 0/9，环境 1 实测 162.159.198.1、162.159.198.2 和 162.159.199.1 均成功。缺少 UDP 逐层错误，不能区分服务未提供、路径限制和认证失败。
- 北京时间 10:47:13–20 在环境 1 以独立 SO_MARK 0x100cf 套接字逐地址测试 TCP 443：常规 www.cloudflare.com HTTPS trace 9/9 返回 200；消费端 MASQUE 域名、ALPN h2 的 TLS 握手 9/9 收到连接重置，三个 UDP 成功的对照地址同样重置。10:47:45–10:48:09 固定两组 ALPN 均为 h2 复核，九地址中四个普通域名成功协商 h2、WARP 域名重置，另五个两个域名都在 TCP 建连时超时；对照组一个同样差异、两个同样超时。该对照未使用客户端认证，不能替代完整 WARP 隧道或定位重置来源。正式隧道未切换。复验应保留同端口、同协议对照和各阶段错误，不以普通 HTTPS 探活判定 WARP 可用。

### 2026-12-23 · WARP 当前远端端口（环境 1 v0.9.304 只读核验，本地候选未部署）

- 北京时间 10:50:27、10:52:58，warp-cli 2026.8.2115.0 显示 MASQUE UDP，Endpoints 只含 IPv4 和未指定的 IPv6。foxray-warp 中同进程有 6 个已连接 UDP 套接字，目标端口 443、500、1701、4500。唯一 ASSURED 流由本地临时端口 46559 对应远端 162.159.198.2:500，与 10:13:27–30 的独立外层观测相符。跟踪计数关闭，不能用字节增量判断。
- 复验：[warp](../backend/internal/gateway/services.go) → [observeWarpEndpoint](../backend/internal/gateway/warp_endpoint_observation.go) → [前端显示](../frontend/src/warp_endpoint.ts)。比对同一时刻的客户端状态、网络空间内按目标筛选的 ss 与 conntrack，核对 PID 和双向流的原始五元组。[测试](../backend/internal/gateway/warp_endpoint_observation_test.go)回放六套接字、同端口多流、冲突、单向、断线、协议及进程不匹配，核对缓存、计时和候选隔离。Linux 隔离网关全量回归、go vet、前端构建通过；合成数据浏览器核对 1440/390 px 两处显示，首页另核对 320–1920 px 共 9 种宽度。TCP、WireGuard 仅合成回归；未实切官方隧道。仅适用于 IPv4，不能保证空闲或切换期始终有唯一匹配。

### 2026-12-23 · WARP 混合候选来源（v0.9.305）

- [现有延迟采集](../backend/internal/gateway/warp_monitor.go)在同一连接前后得到相同入口且检测成功时记录 UDP 线索，按地址每日最多一次。近 30 天最多取 64 个。[候选计划](../backend/internal/gateway/warp_smart_pool.go)读取新口径成功历史、客户端记录、内置、近期订阅缓存和其他端口，按 10/7/5/2 预留、冷却去重并补位。[发现](../backend/internal/gateway/warp_discovery.go)仍逐个建隧；自定义范围不参与混合。独立探测、官方切换、现网连接观测是三份不同的证据。
- 复核 BestCF 两个默认清单时使用 FoXray-Gateway/0.9.305 请求均返回 200，各 10 条 IPv4，不能假定清单内端口与文件名一致。环境 1 旧配置 BestCF 和在线各 1 条，间隔为 0；不改写。现网无 IPv6 默认路由，未扩展 IPv6。已通过[专项回归](../backend/internal/gateway/warp_smart_pool_test.go)和桌面、手机浏览器验证。新端口能否持续建隧及官方客户端是否能切换仍以实测为准。

### 2026-12-23 · 环境 1 v0.9.305 升级复验

- [状态采集](../backend/internal/gateway/services.go) → [端口匹配](../backend/internal/gateway/warp_endpoint_observation.go) → [成功轮次](../backend/internal/gateway/warp_monitor.go) → [线索文件](../backend/internal/gateway/warp_smart_pool.go)。11:30:46 复核 6 个套接字、唯一双向流和新增的 0600 缓存，三者对应当前远端 162.159.198.2:500/UDP；客户端统计仍仅报 IP。既有端点配置、候选结果、正式验证记录和订阅摘要不变。
- 复验方法和限制见本版验收（历史文件 `VERIFICATION_v0.9.305.md`）。后续在获授权的优选任务中核对来源分布及逐端点真实建隧结果，持续可用性和正式切换结果不能从本次学习推断。

### 2026-12-23 · 环境 1 v0.9.305 手动指定 MASQUE UDP 端点超时

- [延迟预选](../backend/internal/gateway/warp_metrics.go)通过独立 SOCKS 调用[三次请求](../backend/internal/gateway/probe.go)，首访与复用合计。[评分](../backend/internal/gateway/warp_quality.go)中三次成功且其他条件满足即可参选，历史少于三条不加权。11:41:27（北京时间）内置候选 162.159.198.1:4443 三次均成功，中位 286 ms、最慢 2141 ms，历史 1 条；11:42:53 测速 1611 KiB/s。按均衡权重重算，前三名原分 54.2、53.5、52.7；去除测速项仅作对照，分别为 57.11、57.27、57.33。单轮排名不证明正式隧道可用。
- [手动激活](../backend/internal/gateway/warp.go)仅 masque-h2 切换前再独立预检，masque 直接设置 H3Only 和指定地址，[等待](../backend/internal/gateway/services.go)最长约 45 秒，两次连续轮询特定 Unable 文案才提早终止。warp-svc 于 11:43:54.213 接受指定端点，首轮握手超时后改用非 PQ 进入建连，11:44:00.564 开始隧道连通性检查。11:44:08.564 和 16.916 Tunnel trace 超时；11:44:10.235 QUIC 空闲超时、连接关闭，16.916 报 BrokenPipe，后续握手多次 AllChecksTimedOut，目标从未 Connected。11:44:40.468 [正式失败](../backend/internal/gateway/warp_official_results.go)写入 1 次，首次冷却 1 小时。40.557 清除指定端点，恢复原自动选择，42.781 Connected/NetworkHealthy，实际为 162.159.198.2:443/UDP，不保证与切换前端口相同。
- 只读复验：journalctl -u warp-svc --since "2026-12-23 03:43:50 UTC" --until "2026-12-23 03:44:55 UTC" 按状态、建连、trace 与 QUIC 错误筛选，核对 warp-scout-results.json 与 warp-official-results.json 对应项。11:48:19 warp-cli tunnel stats 与 foxray-warp 内 ss、conntrack 的唯一 ASSURED 流一致。无当时的外层双向抓包，不能判定具体丢包位置、端口被封或对端服务故障。未重试切换或改现场配置。

### 2026-12-23 · v0.9.306 WARP 切换保护回归

- [延迟与质量](../backend/internal/gateway/warp_quality.go) → [排名](../backend/internal/gateway/warp.go) → [切换前独立预检](../backend/internal/gateway/warp_candidate_probe.go) → [验证和恢复](../backend/internal/gateway/warp_verify_best.go)。回放首访 2141、复用 284/286 ms，复用中位数 285 ms、抖动 2 ms；不把没有连接复用证据的重连混入。历史间隔 300 秒，失败打断，短时间连点不累计。分时条件和正式历史边界见[测试](../backend/internal/gateway/warp_stability_test.go)。
- 只读复核环境 1 11:43:54–11:44:40 的 warp-svc 日志：journalctl --grep 与 -n 160 组合按逆序返回，改用 -n +160 核对正序，25 条命中记录。按目标确认后识别隧道连通性失败与中断，不把后来的握手超时当作唯一原因。日志受限、版本差异或端点证据冲突时使用原错误。未在生产重放断开动作。

- 环境 1 于北京时间 13:25:22 从 v0.9.305 升至 v0.9.306，保留原正式隧道和手动模式。[延迟写入](../backend/internal/gateway/history_intervals.go)以目标为单位决定是否沿用原窗口，[统计写入](../backend/internal/gateway/latency_rollup.go)更新 latency_stats.last。13:27:02 复核，WARP、WireGuard 的旧窗口已有升级后成功样本；仅按窗口起始时间计新增行会误判停采。见生产验收（历史文件 `VERIFICATION_v0.9.306.md`）。

### 2026-12-23 · v0.9.307 开发中：WARP 自动补齐分时验证

- v0.9.306 的手动发现只执行首轮；[周期评估](../backend/internal/gateway/automatic.go)要求启用自动策略，后续可能调用 chooseWarp 并验证切换。新的一次性任务从 [WarpPage](../frontend/src/warp.tsx) 经 warpAction → [submitWarpRounds](../backend/internal/gateway/warp_rounds.go) → discoverWarp（仅智能发现）→ completeWarpRounds → scanWarpTargetsLocked → saveWarpQuality → rankWarp，到更新推荐为止。最多跟进 3 个候选、每个最多补 2 轮。等待时释放独立探测锁，保留一个后台任务和评估互斥锁；不额外启动服务，不新增持久化表。
- [模拟时钟回归](../backend/internal/gateway/warp_rounds_test.go)：从一轮开始跨两次 300 秒间隔，第二轮丢包 50% 的候选不再补测；指定已有两轮的候选只探测一次。重复任务、取消、监控关闭和探测锁释放验证通过。Linux 隔离网络 WARP、Scout、官方验证与内核路由专项、Go vet、正式前端构建通过。Chromium 合成 API 在 1440/390 px 验证启动、重新载入、取消、单个指定以及关闭监控后仅测一次，未向正式切换接口提交。未部署，未实测公网三轮或改变正式隧道。

### 2026-12-23 · v0.9.307 环境 1 部署与复核

- 北京时间 13:50:52 环境 1 从 v0.9.306 升级至 v0.9.307（bd86cf3）。本次自动补测使用现有管理进程和质量历史，无新增常驻服务。真连接延迟已开启、手动模式保持，正式隧道仍为 162.159.198.2:443/UDP，握手延续。13:52:12 查监控库：WARP 新窗口两轮 6/6，Xray 三个节点和 WireGuard 的旧窗口继续更新 latency_stats.last。
- 部署与回退（历史文件 `DEPLOYMENT_v0.9.307.md`） · 生产验收（历史文件 `VERIFICATION_v0.9.307.md`）。线上未启动整轮优选或切换隧道；分时间隔及任务交互在隔离环境验证。

### 2026-12-23 · v0.9.308 WARP 手动对比、自动补测与状态卡片

- 环境 1 v0.9.307 于 13:57:46（北京时间）留下 warp.discover，24 次中独立隧道通过 17 个，无后续补测记录。14:44 监控开启，手动模式，客户端仅报 IP，进程四个远端端口中只有 UDP 443 有双向 ASSURED 记录。旧版发现依赖前端显式标记，不能从日志还原当时请求体。
- warpAction → submitWarpRounds 由服务端识别智能发现与监控状态；warpScoutView 只向同一轮的实际候选暴露排期。warpComparisonAddress → verifyWarpSelection → sameWarpBaseline 在明确手动确认后接受可信观测；不改变周期切换基线、监控键或用户选点设置。回退确认自动设置和连接，重新比较要求同协议、同设置、同地址和端口。
- 隔离网络与浏览器使用验收记录（历史文件 `VERIFICATION_v0.9.308.md`）中的场景。公网三轮达标及正式切换结果取决于后续操作，不能用独立预检替代。

### 2026-12-23 · v0.9.308 环境 1 验收

- 北京时间 14:49:01，环境 1 从 v0.9.307 升级到构建 143c16d。管理、独立 DNS、178 份网页资源、TCP/UDP 解析和两条 HTTPS 路径通过。11 个配置及结果文件摘要与权限保持；WARP 进程及握手延续，进程四个端口中仅 UDP 443 有双向确认。延迟开关开启、手动模式保持。
- 14:50:22 已确认主机、流量、业务、Xray 三节点、WireGuard 和 WARP 延迟续写。WARP 跨升级汇总桶新增一次 3/3 请求。生产没有发起优选或切换，旧任务不追溯。见部署与回退（历史文件 `DEPLOYMENT_v0.9.308.md`）和验收数据（历史文件 `VERIFICATION_v0.9.308.md`）。

### 2026-12-23 · v0.9.310 分页表格与说明图标

- WARP 候选在 warp.tsx 合并协议、筛选排序，ui.tsx 的 Table 分页后由 table_column_sizing.tsx 测量可见单元格。旧版失败说明紧接块级时间，SettingInfo 把前一行宽度当作负间距补偿，测量克隆又计入该间距。在 1440 px 合成数据上把该行换页，480 px 异常列宽随之移动。
- 新版说明跟随主值，仅对同一行相邻内容补偿间距。Table 按结果集共用首次有效自动宽度，外部分页使用不含页码的查询标识；实时分流加载时保留表格组件但清空并隐藏数据。仅手动宽度写浏览器本地。后端不增加请求或存储。
- 复核见验收（历史文件 `VERIFICATION_v0.9.310.md`），真实用户本机手调列宽和缩放未读取。

### 2026-12-24 · v0.9.310 同出口策略重应用、切换日志与任务已读

- [保存配置](../backend/internal/gateway/xray_settings.go)判断路由相关配置发生变化且代理启用或此前已接管时，调用 [proxyControlConfigLocked](../backend/internal/gateway/proxy.go)。重新应用成功即更新 lastSwitch 并写 switch.result，默认方式 manual、耗时固定为 0，成功时错误消息为空；[noteExitSwitch](../backend/internal/gateway/exit_runtime.go) 在原出口与目标相同时跳过出口驻留时间更新，但不阻止写日志。
- 环境 1 只读复核：按非空 ui_action 关联 switch.result、proxy.updated、policy.save，并比较原出口和目标。留存 71 条中 67 条出口相同，服务端未读的 14 条均属此类。抽查一例 routing_changed 为真且 icmp_changed 为假，同期 foxray-engine 的 systemd 日志显示停止到再次启动完成约 2.76 秒。该时长不等于业务中断时长，审计未记录具体改动字段。
- [切换列表](../backend/internal/gateway/log_retention.go)读取逐条标记及分类截止时间。前端 [api](../frontend/src/api.ts) 发起操作时先在本地确认 ui_action，[已读同步](../frontend/src/read_state.tsx)常规写回仅提交日志 ID 和分类截止时间。[任务历史](../backend/internal/gateway/task_history.go)未返回服务端已读字段，[任务中心](../frontend/src/task_center.tsx)按浏览器已读键计算已加载结果中的失败待看数。复验可按 log_id 对照任务历史和 log_read_entries，再在两个独立浏览器存储环境比较同一条结果。本次未读取用户浏览器状态，不能据数据库反推界面中的未读任务明细。

### 2026-12-24 · v0.9.311 切换与任务阅读状态

- saveXraySettingsLocked → proxyControlConfigLocked → auditProxyApply 按出口 ID 判断。切换等待时间与出口变更保持一致；仅改变代理/私有 DNS 上游不重建已接管的 Xray。legacyReapplySQL 仅识别有明确原、目标且相同的成功行，历史失败及缺字段的记录继续可查。
- submitTask → auditWithID → loadTaskReads / queryTaskHistory：实时和历史同用 logReadSQL，事务确认后刷新；任务列表按任务 ID 合并，筛选未读 error。核验方法见 v0.9.311 验收（历史文件 `VERIFICATION_v0.9.311.md`）。旧审计不能还原具体改动，耗时不可从服务停启时刻反推。

### 2026-12-24 · v0.9.311 环境 1 上线复核

- 管理与独立 DNS 切至 8ec7e13，转发进程未重启。只读执行已部署版本的 legacyReapplySQL 对照操作库，原 71 条中命中 67 条同出口成功，余下 4 条均为已读。任务失败阅读状态核对以已加载范围为限。见验收（历史文件 `VERIFICATION_v0.9.311.md`）及部署回退（历史文件 `DEPLOYMENT_v0.9.311.md`）。

### 2026-12-24 · v0.9.312 WARP 候选复测与手动清理

- 复核 v0.9.311：warp.tsx 将三类 collections 合并后先选完整筛选结果，Table 内才分页，导致 29 条选中超出原 scan 上限。环境 1 只读查看到 10 条旧版 WireGuard UDP 候选，均无建隧和有效指标。discoverWarp 只在成功时替换对应协议的列表，整轮失败保留原候选。旧口径失败地址可供复测，不能直接参与推荐；不能由旧失败推断当前可用性。
- v0.9.312 WarpPage → usePagination → Table 共用页切片，显式跨页使用筛选键快照。warpAction → scanWarpTargets 在探测锁内核对候选，按 10 个一批分协议保存历史。warpScoutView 与 pruneWarpSelection 共用资格判定，提交前用最新客户端状态和检测时间校验，不写入视图派生字段。见本地验收和未测项（历史文件 `VERIFICATION_v0.9.312.md`）。

### 2026-12-24 · v0.9.312 环境 1 上线复核

- 8bd8374 已部署。WARP 三类候选共 39 条，升级前后文件摘要一致；真实检测、批量清理和端点切换未在生产触发。线上资源与本地正式构建一致。见验收（历史文件 `VERIFICATION_v0.9.312.md`）及回退（历史文件 `DEPLOYMENT_v0.9.312.md`）。
- 复核 history_intervals.go：storeMeasurementAt 在当前汇总窗口内沿用历史行的 t，storeLatencyStats 更新实际采样时间。升级后 WireGuard ICMP 和 WARP 均出现代表点早于进程启动、采样仍在继续的情况。核验续写时按服务与节点检查 latency_stats.last，不能只统计启动后 samples 或 icmp_samples 的新增行数。

### 2026-12-24 · 全站表头选择与 WARP 行操作（v0.9.312 后本地改动）

- 复核 12 处选择列定义：原通用资源表 8 处与节点、订阅、分流规则、候选端点 4 处，现共用 [table_selection.tsx](../frontend/src/table_selection.tsx)。Table 传入实际分页切片，选中范围按可选记录计算，不影响业务开关、只读表和单选项。WARP 行内「复测」仍只传本行协议及端点。
- 正式构建、圆角及配置同步检查通过。用 Chromium 模拟接口，依次进入 WARP、节点、订阅、网络接口、路由、策略路由、WireGuard 接口及 Peer ICMP、域内及域间防火墙规则、额外 DNS 转发、分流规则弹窗。1440、390、320 px 下检查本页及跨页选择、取消、半选、翻页、末页和键盘。另用触摸模拟验证双击。截图位于 output/playwright/selection-{1440,390,320}.png。旧 wg_probe_targets.tsx 仅确认静态接入，无独立页面入口。
- 320 px 下原选择摘要从两行缩为一行，第二次点击落到首行；预留最大计数宽度后 36 组通过。另复现缩小筛选至 1 条时刷新逻辑恢复旧键，使用快照身份校验后本页、跨页均清零。自动刷新替换 1 条再恢复时，原选 23 条保持剩余 22 条，未自动追加。折叠规则末页显示 7 行对应 10 条，双击选全部 30 条。未连接生产做批量操作。

### 2026-12-24 · v0.9.312 环境 1 候选清理入口复核

- GET /api/warp/scout → warpScoutView → enrichScoutStatus → rankWarp / applyWarpOfficial → warpCandidatePrunable。warpRoundEvidence 只使用当前探测版本的质量记录；旧版成功记录可在历史中显示，但不阻止清理。整轮 HTTPS 全失败时 saveWarpQuality 跳过写库，不等于禁止清理。官方失败记录仍会使 official_ok 非空，独立于冷却是否结束。
- 复验：对照健康接口、HTTPS 入口引用的脚本、候选快照、当前隧道、官方记录及按探测版本分组的质量库。截图勾选的 7 条按现场数据均符合清理条件；另有未选中的官方验证失败记录受保护。线上脚本含「复测已选」和工具栏「清理已选无数据端点」，截图按钮与旧版一致。未核实截图标签页实际加载的脚本，未提交清理或复测。

### 2026-12-24 · v0.9.313 表头选择与复测

- TableSelectionHeading 在跨页全选时覆盖叠页图形，勾形来自用户提供的 SVG，外框使用独立的 --radius-checkbox；行选择和键盘焦点仍由输入框处理。未选、半选、本页单勾保留原生外观。正式构建验证结果见验收记录（历史文件 `VERIFICATION_v0.9.313.md`）。
- WarpPage → 行菜单「复测」→ scan 的请求仍限当前行的协议和地址；批量选择只改变本地状态，不自动发起检测或清理。后端除版本号外没有变更。
- 环境 1 已部署 cd3e895，HTTPS 入口、脚本及样式对应正式构建，178 个网页文件通过摘要核对；检测、清理交互只在本地模拟。候选、转发进程、接管及监控续写见现场验收（历史文件 `VERIFICATION_v0.9.313.md`）和回退说明（历史文件 `DEPLOYMENT_v0.9.313.md`）。

### 2026-12-24 · v0.9.313 WARP 候选发现与 Throne 1.4.7 对照

- Throne 官方 1.4.7（1df394d）[WarpWorker](https://github.com/throneproj/Throne/blob/1.4.7/src/scanner/WarpWorker.cpp)：ScanManager 读取可编辑的分协议列表，空时回退 WarpPresets。先用本机握手响应筛选端口，再分段轮流抽样，对握手成功候选通过隧道做 URLTest，只有数据验证成功才进入结果。排序先按握手未应答比例，再按成功握手中位数。对话框预选首项，应用需要用户操作。与 dev aa4d753 比对，相关的 WarpWorker、WarpPresets、warpprobe 与查找窗口无差异。
- FoXray [discoverWarp](../backend/internal/gateway/warp_discovery.go) → [planSmartUDP](../backend/internal/gateway/warp_smart_pool.go) 合并当前、官方观测、历史、内置、订阅及端口扩展，每轮至多 24 个候选。内置 MASQUE UDP 固定三个 IPv4 入口，MASQUE TCP 另设两段候选。probeScoutCandidate 与 scoutTrueLatency 独立建隧及验证复用请求；warpRoundEvidence 分时计数，verifyWarpSelection 用官方客户端比较、恢复或保留。parseScoutJSON 可接收三字符 colo，缺失不能推定位置。
- 复验：比较上述版本的 WarpWorker::discoverPorts、roundTargets、dataCheck、better 与 FoXray 的 warp_discovery_sources.go、warp_quality.go 和 warp_verify_best.go。握手成功率不等于业务请求成功率。仅源码核对；未实测 Throne 在本地宽带的命中率或验证其候选与 warp-svc 的兼容性。

### 2026-12-24 · v0.9.313 后续开发：实时分流页取消暂停显示

- [XrayPage](../frontend/src/views.tsx) → [ProxyLive / LiveLane](../frontend/src/proxy_live.tsx) → [useResource](../frontend/src/ui.tsx)：直接展示实时状态、拓扑和记录，删除顶部吸顶栏、记录跳转和冻结快照。仅激活的页签轮询观测接口，输入搜索时仍防抖；后台采集与保留设置不变。草稿和离开保护仍由配置页维护。
- 复验：正式前端构建与配置同步检查通过。Chromium 拦截接口返回模拟数据，在 1440 和 390 px 宽度下分别打开 DNS 和代理分流，状态卡顶部无占位，三块内容之间均为 12 px。检查自动刷新、切页停止隐藏页轮询、手动刷新、搜索、路径筛选、排序、分页、详情、总开关关闭提示。修改接管模式草稿后切换两个实时页，离开模块有确认提示，取消后草稿仍保留。未连接线上服务或部署。

### 2026-12-24 · v0.9.314 端点发现、实时分流与部署

- v0.9.313 的 planSmartUDP → [轮换与初筛](../backend/internal/gateway/warp_screen.go) → discoverWarp → scoutTrueLatency。检查 WarpScout v0.19.0 的 runSocksCmd：独立隧道握手后才绑定回环监听，监听后仍需另外验证数据。端口响应只作排队线索；独立账号、单任务串行和官方客户端保护保持分离。轮换只记端点、次数、最后尝试时间及是否握手。无 IPv6 路由时不进入验证。
- [候选视图](../frontend/src/warp.tsx) 以实测代码筛选，缺失显示未确认，不从地址推断。Job.details 经任务中心显示阶段比率和失败分类。代理实时分流两页随同版交付。上轮 Throne 对照仍适用于旧发现机制。
- 验收方法及边界（历史文件 `VERIFICATION_v0.9.314.md`）：环境 1 上联没有 IPv6 默认路由，不能据此确认双栈网络下的实际端点质量。独立探测、实际切换耗时和新端点命中率需要在相同线路、多轮任务下比较。

- 环境 1 已应用 6514f4f，独立 DNS 及管理程序均为 0.9.314，业务、接管与监控续写验证通过。候选快照和独立服务进程未变。现场记录见部署与回退（历史文件 `DEPLOYMENT_v0.9.314.md`）。

### 2026-12-24 · v0.9.314 环境 1 智能优选误判与任务详情（工作区，未部署）

- 北京时间 13:23:18–13:23:47，手动 warp.rounds 记录 32 个候选，快速握手 13/19，慢测未执行，没有入围和完整隧道验证记录。[screenSmartUDP](../backend/internal/gateway/warp_screen.go) 的初筛触发阈值为连续 4 次失败，与 [discoverWarp](../backend/internal/gateway/warp_discovery.go) 的连续 3 个完整验证失败共用错误文案。当天该分钟未写入 warp_quality，原 UDP 19、TCP 2 个候选仍在。
- 13:23:58 结束的 WARP 分钟桶收发均非零。13:27 复核官方客户端 Connected / healthy；按 directDialer 同一出口、SO_MARK 65743、1.6 秒超时和 350 毫秒间隔，1.1.1.1 与 8.8.8.8 的 TCP 443 两轮均超时，223.5.5.5 的 TCP 443 两轮均约 6 ms。对照地址只用于现场诊断。不能据此认定任务时段完全断网，也无法还原各次握手未响应的网络原因。
- 工作区：支持分段的智能 MASQUE UDP 使用当次已成功端点再次独立握手，避免把固定 TCP 目标不可达等同于 WARP 不可用。旧错误保留。Linux 隔离环境 go test ./internal/gateway -run 'TestWarp|TestScout|TestDiscover' 通过（回退计划文件要求 UID 0，使用 unshare -Ur）。模拟 13/19 复核通过后完成 32 个，验证真实失败、无对照、恢复与取消。
- [任务详情](../frontend/src/task_center.tsx) → /api/operations/{id}：日志按需展开，同正文去重，不同正文保留。正式构建 + Chromium 模拟 API 验证 1440、390、320 px，覆盖键盘展开、复制反馈（模拟剪贴板）、跨日、长日志、收起和返回。线上未重跑优选或切换，实际端点复核效果待验。

### 2026-12-24 · v0.9.315 环境 1 部署

上述改动已随 0035cee 在环境 1 生效。独立 DNS 和管理服务运行二进制、页面资源、转发、候选及监控续写见验收记录（历史文件 `VERIFICATION_v0.9.315.md`）。后续正常优选触发直连检查时，核对任务详情中的复核结果和完整验证阶段；保留旧任务失败原文。

### 2026-12-24 · v0.9.315 Loyalsoldier 规则订阅与分流引用复核

- 基于 136285d。[分流配置](../frontend/src/views.tsx)以 draftOnly 打开 [RuleSetsEditor](../frontend/src/custom_rules.tsx)；[订阅管理](../frontend/src/rule_subscriptions.tsx)枚举全局两库、每集一个主源、GFW 直连例外及有 feed_url 的独立规则。不是任意多份命名列表的全局注册表。共享库在「管理」独立预览和应用，更新计划单独保存；规则修改走「保存到草稿 → 完成编辑 → 全部保存并应用」。
- [GeoTagPicker](../frontend/src/geo_library.tsx)展示 kind:tag，持久化裸标签。[parseGeo → resolveGeoRules](../backend/internal/gateway/geo_library.go)按内容摘要缓存并展开域名或网段，每次展开最多 100 万项，标签不接受 @ 属性。更新缺已引用标签时阻止应用。[routingPlan.dnsRules](../backend/internal/gateway/routing_plan.go)跳过 GeoIP；[lanDNSDecisionContext](../backend/internal/gateway/lan_dns.go)在专属上游和排除之后按顺序匹配，端口须空或含 53、应用协议须为空、传输协议须匹配。域名按项遍历，正则在匹配路径编译；大组重复引用存在额外开销，未测生产时延。
- [previewFeed](../backend/internal/gateway/rule_subscription_jobs.go) → [refreshList](../backend/internal/gateway/rule_subscriptions.go) → fetchFeed → [decodeRuleSource](../backend/internal/gateway/community_rules.go) → mergeFeed。单规则限 500 项；主源每 500 项拆分，平面数据上限 250000 项，规则集总分组数另受限。[新地址草稿预览](../backend/internal/gateway/rule_sets.go)非预置、未保存主源走 2 MiB 限额，已保存常规域名主源走 8 MiB。文件名不决定阻断动作。
- 复验：取 [上游 release 快照 3966318](https://github.com/Loyalsoldier/v2ray-rules-dat/tree/396631878a737c718bba85b87d3a4eb849fb18d9) 与同版 sha256sum 对照，两库一致。离线 Linux Go 1.27.4 临时 overlay 直接调用 parseGeo、decodeRuleSource；GeoSite 1570、GeoIP 261 个可用标签。direct-list / proxy-list / reject-list 分别解析 108159 / 27053 / 217933 项（217 / 55 / 436 组）；reject-list 文本 4577495 字节，超新地址预览限制。proxy-list 与 geolocation-!cn 字面匹配项交集 26900，不能据此认定两种文件始终等价。
- 环境 1 仅复核已安装库摘要、订阅计划和公开标签交集。两库为默认源，分别有 GeoSite 1568、GeoIP 260 个标签，两库和两个公共主列表均手动更新。按已保存目标去重做精确交集，当前 27450 项公共代理列表包含 27449 项 geolocation-!cn。交集不等于实际命中或策略等价。未写入现场、未切换订阅或验证新版端到端应用。复验可用草稿「分流模拟」核对专用标签放在公共列表前后的 DNS 与业务结果。


### 2026-12-24 · v0.9.316 共享资源、分流和 WARP

复核 rule_resources → resolveGeoRules → routingPlan → Xray / DNS IPC / WARP，模拟走 rule_explain，ranking、补测和测速前经 orderWarpChoices。旧 DNS 投影遗漏 manual_order，已补齐。环境 1 既有代理主列表与已安装标签差 1 项、直连主列表完全一致。迁移先检查标签子集、原动作和绑定，保留差集，指纹约束并通过正常策略提交。隔离测试与生产复验方法见 验收（历史文件 `VERIFICATION_v0.9.316.md`）。未测极限吞吐，未以中心代码推算物理线路。


### 2026-12-24 · v0.9.316 环境 1 实施

已部署 be38d76。两套预置由 67/229 行迁移至 15/8 行，Geo 标签加精确差集；保留 GFW 手动优先级和补充开关、现有 DNS 规则作用域。全局代理不变。生产策略和监控复核见验收记录（历史文件 `VERIFICATION_v0.9.316.md`），回退见部署（历史文件 `DEPLOYMENT_v0.9.316.md`）。实际推荐的跨中心覆盖量仍取决于后续质量样本。

### 2026-12-25 · v0.9.318 WARP 候选清理与末页高度

- [候选资格](../backend/internal/gateway/warp_selection.go)继续保护当前端点、成功官方记录、成功历史、有效质量指标和有效探测证据；`official_ok=false` 且没有有效数据的端点现在可以清理。成功官方证据仍保护候选，失败记录本身不再形成永久阻断。
- [候选表](../frontend/src/warp.tsx)将清理文案明确为「失败且无有效数据」，并说明只移出候选列表、历史记录保留；[公共表格](../frontend/src/ui.tsx)新增 `reservePageHeight`，WARP 候选表关闭满页高度预留，末页按实际行数显示。
- 本地前端正式构建和浏览器模拟已通过。Go 后端测试因工作机没有 Go 工具链未执行；生产验收在 v0.9.318 部署记录中补充。

### 2026-12-25 · v0.9.318 环境 1 部署验收

- 环境 1（192.168.1.8）从 v0.9.317 升级到 v0.9.318，管理和独立 DNS 健康接口、五个关键服务、DNS 双协议和 HTTPS 均通过；Xray、WARP、dnsmasq 未重启，回退定时器已解除。
- `warpCandidatePrunable` 现在将仅有官方失败记录的候选视为可清理，但仍保护当前端点、成功官方记录、成功历史、有效质量指标和有效探测证据。前端将清理条件写成「失败且无有效数据」，并保留历史记录说明。
- `Table.reservePageHeight` 默认保持旧表格行为，WARP 候选表显式关闭满页高度预留；正式构建、浏览器模拟及环境 1 资源标记核对通过。生产未触发真实清理、复测、优选或切换。
- 现场记录见 DEPLOYMENT_v0.9.318（历史文件 `DEPLOYMENT_v0.9.318.md`） 与 VERIFICATION_v0.9.318（历史文件 `VERIFICATION_v0.9.318.md`）。

### 2026-12-26 · v0.9.318 环境 1「域名未识别」现场复核

- 北京时间 2026-12-26 11:04 左右只读核对环境 1（192.168.1.8）。foxray-engine、独立 DNS、WARP、dnsmasq、Komari 均 active，NRestarts=0。现场 RSS 约为 warp-svc 430.6 MiB、Xray 144.8 MiB、FoXray 管理进程 217.5 MiB、DNS worker 88.3 MiB。
- routing.sock `/status` 返回 received=24968、identified=24968、rule_snapshots.missing=0、retained=1268；flow_classes 中 Xray 接管 1198。这里的 identified 只表示规则/策略版本已关联，不代表域名识别率。
- DNS worker 1053、1057 均 ready；当前 inflight=0，代理熔断为 closed，累计 1 次熔断后恢复。conntrack 统计到 `.252` 相关 806 条，其中目的端口 443 共 266 条（未分协议）；原目的 53 端口 328 条均见网关 DNS 的重定向回复元组，不代表全部应答成功。
- 采样更正：首轮 35.1 秒捕获 198 个 TCP/443 SYN，75 个目标，未去重重传。原脚本把非空列表当成命中；[DNS worker](../backend/internal/gateway/dns_worker.go) 对无匹配也会返回含空字符串的等长列表，已用保留测试地址复核。因此撤回首轮命中率，原样本无法重算。11:10:21–11:11:03 重新按 SYN 时间查询并校验 OK、长度和每个字符串，成功解析并按连接元组去重 13 条，涉及 7 个目标，8 条有唯一映射、5 条为空，另有 1 行未解析。未与实际空域名行一一对应，无法推算 TTL 过期占比或拓扑补齐率。
- 源码链路复核：`proxy_observations.go:153-208` 的实时代理拓扑只从 Xray Webhook 的 `Target`/`Destination` 提取 HTTP Host、TLS SNI、QUIC SNI；Webhook 没有域名时直接留空。`connections.go:419-495` 的 DNS 回填仅作用于连接列表，且在过滤直连/阻断后执行，不会回填代理实时拓扑。`connection_dns.go:194-215` 仅在连接时间落于 TTL 且同一客户端/目标只有一个唯一域名时返回；多域名共享 IP、连接早于应答或 TTL 已过期都会保守返回空。
- 结论：代理分流实时拓扑中的 Xray 回调行没有 DNS 回填，DNS 映射过期不会直接清空这些行的域名。活动连接列表的 TTL 影响程度未知。SNAT 下多个客户端共享源地址可能增加同 IP 多域名歧义。未修改代码、配置或生产服务，未部署。
- 建议：先在实时拓扑中异步批量补充“同源客户端+目标 IP+真实首包时间”对应的唯一 DNS 域名，仅用于展示并标注“DNS 推断”；保留“核心 Host/SNI”“DNS 推断”“多域名歧义”“TTL 过期”“无记录/未捕获握手”等原因，不用 DNS 推断改写既有分流出口或规则结果。实施前先做 5–15 分钟聚合统计，确认空域名记录中各原因占比。

### 2026-12-26 · v0.9.318 实时拓扑保留上限评估

- 环境 1 只读，11:04:35–11:14:35（北京时间）。两路各 5 秒刷新、10 分钟、5000 条。[设置](../frontend/src/live_topology.tsx) 与 [校验](../backend/internal/gateway/live_topology.go) 限制每路 1–5000，初始值 2000。路由状态 retained 抽样 1268、2264、2282、2294、1777、1867、1887、1757（最高采样 45.9%）；同期 DNS worker 1053、1057 的 queries 增量为 2322、94，Dropped 保持 6。查询量不等于 DNS 窗口保留条数，未读取其登录后明细；不外推全天高峰。5000 条覆盖完整 600 秒要求任一滚动窗口进入的记录数不超过 5000（等效平均约 8.33 条/秒）。
- [内存窗口](../backend/internal/gateway/observation_window.go) 首次写入按容量分配环，新增使该路查询缓存失效；prepare 复制未过期记录，[DNS](../backend/internal/gateway/dns_observations.go) 和 [代理](../backend/internal/gateway/proxy_observations.go) 的 view 先筛选、聚合节点和边、排序再分页。代理来源可包含端口，[界面](../frontend/src/dns_observations.tsx) 每列显示 7 项但仍接收全部图数据。WARP 关联还存在锁内遍历。[路由回调](../backend/internal/gateway/routing_webhook.go) 的 16384 个连接键与 [DNS 推断](../backend/internal/gateway/connection_dns.go) 的 16384 条映射均独立于拓扑容量。提高容量不会延长 DNS TTL 或补齐域名。
- 本地 WSL amd64、Go 1.27.4、GOMAXPROCS=2、3b66f95，临时 go test -overlay 直接配置窗口（绕过设置上限，仅合成测试）。两路分别填满 5000 / 20000 / 100000 条，8 个源 IP、17 条规则、代理源端口 10000+i%50000、每条 DNS 一次尝试及一个答案。每轮追加一条使缓存失效，按时间倒排、取首 20 行并 json.Marshal 整个 view，5 次中位数：DNS 3.2 / 11.7 / 64.8 ms，代理 10.4 / 49.3 / 183.4 ms。代理未压缩响应 0.82 / 3.24 / 8.07 MiB；10 万条时约 5 万个来源组合，换成只用 8 个源 IP 的对照为 15.5 KiB、80.2 ms。单次分配量不等于常驻内存。代理结构体 304 B，10 万槽位首次分配约 29 MiB，不含字符串和查询副本。未测线上延时、浏览器渲染和并发上限。
- 建议按源 IP 聚合图、明细保留端口，限制图数据和重建开销后再开放 10 万条排障上限。未改产品或线上设置，未部署。
-
### 2026-12-26 · v0.9.319 P0～P2 域名展示与实时拓扑优化

- `observeProxyRoute` 先保留核心 Host/SNI 证据；缺失时由 `scheduleProxyDomainEnrichment` 在 Webhook 锁外批量调用 DNS worker，写入 `domain_basis=DNS 推断` 和说明。回填只改变展示字段，不改规则、出站或出口，无法唯一映射时继续显示目标 IP。
- `proxyObservation` 增加域名证据字段，代理记录支持域名状态快捷筛选；前端目标单元格固定单行，可靠域名显示域名并在悬停显示 IP，无可靠域名直接显示 IP并在悬停显示原因。详情展示域名证据、IP、规则证据与限制。
- 实时拓扑容量校验从 5000 提升到 100000，默认 10000；设置弹窗提供 1 万、3 万、10 万条组合并允许逐项修改。节点/连线响应分别限制 200/500，明细仍分页。环形窗口和查询缓存保持不变。
- 验证重点：域名识别关闭、核心域名、DNS 唯一映射、无映射、共享 IP 歧义、容量边界和快捷筛选；未覆盖生产高峰下 10 万条浏览器渲染和 DNS worker 长时间不可用场景。

### 2026-12-26 · v0.9.319 P0～P2 已部署环境 1

- 基于提交 5fbd36d 完成正式构建，在线包 SHA256 为 1b8fdb5733125363bc32a84483584fe2eb4c287f43c05e74ac3bf51c050d7e17。后端全量 Go 测试、前端正式构建、配置同步检查、Python 单测和 git diff --check 均通过。
- 环境 1（192.168.1.8）北京时间 12:43:05 从 v0.9.318 升级至 v0.9.319。健康接口、管理 HTTPS、独立 DNS、Xray、WARP、dnsmasq、Komari 和数据库 quick_check 均通过；Xray/WARP/dnsmasq PID 保持不变，回退定时器已解除。环境 2 未操作。
- 代理目标单元格已按“可靠域名优先、悬停显示 IP；无可靠域名显示 IP、悬停显示原因”交付。DNS 推断只写展示证据，不改分流规则、实际出站、传输出口或结果。
- 实时拓扑默认容量为 10000、上限 100000；节点/连线响应限制为 200/500，明细仍分页。未覆盖生产高峰下 10 万条同时渲染和 DNS worker 长时间不可用时的浏览器体验，后续应以实测采样决定是否继续提高容量。

### 2026-12-26 · v0.9.319 环境 1 `warp-svc` 内存占用高现场复核

- 北京时间 2026-12-26 14:11–14:25 对环境 1（192.168.1.8，v0.9.319）及环境 2 做只读复核，未修改配置、未重启服务。环境 1 `warp-svc`（`cloudflare-warp 2026.8.2115.0-1.el10`，`MainPID=220322`）自 12-19 19:49:52 CST 起连续运行 6 天 18 小时、`NRestarts=0`，RSS 从 12-19 刚重启后的约 110.9 MiB 增至 `448.01 MiB`（`PSS=445.17 MiB`，`RssAnon=415.72 MiB`，cgroup `memory.current=491.5 MiB`，`VmHWM=545.14 MiB`，cgroup `memory.peak=588.8 MiB`）。整机总内存 3,648 MiB、当前可用 2,098 MiB，无 Swap、无 OOM。
- **已排除的历史因素**：`95-foxray-memory.conf` 进程级 THP 禁用生效，`THP_enabled=0`、`AnonHugePages=0 kB`、`anon_thp=0`；进程仅持有 11 个 socket FD（其中 UDP 6 个、TCP 0 个，cgroup `sock=24 KiB`），已连续在线 3.1 天无断连重握手，本次不是 THP 膨胀或断网 UDP 套接字留存所致。
- **内存构成分解**（`/proc/220322/smaps`）：
  1. 6 个 64 MiB 对齐的 glibc `ptmalloc2` per-thread arena 合计 `325.96 MiB` RSS（其中 5 个接近占满：`63.99 / 63.87 / 62.92 / 60.40 / 56.06 MiB`，第 6 个 `18.72 MiB`，另保留 10 个空/微占 arena）；主 `[heap]` `33.25 MiB`；两项共 `359.21 MiB`（占总 RSS 80.2%，全为 `Private_Dirty`）。
  2. 13 个 `3.91 MiB` 匿名块合计 `50.79 MiB` RSS，与 13 个 `tracing-appender` 非阻塞日志线程一一对应，属启动即常驻的固定通道缓冲区。
  3. 可执行文件与共享库映射 `RssFile=32.29 MiB`（`/bin/warp-svc` 本体 `31.15 MiB`），34 个 2 MiB 虚拟线程栈实际 RSS 仅 `0.93 MiB`。
- **关键实测发现（双环境互证）**：
  - 20ms 轮询捕获到环境 1 每 2 分钟在 `:55` 秒（实测 `06:19:55`、`06:23:55` UTC）由 `tokio-rt-worker` 触发约 220 ms 100% 单核 CPU 尖峰，瞬时 `mmap` 约 `111–127 MiB`（两次各 ~55.5 MiB 波峰，RSS 瞬时 `+71~99 MiB`，观测期内将 `VmHWM` 从 `550,100 KiB` 推至 `558,220 KiB`），随即释放；尖峰结束 1 ms 后立刻打印 `upload_stats{context="timer"}: actor_statistics::handler: Skipped uploading aggregate stats because registration was none!`。二进制符号确认存在 `actors/actor-statistics/src/{handler,lib}.rs`、`StatsPayload::grow_one`、`indexmap`、statistics/histogram snapshot 及仅在切换注册时重置统计的文案。
  - 环境 2（同版本 `2026.8.2115.0`，自 12-19 15:07 CST 运行 6 天 23 小时，**当前 WARP 断连、0 隧道流量**）RSS 已达 `548.11 MiB`（`VmHWM=647.76 MiB`，8 个 64 MiB arena 占 `349.39 MiB`），且在 20ms 监测中于 `06:23:17` UTC（`upload_stats` 定时跳过前 ~200 ms）复现完全相同的 `51.0 MiB × 2 = 102.0 MiB` 临时 `mmap` 尖峰（`+87.4 MiB` RSS）。结合环境 1 `host_chart_samples` 显示 12-22 全天仅 75.8 MiB 流量时整机内存仍同步上涨，反证高内存并非主要由环境 1 的 32.5 GB 业务流量导致。
  - **高频后台事件与隔离关联**：[modules.go](../backend/internal/gateway/modules.go) 与 `foxray-isolation.conf` 的 `TemporaryFileSystem=/run/dbus:ro /run/NetworkManager:ro`（[services.go](../backend/internal/gateway/services.go) `verifyWarp` 校验）使 `power_notifier` 每 3 秒报一次 D-Bus 连接失败（约 28,800 次/天）；隔离口 `cfwarp_route_change_log.txt` 每天约 5,000 次 `NewNeighbour` 事件；FoXray 每分钟调用 3 次 `warp-cli` IPC 查询；`sysinfo-0.38.4` 持有 261 个 `/proc/*/stat` FD（其中 70 个为已退出 PID，12 分钟内总数 303 与 70 均未增长，暂非失控 FD 泄漏）。
- **复验方法**：核对 `systemctl show warp-svc`、`/proc/PID/smaps` 按 64 MiB 对齐段与 3.91 MiB 块聚合、`/proc/PID/fd` 与网络命名空间 socket inode 交集；以 20–50 ms 轮询 `/proc/PID/status`（`VmRSS`/`VmHWM`/`VmSize`）并与 `cfwarp_service_log.txt` 的 `upload_stats` 时间戳对齐；只读查询 `/opt/foxray/latency-history.sqlite3` 的 `host_chart_samples` 与 `traffic_samples`。
- **未确定项**：`warp-svc` 闭源且未读取进程原始内存，无法精确拆分 `359.21 MiB` 堆与 6 个 arena 中 `actor_statistics` 存活对象、其他模块对象与 glibc 碎片/未归还空闲页的各自占比；12-24 12:00Z 后整机增速放缓，长期是否封顶及后续 Cloudflare 版本是否修复待验证；`MALLOC_ARENA_MAX=2` 在多天运行下的实际压降幅度需单独授权与对照实测。

### 2026-12-26 · v0.9.320 连线高亮视觉修复

- 影响范围：`frontend/src/dns_observations.css`、`frontend/src/interaction.css` 与 `docs/UI_DESIGN.md`。
- 调用路径未变化：`live_topology.tsx` / `proxy_live.tsx` 仍生成同一拓扑数据，CSS 只控制选中路径的视觉呈现；采集、存储、查询、规则编译和服务进程不变。
- 设计约束：高亮只能通过颜色、透明度或虚实状态表达，必须保持与普通连线相同的线宽。
- 复验方法：正式构建后在桌面宽度检查 DNS 与代理拓扑的普通路径、选中路径、键盘焦点和窄屏布局；同时核对 `/api/health`、DNS、Xray、WARP、dnsmasq、Komari 状态。
- 未确定项：未覆盖所有浏览器渲染引擎的像素级差异，不影响线宽规则和服务端行为。

### 2026-12-26 · v0.9.320 环境 1 部署验收

- 北京时间 14:35:51 在环境 1（192.168.1.8）完成 v0.9.319 → v0.9.320 升级，环境 2 未操作。迁移记录标记 `verified:true`，管理服务、独立 DNS、Xray、WARP、dnsmasq 和 Komari 均 `active/enabled`，DNS 1053/1057 与管理 HTTPS 正常。
- 架构复核结果：本版只改变 `dns_observations.css`、`interaction.css` 及设计规范，`live_topology.tsx` / `proxy_live.tsx` 的采集、内存窗口、查询和渲染数据路径未变；不存在新的进程、接口、存储或规则编译链路。
- 浏览器在 DNS 实时拓扑中选中 `default · 默认直连` 路径，确认选中线仍为与普通线相同的细线，仅通过强调色、节点底色和路径筛选表达；线上 CSS 资源存在 `stroke-width:1.4px`，不存在拓扑选中规则的 `stroke-width:3.5`。
- 未确定项：未对所有浏览器内核做像素级对比；该限制只影响渲染差异，不影响连线线宽规则、服务状态或数据链路。



### 2026-12-26 · v0.9.321 候选 · 环境 1 WARP 内存治理实施、2026.9.3927.0 升级与代码加固复核

- **Phase 0（离线预检）**：备份环境 1 原 `warp-svc.service` 与 5 个 drop-in 至 `/opt/foxray/private/warp-phase0-backup-20261226/`，离线拆包比对 `cloudflare-warp-2026.9.3927.0-1.el10.x86_64.rpm`：`warp-svc.service` 与 `2026.8.2115.0` 无差异，`warp-cli` 全部 12 项 FoXray 解析关键词保留，但 `actors/actor-statistics/src/{handler,lib}.rs` 行号与日志文案完全一致；官方仓库已移除 `2026.8.2115.0` RPM。
- **Phase 1（环境 1 受管 `MALLOC_ARENA_MAX=2`）**：新增并校验同版本脚本 warp_memory_v0.9.321.py（历史文件 `warp_memory_v0.9.321.py`）（SHA256 `efa30fcae2408ca54e5fa7f7b98eb6bb5f32b95e9d1d387d020b401dd262cb99`）及配套 README、离线单测 test_warp_memory_v0.9.321.py（历史文件 `test_warp_memory_v0.9.321.py`）（7/7 通过）。北京时间 15:06 于环境 1（192.168.1.8）执行 `--apply`，由 `v0.9.291` 片段平滑升级至 `v0.9.321`（原片段备份至 `/opt/foxray/private/warp-memory-v0.9.321-prev.conf`），180 秒回退定时器自动解除；新进程 `PID=1461289` 校验 `THP_enabled=0`、`MALLOC_ARENA_MAX=2`、`netns` 匹配、`/run/dbus/system_bus_socket` 不存在、`PSS` 由 `444.51 MiB` 降至 `101.55–104.01 MiB`、主机可用内存 `2,098 → 2,457 MiB`、`warp=on`、直连/代理 HTTPS 与 53/1053/1057 双协议 DNS 均通过，其余服务 PID 未变。
- **Phase 2（环境 1 升级 `cloudflare-warp 2026.9.3927.0`）**：按用户授权，先打包备份 `2026.8.2115.0` 非 `/var` 文件清单至 `/opt/foxray/private/warp-phase0-backup-20261226/cloudflare-warp-2026.8.2115.0-files.tar.gz`，北京时间 15:10 升级至 `2026.9.3927.0-1.el10.x86_64`。`warp-svc` 新进程 `PID=1462104` 4 秒恢复 `warp=on`（`MASQUE UDP 162.159.198.2`，`Colo: LAX`），全部 5 个 drop-in 保持完整，`THP_enabled=0`、`MALLOC_ARENA_MAX=2`、`netns` 与无 D-Bus 隔离全通过，`PSS=103.77–108.84 MiB`、64 MiB arena 数为 `1`、UDP `2` 个，主机可用内存 `2,414 MiB`，管理健康（`v0.9.320`）、HTTPS 与双协议 DNS 均通过，其余服务 PID 未变。实机日志证实 `2026.9.3927.0` 启动时仍记录 `A non-teams registration was used to attempt uploading stats!` → `new_registration_id=None`，并在 `07:12:26`、`07:14:26`、`07:16:26` UTC 连续每 2 分钟跳过上传（`Skipped uploading aggregate stats because registration was none!`），确认上游新版未移除 Consumer 统计跳过行为。已在环境 1 部署只读巡检脚本 warp_memory_watch_v0.9.321.py（历史文件 `warp_memory_watch_v0.9.321.py`）（SHA256 `1c2cc425379bf57ab6dfc2d9885b8ee957431974ce2f883d7dbbb4b51974636e`）并记录 `PID=1462104` 的初始基线快照。环境 2 为 `@foxray-offline` 未作变更。
- **Phase 3（本地 FoXray 代码候选，未发版、未部署管理端）**：[services.go](../backend/internal/gateway/services.go) 与 [app.go](../backend/internal/gateway/app.go) 将 `warp()` 状态缓存调整为 30 秒并为 `warp-cli settings` 增加 5 分钟独立缓存（绑定 `MainPID`，`invalidateWarp()` 或进程非活跃时立刻清空）；[service_memory.go](../backend/internal/gateway/service_memory.go)、[service_memory_linux.go](../backend/internal/gateway/service_memory_linux.go)、[host.go](../backend/internal/gateway/host.go)、[history_usage.go](../backend/internal/gateway/history_usage.go)、[http.go](../backend/internal/gateway/http.go) 增加 `service_memory_samples` 5 分钟分服务采集、保留期清理与只读接口 `GET /api/system/service-memory`（按同 `(pid, started_us)` 代次计算斜率与 `elevated`/`high` 双门槛提示，无自动强杀）。WSL Ubuntu 24.04（`/opt/foxray-test/go/bin/go`）验证 `go vet ./...`、`go build -buildvcs=false ./cmd/foxray`、`-race` 专项单测（5.221s）及 `TestWarp|TestHost|TestMonitor|TestServiceMemory|TestHistory` 回归（26.392s）均通过；两套 Python 离线单测（7/7 + 2/2）通过。
- **未确定项与后续观测**：`2026.9.3927.0` + `MALLOC_ARENA_MAX=2` 在 24h / 72h / 7d 下的真实 `PSS` 斜率与 2 分钟 `upload_stats` 尖峰幅度需按多天采样确认；若 7 天后仍超 350 MiB 且尖峰复现，再按 Phase 4 评估 `90-log-info.conf` journald 过滤或隔离验证 `jemalloc`。本次未在开发仓库执行 `v0.9.321` 打包发版或升级环境 1 管理程序。

### 2026-12-26 · v0.9.321 环境 1 正式部署与 Phase 4（日志降噪 + `jemalloc`）验收

- **Phase 3 正式发版与环境 1 上线**：基于提交 `c2a1ca0` 构建 `FoXray-Gateway-v0.9.321-linux-amd64.zip`（SHA256 `ac90c17668625d44112e3cf4c3d9d1d56c368776e82731f448bc04b973f522a9`）。北京时间 15:36:07 完成环境 1（192.168.1.8）升级，迁移记录 `/opt/foxray/private/migration-v0.9.321-20261226-073607.json` 标记 `verified:true`。实测 `service_memory_samples` 稳定按 5 分钟落库（`07:37:36Z`、`07:42:36Z` 共 10 行，自动识别 `warp-svc` PID 换代），`warp-cli settings`（`GetConfigSources`）受 5 分钟独立缓存约束，稳态调用频次较升级前（1 次/分）降低 80%。
- **Phase 4.1（journald D-Bus 降噪）**：实测发现 `warp-svc` 标准输出在模块名与冒号之间插入 ANSI 颜色转义（`\x1b[0m\x1b[2m:\x1b[0m`），字面匹配 `power_notifier: dbus connection failed` 会失效；改写 `/etc/systemd/system/warp-svc.service.d/90-log-info.conf` 为 `LogFilterPatterns=~network_info::linux::power_notifier.*dbus connection failed, trying again in` 后，`PID=1469126` 连续运行 2.5 分钟期间 journald 保留 `590` 行常规 INFO/WARN 日志、D-Bus 重试告警降至 `0` 行，且不改变 `/run/dbus:ro` 隔离与 `verifyWarp()` 校验（原件留存于 `/opt/foxray/private/warp-phase0-backup-20261226/90-log-info.conf.orig`）。
- **Phase 4.2（`jemalloc` 隔离与线上验证）**：核实 `/bin/warp-svc` 文件能力为 `=ei`（无 `+p`，`AT_SECURE=0`），在 `warp-svc.service` 完整 systemd 沙箱与 SELinux Enforcing 下可通过 Python `os.execve` 注入 `LD_PRELOAD=/usr/lib64/libjemalloc.so.2` 与 `MALLOC_CONF=dirty_decay_ms:5000,muzzy_decay_ms:5000,narenas:2`。首次切换（`07:37:22Z`，`PID=1467744`，无崩溃/异常退出）遇到 `162.159.198.2` MASQUE UDP 短时丢包抖动（同时影响回退后的 glibc 进程 `1468266` 耗时 112 秒建隧），70 秒健康检查准确自动回退至 `v0.9.321` glibc，现场验证了受管回退闭环。网络恢复后于 `07:42:04Z` 重试，8.9 秒切入 `jemalloc`（`PID=1469126`）：`THP_enabled=0`、`AnonHugePages=0`、netns inode `4026532668` 与无 D-Bus 隔离全通过；10 MB WARP 下载 + 12 秒衰减后 `PSS=112.93 MiB`；首个 2 分钟 `upload_stats` 周期（`07:44:07.292Z`）+ 23 秒衰减后 `PSS=112.78 MiB`、`VmHWM=116.04 MiB`、cgroup `66.42 / 69.27 MiB`、`NRestarts=0`、整机可用内存 `2,457 MiB`（较 Phase 0 基线释放 `+359 MiB`）、全业务与 53/1053/1057 双协议 DNS 6/6 正常。
- **未确定项与复验方法**：`2026.9.3927.0 + jemalloc` 在 24h / 72h / 7d 连续运行下的 `PSS` 斜率及 2 分钟 `upload_stats` 大快照演化仍需长周期观测；复验可直接查询 `GET /api/system/service-memory?hours=168` 或在环境 1 运行 `/opt/foxray/private/warp-memory-v0.9.321/warp_memory_watch_v0.9.321.py --report`。环境 2 未变更。

### 2026-12-26 · v0.9.321 环境 1 `warp-svc` 内存优化复核

- **现场版本与进程**：环境 1（192.168.1.8）管理服务为 v0.9.321，`cloudflare-warp` 为 `2026.9.3927.0-1.el10`；`warp-svc` 主进程自 07:42:04 UTC 运行，`NRestarts=0`，当前 30 个线程、37 个 FD，无 OOM 事件。服务已实际加载 `/usr/lib64/libjemalloc.so.2`，`MALLOC_CONF=dirty_decay_ms:5000,muzzy_decay_ms:5000,narenas:2`，THP 为 0。
- **短期实测**：07:37:36–08:07:37 UTC 的 `service_memory_samples` 共 7 个 `warp-svc` 样本；最新 PID=1469126 代次的 PSS 为 112.99–115.28 MiB，RSS 为 115.99–118.32 MiB，匿名内存为 64.54–66.57 MiB，cgroup current 为 66.81–69.09 MiB，cgroup peak 为 69.59–69.80 MiB。UDP 套接字由切换初期 2 个稳定到 1 个，20 分钟内 PSS 仅增加约 2.3 MiB，未见断网后快速膨胀。
- **与旧基线对比**：v0.9.319 现场旧进程曾达到 PSS 445.17 MiB、RSS 448.01 MiB；v0.9.321 的 `MALLOC_ARENA_MAX=2` 阶段已降至 PSS 101.55–104.01 MiB，jemalloc 阶段现场约 112.78 MiB，当前新代次约 113–115 MiB。结论是内存优化已经产生明显效果，当前约 118 MiB RSS 主要由约 66 MiB 私有匿名内存和约 53 MiB 文件映射组成，不能把 RSS 全部视为可回收堆泄漏。
- **主机影响**：主机总内存约 3.6 GiB，可用约 2.4 GiB，无 Swap、无 OOM；本次检查未发现 `warp-svc` 已造成系统内存压力。当前 30 分钟窗口过短，不能据此证明 24 小时、72 小时或 7 天无长期斜率。
- **监控缺口**：内置只读巡检脚本 `warp_memory_watch_v0.9.321.py --report` 当前 JSONL 只有 07:44:50 UTC 的一条新代次快照，因此返回 `observed_hours=0`、`slope=null`；主机监控已在 SQLite `service_memory_samples` 中按 5 分钟写入 7 条记录。两套采样存储目前不是同一条数据源，长周期判断应以 SQLite/API 的同一 `(pid, started_us)` 代次为准。
- **未确定项与复验方法**：继续保留 24h、72h、7d 观测；若同一 PID 代次达到 72 小时后 PSS 日均增速仍超过 40 MiB/天，或 PSS 超过 350–384 MiB，再执行只读报告并评估显式 `--reclaim-memory`。在长周期证据形成前，不建议再次切换分配器、设置低 `MemoryMax` 或自动重启 WARP。

### 2026-12-26 · v0.9.322 DNS 与代理实时拓扑专项收尾（本地验证）

- 质量统计修正为业务口径：代理排除访问本机、系统检测、隧道自身；DNS 排除诊断记录。异步 DNS 回填后刷新 `domain_status`，关闭域名识别时写入 `disabled`，裸 IPv6 来源不再按最后一个冒号截断。
- `observationWindow` 从固定最大容量预分配改为按需分段扩容（初始 256，最高到配置上限），过滤/排序快照保留最多 8 组有界缓存，翻页复用快照。该设计不会改变保留时间、淘汰顺序或原始观测内容。
- 新增 `POST /api/monitoring/topology/diagnostic`：15/30/60 分钟临时打开 DNS 与代理拓扑，自动恢复开始前的设置；报告只返回质量、容量和采集状态。未新增数据库表、未写入业务凭据。
- 针对性 Go 测试（质量、拓扑开关、代理/DNS/WireGuard）和前端正式构建已通过；全量 Go 回归正在等待完成。10 万条高峰浏览器渲染、环境 2 现场验收及长周期内存曲线仍需后续验证。
### 2026-12-26 · v0.9.323 WARP D-Bus 日志与 IPC 减频复核

- **调用链**：WARP 模块安装/校验 → `ensureWarpJournalFilterAt` 写入 `90-log-info.conf` → `systemctl daemon-reload`；运行态 `services.go:warp()` 在 `warpMu` 内分别命中状态、设置和隧道统计缓存。缓存键包含 `warp-svc` 的 `MainPID`，断开或 `invalidateWarp()` 会清空，避免把旧端点统计带入新连接。
- **隔离证据**：保留 `TemporaryFileSystem=/run/dbus:ro`，`verifyWarp()` 仍要求 `/proc/<pid>/root/run/dbus/system_bus_socket` 不存在。日志过滤只作用于已确认的 power notifier 重试行；它降低 journald 记录和伴随分配压力，但不会阻止 `warp-svc` 内部继续尝试连接。
- **查询口径**：`status` 与 `tunnel stats` 的 TTL 均为 60 秒，`settings` 为 5 分钟；这是分层缓存和减频，不是未经官方支持的“合并命令”。部署验收应在 10–15 分钟窗口比较 `warp-cli` 调用次数、WARP 连接和端点展示是否正常。
- **内存监控边界**：用户撤回本轮 P1 应用内内存斜率监控。此次不加入 30 分钟增长阈值、重连计数告警或应用内自动判定；既有只读采样接口不删除，PSS、服务组内存、UDP 数和重连长期趋势由外部监控采集与告警。
- **未确定项**：日志过滤不能证明上游重试行为已停止；仍需部署后核对 journald 新增 D-Bus retry 是否被过滤、`warp-cli` 调用频次是否下降，以及 WARP/DNS/代理业务基线是否保持。环境 2 本轮不变。
### 2026-12-26 · v0.9.324 DNS 与代理实时拓扑专项复核与补齐

- **复核范围**：`dns_observations.go`、`proxy_observations.go`、`observation_window.go`、`observation_table.go`、`live_topology.tsx`、`proxy_live.tsx`，以及 `/api/network/dns/observations`、`/api/proxy/observations`、`/api/monitoring/topology/diagnostic` 调用链。
- **已确认沿用**：域名识别优先 HTTP Host/TLS SNI/QUIC SNI/Xray 核心事件，DNS 只作辅助展示；规则快照按事件版本读取；连接关联保留歧义；来源 IP 聚合；10 万条按需扩容；质量统计排除访问本机、系统检测、隧道自身和 DNS 诊断；实时拓扑关闭会停止采集、刷新并清空对应内存窗口；临时排障窗口结束自动恢复设置。
- **本版本补齐**：DNS 与代理记录均提供同一组快捷筛选（域名识别、DNS 推断、规则未获取、无法唯一关联、默认直连、阻断及系统类状态）；记录操作统一为多级操作菜单，可进入详情、命中规则、域名识别依据、分流模拟、DNS 诊断和复制连接信息；查询页大小限制为 500；拓扑接口增加每页点数、总点数、响应字节估算、预算上限和版本号；同一服务的拓扑查询并发限制为 2，超限返回 429 并提示稍后重试；JSON 响应统一写入 `Content-Length` 与 `X-Foxray-Response-Bytes`。分流模拟复用详情内现有推演，不连接目标或应用配置。
- **缓存与性能边界**：观测窗口仍是有界环形缓冲，过滤／排序快照最多保留 8 组；缓存命中复用已聚合结果，缓存未命中仍需扫描当前保留窗口完成过滤、排序和拓扑聚合。本轮没有把该路径宣称为完全增量聚合，后续需以真实 10 万条数据和并发压测决定是否继续拆分增量索引。
- **未完成的现场证据**：浏览器真实 10 万条渲染、生产 P95 查询和长时间高并发内存曲线仍未完成；本轮使用本地单元测试、前端正式构建和发布后接口验收，不向现场写入合成业务记录。

### 2026-12-26 · v0.9.324 分流决策动作语义色与 DNS 广告阻断展示复核（本地未部署）

- **调用路径**：DNS 决策由 `dnsObserveDecisionWithMeta` 进入 `dnsObservationPath`；Xray 事件由 `observeProxyRoute` 进入 `proxyObservationPath`；WARP 归因由 `classifyWarpLocked` 补齐连接证据；统一展示由后端 `observationRuleTone` / `contextualRuleDecisionLabel` 和前端 `FlowDecisionStatus` / `flowDecision` 负责。
- **展示规则**：事件时有具体规则快照时，主值只显示「优先级 · 规则名」，规则顺序仍只放在详情。代理/WARP 动作使用蓝色系，直连使用绿色，阻断（包括 DNS 广告阻断）使用红色；规则未获取、规则快照缺失、无法唯一关联和归属未确认使用橙色；访问本机、系统检测、隧道自身使用灰色。默认 WARP/代理不再落到通用绿色，而按实际出站显示蓝色。
- **证据边界**：规则名称来自事件对应的不可变快照或规则标识，不使用当前配置重算历史记录。`P7 · 广告域名` 这类 DNS 阻断保留具体规则名并标为 danger；WARP 已确认出站但缺少规则证据显示 `WARP · 规则未获取` 并提示缺少的是规则证据。
- **验证**：已补充 Go 回归覆盖具体 WARP/直连规则、默认 WARP/代理/直连、DNS `P7 · 广告域名` 阻断及 `WARP · 规则未获取`；`go test ./internal/gateway -run 'TestObservationQualityAndUnifiedStatuses|TestObservationRuleDecisionLabelsAndActionTones|TestProxyRuleSnapshotsAreExactImmutableAndPublic|TestProxyRuleSnapshotPriorityTagsAndLegacyInference|TestWarpAttributionTunnelInternalAndLateReply|TestWarpAttributionDirectTakeoverNFTAndConntrackFallback' -count=1`、前端 `npm run build` 与 `git diff --check` 通过。
- **限制**：本轮只修改源码、设计规范和架构复核记录，未发布、未部署，未做线上浏览器验收。

### 2026-12-26 · v0.9.324 环境 1 部署验收

- 使用本轮最终构建包 `FoXray-Gateway-v0.9.324-linux-amd64.zip`，SHA256：`6f9ca2dd6213fa8ee1dac9cdf0920f03454c506031d7a7b026b227ceab94c29e`。环境 1（192.168.1.8）原先已运行另一份 v0.9.324 构建，本轮按二进制哈希核对后替换；环境 2 未操作。
- 预演返回 `verified=true`，应用记录 `/opt/foxray/private/migration-v0.9.324-20261226-134707.json`，记录 `verified=true`、`previous_version=0.9.324`、`version=0.9.324`，`forwarding_semantics_unchanged=true`。
- 管理健康返回 `ok=true`、`dns_ready=true`、`version=0.9.324`；`foxray.service`、`foxray-dns.service`、`foxray-engine.service`、`warp-svc.service`、`dnsmasq.service`、`komari.service` 均为 `active/enabled`。当前管理二进制 SHA256 为 `4b4d03da54135823a356b8e22ee5b2fb79ea87f787a6fca2b19f3601903dd673`。
- DNS worker 返回 v0.9.324，53、1053、1057 的 UDP/TCP 查询均取得应答；管理 HTTPS 返回 200，Xray/WARP/dnsmasq/Komari 进程保持运行，未重启整机或替换 Xray 核心。
- 全量 Go 回归在 Windows 工作区仍受既有 SQLite 文件同步超时影响，并有一处依赖返回顺序的旧测试不稳定；本轮定向 Go 测试、前端正式构建、Python 回归和打包校验均通过。

### 2026-12-26 · v0.9.325 诊断详情与实时拓扑标题展示复核

- **复核范围**：`diagnostic_result.tsx`、`dns_diagnostic.css`、`style.css`、`proxy_live.tsx`、`proxy_page.css` 与 `docs/UI_DESIGN.md`。
- **确认结果**：诊断字段值与路径正文此前未设置局部字号，继承全局段落样式，造成结果视觉过大；已统一为 13px/22px，字段标签为 12px/18px，提示文字保留公共小字号。实时拓扑标题区的刷新/保留状态和识别质量摘要已合并为右上角上下两行信息蓝，窄屏自动换行。
- **验证方法**：执行前端正式构建、`git diff --check`，并在宽屏与窄屏检查诊断结果和 DNS／代理实时拓扑标题布局；未改变后端采集、存储和分流逻辑。
- **部署范围**：本版本只部署环境 1（192.168.1.8），环境 2 不操作。
- **最终视觉验收**：北京时间 22:42 使用正式静态包配合隔离合成接口复验 1440×900 与 390×900。拓扑右上角两行的字号均为 12px/18px、颜色均为 `var(--metric-blue)`；宽屏两行右边界与标题行一致，窄屏自动换行，页面横向溢出为 0。诊断结果字段值与路径正文实测为 13px/22px，字段标签为 12px/18px，窄屏横向溢出为 0。截图分别为 `output/playwright/v0.9.325-topology-1440.png`、`output/playwright/v0.9.325-topology-390.png`、`output/playwright/v0.9.325-diagnostic-1440.png`、`output/playwright/v0.9.325-diagnostic-390.png`。
- **现场部署证据**：迁移记录 `/opt/foxray/private/migration-v0.9.325-20261226-143112.json` 标记 `verified=true`；健康接口为 v0.9.325 且 `dns_ready=true`，六个受管服务均为 `active/enabled`，53、1053、1057 的 UDP/TCP 查询均取得应答。

### 2026-12-27 · v0.9.326 实时拓扑摘要与连接记录工具栏复核

- **复核范围**：`frontend/src/proxy_live.tsx`、`frontend/src/proxy_page.css`、`docs/UI_DESIGN.md`，覆盖 DNS／代理实时拓扑标题区和连接记录工具栏的渲染与响应式布局；后端采集、存储、规则编译、拓扑接口和查询预算未改。
- **展示链路**：标题区将运行/读取状态、更新时间、当前记录数、域名识别率、规则确认率和归属确认率组合为单行主摘要；自动刷新、保留期限、容量、点数、响应预算、查询版本和质量明细通过 `title` 与 `aria-label` 提供；查询失败、采集丢弃和容量淘汰仍常显。
- **工具栏链路**：连接记录沿用 `AdaptiveSearch`，局部 CSS 将搜索框设为优先占用剩余宽度，快捷筛选固定为紧凑宽度；窄屏先让搜索框换行占满，再排列筛选控件。
- **本地验证**：前端正式构建、定向 Go 回归、`git diff --check`、Linux amd64 包清单和升级预演均通过。未改变 DNS、代理、Xray、WARP、WireGuard 或监控数据。
- **环境 1 验收**：v0.9.326 已部署到 192.168.1.8，迁移记录 `/opt/foxray/private/migration-v0.9.326-20261227-024625.json` 为 `verified=true`；管理健康 v0.9.326、`dns_ready=true`，六个受管服务 `active/enabled`，失败单元为 0，DNS 53/1053/1057 UDP/TCP 均有应答，Xray/WARP/dnsmasq/Komari PID 保持。环境 2 未操作。
- **未确定项**：当前管理页面需要登录且 HTTPS 证书名称与 IP 不匹配，本轮未修改认证或证书配置，未完成带真实生产数据的浏览器像素级复核；仍需在已登录且证书受信的浏览器会话中检查摘要省略、悬停提示宽度和低于 320px 的窄屏。该限制不影响构建、静态包加载、服务状态和接口验收。

### 2026-12-27 · 环境 1 重启后 WARP 未自动连接复核

- **现场范围**：仅环境 1（192.168.1.8），未操作环境 2；FoXray 管理版本 v0.9.326，WARP `2026.9.3927.0`，本轮只读核对并完成时间恢复后的状态验证，未修改产品代码或 systemd 配置。
- **已确认根因**：本次启动记录的系统时间为 `2026-05-19 00:00 UTC`，实际日期为 `2026-12-27`，相差约 7 个月。`warp-svc.service` 在 `00:00:15` 启动，而 `chronyd` 直到后续才取得 NTP 源；WARP 日志明确出现 `Failed to synchronize NTP time`、`InvalidCertificate(NotValidYetContext)`、DNS 超时及 `Happy eyeballs error AllChecksFailed/AllChecksTimedOut`。因此 WARP 的 TLS 证书被判断为尚未生效，自动连接和手动连接均会失败；不是注册丢失，也不是 `warp-svc` 未启用。
- **启动链路现状**：`foxray-warp-network.service`、`warp-svc.service`、`foxray.service`、`foxray-dns.service`、`chronyd.service` 均 enabled/active，`systemctl --failed` 为空。现有 `warp-svc` 仅等待 `network-online.target` 和隔离网络，没有等待 `chrony` 完成时间同步的屏障。
- **恢复证据**：北京时间约 `2026-12-27 12:35:06` 手动校正系统时间并重启 chronyd 后，`chronyd` 于 `12:35:39` 选中 NTP 源、`12:36:29` 完成校时；WARP 随后自动重试并恢复 Connected。`12:42:06–12:42:56` 连续 60 秒采样均为 `Connected/Network: healthy`，端点 `162.159.198.2`、Colo `LAX`，延迟 `234–247 ms`，丢包 `0.26–0.34%`。
- **次要现象**：恢复后的延迟偏高，属于当前物理出口到 LAX 端点的网络质量表现；本轮未证实为启动失败根因，也未发现 WARP 命名空间、默认路由或注册信息丢失。
- **建议的下一项变更**：为 `warp-svc.service` 增加 `After=chrony-wait.service` 和 `Wants=chrony-wait.service`，并启用发行版已有的 `chrony-wait.service`，让 WARP 在系统时间有效后再启动；同时检查虚拟化/主机 RTC 在下次重启前是否会回到错误日期。该变更尚未部署，需单独发版或现场授权后实施并用一次受控重启验收。

### 2026-12-27 · v0.9.327 Xray 自启恢复与节点状态颜色实现

- **复核范围**：`backend/internal/gateway/modules.go`、`capture_tun.go`、`startup_order.go`、`app.go`、`capture_maintenance.go`、`reconcile.go`，以及 `frontend/src/nodes.tsx`、`frontend/src/style.css` 和节点状态相关页面。
- **调用链与根因**：系统重启时 `foxray-engine.service` 只依赖 `network-online.target`；本次现场系统时间落后约 7 个月，Xray/WARP 在 NTP 校时前启动，导致 WARP 证书和 Happy Eyeballs 失败，Xray 随后未能在启动窗口内完成已保存接管快照的核验。手动连接后核心正常，说明核心配置和节点本身可用。
- **实现**：新增受管 `10-foxray-time-sync.conf` drop-in，给 `foxray-engine.service` 和 `warp-svc.service` 写入 `Wants=chrony-wait.service`、`After=chrony-wait.service`；新建 Xray 单元也包含相同依赖，TUN 安装路径和模块纳管路径幂等补齐，随后执行 `daemon-reload`。不使用 `Requires`，不强制全局启用 chrony-wait，不扩大 WARP D-Bus 暴露面。
- **恢复边界**：保留 `control-state.json` 摘要、配置哈希、核心 PID 核验和 2/4/8/16/30 秒有限重试；该改动只能消除“错误时间先启动”这一已确认路径，主机 RTC/NTP 本身仍需在下次受控重启时复验。
- **展示实现**：新增前端 `nodeStatusTone` 公共映射，节点卡片和节点管理表格统一区分当前出口/可用（绿色）、不可用/失败/故障（红色）、停用（灰色）、待检测/未确认（橙色）及未知（灰色），状态文字不被颜色替代。
- **验证**：前端 `npm run build` 已通过；Go 测试和 Linux amd64 发行构建需在具备 Go 工具链的环境完成。环境 1 只在发布包生成后部署，环境 2 不操作；真正的开机自启效果需下一次用户安排的受控重启确认。

### 2026-12-27 · v0.9.327 环境 1 部署后复核

- 发行包 `FoXray-Gateway-v0.9.327-linux-amd64.zip` SHA256 为 `f4349aad1745a7a4d248012bdb76415f37fe7804b58549bff493cfbda1081697`；升级预演和受保护应用均返回 `verified=true`，迁移记录为 `/opt/foxray/private/migration-v0.9.327-20261227-051250.json`，`forwarding_semantics_unchanged=true`。
- 管理健康接口返回 v0.9.327、`ok=true`、`dns_ready=true`；`foxray.service`、`foxray-engine.service`、`foxray-dns.service`、`warp-svc.service` 均为 `active/running`，`systemctl --failed` 为空。Xray 核心保持原 PID，未替换外部核心或重启整机。
- 部署后读回 `foxray-engine.service` 和 `warp-svc.service` 均包含 `Wants=chrony-wait.service`、`After=chrony-wait.service`。其中 WARP drop-in 由现有模块纳管命令幂等补齐并经 `systemctl daemon-reload` 生效；当前 chrony 已同步，服务日志最近 5 分钟无 warning。
- 前端正式构建和后端定向 Go 回归通过；全量 Go 回归在 Windows 工作区出现既有长时间无输出，未作为通过证据。真正的开机行为仍待用户下一次受控重启验证，环境 2 未操作。

## 2026-12-28 · v1.0.0 在线发行与升级边界

- 基准：v0.9.327 的源码树。复核 `backend/internal/gateway/manager_upgrade.go` 的 `trustedManagerAsset` 与 `verifyManagerArchive`、`updates.go` 的三段式版本匹配、安装器的服务联动、升级器的双链接和失败回退路径。管理端按 `FoXray-Gateway-v1.0.0-linux-amd64.zip` 取运行包，源码包不参与管理更新。
- 删除独立依赖仓库构建与本地软件源安装分支。网络断联处理与备份还原仍各自独立。DNS 探针随前端构建内嵌，下载文件名与源码同版。WARP 辅助工具可精确识别上一系列受管片段，拒绝非受管修改。
- 复验：执行[构建步骤](../build_release_v1.0.3_README.md)、安装预演、Python 归档与回退测试及独立 DNS 网络命名空间用例。WSL 缺少 NFT_SOCKET；真实防火墙检查使用 Linux CI。此次为发行整理，不代表已在生产机新装、升级或重启。

## 2026-12-28 · v1.0.0 前端组件选型评估（8be9f2b）

- 现状：frontend/package.json、vite.config.ts 使用 React 19、TypeScript、Vite、Lucide 和 Recharts，无 Tailwind。main.tsx 全局挂载 ThemedSelects；ui.tsx 的 Modal 使用原生 dialog，Table 接入 table_selection.tsx 和 table_column_sizing.tsx，保留本页/跨页选择及列宽行为。action_menu.tsx 已支持多级菜单和方向键。style.css 中 --muted 指辅助文字，明暗切换使用 data-theme。
- 对照 [shadcn/ui](https://github.com/shadcn-ui/ui/tree/42c55c5e1be513ae0229df1a328816b6bd116e62)、[Zeron](https://github.com/Carlosfengv/zeron-ui/tree/01ac99270651a45d313f9f4ce97788e3f9122bb8)。两者默认主题均区分 muted 背景与辅助文字，不宜覆盖全局变量。建议参考 shadcn 的多选组合框，用无样式 Base UI 与现有 CSS 做局部验证；Zeron 的 infinite-log-controller 区分顶部合并与离开顶部后暂存，适合借鉴阅读位置保护，新增条数与 read_state.tsx 的持久化未读数应分开。
- 复验范围：从 custom_rules.tsx 到 rule_resources.tsx 的 ResourcePicker，保留同类型限制、去重、未知引用及原有 ID 编码；核验中文输入、键盘、内嵌弹窗的焦点与层级、窄屏和明暗主题，比较构建体积。这里只做源码与规范评估，未接入、未渲染对照或测量性能变化。

## 2026-12-29 · 环境 1 独立 Komari 内存与时钟跳变（只读）

- 运行环境为 FoXray v0.9.327、Komari 1.6.1、net-forecast 26.1021.6。本地 v1.0.0（8be9f2b）的 `komari_bridge.go` 提供 HTTPS 转发，`service_memory.go` 的五个采样对象不含 Komari，现场 service_memory_samples 也无 Komari。Xray/WARP 已有 chrony-wait 依赖，Komari 没有。以下均为北京时间。
- 12 月 27 日启动时内核 RTC 取值落在 2025 年，Komari 启动时系统显示 2026-05-19。12:35:06 系统前跳约 222 天，12:36:29 chronyd 再校正约 50 秒。按 journal 单调时钟还原，旧时钟下 08:40 的任务应在开机后 2401.72 秒触发，首条慢查询在 2401.99 秒出现。12:43:33–39 记录 20,000 条慢查询（clients 14,406、ping_tasks 5,594），另有 38,193 条服务消息被限流，内容未知。host_samples 可用内存从 12:43 的 2,587 降至 12:45 的 1,732 MiB；12:42 和 12:47 另五项服务 RSS 总量基本不变。
- 高可信推断：插件 `script.js` 以 `*/10 * * * *` 注册 server.cron，fetchCoreClients 调用 admin:listClients 和 common:getNodesLatestStatus，与慢查询来源 client.go:175 和 ping.go:91 一致。[插件调度](https://github.com/komari-monitor/komari/blob/1.6.1/internal/plugin/cron.go) 进入 [调度器](https://github.com/komari-monitor/komari/blob/1.6.1/internal/scheduler/scheduler.go)，按上次计划时刻推算下次，逾期等待归零并异步触发。模型估算约 31,993 个到期时段，非实测调用次数。1.7.0 对应逻辑仍在。
- 12 月 29 日 09:35–09:42 进程 RSS 约 655→645 MiB，峰值 926.6 MiB；末次 PSS 645.3，其中匿名 621.4（含匿名透明大页 592）、文件 23.9 MiB。服务组 696.5 MiB，不能与 PSS 相加。主机 24 小时 1,440 条可用内存均值采样最低 1,724 MiB。未采集 Go 堆剖析，不能认定全部大页可释放或存在持续泄漏。
- 复验：对齐 journalctl -b 的实时与单调时间、chronyd 校时记录、只读历史库和 /proc/<pid>/smaps_rollup、cgroup memory.stat。建议核对虚拟机 RTC 和启动校时，隔离验证插件用 `@every 10m`，对照重启前后的堆、PSS 和大页。未改生产配置、重启或部署。

## 2026-12-29 · WireGuard 客户端转发到局域网的出口归属

- 环境 1 运行 v0.9.327；对照 4ef01f2 与 v1.0.0 的相关采集、分类及质量代码，行为相同。北京时间 09:51:11–18 只读核验同一客户端至同一 LAN 服务的 TCP：路由查找指向直连 LAN 接口，连接跟踪有 42 项源地址转换映射（1 ESTABLISHED、41 TIME_WAIT），短时采样有 3 条按映射匹配到两接口完整往返。截图中较早的每一条历史观测未逐一复原。
- `wgnetwork.go` 为服务端配置 LAN 出接口上的 masquerade，现场有对应规则。`connections_business.go` 的原方向 forwarded 集合只记隧道入接口与原始连接端点；egress 只匹配从隧道发出的原方向报文。现场同目标 ingress、forwarded 各 23 项，隧道 egress 0 项，与 LAN 转发相符。
- `proxy_observations.go` 初始化规则为未采集；`tunnel_observations.go:classifyWireGuard` 的 forwarded 分支确认为客户端转发并置 proofFinal，未填充非隧道出接口；`observation_quality.go` 据此可同时给出归属已确认和规则缺失。该路径不能据此判为代理默认直连，也不同于网关本机 INPUT。
- 复验：按原始五元组核对 nft 方向集合、带 iif 的路由查询、conntrack 及双接口包头，区分实际转发和路由推演。建议在原方向转发后记录真实出接口，核对事件时直连网段及代理接管冲突后再标注局域网转发。未修改应用及现场。

## 2026-12-29 · WARP 拓扑“不适用”聚合和出口证据

- 环境 1 v0.9.327，对照 v1.0.0 的相关分类与展示代码。09:50 截图的 62 条由隧道自身 30、系统检测 10、访问本机 22 构成。`tunnel_observations.go` 用同一规则占位值，`proxyObservationPath` 以规则或规则 ID 和版本聚合，不按流量类型拆分；表格 `flow_decision_status.tsx` 则优先使用流量类型。质量统计排除这三类，标题在路径筛选前生成。
- 09:59:42 只读汇总 WARP 空间内 600 秒的 nft 原向上行集合：隧道本地 IPv4 来源 DNS 20、HTTPS 10、NTP 10。延迟检测周期 60 秒，10 轮 DNS 每轮两条并与 HTTPS 活动相邻，后续通过进程套接字确认一轮两条 DNS 来自 FoXray。`RunWarpProbe` → `warpDialer` 解析检测目标，但 `monitor_probes.go` 只标记 TCP；`classifyWarpLocked` 将未匹配探测且有本地发包证据的流量归为隧道自身，不能据此断言发起进程是 warp-svc。
- `observeProxyRoute` 的“配置绑定”只说明核心已选出站、尚未关联隧道观测；`correlateXrayWarpLocked` 和 `upgradePendingXrayWarpLocked` 尝试唯一匹配。未合并的隧道侧记录与核心事件可能描述同一业务，不能把相同数量的缺规则记录与配置绑定记录逐条配对。复验可对比筛选快照、命名空间地址、被动集合的协议/端口/过期时间和进程套接字。未逐条复原截图时段，未确认 NTP 进程。未改应用或部署。

## 2026-12-29 · v1.0.1 代理拓扑证据、归属与范围

- connections_business.go → confirmWireGuardInputs → classifyWireGuard：独立网络空间以模拟入口、直连出口和 masquerade 发送 UDP。真实内核的动态集合返回原四元组与 lan5，conntrack 回复目的为 SNAT 后的地址。该试验不使用生产流量；仅覆盖 IPv4，动态集合不支持或多出口冲突时保留未确认。单测另覆盖 DNAT、重复映射、无方向和延后补充。
- RunWarpProbe → traceProbe / warpDialer → probeEvidence → classifyWarpLocked：按协议、端点和时间匹配，DNS 用途来自检测解析器；同目的的其他端口和复用时间窗外的包不标为检测。NTP 仅为用途推断。Xray 核心与隧道唯一关联时合并，保留中转和配置依据；短连接缺套接字或并发歧义时不能保证一条观测等于一次业务。
- proxyObservationStore.view → proxy_live.tsx → DNSTopology：复验范围切换、聚合和列表过滤、出口证据、无样本及来源端口高亮。正式构建在 1440、768、390 px 以合成数据验证；现场按本地 /status 的脱敏分类、采集集合和实际业务交叉复验。

### 2026-12-29 · v1.0.1 环境 1 部署复验

- 北京时间 10:53:43 完成；独立 DNS 与管理端同版，Xray、WARP、dnsmasq PID 未变。网关健康、DNS TCP/UDP、普通 HTTPS 与 178 项静态资源校验均通过。升级器确认转发语义不变。10:55:00 本地套接字 /status 累计 112 条：业务 101、系统 11；局域网转发与已还原 SNAT 均 27 条。最近 60 秒按隧道和协议核对，TCP 21、UDP 1 的转发集合均有真实 LAN 出口。早期 11 条客户端转发未补算出口，未见增加。
- 两轮检测对应域名解析 4、延迟检测 2，另有时间同步 2 和后台通信 3。未观察到可唯一合并的 Xray/WARP 对，双向到达及并发候选的验收证据限于回归测试。仅为这个短窗口的样本，不代表长期确认率。


## 2026-12-29 · v1.0.2：代理拓扑刷新、系统范围与同名决策

- 现场只读核验（北京时间）：10:55 仍有 11 条早期客户端转发；11:07:59 本地路由套接字 /status 窗口 253 条，业务 213、系统 40（原口径），需要规则的 80 条均已确认。早期未归属项已不在窗口，符合到期行为，不能逐条证明截图来源。连接监控采样 10 秒，用户界面刷新 5 秒；Xray 回调另行写入。未调用需登录的生产明细接口，未测线上浏览器端到端耗时。
- 核心选择器只核对目标优先级：第 19 条 P13.quic，UDP、QUIC、阻断；第 20 条 P13，代理。blockProxiedQUIC → proxyRuleSnapshots → proxyObservationPath：原先保留父规则名称但只用颜色区分。基于校验过的规则快照显示实际动作及派生原因，按版本与事件时规则 ID 独立筛选，未改变分流。
- proxyObservationStore.view → proxy_live.tsx → DNSTopology：访问本机归系统，局域网转发仍归业务。先筛路径及快捷条件再构建节点和边；查询时间和最新匹配时间分离。切回可见页立即查询；隧道采样周期与刷新周期兼容时按服务器采样时间对齐首轮。未改变后台采集、历史记录及用户的刷新周期。
- 复验：Go 全量测试通过。BenchmarkProxyTopologyRefresh（WSL，合成 10 万条，20 条分页，清除多视图缓存；选中路径、快捷筛选分别命中 4%）前后约 69.6 → 21.4 ms、157.0 → 28.1 ms，默认查询 315.2 → 171.9 ms；250 条默认查询 0.55 → 0.31 ms。为短时冷查询基准，非生产网络耗时或 P95。正式构建后用 FOXRAY_TOPOLOGY_ONLY=1 执行 tests/ui_regression_v1.0.2.cjs，验证 1440/768/390 px 摘要、悬浮分组、单级菜单、模拟参数、同名分支、可见性和采样对齐。六次相同拓扑手动刷新时，节点布局读取由 264 次降至 0，节点增减和容器变化仍需测量。原 5 秒自动刷新模拟距离下次采样 1 秒，第二次请求约 1.32 秒；实际采样抖动仍可能延后出图。
- DNS 与代理共用 DNSTopology：取消高亮只修改当前记录选择；筛选节点按同一标识切换，节点缺失时保留解除入口。三档浏览器回归覆盖鼠标取消高亮，桌面另测同名节点解除筛选和 DNS 键盘取消。

## 2026-12-29 · v1.0.2 开发修订：WireGuard 发现流量及拓扑详情（未部署）

- 环境 1 11:58:06（北京时间）只读核对：截图目标是入口接口 /24 网段的实际广播地址。原先仅检查已分配的本机地址，广播未归入本机接收或其他已识别类别，落入隧道入站的缺规则分支。窗口 64 条，业务 45、系统 19；需规则的 15 条均已确认。截图事件已过期，未核实载荷、客户端进程或线上新逻辑。
- connections.go → confirmWireGuardInputs → classifyWireGuard → proxyDecision / proxyQuality：从当批接口前缀和方向识别 UDP 广播、特定发现组播。系统服务不要求业务规则，普通单播、转发和证据冲突不得仅凭端口归类。仅观测入口时不虚构出口，转发证据可覆盖先前推断。复验 TestWireGuardSystemServiceScopeAndEvidence、TestWireGuardServiceBoundaries。
- LiveLane 原先「域名识别依据」与「详情」调用相同函数，而规则视图替换了原详情。现由 ProxyDetail / DNSObservationDetail 共享 ObservationDetails，读事件快照，不重复请求。三档浏览器实测菜单、规则直达及焦点、复制、系统分类与筛选；DNS 另验缺快照提示、上游尝试和应答。
- WSL Go 全量无缓存测试与 vet、正式前端构建、FOXRAY_TOPOLOGY_ONLY=1 的 UI 回归通过。浏览器使用合成数据，未改变生产服务。后续部署后需等待真实广播再次出现核对。

## 2026-12-29 · v1.0.2 环境 1 普通刷新代理拓扑等待（只读定位）

- 北京时间 12:15–12:22。环境 1 /api/health 版本 1.0.2，路由套接字 /status 窗口 284 条（业务 243、系统 41），7 次聚合读取 0.66～1.46 ms。此接口不等于拓扑 HTTP 请求。Edge 已登录页普通刷新：背景 /backgrounds/gradient.webp 约 3.3 MB，5.82 s；约 25.6 kB 的 /api/proxy/observations 5.71 s，plans、read-state、host-mode 同期 5.71～5.74 s。再次刷新时 session 44 ms、state 104 ms，背景已下载 1.3 MB 时上述四个请求均挂起且页面显示「正在读取」。正常后观测到拓扑轮询约 24～51 ms。仅查看请求列表的体积和时间，不导出登录态或报文。
- main.tsx → applyPageBackground → afterFirstPaint：页面 load 后两帧及 idle 即开始取大图，低优先级不保证晚于管理会话和 state 之后才挂载的 ProxyLive → useResource。可见页挂载即发请求，tunnelRefreshDelay 只调整后续轮询。http.go 仅对 /assets/ 设长期缓存；HEAD 证实背景 3347650 B（3840×2160）的响应为 no-store，普通刷新也重下。
- 对照：同机同一 HTTP/2 连接，流窗口 6 MiB、连接窗口 15 MiB，预览图 824 B 时健康检查 8～12 ms，完整图 5132 ms、其后 85 ms 发起的健康检查及未登录会话均 5046 ms；默认窗口并未出现相同幅度的排队。说明当前链路大响应可阻滞后续小响应，不能由此锁定物理限速原因或推广到所有客户端。
- 正式包 web/ + Playwright 隔离复验：模拟登录、state、20 行拓扑；以同一 HTTP/2 连接公开健康检查响应作为拓扑返回前的等待条件，背景取现场公开静态文件。仅预览 → 原图 → 仅预览，首个加载提示至连线 DOM 出现为 70 → 4355 → 43 ms。原图从 125 到 4556 ms，小请求从 326 到 4559 ms。不是生产优化后的实测速率。建议先压缩并版本化缓存内置背景、首屏业务数据就绪后再加载，保留 API 与 HTML 的 no-store；验收普通刷新和空缓存。未修改运行代码或部署。

## 2026-12-29 · v1.0.3 管理页首屏与状态快照

- 版本化入口见 ARCHITECTURE.md。Vite 从 src/backgrounds 导入并内联预览，原 3840×2160 渐变、网格经 WebP 重编码，由 3,347,650 / 3,590,116 B 降至 54,682 / 62,962 B，尺寸不变。静态路径沿用 assets 缓存；不无限缓存固定名称。会话 → 全局 state → 当前 LiveLane 通过 first_content.ts 接续；不等待隐藏视图。保留网络确认的及时性。
- app.go / http.go / state_response.go：按现有状态 JSON 快照复用 gzip，协商失败和小响应回原文，浏览器不存储动态状态。TestStateSnapshotNegotiatesEncodingAndInvalidates 与 TestHashedBackgroundCache 覆盖原文等价、更新失效、协商与缓存。
- 复验：正式前端构建后执行 FOXRAY_TOPOLOGY_ONLY=1 的 tests/ui_regression_v1.0.3.cjs。阻塞两类模拟响应，验证接口未返回时没有高清请求、连线或错误先出现；另测停用、登录、日志页与 1440/768/390 px 详情。生产浏览器的首轮、普通刷新与状态传输需部署后单独复核，模拟结果不外推。

## 2026-12-29 · v1.0.4 代理规则名与事件快照

- 旧版 proxyRuleSnapshots 使用匹配类型和动作拼接名称，即使活动规则已命名也显示泛称。代理的 TUN 规则携带优先级，但 GeoSite 和订阅展开后不含用户名称。DNS 和 WARP 独立接管的快照本已读取规则名称。
- matchEngineRuleIdentities 在快照构建时复用活动策略的有限投影，按实际优先级和完整 TUN 条件、出站、顺序核对，验证回调版本与选择器指纹后才使用名称。兼容旧版无标签规则。私有域名保留系统名称；缺证据时不按 P 编号回查。应用、回退和重新认领使名称缓存失效，保留原引擎身份，规则名摘要仅用于拓扑分组与筛选。回调跨越换代且有时间证据时不套用新快照。
- TestProxyRuleSnapshotPriorityTagsAndLegacyInference、TestProxyNamedRulesRenameReorderAndLateCallbacks 覆盖停用行保位、模拟 GeoSite、同出口不同名、QUIC 红色与 WARP 蓝色、仅改名、调序、过期回调和旧记录。Playwright 拓扑专项在 1440/768/390 宽度通过。现场可在命中对应规则后检查拓扑、连接记录和详情；不要求重存规则或重启核心。

## 2026-12-29 · v1.0.3 环境 1 升级与 Edge 实测（北京时间）

- 12:46:28～12:46:48 从 v1.0.2 升级，verified=true、rolled_back=false。运行包清单 502 文件，线上程序与 176 份 Web 文件匹配，原核心配置及监控设置一致。管理及独立 DNS 运行新版，Xray、WARP、dnsmasq PID 不变。53/1053/1057 上 UDP/TCP 双域名共 12 次应答，HTTP 与 HTTPS 健康检查通过。
- 12:50～12:53 在原登录 Edge 的代理分流页面按时间顺序观察网络面板，未勾选禁用缓存、无限制。每次取导航后首个业务范围 observations，不将后续轮询计入。结果均为 HTTP 200，高清渐变请求均排在首次拓扑请求之后。单位 ms，DOMContentLoaded 只指文档解析，不是连线可见时间；各请求会并行，不相加。

| 刷新 | 主 JS | 主 CSS | DOMContentLoaded | state | observations | 渐变图 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 普通 1 | 12750 | 6780 | 12900 | 895 | 354 | 838 |
| 普通 2 | 3280 | 4000 | 4160 | 188 | 225 | 646 |
| 绕过缓存 | 262 | 191 | 380 | 46 | 23 | 38 |
| 普通 3 | 0（内存） | 0（内存） | 107 | 58 | 25 | 29 |

- 对照升级前普通刷新同一首请求 5710 ms、背景 5820 ms。新渐变传输 54.8 kB、state 38.7 kB。网络面板显示前两轮 JS/CSS 传输 533/165 kB，最后一轮各 0 B；静态响应启用 gzip 和长期缓存。观察到后续个别轮询亦有秒级波动。可确认旧大图阻塞已解除；不能凭这些样本将每轮差异归于特定物理网络、证书或浏览器，也不能以最快接口响应代替整页耗时。
- main.tsx → Tasks：延后的是 /api/tasks、/api/logs/read-state、/api/updates。task_center.tsx 的历史页签默认选中，单独的 /api/tasks/history（现场 51.6 kB）仍与 state 并发，用于历史任务未读数。若继续减负，可测量延迟历史首批或只读摘要的效果，需保留未读告警和主动操作的及时性。
- 12:49:46 路由 /status 七次 0.56～1.35 ms，窗口 151 条中业务 124、系统 27，rule_missing 10，不能把这些记录直接判作系统服务。12:54:15～12:54:26 Edge 系统流量 47 条，快捷筛选系统服务 0 条，已还原业务流量及空筛选。NBNS 等有自动化正反例，尚未捕获新版真实广播样本。复核可在下次匹配时筛选系统服务，查看详情中的识别依据和方向。

## 2026-12-29 · v1.0.3 代理分流命中名称核对（只读）

- 12:58 环境 1：配置与引擎文件均匹配已应用记录，核心 PID 一致。活动规则集 P8 有非空自定义名，GeoSite 规则解析为 178 项域名条件；第 10 条 P8.quic 为派生阻断，第 11 条 P8 为 WARP，两者均无配置名称字段。只核对当前版本，截图无历史事件 ID，未对历史记录重算。
- compileRoutingPlan → resolveGeoRules → renderEngineRulesWithPriority：保留优先级、条件和出站，未把用户命名带到观测快照。proxyRuleSnapshots 校验回调后固定以 kind + nameAction 合成名称；proxy_observations.go → proxyDecision → flow_decision_status.tsx 直接展示，故「域名WARP」不是配置中保存的名称。dnsRuleDisplayName 则优先取 name/remark。UI_DESIGN.md 的 P8 示例只适用于原名确实如此的情形。
- 修复方向：应用时保留版本、规则 ID 与原始名称的对应关系，派生 QUIC 复用父规则名并保留实际动作。用两条同动作不同名称、仅重命名、调序、缺快照及派生阻断做回归。此次只定位，未改运行逻辑。

## 2026-12-29 · v1.0.4 环境 1 规则名称上线验收

- 北京时间 13:12:16～13:12:36 环境 1 从 v1.0.3 升级，核心配置与升级前逐字节一致。通过实际 HTTPS 204 连通性请求验证：本机路由套接字 /status 报告接收事件从 7 至 8，关联快照从 7 至 8，缺失 0；实际顺序 11 对应 P8 的 WARP 分支，last_name 与「P8 · 配置原名」逐字一致，和旧拼接名称不同。仅输出比对结果，未写入真实业务明细。
- 正式包、实际可执行文件与 176 个网页文件验证通过。真实请求只验证了 WARP 分支；派生 QUIC 阻断、改名、换序和迟到回调通过 Go 回归，UI 使用正式构建及模拟事件验证。未改动线上规则制造测试条件。

## 2026-12-29 · v1.0.4 基线后续开发：规则明细与决策同名

- 北京时间 13:22 环境 1 只读核验：活动规则集为手动排序，直连例外启用。核心第 6 条标签 P5，出站 out-direct，31 个域名条件与保存的订阅规则逐项相同。13:35 再核对 P5 仍匹配，管理与 DNS 运行 v1.0.4。未提取访问明细。截图中的 7 是窗口过滤后、分页前经过节点的记录数，单张截图不能确定是哪 7 条或属于哪张图。
- 旧版 custom_rules.tsx 对订阅行做别名转换，后端则用保存的名称。现由 rule_names.ts 与 routingRuleName 按分层和默认名匹配，代理核验事件标识后取名，LAN/独立 DNS 与 WARP 事件、快照及模拟使用相同显示名。DNS 的 rule_named 避免旧格式清洗截断自定义名；模拟的 rule_label 与核心 rule 分离。私有域名列表和 WARP 自身本地解析分开判断。未改变策略顺序与转发动作。
- 复验：Go TestSubscriptionNamesAcrossRoutingDecisions、TestPrivateDomainDecisionRequiresEnabledListHit、TestSimulateRouteDraft 及相关 DNS、代理、WARP、观测和订阅专项通过；gateway 包 go vet、前端正式构建、Playwright 的 FOXRAY_TOPOLOGY_ONLY 和 FOXRAY_SIMULATION_ONLY 通过。浏览器为合成数据，未部署或验证线上新版展示。

## 2026-12-29 · v1.0.5 自动派生 QUIC 阻断决策

- blockProxiedQUIC 在代理或 WARP 规则前生成带 .quic 标识的窄规则。proxyRuleSnapshots 核实回调、阻断动作、协议及相邻父规则的代理出站，proxyDecision 在显示名末尾加（QUIC）；保留配置名、原始标签与独立的筛选 ID。分流模拟复用同一显示逻辑；规则卡片、列表和详情展示同一解释。未修改核心分流条件、策略顺序或监听范围。
- 复核 TestProxyRuleSnapshotPriorityTagsAndLegacyInference、TestProxyNamedRulesRenameReorderAndLateCallbacks 和 TestSimulateRouteDraft：派生阻断带标识，手写阻断和普通 UDP 443 无标识。正式前端构建、拓扑及模拟专项通过；使用合成事件验证标题、分支筛选和悬停说明，不代表生产流量样本。

## 2026-12-29 · v1.0.5 环境 1 验收

- 北京时间 13:59:56–14:00:16 由 v1.0.4 升级至 v1.0.5，核心、监控及规则配置与备份逐字节一致，未迁移核心观测，Xray、WARP、dnsmasq PID 不变。管理和独立 DNS 版本一致，线上 176 个 Web 文件与包一致。
- 14:00:40 公开测试请求对应的代理快照由 38 增至 39，第 6 条名称精确等于「P5 · 直连域名列表」（目标根路径 HTTP 404，只验证命中）。14:01:19 起以系统 OpenSSL 向同一公开测试目标发起 QUIC，再用 curl TCP HTTPS。受限路由套接字 /status 接收和附加快照均为 46 → 47 → 48，缺失 0。第 10 条回调 ID 与 P8.quic 一致，UDP/QUIC、out-block，QUIC 超时；第 11 条 P8 对应 out-warp，HTTPS 204。两个分支的其他选择条件一致。显示后缀由决策层添加，快照原名保持不变。页面交互以本地正式构建合成事件验证，未读取生产会话。

## 2026-12-29 · v1.0.5 WARP 隧道观测与原始决策未合并

- 环境 1 运行程序与本地 v1.0.5 包内管理程序 SHA256 一致，工作线 main 68a5736。按三个目标在代理分流页独立搜索，16:12:14–15（北京时间）的 Xray / tun 事件分别为 6、4、3 条，命中相同规则且选择 WARP。16:12:22 隧道侧另记 13 条。复核主机及隔离网络空间的 nft 双向计数，三组数量吻合；16:14:40 的 ss、两侧 conntrack 仅余各一条 Xray 长连接，另外十条最后一批包早于该轮采样。两模块配置采集间隔均为 10 秒。16:15:34 路由套接字 /status 报告业务 102、规则确认 89、缺规则证据 13，持有规则 ID 却缺快照为 0。以上为窗口内观测数，不等于独立业务总量。
- [采集](../backend/internal/gateway/connections.go) → [隧道计数](../backend/internal/gateway/connections_business.go) → [出口归因](../backend/internal/gateway/tunnel_observations.go) → [核心关联](../backend/internal/gateway/proxy_observations.go)。计数器比短连接的进程套接字留存更久。缺套接字及接管映射、有转发证据时仅标记隧道转发；已确定 Xray 套接字时，同批同目的多套接字或首次观测前后 15 秒内多个可用核心候选均拒绝配对，即使规则相同。核心回调带客户端元组，不带拨号后的本地端口。
- 复验：在窗口内对同目标、端口及协议比较核心决策、内核转发与套接字；同时查看规则快照缺失与规则未确认两个计数。不能根据同目的、时间顺序或流量大小硬配原始连接。候选规则一致性可独立展示，需与逐连接确认区分。未修改代码、服务、采集或策略。

## 2026-12-29 · v1.0.5 同版补丁：WARP 会话关联与拓扑去重

- [核心只读会话流](../backend/internal/gateway/warp_session_linux.go) → [入口与拨号端点](../backend/internal/gateway/warp_session.go) → [观测窗口](../backend/internal/gateway/proxy_observations.go) → [去重及分组投影](../backend/internal/gateway/warp_projection.go)。沿用官方 Xray 26.11.9，增加受管启动覆盖。核心 access 仍关闭，info 仅进自持读端的匿名管道；服务端只取必要元数据，原文不入库。管理停止时可能丢事件。启用路由嗅探 routeOnly 后，分流处目标可为域名，即使入口和拨号处均为同一 IP。规则行允许同协议、同端口的有效域名，不将域名作为匹配键，仍要求入口 IP 与拨号目标一致。
- 复验：[用例](../backend/internal/gateway/warp_projection_test.go)覆盖同规则 6+4+3、反向到达、混合规则、缺套接字、版本和改名、过期、端口冲突、DNS、独立接管、检测及关闭重开。隔离 Linux root 回归中预设测试缺少的 JSON 补齐后通过；最终版 WARP、代理、真实核心和观测相关回归及前端正式构建通过。首次启用前用现场核心核对合并配置仅日志项不同并做独立回环测试。
- 环境 1 北京时间 16:53:23 初次部署，6 个公开测试请求折叠 6 条重复观测，按组确认；实测发现 routeOnly 的规则目标格式差异，16:59:19 修正并部署。16:59:40–17:00:26 并发 6、4、3 次 HTTPS，13 次均为 204。经现有采集轮次，受限路由套接字 /status 中 warp_dials、warp_exact、warp_duplicates 依次从 0 到 6、10、13，warp_group、warp_unresolved 均为 0。17:00:44 复核未变。核心文件、engine.json、业务和监控配置摘要保持一致，管理及 DNS 健康，176 个网页文件内容一致，入口及脚本 HTTPS 200。
- 仅代表此次 TCP 短连接样本。持续高并发下事件丢失率、UDP 与长时资源开销未量化，未取得完整证据时保留不确定状态。分组结果不计为逐连接实测。

## 2027-01-01 · v1.0.5 开发工作区精确 DNS 改写

- [DNS 改写表格](../frontend/src/dns_rewrites.tsx) → 共享草稿 → `/api/config` → [策略保存](../backend/internal/gateway/xray_settings.go) → [独立进程策略投影](../backend/internal/gateway/dns_runtime_policy.go) → [本地应答](../backend/internal/gateway/dns_rewrite.go)。精确命中优先于后缀、强制代理和阻断，业务连接仍按原规则分流。已核对改写单独保存、旧策略快照、同步失败后的配置恢复与重试标记。
- [九组定向测试](../backend/internal/gateway/dns_rewrite_test.go)覆盖配置及报文校验、五个解析入口的 TCP/UDP 逻辑、未配置类型不向上游查询、只读冲突检查、WARP 地址集、诊断和观测。隔离 Linux 环境下 `go test ./... -count=1` 及 `go test -race ./internal/gateway -run '^TestDNSRewrite' -count=1` 均通过。
- [工作进程生命周期](../backend/internal/gateway/dns_worker_linux_test.go)在隔离用户、PID 和网络命名空间运行。真实 1053、1057 监听的 UDP/TCP 已验证覆盖原阻断、进程重启恢复、删除后重新阻断，诊断 IPC 取得本地改写证据。复验时在 backend 目录使用已配置 Go 工具链的 Linux 环境，命令为 `unshare -Urpf --mount-proc sh -c 'export FOXRAY_DNS_WORKER_TEST=1; unshare -n go test ./internal/gateway -run ^TestIsolatedDNSWorkerLifecycle$ -count=1 -v; exit $?'`。保留用例内的网络隔离检查。
- 正式前端构建及[界面回归](../tests/ui_regression_v1.0.6_README.md)的完整脚本与改写、模拟、拓扑专项均通过。回归脚本按现有控件区分占位行与数据行，按实际列名和行菜单查找详情，按页面可见性验证实时刷新。六种宽度检查管理表格、分页、只读和错误提示，1440 与 390 像素复验草稿及统一保存。Kettu 浏览器使用本机合成数据核对入口和冲突提示。
- 未部署、未检查生产负载或客户端路径，未迁移旧规则。hosts、dnsmasq 缓存或本地规则可能先行应答。需按入口分别验证，不能只凭返回的地址确认由 FoXray 命中。

## 2027-01-01 · v1.0.5 DNS 改写同版部署复核

- 环境一使用开发工作区 `68a5736` 及本轮改动的隔离快照构建。比对 873 个源文件、504 个运行包成员和 176 个已部署网页文件。升级脚本预演后执行默认同版升级。管理、独立解析进程的 `/proc/<pid>/exe` 摘要均等于新程序，未重复安装 WARP 会话覆盖。
- [升级脚本](../upgrade_v1.0.6.py) 切换版本链接并重启独立解析和管理服务。复验时，先按[运维手册](OPERATIONS.md)只读核对健康接口、工作进程状态和 TCP、UDP 端口归属。现场 1053 和 1057 由同一工作进程持有。确认升级记录已通过校验且无回退，受保护基线一致。额外备份的 24 个文件中，仅 [TUN 辅助程序](../backend/internal/gateway/capture_tun.go) 的 systemd 启动后命令替换了版本路径。Xray、WARP 和 dnsmasq 的 PID 均未变化。
- 复验时使用相同客户端和域名，对照 53、1053、1057 三个入口的双协议应答，并分别核对 hosts、dnsmasq 和指定上游。现场原有记录解析保持一致。通过证书主机名定向验证管理端 HTTPS 的首页、脚本、样式和 gzip 内容。未登录访问改写冲突检查接口返回 401。生产改写列表仍为空，未在生产验证新增规则命中。新增、删除和重启验证使用上一节隔离测试。VPN 服务已核对，未实测远端 VPN 客户端回程。

## 2027-01-01 · v1.0.5 环境一精确 DNS 改写迁移复核

- 单独替换配置文件后，[启动校验](../backend/internal/gateway/capture_maintenance.go)无法匹配原接管记录，管理健康检查通过时策略仍可能未启用 LAN，1053 不可用。两次受保护尝试均回退，原配置和工作进程策略摘要均恢复。应通过界面保存，或按[预置规则维护](../backend/internal/gateway/preset_migration.go)的进程顺序在管理单元停止期间使用同版应用保存逻辑。
- 本次从部署快照构建一次性维护程序，先核对原配置、接管状态和策略编译，再调用 `New`、`ConnectDNSWorker`、[saveXraySettings](../backend/internal/gateway/xray_settings.go) 和 [maintainControlState](../backend/internal/gateway/reconcile.go)。重新启动管理服务后，校验核心进程、规则、持久接管状态与监听。配置仅改变 `dns_private_upstreams`、`dns_rewrites`，独立工作进程策略仅改变 `Private` 和 `Rewrites`。独立 DNS、Xray 和 WARP 进程保持原 PID。
- 隔离回环端口上的 dnsmasq 2.90 复现 `stop-dns-rebind` 拦截内网应答，放行对应域名后得到正确地址。实际 53 入口保留全局防护、域名例外、子域本地限制和独立反向记录。通配子域限制会让[来源检查](../backend/internal/gateway/dns_rewrite_conflicts.go)标记未能完整核对。界面改写只维护正向应答，改地址时另行复核 PTR。
- 复验 53、1053、1057 的 TCP 和 UDP。独立解析入口的 A 应答 TTL 为 60 秒，53 可读到递减的缓存 TTL。AAAA 和 HTTPS 记录查询均为空应答，反向记录、公共域名解析、默认客户端及指定 DNS 服务器查询、缓存更新后访问均通过。已验证实际中继端口的 TLS 和 HTTP，应区分 HTTPS 记录查询与 HTTPS 业务访问。未在已登录的生产管理页中复核显示。

## 2027-01-01 · v1.0.5 代理 DNS 缓存及策略切换

- [工作进程](../backend/internal/gateway/dns_worker.go)的 workerReconcile 先发布新策略，再使各监听失效。原先只检查监听代次和请求上下文，切换默认代理的短暂间隙可命中旧答案。[缓存键](../backend/internal/gateway/dns_proxy_cache.go)加入策略快照，同时隔离正应答、过期应答与在途请求。TestProxyCachePolicyPublication 在两步之间发起同名请求，修复前只访问一次上游，修复后分别取得两个出口的应答。
- [智能监听](../backend/internal/gateway/lan_dns.go)在代理准入前匹配缓存，先记录实际出口失败，再决定能否沿用短期过期答案。复验运行 TestProxyCache 系列和 TestProxyDNS 系列，覆盖多个并发事务、过期刷新、失败与拒绝、取消、切换及熔断。独立用户、PID、网络命名空间内运行 TestIsolatedDNSWorkerLifecycle，验证 1057 转交与 1053 直入的 TCP、UDP 四次查询仅建立一次 CONNECT。代理故障用合成上游模拟，未在运行中的网关主动断网。
- 接管规则将经过网关的 LAN 目标端口 53 重定向至 1053。同一二层网段中的其他解析器可能不经过网关。验收需核对实际转发路径、应答和按域名验证的 TLS 握手，仅检查 DNS 返回码无法识别指向错误地址的成功应答。

## 2027-01-02 · v1.0.6 直连 DNS 缓存

- 复核 `resolve → queryDirect → tryDirect` 和 `resolveSystemDNS → resolve`。旧版只合并在途直连查询。新增缓存先查分流结果，再核对策略、上游组和报文。命中返回独立副本，更新状态与拓扑。代理与直连共享报文检查，代理持续排除否定应答。
- 运行 [TestDirectCache 系列](../backend/internal/gateway/dns_direct_cache_test.go) 和代理、直连保护、观测竞态回归。合成的 26 次同名 A 请求保留 26 条记录，访问上游 1 次，拓扑节点计数 25。验证 SOA 有效期、CNAME、到期失败、无效报文、事务 ID、容量、诊断旁路、切换与停止。独立进程生命周期验证 1053 和 1057。发行构建下按[界面回归](../tests/ui_regression_v1.0.6_README.md)的直连缓存专项复验桌面和手机详情。
- 实际命中比例取决于报文、上游 TTL 和应答结构。缺少合法 SOA 的空结果不能推断有效期。排查时同一时间核对入站、上游查询和缓存命中增量。隔离环境的故障模拟不代表真实上游可用性。

## 2027-01-02 · v1.0.7 DNS 缓存管理

核对 `saveXraySettings → dnsWireSnapshot → compile` 及 `cacheOperation → dnsCall → manageCache`。默认快照无扩展字段，缓存仅在监听进程内存中。验证配置越界、同步失败回退、应答 TTL、分组删除和只读保护。可运行 Go 的 TestDNSCache 系列，配合独立 DNS 生命周期测试及界面回归的 FOXRAY_CACHE_PANEL_ONLY。真实上游故障和线上清空不在验收范围。
