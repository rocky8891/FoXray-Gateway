# FoXray Gateway v0.9.246 验证记录

日期：2026-12-12。范围：v0.9.246 新增「DNS 上游传输协议优先级配置（`dns_upstream_transport`）」、「DNS 查询记录『解析 IP』列与完整窗口筛选/排序」及「DNS 查询详情弹窗 42 px 复制按钮规范化」。

## 变更验证摘要

1. **DNS 上游传输协议优先级（`dns_upstream_transport`）**：
   - 覆盖 `udp_prefer`（默认，UDP 优先、收到 `TC=1` 截断标志自动转 TCP）、`tcp_prefer`（TCP 优先、TCP 超时/拒绝/失败在预算内自动回退 UDP，尝试协议记录 `tcp→udp`）、`udp_only`（仅 UDP，收到截断不转 TCP）、`tcp_only`（仅 TCP，失败不回退 UDP）四种真实本地 UDP/TCP DNS 套接字回归测试。
   - 配置校验覆盖 `/api/config` 与 `/api/network/dns/policy`，拒绝非法枚举值；仅修改 `dns_upstream_transport` 时刷新系统/LAN/WARP 解析器策略快照并清理 `dnsmasq` 缓存，不触发 `foxray-engine.service` 重启。
   - 经 Xray 核心 HTTP `CONNECT` 转发的代理上游保持固定 TCP 传输，界面 `ⓘ` 说明与文档一致。
2. **DNS 查询记录「解析 IP」列与详情弹窗**：
   - `/api/network/dns/observations` 列表项输出 `answers` 与提取自 `A`/`AAAA` 应答的 `answer_ips`；前端在「类型」列后展示「解析 IP」（有 IP 显示逗号分隔地址，无 IP 回退展示 CNAME 等应答摘要或 `—`），悬浮 `title` 展示完整 RRset。
   - 完整保留窗口支持 `f_answers` 列筛选与 `sort=answers` 排序，先过滤、汇总拓扑并排序后再分页。
   - 「DNS 查询详情」弹窗底部统一为 `42 px`「复制详情」按钮（移除旧「完成」按钮），右上角关闭按钮保持 `32×32 px`，点击复制后保持弹窗开启并切换“已复制”反馈。

## 构建、自动化测试与 UI 验证

| 验证项 | 结果与范围 |
| --- | --- |
| Go 单元测试 | Linux `go -C backend test ./... -count=1` 全包通过 |
| Go 竞态检测 | Linux `go -C backend test -race ./internal/gateway`（DNS 传输模式、LAN/系统解析器、观测窗口与策略校验）通过 |
| Python 升级与回退测试 | Linux `python3 -m unittest discover -s tests -v` 42 项（39 项通过，3 项历史归档脚本按既有逻辑跳过） |
| 安装脚本静态与计划检查 | `bash -n install_v0.9.246.sh` 与 `bash install_v0.9.246.sh --plan` 通过 |
| 配置同步与圆角令牌检查 | `check_config_sync_v0.9.246.mjs` 与 `check_radius_v0.9.246.mjs` 通过 |
| 正式前端构建 | `npm --prefix frontend run build`（`tsc -b` + `vite build`）通过 |
| 浏览器 UI 验收（Playwright） | 1920×1080 深色与 390×844 浅色窄屏：验证「解析 IP」列渲染与悬浮完整 RRset、「DNS 查询详情」弹窗 `42 px` 复制按钮与 `32 px` 关闭按钮、「上游传输协议」`42 px` 下拉框与「直连上游」等宽对齐、切页草稿保留、保存请求负载及零横向溢出，页面控制台零异常 |

## 生产环境滚动升级与验收顺序

正式发行包生成并校验 SHA-256 后，按既定顺序依次通过 `upgrade_v0.9.246.py`（带 300 秒独立看门狗自动回退）升级并执行实时业务验收：

1. **先升级并验收环境 2**，确认管理服务 `/api/health` 版本为 `0.9.246`、原有接管/WARP/DNS 配置未篡改、无残留待确认回退定时器、系统/策略 DNS 查询正常且实时观测返回 `answer_ips`、普通 HTTPS 连通正常。
2. **环境 2 全部通过后再升级并验收环境 1**，确认 Xray 接管、原有节点与已停用 WARP 状态保持不变、`vpm-tun` 的 `rp_filter=2`、系统/策略 DNS 与普通 HTTPS 连通正常。

运行配置、私有备份与现场原始日志仅保留在各服务器 `/opt/foxray/private/` 目录，不进入公开源码或发行资产。
