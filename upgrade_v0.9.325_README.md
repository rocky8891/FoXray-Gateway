# FoXray v0.9.325 升级与回退

本版包含实时拓扑域名展示、DNS 推断回填、域名状态筛选和拓扑容量优化。使用常规升级命令，不迁移规则、节点、DNS 或外部核心；回退使用本版升级记录，保留 v0.9.318 作为直接回退点。

适用完整脚本：upgrade_v0.9.325.py，配套 dns_unification_v0.9.325.py 与 v0.9.325 在线包放在同目录。已有安装使用版本化程序与 web 符号链接。需要 Linux amd64、root、systemd、Python 3、curl、nft、iproute2。

```sh
python3 upgrade_v0.9.325.py --archive FoXray-Gateway-v0.9.325-linux-amd64.zip --sha256 <安装包SHA256>
python3 upgrade_v0.9.325.py --archive FoXray-Gateway-v0.9.325-linux-amd64.zip --sha256 <安装包SHA256> --apply
```

先校验 SHA256 与包内清单。执行分两阶段：暂停旧管理进程，建立私有检查点，恢复已保存接管并验证 DNS 和普通 HTTPS；预修复成功后形成独立可用基线，再切换新程序与前端。只有 FoXray 观测回调需要更新时才校验和重载核心，其他转发条件、顺序、DNS 和出口均保留。

两阶段分别由独立 300 秒 systemd 看门狗保护。看门狗核对进程身份后终止超时工作进程，再恢复旧入口、核心配置及接管；最终验证版本、管理连接、接管范围与规则内容、策略路由、DNS 和普通 HTTPS。失败或超时自动回退，回退验证失败保留记录与看门狗，不声称恢复成功。不要同时编辑配置或运行另一升级。

仅 vpm-tun.rp_filter 设置为 2；新增专用 sysctl 和核心 ExecStartPost drop-in，保留原服务钩子。助手不启用接管。此修复需要随回退版本保留，避免回到已确认不可用的严格校验状态。

私有升级记录位于 /opt/foxray/private/migration-v0.9.325-<时间>.json，预修复记录为 pre-repair-v0.9.325-<时间>.json。手动重试回退：

```sh
python3 upgrade_v0.9.325.py --rollback /opt/foxray/private/migration-v0.9.325-<时间>.json --apply
```

root-only 维护 CLI（不启动第二个管理服务）：

```sh
/opt/foxray/foxray --base /opt/foxray --capture-maintenance checkpoint --capture-record /opt/foxray/private/capture-manual.json
/opt/foxray/foxray --base /opt/foxray --capture-maintenance reconcile --capture-record /opt/foxray/private/capture-manual.json
/opt/foxray/foxray --base /opt/foxray --capture-maintenance verify --capture-record /opt/foxray/private/capture-manual.json
/opt/foxray/foxray --base /opt/foxray --capture-maintenance commit --capture-record /opt/foxray/private/capture-manual.json
```

reconcile 恢复保存状态；verify 只核验；rollback 在外部恢复版本/配置后恢复并核验接管。检查点必须位于 root 私有目录。普通维护命令不提供独立网络业务确认，升级脚本负责该验证和看门狗。保存关闭时不会自动开启。

维护检查点额外保存当时的 nft 接管规则。核心重建后按原规则恢复节点直连排除地址及顺序，避免恢复阶段重新解析节点导致排除项变化；普通用户保存配置仍按正常流程生成新规则。

系统 DNS 和 WARP 专用 DNS 保持原配置；本次升级不要传旧环境迁移选项 --retire-legacy-dns 或 --warp-gfw-default。双环境按环境 1、环境 2 的顺序分别执行，前一套验证通过后再继续，保留升级前已保存的接管、节点、WARP 状态及网络基线。不安排整机重启。

## 已有 DNS 传输策略

直连 DNS 使用 UDP 优先、截断转 TCP；代理 DNS 仍通过核心所选出口的 TCP 转发。现有上游地址与规则不变。直连网络过滤 TCP 53 时，不再先逐一等待 TCP 超时。

## 监控派生表迁移

首次启动回填主机数值派生表，原始历史不删除。建议升级前在服务器本地用 SQLite backup API 保存监控数据库，目录和文件仅 root 可读。新增表和触发器兼容旧程序对原始表的读写；本次不删除旧表、不执行 VACUUM。系统日志保持最多 30 天及 1 GiB。

## 独立 DNS 迁移

本版应用前先检查受管主单元、启用标记及两个片段是否冲突。安装或从已有独立 DNS 更新时补齐 `foxray.service.d/50-foxray-dns.conf` 和 `foxray-dns.service.d/50-foxray-dns-network.conf`。保留原主单元和其他本地片段。切换后读回 systemd 依赖，检查管理重启期间 DNS PID 保持不变并核对双协议监听。[入口自检说明](docs/OPERATIONS_v0.9.325.md)。

回退至旧版独立 DNS 时保留兼容的启动依赖和原有独立运行方式。首次从嵌入式模式迁移时，回退撤销受管片段、DNS 单元及标记，恢复原监听归属。不要仅切换管理程序链接。

旧版首次升级使用 `upgrade_v0.9.325.py`。先在本机私有目录备份两份 SQLite 数据库。移交监听期间可能短暂中断解析。核对 `foxray-dns.service` 独立运行、原端口唯一归属和业务基线。回退需同时恢复旧版 DNS 监听和接管。不要同时运行两个升级任务。

以 root 执行 `/opt/foxray/foxray --base /opt/foxray --dns-worker-status` 可查版本、PID、端口、控制协议和丢弃数。校验失败时先排查监听和策略同步，避免同时启动两个解析器。

## 日志已读持久化

首次启动在 operation-history.sqlite3 增加 log_read_cutoffs、log_read_entries 和清理触发器，原日志表及 ID、时间、类型、结果保持兼容。旧程序回退可继续读写原表；升级不会批量标读现有检测记录。旧浏览器标记在打开新版时迁移，只有服务端提交成功才确认。升级前备份同一数据库即可同时保存日志和已读状态。

## v0.9.325 监控设置

从 v0.9.287 升级时保留已保存的独立间隔与检测开关。升级前备份操作及监控数据库，升级后核对有效间隔和曲线刷新。

三个服务的分区布局和隐藏选项已停用，旧页面提交这些字段时会被拒绝，请升级后刷新页面。服务器与主页布局独立保留。升级前另外备份 manager-settings.json 中的旧分区布局与显隐选项，便于按需找回旧版展示偏好。

启动顺序只约束同时排队的服务，不强制拉起已禁用的核心。回退到 v0.9.288 之前的版本前，先将新建的多端口规则拆为多条单端口或范围规则，避免旧版无法识别。


## v0.9.325 断网保护和防火墙状态

本版同时切换 FoXray 管理和独立 DNS。使用原来的代理策略，按实际出口限流、熔断和探测。保护状态仅存在内存，不要求重写防火墙配置。核对两个进程版本、DNS 双协议及常用出口；如需回退，使用上述迁移记录同时恢复旧程序、页面及原 DNS 策略，不能手工单独切换管理程序。已确认升级成功后不要重复执行 --apply。
本包不替换外部 Xray 可执行文件，不调整 WARP。单独构建的核心不随管理端升级。见 [断网保护说明](docs/OUTAGE_GUARD_v0.9.290.md)。

## v0.9.325 管理与 WARP 独立步骤

管理程序按需构建 /api/state 并使用进程级内存策略，升级脚本不主动重启 WARP 或替换 Xray。Linux 既有 WARP 按 [受控内存步骤](warp_memory_v0.9.325_README.md) 单独执行，预先核验可回退。已有 WarpScout 0.16.1 可兼容，0.19.0 使用 JSON 输出。升级后独立核对已下载工具的发行摘要、平台及版本，备份 probe-tools/warpscout，再在无探测任务时原子替换。回退旧管理程序前先恢复配套的 WarpScout。全新安装使用 0.19.0。新增 warp_quality 表兼容旧版，无需还原历史数据库。

## v0.9.325 WARP 验证记录

从 v0.9.291 升级时保留 warp-official-results.json、warp-endpoint-results.json、warp-scout-results.json、warp-endpoints.json 及两份 SQLite 库，备份放在本机私有目录。旧正式连接失败按单次计算。冷却期在管理服务重启后仍有效，不需重新发现或切换。官方结果文件读取出错时禁止指定端点切换，先查格式、权限和磁盘，不要清空历史。确认当前隧道正常、候选标题与失败时间一致。按迁移记录回退程序、网页及独立 DNS，旧版会忽略新增字段，回退后不再执行新冷却规则。此升级无需切换 WARP、替换 WarpScout 或更新 Xray。


## 可选 Xray 单进程透明大页设置

仅 v0.9.325，在预演及应用命令末尾加 --engine-no-thp。仅支持 /opt/foxray 标准 vpm-engine 用户、simple 服务、原版 run -c 命令且未安装同名覆盖文件。预检失败即停，不与核心遥测迁移同批。会重启核心，已有连接短暂中断。安装 95-foxray-thp.conf，先执行进程级 prctl 再 exec 原程序；验收需新 PID、THP_enabled=0、保持同一代、配置和接管检查通过。随同版迁移记录回退；若覆盖文件被手工修改则拒绝覆盖。系统全局参数不变。


## v0.9.325 监控升级

从 v0.9.294 升级无需再传 --engine-no-thp。用 SQLite backup 备份监控和日志数据库并校验。沿用原延迟分项表，无需重建或回填。升级前检查模块总开关：关闭时也暂停 Xray 周期探测和依赖的自动切换。完整监控下验证 latency_phases 持续写入。回退到 v0.9.294 后不识别仅健康模式，可能恢复历史记录，须重新核对检测和优选策略。

## v0.9.305 WARP 升级兼容性

升级保留订阅地址、自动优选策略及当前隧道。使用 SQLite 在线备份保存 latency-history.sqlite3、operation-history.sqlite3 并验证 quick_check。新质量记录以协议后缀隔离新旧探测口径，无需改表。旧版本忽略新口径及 warp-udp-seeds.json 线索缓存；程序回退不需要回灌监控数据库。

## v0.9.306 兼容性

从 v0.9.305 升级不迁移 SQLite 表，不修改端点策略、官方冷却或当前连接。历史键 official-sni-reuse-v3 仅供新版评分，旧指标可回看，分时推荐从新口径重新累计。旧版本忽略新增的官方尝试列表，回退后仍可读取最后一次结果及原有计数。回退无需恢复数据库。

## v0.9.325 一次性自动复测

从 v0.9.309 常规升级，保留监控开关、手动/自动切换模式和质量历史，不增加数据库迁移或常驻服务。升级或回退前等已有检测结束。一次性任务不跨管理进程重启；已提交的质量记录保留。回退时按迁移记录恢复网页、管理和 DNS，无需回灌历史库。

v0.9.325 智能优选由服务端判断是否补测。手动应用推荐支持交叉核对的当前端口，回退仍恢复原自动设置；不写固定端口，不迁移表。升级后刷新页面，检查服务、DNS 和监控续写。

v0.9.325 统一状态卡片与统计卡片排版，调整 WARP 候选工具栏顺序。升级前确认无进行中的自动复测，验收时刷新浏览器检查卡片和按钮。

v0.9.325 修正检测失败提示图标间距，分页表格复用自动列宽。刷新页面，确认翻页后列边界稳定，并检查手动调整及恢复自动列宽。

## v0.9.325 端点复核与任务详情

从 v0.9.314 升级无需传可选迁移参数。等待现有优选或复测结束后，备份端点记录与两份历史库。按常规方式预演、应用，核验任务详情、服务、候选和监控续写。无需切换端点或恢复数据库。


## v0.9.325 旧版预置迁移（可选）

常规升级保持原策略。迁移仅支持两套手动默认源、活动 GFW、屏蔽代理 QUIC 和独立 DNS。确认现用规则、备份和业务基线后，用 root 执行 /opt/foxray/foxray --preset-maintenance preview。检查 before、after、目标差集和两套核心与 DNS 预检。暂停管理单元，保留独立 DNS、Xray 和 WARP；执行 /opt/foxray/foxray --preset-maintenance apply --preset-expected <before>，无论执行结果都重新启动管理单元。应用将正常重载 Xray，短时连接可能重建。

原规则保存在 /opt/foxray/private/preset-v0.9.316.json。回退先核对未发生后续编辑，暂停管理单元，以相同方式使用 rollback 和 <after>，恢复管理并验证 DNS、接管、网页和普通 HTTPS。禁止直接改写 config.json 或覆盖检查点。需要退回 v0.9.315 时先恢复规则并解除新增订阅引用，再走原升级记录回退。
