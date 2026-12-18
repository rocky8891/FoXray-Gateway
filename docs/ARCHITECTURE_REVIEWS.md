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

- [主机采集](../backend/internal/gateway/connections.go)调用 [hostTracks](../backend/internal/gateway/connection_lifecycle.go)，依赖系统 conntrack 命令。环境 2 原有内核跟踪项、缺少用户态命令，旧版主机峰值为空。新表记录 9 轮失败。补齐 conntrack-tools 后 extended,id 和空维度主机汇总恢复。现有[安装器](../install_v0.9.278.sh)未显式安装此依赖。新部署需核对工具及权限，主机采集不要求启动 conntrackd。
- [路由回调](../backend/internal/gateway/routing_webhook.go)的 /status 仅统计已收事件。环境 1 收到并识别 450 个事件，仍有 29 轮存在出口待确认。[DNS 进程](../backend/internal/gateway/dns_worker.go)的 dropped 统计队列或投递丢弃，随进程重启清零。复核要同时看解析应答和事件投递。
- 复验时按模块对照 business_quality、business_peaks 和 traffic_samples，检查实际运行文件、DNS 双协议和管理网页资源。详见[部署记录](DEPLOYMENT_v0.9.278.md)和[验证记录](VERIFICATION_v0.9.278.md)。长时负载与全部出口归因未验证。

## 2026-12-17 · v0.9.279 监控卡片与图表

- 服务器、流量、活动连接经 [MonitorActions](../frontend/src/monitor_actions.tsx) 复用 [ActionMenu](../frontend/src/action_menu.tsx)。单选返回图表，多选继续编辑。汇总窗口在弹窗确认后应用，复用原查询。设置表单保留独立设备选择。
- [HostChart](../frontend/src/host.tsx) 使用 linear 和 connectNulls=false。合成样本的活动连接路径有斜线，缺测两侧是分开的路径段。检查时比较统计项、标题与按钮的纵坐标中点。见[验证记录](VERIFICATION_v0.9.279.md)。界面回归使用模拟数据，无法据此判断采集质量。

## 2026-12-17 · v0.9.280 卡片标题与监控工具栏

- PageHeader 和 SettingInfo 共用卡片标题中线。HostStatus 提供时间范围、刷新、导出和布局，useMonitorSections 直接提供布局按钮。图表选项沿用 MonitorActions，连接质量和采样覆盖沿用原查询。此次未修改采集和存储。
- 用本地正式前端和模拟数据核对 43 个页面及视图，覆盖 1440、768、390 px。复验见[界面回归](../tests/ui_regression_v0.9.280_README.md)。服务端静态文件与在线检查见[部署记录](DEPLOYMENT_v0.9.280.md)。

## 2026-12-17 · v0.9.280 隧道入口与规则证据复核

- 路径为 [连接采集](../backend/internal/gateway/connections.go) → [双向计数](../backend/internal/gateway/connections_business.go) → [拓扑归因及连线](../backend/internal/gateway/proxy_observations.go) → [连接观测详情](../frontend/src/proxy_live.tsx)。WireGuard 的入包和出包均可产生接口记录。WARP 的入口未确认且规则未采集表示本轮未取得可关联的接管记录、Xray 套接字或隧道地址。
- 环境 1 只读复查，WireGuard 对端有近期握手，间隔 128 秒两方向收发计数均增加。两个命名空间均有双向观测规则。北京时间 22:08:39 核心回调收到和识别各 209 条，只说明回调总体情况。22:09:37 按未确认入口筛选时原 WARP 记录已不在结果中，无法确认单条记录的原始客户端、进程和具体未匹配原因。
- 复验可运行 TestWarpAttribution 和 TestProxyObservation 系列测试。另用隔离合成数据向 observeProxyConnectionsWithAttribution 传入 30 条 WireGuard 和 1 条无归因的 WARP 记录，得到 31 条入口未确认、规则未采集，模块到接口连线为实线。下一轮只补本地地址，同一连接仍被去重，新连接才显示「WARP / 隧道地址」。线上复查需在保留窗口内按入口筛选，在下方记录中查看对应行的「详情 → 依据与限制」。

## 2026-12-17 · v0.9.280 基线的本地界面修订

- [SettingInfo](../frontend/src/ui.tsx)测量相邻文字或控件，使用[全局定位样式](../frontend/src/info_spacing.css)对齐主体右上角。移除了卡片标题居中覆盖，取代上条标题中线约定中关于 ⓘ 的部分。服务器时间范围按普通下拉显示。复验见[界面回归](../tests/ui_regression_v0.9.280_README.md)。本次未改动采集、代理或隧道逻辑。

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
- 复验监控写入时，按迁移记录核验时间选择新桶，查询 business_quality 对应服务无维度合计及 traffic_samples。主机与三项服务均有新样本。图表采用 flow_chart.tsx、views.tsx、host.tsx 共享的趋势边距与样式，实际汇总粒度随查询结果显示在标题 ⓘ。实测视口、样本和限制见[验证记录](VERIFICATION_v0.9.282.md)。

## 2026-12-18 · v0.9.283 · 无传输出口

proxy_observations.go 和 tunnel_observations.go 对阻断与本机接收使用同一个出口值。proxyObservationPath 使用该值生成节点 ID，view 按节点汇总并保留两条出站连线。proxy_live.tsx 的路径选择、记录和详情使用同一个字段。以合成观测复验，阻断 80 条和本机服务 14 条合为「无」94 条，另有 1 条「未确认」。选择该节点并按「访问本机」筛选返回 14 条。正式前端构建在 1440、390 px 通过验证。部署验证见[部署记录](DEPLOYMENT_v0.9.283.md)。

两机部署后核对运行中程序与网页摘要。环境 1 通过 GoHome 请求管理页后，routing.sock 的 flow_classes 中「访问本机」计数从 1 增至 2。该接口只提供流量类型汇总，无法单独证明出口节点计数。环境 2 检查窗口未观测到该分类。页面计数、筛选和详情验证见[本版验证记录](VERIFICATION_v0.9.283.md)。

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

监控参数组合已部署。通过管理入口与发布包比对前端脚本，复验原配置文件摘要、host_samples、traffic_samples 和 business_quality 新记录。两机的日常运行设置保留。覆盖范围见[验收记录](VERIFICATION_v0.9.284.md)，回退位置见[部署记录](DEPLOYMENT_v0.9.284.md)。

## 2026-12-18 · v0.9.286 规则订阅与优先级
分流配置 → RuleSubscriptions → previewFeed / updateList → mergeFeed → saveXraySettingsLocked。旧顺序受 layer 控制，切换到手工顺序后来源独立。Geo 定时更新走 installGeoFeed，和手工预览隔离。回退重新合并目标，不恢复旧节点或动作。见 [Go 回归](../backend/internal/gateway/rule_subscriptions_test.go)、[浏览器脚本](../tests/ui_regression_v0.9.286.cjs)。复验重点：JSON 乱序、分组策略冲突、旧草稿、Geo 缺标签与手机菜单。线上只校验升级前后规则摘要和服务状态，不实改来源或等待定时下载。

## 2026-12-18 · v0.9.287 固定服务监控分区

MonitoringHub → TrafficPage / History / ConnectionsPage 按固定顺序渲染趋势与明细，MonitorSearchRow 统一放置重置、排序和时间范围。去掉 useMonitorSections 及其 15 秒展示策略轮询。启动时 normalizeRetiredOverview 忽略三服务九视图的旧布局和分区键；展示策略白名单不再接受这些键，旧客户端混合提交时整次拒绝。首页、服务器监控和采集配置仍走原路径。活动连接沿用 useConnectionTableControls：业务明细在分页前按服务端字段排序，默认结束时间降序；隧道诊断只对当前列表排序，默认源地址升序。
复验：[布局迁移回归](../backend/internal/gateway/monitor_layout_test.go)检查旧配置、写入拒绝及无关设置保存；[前端回归](../tests/ui_regression_v0.9.287.cjs)的三服务监控及连接用例检查 1440、768、390、320 px 下的单列顺序、控件位置和查询方向。另在合成数据上核验隧道列表、Tab 顺序、自定义范围和服务器布局入口。两台已核对运行程序、网页资源和三类监控写入，见[部署验收](VERIFICATION_v0.9.287.md)。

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
- systemd 已核验隔离网络、WARP、核心、管理服务的顺序，WARP 已加入 multi-user.target 且当前实测出口有效。重启后复查真实启动顺序、接管、DNS、各服务 PSS、THP、WARP UDP 句柄及断网恢复。部署与回退见 [记录](DEPLOYMENT_v0.9.288.md)。

## 2026-12-18 · v0.9.288 环境 1 冷启动后 LAN DNS 失效及 WireGuard 自启失败

- 北京时间 22:08:20 用户重启。隔离网络、warp-svc、核心分别在开机后约 17.57、17.58、23.83 秒启动，管理随后启动；接管记录与核心 PID 一致，IPv4 转发开启。PC 可达管理端，LAN 地址 53 和 1053 的 UDP 超时、TCP 提前关闭；网关经 LAN 地址也失败，回环 53 和 1053 正常。网关自身 HTTPS 和独立 WARP 出口正常。
- DNS 在第 9.84 秒启动，ens16 在第 15.50 秒激活，network-online.target 在第 17.11 秒完成。未配置 topology.json 覆盖。topology.go 的 topologyCache 使用 sync.OnceValues；首次探测无默认路由或 IPv4 时，空 LAN 可能一直保留。lan_dns.go 的 lanDNSClientAllowed → serveUDP / serveTCP 对不被允许的来源分别丢弃请求和关闭连接。仅重启独立 DNS 后 LAN 查询即恢复，符合此时序问题；未直接读取旧进程缓存。已在本机增加启动排序。产品仍需考虑空拓扑的有限重试、旧受管单元兼容及真实 LAN 就绪探测。
- 独立故障：systemd-tmpfiles-setup 退出 73，AVC 拒绝 systemd_tmpfiles_t 创建 foxray_wireguard_runtime_t 目录。两个 wg-quick 的 PostUp → wgnetwork.go:WireGuardNetwork 均因 mkdir 权限不足回退接口。恢复运行目录和两个服务后，另以独立挂载命名空间给 /run 绑定空目录，运行原 tmpfiles 规则。新增目录权限前可重现拒绝，之后成功，属主、模式与标签正确，未清空生产 /run。后续安装预检应覆盖空目录初始化。
- 复验：核对本次启动的单调时间日志、systemctl show 的 Wants/After、服务和接管 PID、SELinux AVC 及目录标签。22:35–22:37 两轮 LAN 侧指定网关 53 端口，四域名各 UDP/TCP，均为 8/8；管理 HTTPS、网关国内外及 WARP 出口通过。22:38:11 另有 1 台 LAN 设备至公网 TCP 443 的 18 条 ESTABLISHED、ASSURED 记录，不能据此判断具体网页结果。工作机仍以原上游为默认网关，两个 VPN 接口近 200 秒无握手。受影响 PC 经网关实际访问、VPN 客户端与加固后的下一次冷启动仍待验证。详见[部署与回退](DEPLOYMENT_v0.9.288.md)。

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
- 复验 TestDNSLifecycleMigrationAndRollback、TestDNSReadinessHealth、独立网络命名空间 TestIsolatedDNSWorkerLifecycle。真实 WSL systemd 用临时单元验证启动顺序和管理独立重启。详见[验证记录](VERIFICATION_v0.9.289.md)。实际主机升级、真实客户端、冷启动尚未验证；显式排除本机地址时必须从受信客户端测。
- 安装验收复核：ServeDNSWorker 能在管理端启动前从磁盘恢复旧策略，仅靠独立 DNS 自检不能确认管理已接入。安装脚本 verify_foxray_dns 在配置 dnsmasq 前还需核对管理端 ok、dns_ready、两端版本及 DNS MainPID；模拟管理不可用、版本错配及 PID 不一致均未通过验收。

### 同日环境 1 部署复核

23:15:30 v0.9.289 实机升级通过。旧网络排序片段与新受管依赖共存。脚本通过 CheckDNSWorker 比对管理单独重启前后的独立 DNS 进程号，LAN PC 双协议连续采样均收到有效应答。dns_worker.go 中队列满或 forwardDNSEvents 向管理端转交失败都会增加 dropped；本次为 8，不能用它推算 DNS 查询失败数，也无法只凭此值区分两条路径。复验可对照同一进程的计数差值、服务日志和客户端探针。详见[现场验收](VERIFICATION_v0.9.289.md)。自然冷启动及真实 VPN 客户端仍待验证。
