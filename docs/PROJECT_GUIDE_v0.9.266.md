# FoXray Gateway 完整项目资料 v0.9.266

适用完整版本：v0.9.266，Linux amd64，Go 管理程序及 React 控制台。本文是当前资料索引与架构说明；按当前页面解释操作，旧版本文档用于查阅历史。

## 资料包怎么用

| 目录 | 内容 |
| --- | --- |
| `release/` | 在线安装包、对应源码包、SHA256SUMS.txt |
| `docs/` | 当前版本使用、配置、运维、备份、许可及验收资料 |
| 根目录及 `tests/` | 当前版本安装、更新、DNS 迁移、构建工具及同版本手册，保留相对路径 |
| `evidence/` | 使用合成数据的明暗主题与窄屏截图 |
| `MANIFEST_SHA256.json` | 资料包中各文件的 SHA256 |

完整源码位于 `release/FoXray-Gateway-v0.9.266-source.zip`，包含后端、前端、测试、CI、规则资源、文档与最近 10 个版本的发行资料。源码包不含 `.git`、依赖缓存、运行配置或数据库；完整提交历史保留在 GitHub。安装包包含 Go 二进制、正式前端构建和在线安装工具。外部组件及 RPM 依赖由安装器在线获取；资料包不含 Rocky 离线依赖仓库。

## 当前功能入口

一级「代理」位于「监控」右侧，二级菜单平铺：

**DNS分流｜代理分流｜分流配置｜高级设置｜自动切换｜DNS诊断｜转发路径诊断**

- DNS分流、代理分流分别展示状态、拓扑、筛选与记录。首次打开 DNS分流，之后记住上次页面。暂停冻结页面显示，后台继续采集。
- 分流配置集中管理接管模式、范围、活动规则集、规则指定出口及 DNS 上游。
- 高级设置提供节点直连、接口和自定义排除、域名识别、QUIC、系统 DNS 与 WARP 专用 DNS。节点直连编辑默认收起。
- 自动切换管理评分选优、主备条件和手动出口。
- DNS诊断、转发路径诊断仅在用户执行时主动探测；实时观测页面不主动测试、不修改网络。

普通配置使用底部保存操作；系统 DNS、WARP 专用 DNS 等网络变更通过独立编辑、预览、限时确认及回退执行。切换配置与观测页面保留普通草稿。原入口自动映射，Xray 节点和订阅仍在 Xray 模块。

## 架构与数据流

```mermaid
flowchart TD
  UI[React 控制台] --> API[Go 管理服务：认证 API、任务与观测]
  API --> CONF[配置与版本快照]
  API --> RULE[同一份活动分流规则]
  API --> NET[Linux nftables 与策略路由]
  NET --> CORE[Xray 独立核心服务]
  CORE --> OUT[直连 / 节点 / 可选 WARP 出口]
  HOST[主机系统解析器] --> CACHE[dnsmasq 本地缓存]
  LAN[经过网关的 LAN DNS] --> DNS[FoXray 策略 DNS]
  CACHE --> DNS
  RULE --> DNS
  DNS --> DIRECT[直连 / 指定 / WARP 上游：默认 UDP 优先，可配置 TCP 优先 / 仅 UDP / 仅 TCP]
  DNS --> PROXY[代理上游：核心所选出口 TCP]
  CORE --> OBS[事件发生时的规则标识、配置版本与实际出站]
  DNS --> OBS
  OBS --> API
```

管理服务、策略 DNS、Xray、WARP、WireGuard 与 dnsmasq 各自运行。WARP 是可选出口，关闭模块保留专用设置；仍引用 WARP 时明确提示依赖，不静默改成直连。

## DNS 的三个层次

| 设置 | 解决的问题 | 修改入口 |
| --- | --- | --- |
| 系统 DNS | 主机应用首先向哪个解析器发送请求 | 代理 → 高级设置 → 系统 DNS |
| DNS 分流上游 | 本地策略收到域名后按哪些规则、向哪个上游查询 | 代理 → 分流配置 → DNS 分流 |
| WARP 专用 DNS | WARP 隔离网络内应用使用的解析器 | 代理 → 高级设置 → WARP 专用 DNS |

系统地址为 `127.0.0.1` 通常表示先向本机 dnsmasq 查询，不等于上游也在本机。WARP 专用地址不代表主机业务一定经 WARP。DNS 决策复用活动代理规则；DNS 特定例外单独展示，不维护第二套国内域名清单。

v0.9.266 支持在「代理 → 分流配置 → DNS 分流」按需配置上游传输协议（默认 `UDP 优先（截断转 TCP）`，另可选 `TCP 优先（失败转 UDP）`、`仅 UDP`、`仅 TCP`），作用于直连上游、域名指定上游和 WARP DNS 上游；经 Xray 核心转发的代理查询继续使用 TCP。保留现有上游地址、分流规则和接管排除。DoH/DoT、应用缓存、未经过网关的请求不会自动获得传统 53 端口接管的完整观测。

## 可观测信息的边界

连接记录保存核心事件发生时的规则标识与配置版本，通过对应历史快照解释规则。缺少快照时显示缺失，不用当前规则冒充历史。域名端口取自实际采集目标；没有端口不推测。实际所选出站、配置绑定的底层接口和访问结果分别标识；“已选择出站”不能代表访问成功。

DNS 与代理事件默认分别保留最近 10 分钟、最多 2000 条内存记录；服务重启清空。两者统计口径独立，不根据域名或 IP 相同强行关联。无流量、采集停用、读取失败分别展示。

## 本版接管恢复机制

1. 仅 WARP 策略切换和地址集写入受锁保护，等待 DNS 后置验证前释放锁；旧策略应答不得写入新集合。
2. 仅设置 `vpm-tun.rp_filter=2`，保留全局、默认、物理接口及其他参数；核心创建 TUN 后由 root 助手设置并读回校验。
3. 升级与受控重启使用 root-only 维护事务：检查点 → 恢复 → 核验 → 提交。检查点保存原接管规则，恢复不重新解析节点来重建排除项。
4. 独立 300 秒看门狗保护升级，失败恢复旧程序与接管并验证；普通网络变更继续使用既有 120 秒确认流程。
5. 保存期望配置与实际接管状态分别展示，恢复失败保留期望，不将其改成关闭。

## 开发与构建

Go 1.27+、Node.js 24、Python 3.9+、Git；竞态检查需要 Linux C 编译器。

```sh
go -C backend test ./...
go -C backend test -race ./internal/gateway
python3 -m unittest discover -s tests
npm --prefix frontend ci
npm --prefix frontend run build
CGO_ENABLED=0 go -C backend build -buildvcs=false -trimpath -ldflags='-s -w' -o ../output/foxray_v0.9.266 ./cmd/foxray
python3 build_release_v0.9.266.py
python3 package_project_v0.9.266.py
```

Linux 内核测试使用独立网络命名空间，需要 iproute2、nftables、Python、root 与真实 Xray 核心；WSL 缺少 nft socket/fib 支持时不能将测试失败视作产品通过。真实 LAN 验收与命名空间模拟分别记录。

## 完整文档入口

- [安装](../install_v0.9.266_README.md)、[升级与自动回退](../upgrade_v0.9.266_README.md)、[离线依赖准备](../prepare_offline_v0.9.266_README.md)
- [使用手册](../foxray_v0.9.266_README.md)、[帮助中心](HELP.md)、[配置参考](CONFIGURATION_v0.9.266.md)
- [运维](OPERATIONS_v0.9.266.md)、[配置备份](CONFIG_BACKUP_v0.9.266.md)、[管理访问](MANAGEMENT_ACCESS_v0.9.266.md)
- [UI 规范](UI_DESIGN.md)、[版本 UI 说明](UI_v0.9.266.md)、[许可](LICENSING_v0.9.266.md)
- [构建与打包](../build_release_v0.9.266_README.md)、[生产验收方法](../tests/capture_acceptance_v0.9.266_README.md)、[验收结果](VERIFICATION_v0.9.266.md)
- [发行说明](../release-notes/v0.9.266.md)、[变更历史](../CHANGELOG.md)、[GitHub 发布页](https://github.com/rocky8891/FoXray-Gateway/releases/tag/v0.9.266)

## v0.9.266 DNS 上游传输协议与应答 IP 展示

- **上游传输协议（`dns_upstream_transport`）**：在「代理 → 分流配置 → DNS 分流」中可选择 `UDP 优先（截断转 TCP）`（默认 `udp_prefer`）、`TCP 优先（失败转 UDP）`（`tcp_prefer`）、`仅 UDP`（`udp_only`）或 `仅 TCP`（`tcp_only`），作用于直连上游、域名指定上游与 WARP DNS 上游；经 Xray 核心转发的代理上游固定使用 TCP。仅修改该项时刷新解析器快照与 dnsmasq 缓存，不重启 Xray 核心。
- **DNS 查询记录解析 IP 列**：在「代理 → DNS分流 → DNS 查询记录」中新增「解析 IP」列，直接展示应答中的 IPv4/IPv6 地址（无地址记录时显示 CNAME 等摘要或 —），支持完整窗口列筛选、排序及悬浮查看完整应答集合；「DNS 查询详情」弹窗底部统一为 42 px「复制详情」按钮。

## v0.9.266 监控和 DNS

- 在各服务监控设置中启用「历史连接明细」后，只有该服务的监控和活动连接也启用时才保存逐条记录。新装、未配置和恢复默认时关闭。已有显式选择保留。关闭后可继续查询尚未到期的旧明细，连接趋势独立保存。
- 进入「代理 → 高级设置 → 实时拓扑设置」。DNS 和代理可分别启用，初始每 5 秒刷新，保留最近 10 分钟且最多 2,000 条。升级时沿用原实时刷新间隔。允许范围为 1～3,600 秒、1～60 分钟、1～5,000 条。达到时间或容量上限即淘汰。
- 「全局设置 → 监控总开关 → DNS & 代理实时拓扑」同时控制两类记录。关闭即清空，重新开启后从新事件开始，并保留独立设置。页面暂停仅冻结显示。解析、转发、诊断、连接统计和历史明细开关均独立。
- 新采样按有效覆盖时间计算主机均值。旧数据缺少原始峰值和覆盖时间。连接趋势先计算同轮总量，再取最大值。旧分组峰值之和可能高估并发。监控容量估算不代表物理写盘量。
- 大范围查询最多返回 12,000 点、压缩前 8 MiB，同时运行两项重查询，单次超时 5 秒。遇到限制时缩小时间范围或减少目标。网络索引与延迟汇总在后台分批生成。
- 管理端继续维护策略和历史库，独立 DNS 服务处理解析。首次迁移须使用同版本升级脚本，确认管理与 DNS 服务状态，并核对当前接管模式对应的 TCP 和 UDP 监听。

## 日志阅读状态 v0.9.266

operation-history.sqlite3 的 log_read_cutoffs 保存六类日志的已读时间边界，log_read_entries 保存单条日志 ID；原 operations 表保持兼容。列表通过索引关联返回 read，GET /api/logs/read-state 只返回分类边界，不下发全部标记。POST /api/logs/read-state 在事务内单调合并，清理日志同步删除单条标记。接口沿用登录、来源校验、只读及维护限制，不触发配置同步和监控快照失效。首次打开新版导入当前浏览器已有标记，同一环境管理端共享，两个环境各自独立。
