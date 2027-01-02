# FoXray Gateway 产品架构

适用版本 **v1.0.7**。从[部署手册](../install_v1.0.7_README.md)、[使用手册](USER_GUIDE.md)和[升级与回退](../upgrade_v1.0.7_README.md)进入具体操作。下文保留历史设计演进，带版本的段落说明当时的引入背景；验证边界见[架构检查记录](ARCHITECTURE_REVIEWS.md)。

## 发布与运行边界

- `build_release_v1.0.7.py` 从已提交的 Git 树、Linux amd64 主程序和前端构建目录生成在线运行包与对应源码包，附带成员清单和外部校验文件。
- `install_v1.0.7.sh` 联网准备依赖。管理进程与 DNS 工作进程使用同一程序的不同入口，服务由 systemd 协调。其余模块按需启用，独立 Xray 核心由组件路径维护。
- 管理网页通过 GitHub 最新正式发行的版本、资产名及 SHA256 校验更新包。脚本路径使用本地 ZIP 和摘要，配套 DNS 迁移模块与检查点。两条路径不应并行执行。

## 管理页首次加载（v1.0.4）

```mermaid
flowchart LR
  Preview[内联预览图] --> Gate[管理会话]
  Gate -->|已登录| State[全局状态]
  State -->|当前为已启用的实时拓扑| Lane[DNS 或代理当前视图]
  State -->|其他页面| Paint[首屏绘制]
  Lane -->|数据、空结果或错误| Paint
  Gate -->|登录页| Paint
  Paint --> Secondary[任务、已读同步、更新提示]
  Paint -->|空闲时| Full[按内容哈希缓存的 4K 背景]
```

- `ManagementGate → App → LiveLane` 在同一文档接续等待；只等可见拓扑，停用及离开页面释放等待。首屏信号经过两次动画帧，内置高清图再低优先级加载，26 秒兜底；解码失败继续用预览。用户手动换图可立即调度，IndexedDB 自定义图保留本地处理。预设预览由 Vite 内联，原图生成 `/assets/<名称>-<内容哈希>.webp`，沿用一年 immutable 缓存。入口 HTML 与动态状态 no-store。
- 全局任务、日志已读同步和版本提示在绘制后发起，App 挂载后最多等 2 秒。主动打开任务、操作反馈、日志或设置按需读取。网络计划确认不受延迟；用户菜单复用首个会话，15 秒后恢复轮询。
- `App.buildSnapshot → stateResponse.write`：沿用一秒快照和强制刷新。仅在客户端接受 gzip 且原文至少 4096 B 时，锁外按需压缩一次，未减小时仍发原文；原文与压缩体在同一快照上原子替换，使用 Vary: Accept-Encoding。只处理不回显请求参数的公共状态字段，登录、配置写入与其他接口不走此路径。

## 进程与数据路径

```mermaid
flowchart LR
    UI[React 控制台] <-->|管理 API| M[foxray.service]
    M --> P[分流规则编译和草稿模拟]
    P -->|核心预检| X[foxray-engine.service / Xray]
    P -->|DNS 策略投影| D
    M --> S[订阅预览与到期任务]
    S -->|保留本地策略并校验| P
    S --> V[(订阅状态与上一版匹配数据)]
    S --> T[(按摘要保存的共享列表)]
    T -->|同类引用去重| P
    D --> I[后缀、精确域名和 CIDR 索引及预编译正则]
    M -->|启动依赖、策略准备和提交| D[foxray-dns.service]
    D -->|等待网络在线| N[network-online.target]
    M -->|配置接管| K[内核策略路由与 nftables]
    L[客户端和本机] --> F[dnsmasq]
    F -->|未在本机应答，转至 1057| D
    L -->|接管的 DNS| D
    D -->|精确改写命中| Local[本地 A、AAAA 或空应答]
    D -->|代理或指定节点| PC[代理缓存与在途合并]
    PC -->|需要查询上游| B[每出口并发限制与熔断]
    B -->|业务或恢复探测| X
    D -->|私有及混合组| R[DNS 上游]
    D -->|公网直连| DC[直连 DNS 缓存]
    DC -->|有效| LC[本地应答并记录命中]
    DC -->|未命中或跳过| DG[在途合并与限流]
    DG -->|业务或恢复探测| R
    DG -->|仅允许回退时| PC
    D --> W[WARP]
    K --> X
    K --> W
    K --> G[WireGuard]
    X --> W
    X -->|决策回调| M
    D -->|解析观测| M
    M --> H[(监控历史库)]
    M <-->|逐条确认及分类边界| O[(操作与已读状态库)]
    P -->|出口变化或同出口重应用| O
```

管理服务提供页面、认证、策略、任务、采集和查询。Xray、独立 DNS、WARP 各自运行。WireGuard 主要在内核处理。Komari 独立部署，管理端提供接入。独立 DNS 未启用时仍有进程内解析路径。具体服务启用状态需在目标环境核对。

### v1.0.7 DNS 缓存配置与管理

```mermaid
flowchart LR
    UI[DNS 缓存面板] -->|全部保存并应用| CFG[配置校验]
    CFG --> W[DNS 策略快照]
    W --> R[智能 DNS 监听]
    UI -->|统计、明细、删除、清空| API[管理接口]
    API -->|本机套接字| R
    R --> D[直连缓存]
    R --> P[代理缓存]
```

- [缓存策略](../backend/internal/gateway/dns_cache_policy.go)从 `config.json` 的 `dns_cache.direct` 和 `dns_cache.proxy` 读取。默认策略省略快照扩展字段，兼容既有快照。仅缓存设置变更沿用 DNS 同步和失败回退路径。有效期以调整后的最短记录为准。默认值与范围见[使用手册](USER_GUIDE.md)。
- [管理实现](../backend/internal/gateway/dns_cache_management.go)通过 `/api/network/dns/cache` 读取智能监听的内存统计。GET 可选 scope、q、page，每页最多 20 条。POST 受管理端写权限约束，按组清空或按记录 ID 删除。锁内复制指针，锁外过滤排序和解码。变更后拒绝旧在途请求回填。缓存内容不写入策略或数据库。
- 下文历史段落描述各功能引入时的行为。当前两组均可选择缓存带有效 SOA 的否定应答。仅正应答可过期兜底。直连默认不开启过期兜底。

### v1.0.6 公网直连 DNS 缓存

[智能 DNS](../backend/internal/gateway/lan_dns.go)先执行本地改写、分流和上游选择。1053 及转入它的 1057 请求仅在命中公网直连时读取[监听内存缓存](../backend/internal/gateway/dns_direct_guard.go)。查询键包含工作进程策略快照、传输模式、有序上游组和事务 ID 以外的完整请求报文。监听代次变化会清空缓存和在途索引。旧查询完成时再次核对策略与代次。

- [报文校验](../backend/internal/gateway/dns_answer_cache.go)仅接受普通 IN A、AAAA 及空选项的 EDNS 0 查询。按序检查 CNAME 和地址，逐条递减 TTL，任一记录过期即重新查询。NXDOMAIN 和 NODATA 需要一条覆盖最终名称且结构完整的 SOA，按 [RFC 2308 第 3、5 节](https://www.rfc-editor.org/rfc/rfc2308.html#section-5) 取 SOA 的 TTL 和 MINIMUM 中较小值，并受别名链限制。零 TTL、截断、格式错误、拒绝、失败和缺少 SOA 的空结果不入缓存。代理继续只缓存正应答。
- 每个智能监听最多保留 2048 条，每份原始应答最多 4096 字节。命中时复制报文，恢复请求 ID。失效条目在再次访问、容量替换或策略清空时释放。直连没有过期兜底。命中不占用上游并发额度，也不重置熔断状态。独立 WARP、指定或混合私有上游、主动诊断、阻断及本地改写沿用原处理。
- 状态字段 `direct_guard.cache_entries` 统计驻留条目，`cache_hits` 统计累计命中，`merged` 单独统计在途合并。[实时拓扑](../backend/internal/gateway/dns_observations.go)按记录窗口和筛选条件汇总「直连 DNS 缓存」节点。每次命中保留客户端记录，出口显示「本地应答」，没有上游尝试。没有持久化或数据库迁移。

### v1.0.5 同版补丁 · 代理 DNS 缓存与合并

[智能解析器](../backend/internal/gateway/lan_dns.go)完成本地改写、分流和必要的直连尝试后，才在首个代理候选上调用[缓存与合并逻辑](../backend/internal/gateway/dns_proxy_cache.go)。1057 转交 1053 的请求复用这条路径。探测、诊断、私有上游、独立 WARP、直连成功和阻断不读取代理答案。原有 Xray 嗅探的 `routeOnly` 保持开启。

- 每个监听按工作进程策略快照、代理动作（含指定端口）、上游传输模式、服务器列表和除事务 ID 外的完整查询报文区分请求。工作进程先发布新策略，再清空监听缓存。两步之间收到的查询也不能复用旧策略的答案或加入旧请求。仅处理普通 IN 查询和无选项、无扩展标志的 EDNS 0 查询。保留大小写和问题类型。并发等待者按自己的截止时间退出，并分别恢复事务 ID。发起者取消时，仍有效的等待者可以重新竞争发起权。
- 最多保留 2048 份不超过 4096 字节的正应答，容量满时替换一项。只缓存完整且问题匹配的 A、AAAA 答案，可带有序 CNAME 链。逐条扣除已过秒数，以全链最短 TTL 为刷新点。过期仅保留 5 分钟兜底资格，访问时检查时限，替换、策略失效、停止监听和进程退出均可提前清除。
- 有效期内直接返回。过期后先按现有顺序尝试代理上游。传输失败、SERVFAIL、熔断或限流时可返回旧记录，TTL 不超过 30 秒和剩余兜底时间，清除 AD 标志。明确拒绝、空答案、NXDOMAIN 和零 TTL 不复用旧记录。没有历史答案时沿用失败响应。旧答案不重置熔断器。
- 独立 DNS 状态的 `proxy_guard` 新增 `cache_entries`（驻留条数）、`cache_hits`（有效期内命中）、`stale_hits`（过期兜底次数）、`merged`（加入在途查询次数）。缓存内容仅在进程内，策略变更按代次隔离旧请求与结果。

### v0.9.290：DNS 代理故障隔离

故障前后对照、回环测试、探测边界和现场回收数据见断网保护与恢复实测（历史文件 `OUTAGE_GUARD_v0.9.290.md`）。

系统 DNS 1057 在 Xray 接管下复用智能 DNS 1053，两者共享[按出口的并发与熔断状态](../backend/internal/gateway/dns_proxy_guard.go)。策略投影只补充当前默认节点对应的本地探测端口 ProxyPort；无映射时省略，老策略可以原样读取。相同端口的默认代理和指定节点共享额度，拨号仍走原入口。直连、VPN 排除、私有上游及独立 WARP 路径维持原路由，直连允许回退到代理时仅代理段受限。

```mermaid
flowchart LR
    A[进入代理候选组] --> J{有新鲜答案或相同查询在途}
    J -->|是| K[返回缓存或等待合并结果]
    J -->|否| B{熔断或额度已满}
    B -->|是| C[检查过期兜底资格]
    C -->|可用| L[返回短 TTL 地址]
    C -->|不可用| M[返回 SERVFAIL]
    B -->|否| D[原出口依序尝试上游]
    D -->|整组失败且未明确拒绝| C
    D -->|收到有效应答| E[清零连续传输失败]
    D -->|连续三组传输失败| F[暂停该出口]
    F --> G[等待 8 / 16 / 30 秒]
    G --> H[原出口单次探测]
    H -->|失败或应答不匹配| G
    H -->|有效 A 应答| I[恢复业务]
```

单出口 8、合计 32 个在途代理查询组，组内顺序执行，探测也占总额度。一次代理尝试 900 毫秒，整个查询 7 秒。合法的 DNS 错误应答和调用方取消不作为传输故障。探测使用独立事务 ID，轮换该出口已配置的上游，查询 example.com 的 A 记录，校验问题、返回码、截断标记及对应记录或别名链。业务不排队、不重放。策略更换或监听停止取消探测；同策略刷新保留退避。状态只在内存，独立 DNS 自检的 proxy_guard 报告 open、inflight 及进程内累计 trips、rejected、probes、recovered。

可独立构建的 Xray 26.11.9 补丁（历史文件 `build_v0.9.290_README.md`）限制每个 Hysteria 客户端的 TCP/UDP 待拨号总数为 64，普通建立预算 10 秒，智能代理或节点探测入口的目标端口 53 为 850 毫秒。只在该 Linux 核心进程禁用透明大页。安装或更新官方核心不会自动应用补丁。WARP 由外部服务维护套接字，使用回收验证脚本（历史文件 `warp_reclaim_v0.9.290_README.md`）独立核验。

### v0.9.293：公网直连故障响应与进程资源

[直连保护](../backend/internal/gateway/dns_direct_guard.go)位于分流判定之后。1057 转至 1053 或 WARP 监听时使用目标监听的保护。每个解析器、策略代次、直连上游组和传输模式分开；不改变原拨号器。指定私有上游、含内网地址的混合组、代理和隧道解析不进入公网直连保护。单个普通 IN 问题或带一个 OPT 的等价报文仅忽略事务 ID，合并期间按调用者还原 ID；诊断、带签名或其他附加记录者不合并。自 v1.0.6 起，智能 DNS 的公网直连先检查上文的应答缓存。取消或策略变化不作为断网，停止或更新策略撤销旧探测。

每监听至多 24 组，初始串行，单次超时后非诊断请求可同时尝试同组的两个备用地址，保留各传输的等待上限。连续两次整组没有有效应答才熔断；有效的 SERVFAIL、REFUSED 可尝试下一个上游，但不触发熔断。本地并发满直接失败；仅已有许可的直连回退可在上游失败或暂停时转代理。探测按 2、4、8、12 秒（封顶）等待，轮换已配置上游，校验 example.com A 的事务、问题、状态、截断与记录链。实际恢复用时还取决于探测耗时与上游可用性。

独立 DNS 自检新增 direct_guards（按监听端口），proxy_guard 保留总数并细分 rejected_exit、rejected_total、rejected_open，报告并发峰值、最近探测毫秒数与恢复 Unix 秒。计数只在进程内，不包含用户域名。无数据库迁移。

Xray 升级选项（历史文件 `upgrade_v0.9.293_README.md`）在接管检查点内对标准启动进程单独禁用 THP 后 exec 官方程序；单独重启核心会短时断开已有连接。保留系统 THP、核心版本、原超时和参数。WARP 仅通过显式维护（历史文件 `warp_memory_v0.9.293_README.md`）复核残留后回收，不由监控自动重启服务。

## 分流数据与本地策略

[订阅入口](../frontend/src/rule_subscriptions.tsx)通过 GET /api/rulesets/subscriptions 读取上次任务结果及已保存版本时间。列表 POST /api/rulesets/feed-preview 只返回草稿；提交分流配置后才生效。共享 Geo 库独立应用，POST /api/rulesets/geo-schedule 以当前摘要校验更新计划。0 表示手动。原配置不自动开启订阅。

[合并器](../backend/internal/gateway/rule_subscriptions.go)以规则集 ID 和源标识区分主列表、直连例外和单规则。平面列表按 500 项分组；分组策略不同且内容变化时拒绝替换。JSON 用 ID、无 ID 用名称绑定，不按下载顺序重排。仅替换目标；首次按模式建立策略。manual_order 开启后以数组顺序编译，旧配置仍按原分层顺序。原有目标按内容引用校验。

[任务](../backend/internal/gateway/rule_subscription_jobs.go)每分钟选最早到期的一项。下载后、写入前检查当前版本与计划；Geo 更新单独生成候选并校验标签。成功或失败均按尝试时间计算下个周期。private/rule-feed-status.json 最多 512 条任务状态；private/rule-data/ 按源哈希交替写入两槽，仅保存标识、名称、类型和目标，配置中的 feed_previous 指针与摘要随提交生效。Geo 复用独立内容库及上一版。订阅元数据不参与路由变更比较。

## 保存分流策略

v0.9.300 的 GFW [模板](../frontend/src/v2rayng_presets.json)显式指定两个订阅位置。[规则编辑器](../frontend/src/custom_rules.tsx)新增 GFW 或恢复默认时用 update-preview 展开直连例外和主列表，在前面保留自定义行，设置 manual_order。下载或校验失败不替换草稿。原有规则集仍按已保存的手工顺序或旧版分层方式处理。[订阅更新](../backend/internal/gateway/rule_subscriptions.go)在原分片位置替换目标。连续且策略相同的公共域名分片仅在界面折叠，搜索、排序和导出使用真实行，优先级显示原范围。P 编号随位置改变。

[管理端](../backend/internal/gateway/app.go)和[前端默认设置](../frontend/src/views.tsx)均默认开启屏蔽代理 QUIC，显式关闭值仍有效。GFW 新模板不再含通用 UDP 443 阻断，恢复模板不切换该开关。海外 DNS 域名用 full: 精确匹配，端点 IP 限 443、853 端口，避免替代智能 DNS 对 53 端口的查询决策。

1. [管理端](../backend/internal/gateway/xray_settings.go)串行处理变更，合并已有配置，检查节点、规则集和 Geo 标签。[规则集](../backend/internal/gateway/rule_sets.go)确定启用顺序、显示优先级和默认动作。[分流编译器](../backend/internal/gateway/routing_plan.go)统一规则顺序、排除、优先级与默认动作。DNS、Xray 与仅 WARP 模式按各自能力投影。
2. [核心生成器](../backend/internal/gateway/proxy.go)插入探测及智能 DNS 入口，解析规则出口，在对应代理规则前插入更窄的 QUIC 阻断条件。主体使用 P 编号，派生标识加 `.quic`。旧版 IPv4 兜底用 `legacy.default.<序号>` 保留原范围。最终默认动作由生成器决定。IPIfNonMatch 要保留解析后二次匹配，解析失败时首出站与默认动作一致。
3. [回调](../backend/internal/gateway/routing_webhook.go)仅附加观测信息。策略摘要和规则指纹标识当次配置下的事件。v1.0.4 的 [代理规则快照](../backend/internal/gateway/proxy_rule_snapshot.go)在核心或规则配置更新后核对完整 TUN 选择器序列、优先级及出站，核对成功才关联配置名称。派生 QUIC 沿用父名称，实际动作独立。仅改名不会改变核心回调，拓扑节点另用名称摘要隔离新旧记录；已记录事件不回查现有规则。预检检查标识和出站引用，再运行真实 Xray 配置测试。通过后准备 DNS 监听、旁路和核心。核心重启或 TUN 检查失败会尝试恢复旧文件和运行状态。
4. 启用接管、保存配置并同步 DNS。已通过代理控制流程提交的配置无需外层再次提交。[DNS 控制器](../backend/internal/gateway/dns_manager.go)按策略摘要 prepare、commit 或 refresh，失败时尝试 abort，核验摘要与监听。各服务分别生效，排障需要检查实际核心、接管和 DNS 三者。

## DNS 选择与业务流量

| 路径 | 输入与边界 | 代码 |
| --- | --- | --- |
| 系统 DNS 1057 | 依据主机路由和接管状态转至相应解析器。未接管时先检查精确改写，再选择私有或系统直连上游 | [system_dns.go](../backend/internal/gateway/system_dns.go) |
| 智能 DNS 1053 | 通过入口检查后先匹配启用的精确改写，再匹配域名指定上游。私有域名和有效的显式规则先于强制代理。通用 GeoIP 不参与域名判断，针对原 DNS 地址的 IP 规则须限定 53。指定节点通过本机探测入口连接，失效时拒绝请求。自定义 VPN 排除域名直连且不跨组。默认直连和兼容直连清单通过 dns_direct_fallback 控制是否允许代理组备用，缺省开启，组内冷却不改变组间顺序 | [lan_dns.go](../backend/internal/gateway/lan_dns.go)、[策略投影](../backend/internal/gateway/dns_runtime_policy.go) |
| WARP 局域网 | 原始端口 53 按智能或强制模式重定向到 1055 或 1056，直接访问内部监听会被丢弃 | [warp_host_mode.go](../backend/internal/gateway/warp_host_mode.go) |
| 仅 WARP 1054 | 优先应用精确改写，使用活动策略和 DNS 应答维护的地址集。端口条件与 ICMP 专用规则不选择 DNS 上游。仅 WARP 无法指定 Xray 节点或识别应用协议 | [warp_host_dns.go](../backend/internal/gateway/warp_host_dns.go)、[内核策略](../backend/internal/gateway/warp_routing_policy.go) |
| Xray 业务 | 按实际网络、端口、协议和目标匹配。代理 QUIC 阻断与覆盖 UDP 443 的普通规则分别受原匹配条件和顺序约束 | [custom_rules.go](../backend/internal/gateway/custom_rules.go) |

## 监控、存储和界面

- 管理服务读主机计数器、服务统计及连接信息。监控库 `latency-history.sqlite3` 保存主机、流量、延迟和连接历史。[主机图](../backend/internal/gateway/host_chart_history.go)使用数值派生表。[流量记录](../backend/internal/gateway/traffic.go)按对象存储时间、上下行量和采样时长。历史写入间隔在监控设置调整。趋势卡片的汇总窗口只控制曲线。每日样本规模取决于活动对象数和实际记录间隔，文件增量还受索引、保留期、WAL、空闲页等影响。
- **v0.9.284 监控参数组合。** [组合表](../frontend/src/monitor_intervals.tsx)只在前端使用，[监控设置](../frontend/src/monitoring_settings.tsx)根据当前草稿和继承值识别组合。[数据卡片](../frontend/src/data_policy.tsx)先保存采集、保留、历史写入到 `/api/monitoring/data-policy`，再按变化调用 `/api/monitoring/display` 保存服务汇总窗口，或调用 `/api/monitoring/probe-intervals` 保存主动探测间隔。沿用分步提交，后一项失败时前一项已生效，未保存的间隔留在草稿中。刷新组合只修改页面读取频率。存储中没有组合名，重启沿用已保存值。
- 日常运行的新装默认值为 10 秒采集、60 秒历史和流量汇总、60 秒主动探测、300 秒延迟历史，页面状态、实时指标和历史图分别每 5、5、15 秒刷新。[历史间隔](../backend/internal/gateway/history_intervals.go)优先采用显式项。服务器指标和连接无独立值时使用全局写入间隔，服务器指标下限为 10 秒。三服务流量与连接缺省 60 秒，延迟缺省 300 秒。延迟按节点和探测类型在达到间隔后的下一次结果建点。曲线查询可能因时间跨度或点数预算进一步合并。
- **Xray 与 WARP 真连接检测（v0.9.293）。** [探测程序](../backend/internal/gateway/probe.go)通过 Xray 节点本地 HTTP 代理入口，或通过 WARP 隔离命名空间和[专用拨号器](../backend/internal/gateway/resolver_linux.go)访问目标。每轮新建客户端，最多 3 次 GET，相隔 100 ms，轮内可复用连接。2xx 成功，实时代表值取成功最小值。[历史写入](../backend/internal/gateway/history_intervals.go)保存建点轮代表值和[累计统计](../backend/internal/gateway/latency_rollup.go)，[趋势](../backend/internal/gateway/recent_latency.go)按成功请求数加权。仅有代表值的旧记录无法还原每次耗时。Xray 的 ICMP 是另一路探测。
- **真连接策略（v0.9.298）。** [监控项开关](../frontend/src/monitor_items.tsx)和[检测卡](../frontend/src/monitoring_settings.tsx)共享[检测配置](../frontend/src/probe_interval_settings.tsx)，服务设置复用同一接口 GET/POST /api/monitoring/probe-intervals?module=xray 或 warp。probe_enabled 是本项启停偏好，preferred_mode 为 full 或 health；旧 mode 兼容 off、full、health。enabled 还要求 module_enabled。监控入口分别保存开关和参数，服务入口一起保存；Xray/WARP 普通 items 写入不再携带 latency。changes、expected 仅提交变动字段，[保存](../backend/internal/gateway/true_probe.go)在写锁下检查冲突。历史间隔通过 data-policy 独立保存，用 expected_storage_interval 校验旧值；分步提交不是跨文件事务。
- Xray 使用 config.json 的 latency_enabled、latency_health_only 和 interval，旧零秒视为暂停，明确开启且未另设间隔时恢复 60 秒。WARP 使用 monitoring-items.json 的 warp.latency 和 _warp_probe.health_only，沿用原迁移逻辑。状态快照不携带私有探测参数。WireGuard 的 latency 仍为显示项，ICMP 策略独立。
- **Xray 与 WARP 首访和连接复用（v0.9.294）。** [探测](../backend/internal/gateway/probe.go)使用原有每轮最多 3 次 GET。第一笔即首访，后续每个请求在 httptrace.GotConn 均确认复用时才计为复用；重试、重定向混入新连接或无证据时不计入复用。位掩码随 WARP 子进程结果传回。这里观察的是检测客户端到目标的 HTTP 连接，不代表上游隧道重新握手或浏览器整页加载。
- [分项聚合](../backend/internal/gateway/latency_phases.go)按节点、建点时间、类型保存计数、总耗时、最小、最大及末值；每个 HTTP 窗口两行，同事务更新，随原样本删除或替换失效。旧窗口无分项则另起点；历史 API 在同一快照和粒度附加 first/reuse，兼容原有 latency。旧记录不能还原分项，混合桶仅对有分项记录的部分计算两类耗时。最近记录使用各窗口最新一轮首访，旧点沿用建点代表值。原健康判断、优选与评分不变。
- **Xray HTTP 时间轴（v0.9.296）**：[detectBatch](../backend/internal/gateway/probe.go) 在并发队列前取批次起点 → [storeMeasurementAt](../backend/internal/gateway/history_intervals.go) 按起点除以历史间隔向下取整判定窗口，samples.t 保留该窗口首次批次的真实起点，latency_stats.last 保存末轮完成时间。旧窗口继续按原 t 读取，不改表、不回填。WARP 和 ICMP 沿用原记录策略。
- [历史接口](../backend/internal/gateway/recent_latency.go) 在 module=xray 的 HTTP 查询中将展示桶宽向上取整为历史间隔的倍数，整 900 秒倍数可使用预聚合，其他粒度按原始窗口读取；first/reuse 与总量共用边界，last_probe_at 来自末窗口的 last。[节点图](../frontend/src/node_latency_chart.tsx) 最多绘制五条，空位仅用于断线和悬浮定位，统计只使用返回的实际记录。
- [曲线与标题](../frontend/src/latency_phases.tsx)以复用为主，Xray 分节点统计，WARP 合并操作栏和隧道趋势。复用均值按成功次数加权，复用 P95 为至少 5 个有效展示桶均值按升序第 ceil(0.95×桶数) 个，不是单请求分位数。成功率分母为含分项的桶内已计数的实际请求，包含重连。[最近检测](../backend/internal/gateway/recent_latency.go)在同一查询取复用均值和窗口内成功及尝试数，区分部分失败、全部失败和未测。
- **延迟图展示（v0.9.297）**：[节点图](../frontend/src/node_latency_chart.tsx)用同一坐标轴定位高亮点与提示框，缺测时只按时间线定位。[WARP 趋势](../frontend/src/views.tsx)默认从同一份历史响应绘制复用和首访两条线，只有旧记录时显示旧口径。曲线切换不改变探测、写入、查询粒度或统计口径。
- **WireGuard ICMP（v0.9.304）**：[调度](../backend/internal/gateway/wgmonitor.go) → 运行接口清单 → 按接口读取 Peer 配置与目标归属 → 校验实时路径并探测 → icmp_samples / latency_stats。停用目标和不在清单的接口不采集；失败后复核接口仍在，落库前复核策略。无握手不是过滤条件。独立 Peer 状态探测与路由控制不使用此开关。
- [监控目标](../frontend/src/wireguard_latency.ts)用接口、Peer 和目标地址匹配当前策略；[History](../frontend/src/views.tsx)将所选时段内有记录的非当前目标作为历史目标，最近检测只读取当前目标对应的最新记录，纯历史视图停止 recent=1 轮询。数据库格式与保留规则不变。
- **服务监控导航（v0.9.299）**：[视图定义](../frontend/src/monitor_labels.ts)按 latency、traffic、connections 排列，供监控开关和 [MonitoringHub](../frontend/src/hubs.tsx) 共用。Xray/WARP 标为真连接延迟，WireGuard 标为 ICMP延迟。首次访问及原视图不可用时按上述顺序打开第一项可用视图；已有可用的 foxray.monitor.view 偏好继续生效。connection_details 仅用于明细开关。

```mermaid
flowchart LR
    Gate[模块总开关与延迟开关] -->|均开启| W[Xray 或 WARP 周期检测]
    W --> Auto[按已有策略自动选路或优选]
    Manual[手动检测] --> Task[任务与端点记录]
    Manual --> Check{监控代次有效}
    W --> Check
    Check -->|是| Health[更新健康缓存]
    Health -->|偏好为完整监控| Raw[原始窗口和累计统计]
    Raw --> Phases[同一事务写入 latency_phases]
    Phases --> Chart[分节点复用趋势与稳定性统计]
```

- [日志已读状态](../backend/internal/gateway/log_read.go)使用 `operation-history.sqlite3` 中的 `log_read_cutoffs` 和 `log_read_entries`，在同一安装的管理用户之间共享。操作日志自动已读。v0.9.311 起任务写入审计后同时发布终态和 log_id。/api/tasks 批量按主键查询，/api/tasks/history 每页 50 条随查询返回 read。任务确认与操作日志自动已读分开；[前端](../frontend/src/read_state.tsx)根据服务端确认而非请求 ui_action 更新阅读状态。无日志的本地通知仍在浏览器确认。
- [保存策略](../backend/internal/gateway/xray_settings.go)在 Xray 已启用且实际接管时，把仅代理 DNS 或私有上游列表的调整交由 DNS 策略同步，保留提交失败回退和缓存失效；不跳过直接上游、核心路由或 WARP 接管策略的必要更新。[应用代理](../backend/internal/gateway/proxy.go)成功后仅原出口与目标不同时更新 lastSwitch 并写 switch.result。proxy.updated 记录是否换出口、原因、配置字段名与应用耗时。查询时把旧版已知同出口成功行映射到自动已读的 proxy.reapplied，未改原始行或旧版保留策略。
- DNS 观测和代理拓扑使用有界内存窗口。v0.9.314 的 [实时分流页](../frontend/src/proxy_live.tsx) 按各自配置的间隔刷新拓扑和记录，不再保存暂停快照。切换页签后隐藏页停止轮询，采集继续；关闭对应采集开关后清空窗口。核心出站选择、隧道实测流量和业务访问成功分别判定。
- [隧道计数与方向](../backend/internal/gateway/connections_business.go)保留原有双向字节计数。附加的被动集合仅匹配 ct direction original，按设备、地址族、协议和原方向端点记录 60 秒，每集合上限 4096。WireGuard 看 prerouting 入接口、postrouting 出接口及 forward 转发。WARP 在独立命名空间区分 output 本地和 forward 转发。附加规则安装失败保留原统计。仅方向集合中的记录不能单独生成业务流。
- [隧道归因](../backend/internal/gateway/tunnel_observations.go)区分接口方向与实际出站。WireGuard 仅有入站证据时只标入口，回包不能证明出口。WARP 排除已识别的 DNS 上游，核对探测、本地发包、主机接管、Xray 套接字和转发链。仅匹配隧道地址不认定为本地进程。列表和详情提供 flow_class，支持按流量类型排序、筛选。
- v0.9.282 增加 WireGuard 的 input 被动集合。原始方向报文的 DNAT 状态位为零、目标地址精确匹配网关接口地址且无转发或出站冲突时，标记为「访问本机」。复用同轮 WARP 采集的主机地址。没有 WARP 采集时，仅在出现 input 候选时批量读取一次主机地址。地址读取失败时保留已有方向证据。此分类不代表应用成功应答。
- v0.9.283 中，Xray 阻断与 WireGuard 访问本机共用传输出口「无」。代理拓扑按出口聚合，路径筛选返回两类连接，实际出站和流量类型可进一步区分。证据不足的出口仍为「未确认」。
- [实时窗口](../backend/internal/gateway/proxy_observations.go)按连接键及可用的 conntrack ID 区分连接，首次关联优先使用已知首次时间，缺失时取首轮最后报文时间。后续证据可原位补齐保留行，保持原标识和时间。唯一核心事件与隧道关联后合并重复观测，多个候选保留待确认。回调关联窗口为 15 秒。缺失跟踪 ID 时无法排除同一元组快速复用。
- [顶栏用户菜单](../frontend/src/management_security.tsx)读取管理会话已有用户名，复用[操作菜单](../frontend/src/action_menu.tsx)与页面导航。外部主页和反馈链接固定指向公开项目，不携带会话或配置。关闭认证时隐藏菜单。

### v1.0.5 实时拓扑归因

#### 规则显示名（v1.0.5）

- 规则编辑器由 `rule_names.ts` 统一处理显示名。Go 端 `routingRuleName` 同样按规则分层和默认原名识别历史订阅名称，优先保留用户命名。Xray 仍先核验已应用的有序规则与事件版本；WARP 使用同代策略快照。WARP 自动生成的私有域名与 VPN 排除行在计算内核策略版本后补充显示名。无需改写持久化规则、核心标签或命中顺序。
- DNS 的管理进程与独立工作进程从事件时规则生成名称，列表与详情的 `rule_named` 标识可直接显示的名称，避免把自定义名中的「第 N 条」当作旧顺序字段清除。WARP 本地域名解析仅在私有域名列表启用且命中时标 P2。业务模拟保留原始 `rule` 标签，用 `rule_label` 显示草稿名称；派生 QUIC 复用父规则名，动作单独说明。

#### 窗口与事件证据

- 代理查询支持 scope=business（默认）、system 和 all。先选范围，再按搜索、列条件、节点过滤，聚合路径与质量后分页。范围是视图缓存键的一部分。访问本机归入系统，局域网转发保留在业务；规则/域名另排除局域网转发。入口按业务记录，出口按排除阻断后的业务记录，仅实际观察计入分子。无样本展示“—”。连接统计与历史库不受此视图切换影响。
- WireGuard IPv4 TCP/UDP：经原方向 FORWARD 的元组，在 POSTROUTING 排除 DNAT，追加实际 oifname 至独立 60 秒、4096 项动态集合。只补充已有字节记录；启用失败不改变字节计数。唯一出接口匹配网关 LAN 接口、目的属于配置网段和该接口当前前缀且无冲突，才确认局域网直连。用唯一 conntrack 反向元组恢复 SNAT。旧计数器没有 60 秒内活动时不在重启后重放。
- 隔离 WARP 检测在 HTTP 取连接和解析器实际拨号时记录套接字、协议、时间和用途，不记录请求内容。最多 16 个套接字/次，父进程短时保存至多 256 个键。匹配后区分延迟检测、速度检测和域名解析；无检测凭据的空间本地 UDP 123 仅推断时间同步，其余为后台通信。地址证据不能确定发起进程。
- 核心与 WARP 双向到达均要求 Xray 套接字证据和 15 秒内协议、目标唯一。只在唯一时合并，保留来源、转换后地址和事件时域名/规则证据。不按目标 IP 或计数强配。出口以接口聚合，实测与配置绑定分别计数。仅本地路由套接字 /status 提供脱敏分类、质量及合并计数。

- 代理窗口先判断范围、路径和快捷筛选，按需构造列值及五阶段路径；按相邻节点和实测/推演聚合边。过滤结果少于原窗四分之一时缩小缓存切片。代理和 DNS 响应增加 `matched_latest`（秒，空结果为 0），表示全量筛选后、分页前的最新时间。`updated` 表示本次查询时间；代理 `latest` 保持原窗口口径，仍用于采集状态，不能用它表示筛选结果的新鲜度。
- 核心规则快照核实派生标识、UDP 和 QUIC 条件、阻断出站与相邻代理父规则后设置 `quic_block`。快照原名与标识不变。`proxyDecision` 与分流模拟共用 `quicBlockLabel`，只对派生阻断在决策名末尾加「（QUIC）」。拓扑节点的 `action` 保留实际动作，`note` 提供说明；列表和模拟使用 `rule_note`，详情取快照解释。节点筛选仍按版本、规则 ID 与名称摘要区分，不按显示文本合并。
- Xray 的路由事件由核心回调写入；WireGuard、WARP 随连接监控采样。代理页首个自动刷新在隧道采集可用且采集间隔为刷新间隔整数倍时，按同一响应的服务器时间差尽量对齐采样完成后约 300 ms，此后保持配置间隔。隐藏时停止自动查询，重新可见时立即读取。位置与连线不变时复用几何数据，尺寸变化仍重新测量。

#### v1.0.4 系统服务与统一详情

- `connections.go` → `confirmWireGuardInputs` → `classifyWireGuard`：复用当批主机接口地址快照；无 WARP 上下文时，仅需核对本机目标或定向广播时按批读取。限 WireGuard 原方向 UDP 入站。按入口接口和 IPv4 前缀（/1～/30）核对网段广播及源地址，或匹配受限广播 UDP 137/138；mDNS、LLMNR、SSDP 使用指定组播地址和端口。排除已知转发、方向冲突、地址转换冲突与实测出口。优先匹配本机单播；发现流量仅在有未经过 DNAT 的 INPUT 证据时标「无」出口。后续更强的转发证据可更新原事件，保留时间和 ID。
- `systemFlow` → `proxyDomainState` → 质量与拓扑：系统流量「系统服务」以具体服务名分组，支持 `domain_state=service`；排除业务指标。不采集载荷，不推断应用进程，不影响转发、监听、连接计量和历史库。
- DNS 与代理各自按记录 ID 获取一次详情，`ObservationDetails` 复用事件时快照、说明及可复制字段。行菜单只有一个查看入口，规则名直接定位「分流依据」。展开域名识别依据和规则条件不追加请求，不使用现行策略补算历史。无需业务规则时说明识别依据。

#### v1.0.5 · WARP 关联补丁

- 入口规则仍以受管 Webhook 的策略指纹、规则 ID 和事件时快照为准。可选的 `--warp-session` 为已启用单进程 THP 优化的标准单元增加独立 log 覆盖及匿名管道，保留原核心和 engine.json。管道读端由核心保留，管理进程按 PID、可执行文件、启动参数及管道 inode 校验并重连；只解析 tun、dispatcher、freedom 三类会话信息。不写原始日志、历史库或调试接口。核心仍有 info 格式化开销；管理停止时仅能缓存有限的管道数据，异步队列满可丢事件。
- [warp_session.go](../backend/internal/gateway/warp_session.go) 在内存按核心会话 ID 核对入口、目标、协议、规则标识和拨号端点。最多 8192 个会话，约 45 秒过期，关闭代理拓扑清空。沿用现有采集周期，入口回调时间误差最多 2 秒；端口冲突、日志不完整或格式不匹配均不据此确认。仅当有匹配的 WARP 观测时标记实测；拨号记录本身不证明流经隧道或业务成功。
- [warp_projection.go](../backend/internal/gateway/warp_projection.go) 在筛选前对窗口副本做关联，保留核心行、原始来源和详情 ID。先用会话还原的五元组，再用唯一的 Xray 套接字候选；无套接字时只接受非独立接管模式下从 WARP 主机接口地址转发的观测。排除已识别的检测、DNS、本地与独立接管记录。剩余候选同协议、目标和 15 秒窗口内策略及规则快照一致且两侧数量相等时按组折叠。数量不等不折叠，冲突不按先后配对。按组不计入逐连接归属确认。原始窗口按采集条目执行容量和过期控制；列表、详情、拓扑和质量统计使用同一去重口径，计费与流量计数不变。

### v1.0.5 监控数据流

```mermaid
flowchart LR
  A[nft 业务计数与 conntrack] --> B[按本次连接绑定证据]
  A --> M[原方向观测与隧道归因]
  WG[WireGuard INPUT 与主机地址核对] --> U[确认访问本机] --> M
  W[WireGuard 原方向转发与实际出口] --> L[LAN 前缀和 SNAT 证据]
  L --> M
  P --> M
  M --> N[代理实时拓扑内存窗口]
  O[Xray 路由回调] --> N
  X[可选 Xray 会话匿名管道] --> J[受限内存中的入口和拨号元组] --> N
  N --> H[按五元组或同规则分组去重] --> Q[业务 / 系统 / 全部与筛选]
  Q --> R[路径聚合、证据质量、最新匹配时间和记录分页]
  R --> S[单行摘要与悬浮统计]
  R --> T[按可见节点与连线更新几何]
  Q --> V[系统范围包含访问本机]
  C[核心回调与已有访问日志] --> B
  B --> D[同轮合计]
  D --> E[(business_peaks)]
  D --> F[(business_quality)]
  P[WARP 检测套接字] --> G[连接明细与实时快照]
  B --> G
  G --> H[明细分页与汇总]
  E --> I[活动连接折线图]
  F --> I
  J[出口或接口计数器] --> K[(traffic_samples)]
  K --> L[流量均速与采样峰值]
```

- [连接生命周期](../backend/internal/gateway/connection_lifecycle.go)通过系统 conntrack 命令读取内核连接跟踪项。缺少命令时主机连接采集会失败，见双环境复核（历史文件 `DEPLOYMENT_v0.9.278.md`）。按主机命名空间中的原方向五元组、区域和内核 ID 关联 Xray 业务连接。连续观测且策略版本一致时沿用有效出站，生命周期缓存最多 16384 项。关闭、失去连续观测、ID 缺失或冲突时停止继承。首次观测时间与真实建立时间可能不同，秒级事件无法消除所有快速复用歧义。
- [调度与检测标记](../backend/internal/gateway/monitor_probes.go)按计划时间推进周期。WARP 隔离探测程序通过 HTTP 连接跟踪返回实际套接字端点与时间，管理端取走临时字段，至多保留 256 个候选，匹配期限为结束后 65 秒。仅给完整元组和报文时间匹配的 WARP TCP 行附加 system_probe。连接明细请求 exclude_probes=1 在分页和求和前排除匹配记录。接口总量、流量趋势、活动连接统计均保留原始范围。Xray 独立探测入口及 WireGuard ICMP 不按目标地址推定为隧道业务检测。
- [连接汇总](../backend/internal/gateway/connections_peaks.go)保留旧表结构，在同一事务中写 business_quality。均值按已观测轮次对应的采样周期加权，另存末次值、峰值时间和采样权重。模块总计另含出口待确认轮数和峰值、集合受限轮数及采集失败轮数。失败轮不作为零，正常空轮保留 0。旧版或混合数据无法复算时仅显示可用指标。清理关联扩展表，单独过期无有效采样的失败记录。
- [流量](../backend/internal/gateway/traffic.go)按实际间隔算速率，重置时保留累计增量，rate_valid 为假，实时末点速率为空。历史以最后有效观测时刻落点。均速由各目标字节和有效秒数计算，合计峰值视图沿用单目标最高值。不同出口及隧道之间可能重复承载业务，不能相加计算整机流量。

- [监控卡片操作](../frontend/src/monitor_actions.tsx)透过共享 [ActionMenu](../frontend/src/action_menu.tsx) 显示单选、多选和同一弹层内的二级菜单。自定义时间与窗口编辑复用弹窗。HostStatus 提供服务器时间范围、刷新、CSV 和布局。从 v0.9.287 起，Xray、WARP 和 WireGuard 的流量、延迟与活动连接改为固定单列，直接渲染趋势和对应明细，停止为分区轮询及提交 /api/monitoring/presentation。[展示策略](../backend/internal/gateway/presentation_policy.go)忽略旧分区偏好，并拒绝写入相应的 `monitor_{模块}_{视图}_layout` 和 `_sections` 字段。三个视图共用 [MonitorSearchRow](../frontend/src/list_controls.tsx)，连接排序沿用明细表的历史查询和实时本地排序。PageHeader 复用 SettingInfo 展示覆盖统计与连接说明，图表的指标和统计方式保留在菜单内。服务器和服务连接历史由 [HostChart](../frontend/src/host.tsx) 用直线连接有效样本，空值断开。采集、聚合和历史查询口径沿用 v0.9.278。

## 分流模拟

控制台通过 POST /api/rulesets/simulate 提交目标和白名单中的规则草稿字段。[模拟入口](../backend/internal/gateway/routing_simulation.go)复用规则引用还原、Geo 展开、智能 DNS 决策、核心 TUN 规则与 WARP 地址集匹配。只读取本地规则和已生效的节点端口。相同条件与本次目标命中冲突用于提醒，不能穷举正则交集。结果只描述给定条件，不写入观测和配置。实际出口需以核心回调或隧道证据核实。

## 精确域名改写（v1.0.6）

[管理表格](../frontend/src/dns_rewrites.tsx)与分流配置共用草稿。保存时由 [配置校验](../backend/internal/gateway/dns_rewrite.go)规范化 `dns_rewrites`。旧配置缺少该字段时使用空列表。最多 4096 条，每条含 `domain`、`enabled`、`ipv4`、`ipv6` 和不超过 200 字的 `remark`。按小写 ASCII 域名去除末尾根点后判重，停用项也参与校验，每个地址族最多一个地址，至少填写一个。首版不处理通配符或 CNAME。

```mermaid
flowchart TD
  Q[进入 FoXray 解析器] --> G{通过入口及策略检查}
  G -->|否| E[按原有条件拒绝或报错]
  G -->|是| R{启用的精确域名命中}
  R -->|否| U[域名指定上游及原有 DNS 分流]
  R -->|是| T{查询类型有对应地址}
  T -->|否| N[NOERROR 空应答]
  T -->|是| W{WARP 公网 IPv4}
  W -->|否| A[本地记录 TTL 60 秒]
  W -->|是| S{活动策略地址集同步}
  S -->|成功| A
  S -->|失败| F[SERVFAIL]
```

- [策略编译](../backend/internal/gateway/dns_runtime_policy.go)只向工作进程投影启用的域名和地址。改写参与策略摘要及 DNS 观测版本，备注不下发。内置解析器和独立进程均在配置编译阶段建立索引。仅调整改写时，[保存逻辑](../backend/internal/gateway/xray_settings.go)沿用 [DNS 策略准备与提交](../backend/internal/gateway/dns_manager.go)，不重载 Xray。同步失败时恢复管理配置并标记 DNS 待重试。工作进程重启读取已提交的策略。
- 对进入相应解析器的 IN 查询，1053、1054、1055、1056、1057 共用精确匹配逻辑。子域名与停用项沿用原策略。命中后缺失的地址族及 HTTPS、SVCB 等类型均不向上游转发。WARP 公网 IPv4 沿用同代策略校验，私网地址不加入公网地址集。DNS 改写不改变业务分流的匹配顺序。
- [只读检查](../backend/internal/gateway/dns_rewrite_conflicts.go)由 `POST /api/network/dns/rewrite-check` 接收 `domains`，仅返回请求名称的潜在来源标签和 `incomplete`。检查普通 hosts 文件、受支持的 dnsmasq 配置及片段，指定上游重叠按页面草稿计算。未展开的配置或读取限制会提示检查不完整。保存只管理 FoXray 规则，不改写其他来源。
- [分流模拟](../backend/internal/gateway/routing_simulation.go)只推演草稿。[DNS 诊断](../backend/internal/gateway/dns_diagnostic_path.go)以本次解析器的改写阶段为证据，区分正常应答、空应答与 WARP 同步失败。查询记录用 `rewrite` 标记，保留命中时的规则快照，不虚构上游或接口。现有诊断验证 A 记录，IPv6 可通过实际 AAAA 查询及记录核对。

## DNS 入口的验收边界

[局域网 DNS 接管](../backend/internal/gateway/lan_dns.go)受接口和来源范围限制。VPN 客户端访问网关局域网地址时可能首先进入 dnsmasq。跨接口 TCP 接收依赖实际监听范围，按入口分别检查 TCP、UDP，详见Git 历史 a98311d:docs/DEPLOYMENT_v0.9.276.md。

## 维护

每次深度检查先读本文和检查记录，对照当前工作副本与对应环境。新增结论附代码入口、证据、适用版本和验证边界。架构变化在同一改动中更新本文、受影响图表和版本手册，再追加检查记录。历史证据保留原时间与版本。

## v0.9.276 诊断联动
代理页持有草稿，分流模拟通过 React 回调传递查询参数。诊断入口不提交草稿或自动发包。网关测试沿用诊断 API。客户端选择下载探针（历史文件 `dns_probe_v0.9.289.py`），从终端向指定服务器发出 UDP/TCP A 查询。[报告导入](../frontend/src/dns_client_probe.tsx)只在浏览器校验格式、域名与地址。网关不保存或认证此报告。

## v0.9.277 弹窗组件

管理端通过 [Modal 和 Confirm](../frontend/src/ui.tsx) 共用原生对话框。标题、说明、内容和底部操作的布局由 [modal.css](../frontend/src/modal.css) 统一管理。常显说明由 intro 或 ModalNote 渲染。应用内离开草稿及日志批量标读由 Confirm 处理，刷新与关闭页面保留浏览器的 beforeunload 确认。

## v0.9.288 启动恢复与防火墙端口列表

- 安装、升级及核心接管生命周期安装共用 SetupCaptureTUN，在 foxray.service.d/foxray-capture-order.conf 声明 After=foxray-engine.service。仅排序，不引入 Wants/Requires。环境 1 同时开机时：WARP 隔离网络 → warp-svc → Xray 核心及 TUN 后置处理 → 管理服务，独立 DNS 也在管理服务之前。客户端开机自启由各机单独控制，隧道连接结果需另验。
- New → verifiedControlRecord → adoptControl：核验配置及核心文件摘要、已应用标志、选择出口、进程可执行文件与配置路径、TUN 和接管范围。只在持久快照有效且初次恢复报错、无维护事务时登记重试，分别等待 2、4、8、16、30 秒（最多五次，另计检查耗时）。用变更互斥锁防止并发切换，按启动时的快照指纹重新校验，成功后通知 DNS、更新控制记录。常规轮询只确认已经恢复的同 PID 状态，不下发规则。
- [规则归一化](../backend/internal/gateway/firewall.go)将端口和范围排序、去重，重叠或紧邻部分取并集，最多输入 16 段。一个管理 ID 和 port 字符串对应一份变更与回退计划；firewalld 和 iptables 按端口段和协议展开，域间策略生成排序后的富规则，nftables 使用端口集合。运行时与永久清单分别核对所有子项并显示部分缺失。诊断按实际命中的连续段比较，转发不支持逐项目标列表。

### 环境 1 的冷启动依赖（2026-12-18，v0.9.288）

以下为环境 1 的持久配置（历史文件 `DEPLOYMENT_v0.9.288.md`），不随 v0.9.288 安装包分发。图中实线为启动顺序，虚线为运行所需条件。

```mermaid
flowchart LR
    N[NetworkManager-wait-online] --> O[network-online.target]
    O --> D[foxray-dns.service] --> M[foxray.service]
    E[foxray-engine.service] --> M
    A[LAN IPv4 地址及默认路由] -.-> D
    S[SELinux 目录权限] -.-> T[systemd-tmpfiles-setup]
    T --> R["/run/foxray-wireguard"]
    R -.-> G[wg-quick PostUp]
```

- [受管 DNS 单元](../backend/internal/gateway/dns_manager.go)原本只排在 network.target 之后。环境 1 用独立 drop-in 等待 network-online.target，保留受管单元的精确文本校验。[拓扑探测](../backend/internal/gateway/topology.go)在各进程内只执行一次；未指定 LAN 时依赖默认出口和接口 IPv4 地址。[来源校验](../backend/internal/gateway/lan_dns.go)始终允许回环，其他来源须属于识别到的网段。网络目标达到、进程运行和回环应答均不能替代 LAN 客户端 UDP/TCP 验收。
- /run 在开机时重建。环境 1 由 tmpfiles 在 SELinux Enforcing 下创建专用目录，供 [WireGuardNetwork](../backend/internal/gateway/wgnetwork.go) 保存每接口的锁与回退状态。目录就绪、接口启动、客户端握手及 VPN 内 DNS 分别验收。

### v0.9.289 受管 DNS 与管理服务联动

启动顺序为 network-online.target → foxray-dns.service → foxray.service。由[受管片段](../backend/internal/gateway/dns_lifecycle.go)同时声明 Wants 和 After，主单元保持 v1。管理单独停止或重启时解析进程继续按现有策略服务；DNS 进程异常退出由其 Restart 策略恢复。独立标记存在时，管理入口先完成同版 IPC 握手、策略与监听确认、观测开关同步，再提供 HTTP。未启用独立 DNS 的旧实例保留嵌入路径。dnsmasq 是另一个本机入口，不加入管理进程的重启事务。

- 安装器和脚本升级走 DNSWorkerUnit；现有网页升级调用候选程序的 SetupCaptureTUN，在共用管理服务排序阶段仅为已启用独立 DNS 的实例补齐依赖。安装和移除前逐一检查受管文件，保留其他片段。部署自检从 systemd 读取生效的 Wants 和 After。
- 新装时，独立 DNS 可能先载入已保存的策略。安装器同时检查本机管理健康接口、两端版本与独立 DNS 的 systemd MainPID，全部通过后才配置 dnsmasq。
- [拓扑发现](../backend/internal/gateway/topology.go)仅长期缓存完整的接口与 LAN 结果，失败或缺少地址时按需重试，最快每秒一次。未发现 LAN 时继续仅放行回环。已有有效快照不会因断网自动切换网段。
- 独立 DNS 每次回复控制状态时核对 LAN 监听所需的接口地址与实际准入规则。管理端沿用三秒轮询，GET /api/health 只读内存；控制中断、状态超过 12 秒、已确认的 PID、策略或必要监听与实况不符、LAN 未就绪时返回 503。不暴露地址或策略摘要。部署命令另做[局域网入口自检](../backend/internal/gateway/dns_readiness.go)，与普通域名解析和真实客户端验收分开。

## v0.9.292 管理进程内存与端点选择

管理进程 Linux 启动时关闭本进程透明大页，未显式设置 GOMEMLIMIT 时使用 192 MiB Go 运行时软目标；不是进程 RSS 上限。每秒仍检查接管，/api/state 的完整快照改为请求触发、锁内二次检查，1 秒内共享结果，保留事件强制刷新。独立 DNS 和 Xray 不经过这段管理初始化。WARP 单独选择 启动片段（历史文件 `warp_memory_v0.9.292_README.md`），不改系统 THP。

~~~mermaid
flowchart LR
  U0[智能或自定义优选] --> P[按协议候选池]
  T[自动计划] --> P
  T --> R[复测]
  UI1[本页或跨页选择] -->|校验候选身份| R
  UI1 -->|确认无数据端点| P1{核对检测时间和保护条件}
  P1 -->|全部通过| P2[仅移除当前候选列表项]
  Y[本机成功入口与订阅缓存] --> U1[智能 UDP 限额去重与端口探索]
  L --> U1
  U1 --> U2[轮换与上联路由检查]
  U2 --> U3[分端口快速握手与慢速补测]
  U3 --> U4[(30 天覆盖记录)]
  U4 --> U2
  U3 -->|快筛连续 4 次未响应| U6{两轮直连均失败}
  S -->|连续 3 个未通过| U6
  U6 -->|否| U7[继续当前阶段]
  U6 -->|是| U8{本轮对照端点再次握手成功}
  U8 -->|是| U7
  U8 -->|失败或无可用对照| B
  U3 -->|最多 24 个完整验证| D
  P -->|自定义或其他协议| D[专用账号按可用地址族直连]
  R --> D
  D --> S[独立 WarpScout]
  S --> H[首访、复用延迟与抖动、HTTPS 成功率及限额测速]
  H --> Q[(warp_quality)]
  H --> U5[独立隧道出口数据中心与任务通过率]
  Q --> L[历史成功端点与失败退避]
  L -->|内置范围内优先重测| P
  L -->|自动复测避开冷却| R
  Q -->|仅当前探测口径计分| V[历史与候选排名]
  F[(本机官方验证记录)] --> V
  V -->|智能优选前 3 个合格候选或指定 1 个| W1[一次性分时复测]
  W1 -->|至少隔 300 秒，最多补 2 轮，不下载测速| R
  W1 -->|完成或取消| W2[结束任务，不切换]
  V -->|连续三轮通过且间隔至少五分钟| C[同协议比较与确认]
  C --> G{端点和协议冷却检查}
  M[手动指定目标] --> G
  G -->|通过| Z1{独立建隧、丢包及三次请求复检}
  Z1 -->|通过| O[官方客户端切换、确认或回退]
  Z1 -->|失败| B
  G -->|暂停| B[保留原隧道]
  O --> F
  N[当前隧道检测] --> K{客户端报告端口}
  K -->|已知| A[端点指标]
  K -->|未知| I[按协议和 IP 保存，不参与排名]
  K -->|仅 IPv4| E[官方进程套接字与双向连接匹配]
  E -->|唯一远端端口| U[隧道管理与首页显示 IP 和端口]
  K -->|已报告| U
  E -->|唯一端口且设置可恢复| B1[手动确认的对比基线]
  B1 -->|测量后及切换前复核| C
~~~

[发现](../backend/internal/gateway/warp_discovery.go) 与 [复测](../backend/internal/gateway/warp.go) 串行使用独立账户，0.19.0 解析 JSON，0.16.1 保留文本兼容。 [评价](../backend/internal/gateway/warp_quality.go) 按协议、端点和秒保存至 latency-history.sqlite3，30 天，约 5 万条；同一秒的边界批次一并保留。整轮无 3/3 成功样本时不写质量历史。GET /api/warp/quality 按端点返回小时桶；原 /api/warp/scout 返回 recent 排名。首访单列，复用请求取中位数；P95 是复用请求的小样本尾延迟。无测速时不写虚构带宽；当有可推荐候选具备带宽时使用统一权重，未测项不得分。所有可推荐候选都没有带宽时，均衡与稳定策略不比较带宽。周期自动切换计划在手动模式、断联、维护、关闭真连接检测时暂停。v0.9.295 以 WARP 检测模式和模块监控共同控制自动调度；关闭不阻止用户手动检测或必要的官方端点回退。官方客户端的 [验证与回退](../backend/internal/gateway/warp_verify_best.go) 使用相对改善百分比，均衡和速度模式下基线带宽有效时要求候选有可比测速。重连留存与端点评分分开验证。

### 2026-12-24 · v0.9.313 表格批量选择

[useRowSelection 和 TableSelectionHeading](../frontend/src/table_selection.tsx)共用一份勾选键集合。业务页传入筛选、排序后的行和选择键，[Table](../frontend/src/ui.tsx)提供与渲染一致的当前页切片。单击替换为本页的可选项，双击按筛选结果建立快照；翻页只保留跨页选择。刷新只剔除失效键，查询条件、排序及页大小变化清空选择。折叠规则从可见行展开到底层规则后再计数；WARP 以协议及端点作键。选中状态只存在前端，不发探测、清理或配置请求。

### 2026-12-24 · v0.9.312 候选表选择、复测与清理

[候选表](../frontend/src/warp.tsx)与公共 Table 共用分页结果。跨页全选用筛选后协议和端点键的快照，刷新不追加新地址。POST /api/warp/scout 的 scan 在 selected_only=true 时只接受列表中已有的最多 100 个候选，持探测锁核对后串行复测；超过 10 个且含下载需确认。每 10 个及末批分协议保存质量历史，保留整批失败保护。原普通 scan 仍限 10 个。

[候选管理](../backend/internal/gateway/warp_selection.go)向 GET 视图添加 prunable；官方失败记录不再单独阻止清理。prune 要求 confirmed、协议、端点与 tested_at，和优选、连接操作、独立检测互斥。重新读取客户端状态并用持久化快照副本核验；未检测、有握手或可用数值、当前或配置地址、近期成功、成功官方验证或保护中的记录不清理；仅有官方失败记录且没有其他有效证据的端点仍可清理。任何目标不符整批拒绝。仅原子更新 warp-scout-results.json 的 collections 和对应 items，不改 previous、官方连接记录、配置或 SQLite 历史。

### 2026-12-23 · v0.9.308 手动比较和补测排期

- [请求入口](../backend/internal/gateway/warp.go)以智能发现参数及当前监控上下文判断是否提交一次性任务，不依赖页面传 complete_rounds。关闭监控或自定义优选仍只检测一轮。GET 的 scheduled_round_at 只在等待期按协议、地址及两项采样时间匹配，返回本批实际排期；next_round_at 只表示最早可复测时间。排期在任务锁内读写，不写数据库，重启后不追补。
- [手动比较](../backend/internal/gateway/warp_metrics.go)优先用客户端可确认的端点。无固定端点且客户端仅报告 IP 时，已连接、协议与恢复设置明确、进程套接字及双向连接仅匹配一个端口，才允许手动将观测值作为基线。标出候选池中已有的当前行并排除补测，不创建候选；维持按协议和 IP 记账。周期自动切换仍要求原有基线。
- [正式验证](../backend/internal/gateway/warp_verify_best.go)需用户确认。测量后、切换前及轮次间恢复后复核设置、协议和端点，基线变化或缺失即停止比较。[恢复](../backend/internal/gateway/warp_restore.go)保留自动选择，确认配置和连接，不把观测值写成固定端点；观测端口冲突时拒绝只按 IP 确认目标。

### 2026-12-23 · v0.9.307 一次性自动补测

- [隧道管理](../frontend/src/warp.tsx)调用 POST /api/warp/scout。智能发现显式传 `complete_rounds: true` 时由[一次性任务](../backend/internal/gateway/warp_rounds.go)在发现后继续；行菜单的 `operation: complete-rounds` 只接受同协议有效候选。未传参数、手动单次检测和自定义发现仍走原逻辑。关闭延迟或模块监控时，不安排后续轮次，已有任务随监控上下文取消。GET 仅在响应中提供 `round_task` 和 `can_complete_rounds`，使用已有任务中心取消；任务不依赖浏览器，管理进程重启不续排，已有质量记录保留。
- 按排名锁定最多三个首轮合格、非当前、尚缺轮次的候选，或用户指定的一个。复用原有官方保护、复用证据和速度模式带宽门槛。按最晚到期时间等待，不持有探测锁和临时路由。每轮在探测锁内复核采样时间、轮次、监控和维护状态，仅复测 RTT、丢包及三次真连接；失败、未增加轮次或已完成的端点退出。任务与原有自动切换评估互斥，不调用选路或正式切换。保留既有历史表和排名定义。

### 2026-12-23 · v0.9.306 分时推荐和切换保护

- [评分](../backend/internal/gateway/warp_quality.go)用 `协议@official-sni-reuse-v3` 单独写入复用延迟和抖动。首访仅在近期结果单列。按新口径近 30 天历史汇总，每个端点取最近一次失败或缺少复用/丢包证据之后的成功记录，从最新通过记录向前选间隔至少 300 秒的三次，最近一次小于 1800 秒。无历史、读取失败、缺少实际复用或数据过期时不推荐。连续三轮是推荐条件，不代替自动确认次数。手动模式不增加周期任务。
- 三次 HTTPS 全部成功计入独立成功率。推荐还要求后两次均由 httptrace 证实复用，且丢包 ≤20%。[本机官方记录](../backend/internal/gateway/warp_official_results.go)按协议和端点保留 30 天最多 128 个结果，旧记录只导入最后一次。两种成功率分别加一成功和一失败作为评分先验，界面仍显示真实样本。均衡/稳定/速度策略中，官方权重 15/18/15，下载权重 3/0/12。正式质量比较仍以当次同口径测量核验改善。
- [手动和验证切换](../backend/internal/gateway/warp.go)仅指定目标时运行[独立预检](../backend/internal/gateway/warp_candidate_probe.go)：先建隧与丢包检测，再独立 SOCKS 发三次请求，超时分别为 20/24 秒。预检失败或取消不触发断开、恢复或官方失败记录。正式等待未通过时[故障归类](../backend/internal/gateway/warp_failure.go)在 1.2 秒内只读本次 warp-svc 日志，按目标和阶段归因，证据不足保留原错误，不将原始日志写入任务。自动端点重置与回退不依赖候选预检。

### 2026-12-23 · WARP 独立直连与历史复测（v0.9.305，含上图反馈路径）

- [探测准备](../backend/internal/gateway/warp_candidate_probe.go)在独立任务开始时原子创建临时 nft 表，结束时删除。仅对 foxray-scout 的 IPv4 流量，在 [Xray 主机接管](../backend/internal/gateway/proxy.go)（优先级 −130）和仅 WARP 接管（−125）后以 route/output −120 重设报文与连接标记 0x100cf、清除 DSCP，避免命中同时要求标记和 TOS 0x04 的 16080 路由。普通账号、官方客户端和已有隧道不经该专用规则。端口仍以客户端明确返回的信息为准，不从多个套接字猜测。
- [历史复测池](../backend/internal/gateway/warp_rechecks.go)从近 30 天 warp_quality 按协议、端点汇总，读取限时 1 秒。内置发现保留已知当前端点作为对照，优先复测最多 3 个最近一轮 HTTPS 3/3 成功、已知丢包率不超过 20% 的候选。复测占用原预算，不改变所选网段或端口；智能 UDP 另走下述混合计划。外部清单按当次内容检测，不补入历史地址。数据库不可用时沿用现有列表与官方保护。
- 智能发现和[自动复测](../backend/internal/gateway/automatic.go)跳过非当前端点的冷却期。独立 HTTPS 未达 3/3，从 30 分钟起按连续失败次数翻倍，最长 24 小时，完整成功重置；整轮无一完整成功不写历史。自定义发现与手动复测不受独立退避限制。独立结果不解除官方冷却，也不替代切换前的质量确认。
- [历史存储](../backend/internal/gateway/warp_quality.go)保持原表结构和清理上限，v0.9.305 的 protocol 键使用 `协议@official-sni-direct-v2`，旧二进制回退仍可写原键。原键的成功数据只作低优先级复测线索，旧失败不触发退避，历史评分只读新键。GET /api/warp/scout 返回 probe_profile；[候选页面](../frontend/src/warp.tsx)按返回值判断检测是否过期。跨口径的部分复测不得继承原质量指标。GET /api/warp/quality 按小时和口径分行，legacy 标识旧记录。

### v0.9.305 · MASQUE UDP 候选来源

- [延迟监控](../backend/internal/gateway/warp_monitor.go)复用已有成功检测；前后状态的当前远端和连接起点一致时写入 warp-udp-seeds.json，权限 0600。按地址最多一天更新一次，最多 64 项，30 天过期。关闭监控不新增周期任务；自然重连只有在监控观察到时才纳入。观测线索与正式客户端切换结果分开。
- [混合计划](../backend/internal/gateway/warp_smart_pool.go)仅用于未限定范围的 MASQUE UDP 智能发现。最多 24 个唯一候选，当前对照和客户端/内置共享 7，近 30 天新口径成功历史 10（成功率优先，再按成功样本延迟），订阅 5，端口探索 2。去重、过滤冷却并补足空位；已知入口为 162.159.198.1、162.159.198.2 和 162.159.199.1，七端口逐个独立验证。订阅来自 BestCF 与自定义在线清单近 7 天缓存，仅用 162.159.197–199 三个 /24 中明确指定支持端口的 IPv4。手动指定清单和范围不混入其他来源。清单默认更新间隔 0，既有设置优先。候选结果带 candidate_origin，发现与正式切换仍分离。

### 2026-12-23 · WARP 当前端口展示（v0.9.305）

- [warp 状态缓存](../backend/internal/gateway/services.go)优先使用官方客户端的 `endpoint_address`。只报告公网 IPv4 时，[端口观测](../backend/internal/gateway/warp_endpoint_observation.go)复用 warp-svc 的 MainPID，在 foxray-warp 内按目标 IP 查询 ss 和 conntrack。协议、源地址及端口、目的地址及端口必须一致。UDP 要求 ASSURED，TCP 要求 ESTABLISHED，排除未回复记录。仅当所有匹配行对应唯一远端端口时返回 `observed_endpoint_address`。无匹配、冲突或读取失败均保留 IP，不沿用上次端口。两次查询共用 750 ms 限时，沿用 15 秒状态缓存，不发包，不开启内核计数。MASQUE 未报告传输协议且允许回退时，原 TCP 判断也限定在同一网络空间和进程。
- GET /api/warp 和 GET /api/warp/scout 的 current 对象供[首页和隧道管理共用](../frontend/src/warp_endpoint.ts)。仅有配置值时，隧道管理标为“配置端点”，首页不将其当作当前端点。v0.9.305 时观测端口只用于显示、检测任务说明和生成待独立验证的候选线索，不改连接起点、候选身份、切换回退或指标键。v0.9.308 新增手动基线例外，见上文。客户端只报 IP 时仍按 `tunnel:协议:IP` 保存。连接跟踪可能在断流后短暂保留，观测不等于客户端确认。

### v0.9.292 正式验证与当前隧道测量

- 独立预检、正式客户端切换和当前隧道检测分别采证。[官方结果](../backend/internal/gateway/warp_official_results.go)按本机、协议、IP:端口维护上次验证状态和时间、连续失败次数、最近成功边界。旧条目按一次处理，不读取任务日志补造次数。独立预检、取消、恢复旧配置不写为目标的官方成功。手动指定目标按建连确认，比较优选还需隧道质量复核。
- GET /api/warp/scout 由 [scoutStatus](../backend/internal/gateway/warp.go) 每次重新计算 official_guards、行内冷却、可推荐性与 can_compare_current。失败后 1/2/4/8/16/24 小时禁止指定该端点；30 天内未恢复时每次失败扣 10 分、最多 30 分，排除推荐。近 30 天同协议最后一次成功后至少 3 个不同目标失败，最近失败后 6 小时禁止该协议指定目标切换。后端在 warpOperate 锁内重新读取记录，早于预检和断开；原隧道恢复不经此门槛。
- [testCurrentWarp](../backend/internal/gateway/warp_metrics.go) 在采样前后核对协议、端点、观测连接起点。warp-endpoint-results.json 在没有实际端口时按 tunnel:协议:IP 保存，接口以 tunnel_only 和 current_metrics 展示，不注入端口测速、候选或 warp_quality；端口可见时沿用旧键并核对协议。未观测到的瞬时同地址重连无法完全识别。

### v0.9.314 · WARP 智能发现

[discoverWarp](../backend/internal/gateway/warp_discovery.go) 在 v0.9.305 的 24 个优先名额外，引入[握手初筛与覆盖记录](../backend/internal/gateway/warp_screen.go)。仅 MASQUE UDP 智能任务合并轮换入口，最多 32 个。内置 162.159.198 和 199 的 .1、.2 及 2606:4700:103::、104:: 两段的 ::1、::2；逐个入口验证，不将网段视为可用结论。主机按上联检查 IPv6 路由；官方客户端独立检查其网络命名空间，切换前复核。自定义优选继续限定所选范围。

WarpScout 0.19.0 以独立用户串行运行，SOCKS 监听就绪只作握手线索。快速阶段 1.6 秒，按地址族和端口控制失败预算，慢速补测最多 8 个、每个 4.8 秒。实际尝试过的地址按上次覆盖时间轮换，warp-udp-coverage.json 按地址端口原子更新，最多 512 条、30 天，不参与评分。完整验证最多 24 个。连续 4 次快筛或 3 个隧道失败后，两轮独立直连目标均失败则终止并保留旧列表。0.16.1 保留完整探测路径。

[独立隧道](../backend/internal/gateway/warp_candidate_probe.go) → [真连接](../backend/internal/gateway/warp_metrics.go) → 质量、分时验证和官方验证。使用报告节点或同隧道 HTTPS trace 实测出口，只保存三字母代码，额外查询不计入延迟和成功率。任务中心复用 Job.details 展示分阶段通过率和失败分类。无新增常驻服务或数据库迁移。

**v0.9.315 · 断网复核**：上图的断网复核适用于支持分段握手的 MASQUE UDP 智能优选。两处连续失败计数均按原阈值的倍数触发。两轮 TCP 直连对照均失败且本轮已有响应时，[warpPathGuard](../backend/internal/gateway/warp_screen.go) 用最近一次成功端点重新独立握手一次（最多 4.8 秒）。成功则继续当前阶段，失败或没有对照则保留原列表和隧道并结束。其他模式沿用双目标检查。取消优先，复核不进入初筛计数、覆盖记录、质量历史或推荐。任务中心按需读取关联日志，仅合并与摘要相同的正文。


## v0.9.316 · 共享订阅、匹配与优选

[共享列表](../backend/internal/gateway/rule_resources.go) GET/POST /api/rulesets/resources。geo_library.resources 保存清单和上一版本，private/rule-resources/<摘要>.txt 按内容寻址。每源 8 MiB、25 万项，最多 32 源，配置备份仍受 64 MiB 总限额；导出按清单校验当前及上一版。手动提交绑定预览摘要和原版本，定时任务复用单源互斥，到期轮询，自动更新移除超过 30% 或新增超过原总量时保留旧版。Geo 按标签数量保护，已引用标签缺失则拒绝应用。只有活动引用内容变化才需要重新加载相应路由。

规则持久化稳定 ID，resolveGeoRules 同类合并，每次最多展开 100 万项。DNS IPC 只传选择器和必要元数据。独立 DNS 保留手动排序，编译阶段复用相同类型与摘要的索引；关键词仍需逐项检查。模拟对相同网络、端口和应用协议检查可证明的域名及子网覆盖，优先报告最早规则；正则和关键词不推导包含关系。模板优先共享标签，GFW 默认直连，大陆白名单默认代理。旧数据只在显式维护或恢复默认时迁移。

[WARP 辅助排序](../backend/internal/gateway/warp_choices.go)：按推荐资格分组，按当前剩余最高分的 3 分窗口安排前三个位置。preferred_colo 为空不偏好，优先保持各位置质量，再参考指定中心和不同已知中心。用于已验证候选、首批补测和带宽抽样，不改质量分、冷却、三轮条件、改善阈值和官方验证。
### v0.9.319 实时拓扑域名证据与容量

代理实时拓扑的域名证据按 HTTP Host、TLS SNI、QUIC SNI、核心目标域名的顺序取得；Webhook 没有可靠名称时，由管理进程在锁外批量调用独立 DNS worker，按同一客户端、目标 IP 和真实连接时间窗口寻找唯一映射。该回填只写入 `domain`、`domain_basis` 和 `domain_note` 展示字段，不改变规则、实际出站、传输出口或结果。多域名歧义、TTL 过期、无记录和未捕获握手继续显示目标 IP及原因。

DNS 与代理观测仍使用各自的环形内存窗口和查询缓存，默认容量为 10000 条，允许 1～100000 条。缓存命中时复用已聚合结果；缓存未命中时扫描当前保留窗口完成过滤、排序和拓扑聚合。响应最多返回 200 个节点和 500 条连线，明细仍按分页读取。容量是内存保留上限，不等同于业务连接数或可承载能力。

### v0.9.321 · WARP 内存治理、状态减频与分服务斜率监控

- **受管内存片段与维护回收**：warp_memory_v0.9.321.py（历史文件 `warp_memory_v0.9.321.py`）（说明（历史文件 `warp_memory_v0.9.321_README.md`））在既有进程级 `PR_SET_THP_DISABLE` 基础上，支持向 `/etc/systemd/system/warp-svc.service.d/95-foxray-memory.conf` 写入 `Environment=MALLOC_ARENA_MAX=2`（glibc 模式）或通过前置 Python `os.execve` 仅向 `warp-svc` 注入 `LD_PRELOAD=/usr/lib64/libjemalloc.so.2` 与 `MALLOC_CONF=dirty_decay_ms:5000,muzzy_decay_ms:5000,narenas:2`（jemalloc 模式），兼容由 `v0.9.291–v0.9.320` 旧片段平滑升级并在 `--rollback` 时精确还原前序片段；同时校验网络命名空间与 `/run/dbus/system_bus_socket` 隔离未破坏。维护窗口显式回收除原 `--reclaim`（256 个空队列 UDP 留存）外，新增 `--reclaim-memory EXPECTED_PID --min-pss-mib <N>`（下限 128 MiB、10 秒双采样确认、独占锁与重启后 PSS 下降校验），不启用自动强杀或低 `MemoryMax` OOM 强杀。
- **WARP 状态与设置缓存分层**：[services.go](../backend/internal/gateway/services.go) 的 `warp()` 将状态缓存由 15 秒调整为 30 秒，并将低频变化的 `warp-cli --accept-tos settings` 拆出独立 5 分钟缓存（按 `warp-svc` `MainPID` 绑定）；显式启停/切换调用 `invalidateWarp()`、进程不活跃或 `MainPID` 变更时立刻失效重查，不引入私有 IPC 协议。
- **分服务长周期内存斜率监控**：[service_memory.go](../backend/internal/gateway/service_memory.go) 与 [service_memory_linux.go](../backend/internal/gateway/service_memory_linux.go) 在 `latency-history.sqlite3` 新增 `service_memory_samples` 表（随 [history_usage.go](../backend/internal/gateway/history_usage.go) `pruneHostHistory` 按主机保留期清理），在 [HostMonitor.flush](../backend/internal/gateway/host.go) 中按 5 分钟节流只读采集 `warp-svc`、`foxray-engine`、`foxray`、`foxray-dns`、`dnsmasq` 的 `MainPID`、单调启动时间、`RSS`/`PSS`/`Pss_Anon`/`AnonHugePages`、`VmHWM`、cgroup `memory.current`/`memory.peak`、UDP 套接字数和 64 MiB 对齐匿名 arena 数量。只读接口 `GET /api/system/service-memory`（`hours` 允许 `1–720`）严格按同一 `(pid, started_us)` 进程代次计算斜率与 24h/72h/7d 净增，并以双门槛（`PSS >= 384 MiB` 或连续 72h 日均增速 `>= 40 MiB/天` 为 `elevated`；`PSS >= 512 MiB` 或 `cgroup_peak >= 768 MiB` 为 `high`）只读提示。配套独立脚本 warp_memory_watch_v0.9.321.py（历史文件 `warp_memory_watch_v0.9.321.py`） 使用相同口径，便于离线与维护窗口抽检。

### v0.9.322 · DNS 与代理实时拓扑专项收尾

- **质量统计口径**：代理域名、规则和连接归属率的分母只包含业务连接，访问本机、系统检测和隧道自身单独计数；DNS 诊断记录从业务质量分母排除并保留诊断数。
- **域名状态一致性**：DNS worker 异步回填后重新计算 `domain_status`；关闭域名识别会把保留记录标为 `disabled`，不伪装成“未识别”。裸 IPv6 来源先按完整地址聚合，再处理带端口地址。
- **拓扑内存和查询**：环形窗口按需从 256 槽分段扩容到配置上限，不再按 10 万条预分配；过滤/排序快照保留最多 8 组有界缓存，翻页复用同一快照。
- **临时排障采集**：`POST /api/monitoring/topology/diagnostic` 支持 15/30/60 分钟临时开启 DNS 与代理拓扑，结束后恢复原设置；报告只包含统计、容量和采集状态，不包含凭据或完整业务配置。
- **连接关联边界**：继续使用五元组、内核连接、核心回调和 NAT 证据，无法唯一证明时保留“无法唯一关联”，不按最近时间强行归属；本版只补齐展示质量状态，不改变实际分流。

### v0.9.323 · WARP 隔离日志降噪与查询减频

- WARP 仍使用独立网络命名空间和 `/run/dbus:ro` 临时文件系统隔离，`verifyWarp()` 继续拒绝命名空间内出现主机 `system_bus_socket`。管理服务在 WARP 模块安装或校验路径幂等维护 `warp-svc.service.d/90-log-info.conf`，只过滤已确认的 `network_info::linux::power_notifier` D-Bus 重试日志，并在写入后执行 `systemctl daemon-reload`；不把主机完整 D-Bus 暴露给 WARP，也不改变服务启停状态。
- `warp()` 对 `warp-cli status` 和 `warp-cli tunnel stats` 分别使用 60 秒缓存，对 `warp-cli settings` 使用绑定 `MainPID` 的 5 分钟缓存。服务停止、进程代次变化、显式失效或断开时清空对应缓存；缓存只减少 IPC 建连频率，不声称三个命令已合并为单次 CLI 调用。
- 本版本不新增应用内 30 分钟内存斜率判定、重连次数告警或自动处置。既有只读 PSS/RSS/cgroup/UDP 采样接口保持兼容，长期斜率与阈值判断交由外部监控完成，避免把长期告警策略绑定到管理服务进程。

### v0.9.325 · 诊断详情与拓扑标题展示

- 诊断结果由 React 诊断组件统一渲染；字段标签使用 12px/18px，字段值及 DNS、转发路径正文使用 13px/22px，提示文字继续沿用公共提示字号。
- DNS 与代理实时拓扑标题区由 proxy_live.tsx 组合刷新/保留状态和识别质量摘要，使用公共信息蓝，并在窄屏按可用宽度换行。该变更只影响展示层，不改变采集、存储、分流或拓扑查询预算。

### v0.9.326 · 实时拓扑摘要与连接记录工具栏

- `frontend/src/proxy_live.tsx` 将 DNS／代理实时拓扑标题区收敛为单个主摘要：常显运行/读取状态、更新时间、当前记录数、域名识别率、规则确认率和归属确认率；自动刷新、保留期限、容量、点数、响应预算、查询版本及质量明细通过 `title`/`aria-label` 提供给鼠标悬停和键盘用户。查询失败、采集丢弃和容量淘汰仍在标题区常显，避免异常被隐藏。
- `frontend/src/proxy_page.css` 使宽屏摘要保持一行并按需省略，窄屏按可用宽度换行；连接记录工具栏让搜索框优先占用剩余空间，快捷筛选固定为紧凑宽度，窄屏先放大搜索再排列筛选。仅改变展示层，不改变观测接口、内存窗口、缓存、采集或查询预算。

### v0.9.324 · 实时拓扑查询预算与诊断联动

- DNS 与代理记录复用同一组快捷筛选语义，连接记录的操作入口使用公共多级菜单，详情、命中规则、域名识别依据、分流模拟、DNS 诊断和复制连接信息沿用事件中的域名、目标地址、协议和端口。分流模拟只打开详情内的草稿推演，不连接目标或应用配置。
- `/api/network/dns/observations` 和 `/api/proxy/observations` 的页大小上限为 500，并在响应中返回 `revision` 与 `budget`：包含最大页项、节点、连线、总点数、响应字节估算和是否超预算。响应同时带 `Content-Length` 与 `X-Foxray-Response-Bytes`，便于外部监控核对展示成本。
- 两类拓扑查询共用容量为 2 的并发闸门，繁忙时返回 429，不并行启动多个保留窗口全量聚合。窗口淘汰和缓存策略不变，尚未实现完全增量索引；10 万条真实浏览器和生产 P95 仍需单独压测验收。

### v0.9.327 · 启动时间同步屏障与节点状态语义统一

- Xray 与 WARP 的受管 systemd drop-in 分别写入 `Wants=chrony-wait.service` 和 `After=chrony-wait.service`。`Wants` 保持没有 chrony-wait 的主机可启动，`After` 保证已安装的时间同步等待单元完成后再启动依赖证书、Happy Eyeballs 和接管规则的服务；不直接开放主机 D-Bus，也不要求全局启用 chrony-wait。
- Xray 的新安装单元同时写入该依赖；已有单元由模块纳管和 TUN 安装路径幂等补齐 drop-in，随后执行 daemon-reload。WARP 保留独立网络命名空间和现有日志过滤，仅新增时间同步 drop-in。
- 开机接管仍以 `private/control-state.json` 的已验证快照、配置摘要和核心 PID 核对为准，保留现有 2/4/8/16/30 秒有限重试；时间未同步导致的早期握手失败不再成为唯一启动路径，仍需在下一次实际重启中验收。
- 节点卡片、节点表格、切换出口和首页当前出口共用 `nodeStatusTone`：当前出口/可用为成功色，不可用/失败/故障/异常/断开为错误色，停用优先为中性灰，待检测/检测中/未确认/等待为警告橙，其他未知为中性灰。颜色只辅助状态文字，服务端状态和接管状态不因展示变更。
