# FoXray Gateway v0.9.247 验证记录

日期：2026-12-13。范围：v0.9.247 图标体系更新、WARP 设置代理跳转卡片、全站状态卡片与防火墙状态绿色高亮、共享规则库「标签内容预览」外置标题对齐、连接观测详情「命中规则」绿色超链接，以及 WARP 隧道类型与候选端点列表区分 `MASQUE TCP` / `MASQUE UDP` / `WireGuard UDP`。

## 变更验证摘要

1. **自定义 SVG 图标与目录同步**：
   - 更新 `ExtraDNSRulesIcon`（额外 DNS 转发规则）、`DomainProtocolIcon`（域名识别与协议）、`SystemDNSIcon`（系统 DNS）与 `BackupIcon` / `ConfigBackupIcon`（Xray 备份、节点与订阅备份、全局设置配置备份），全部跟随 `currentColor`，不引入硬编码固定色，并同步更新 `docs/ICONS.md` 与 `docs/icons/*.svg`。
2. **界面布局、状态高亮与链接规范**：
   - `WARP → 设置` 在服务管理下方新增 `60 px` 紧凑「代理设置 → 前往代理」入口卡片，点击直接导航至一级「代理」页面。
   - 防火墙顶栏（管理工具、开机启动、规则读取完整、最近读取）、默认区域、绑定接口与允许服务，服务管理与版本卡（服务名称、运行状态、开机自启、当前版本、最新版本、最近检查、已启用自动检查），以及 WARP 已连接隧道状态与有效检测指标统一采用主题绿色高亮；停用、关闭、未测和异常保持橙红或弱化色，防火墙「规则概览」保留绿/蓝/紫/橙四色分类计数。
   - 「共享规则库」弹窗将「标签内容预览」移至 `42 px` 状态框外，与「更新来源」「GeoIP 匹配」共用 `<Field>` 标题字号与左边线对齐；「连接观测详情」弹窗内「命中规则」统一为绿色连续下划线文字超链接。
3. **WARP 隧道类型与候选端点 TCP / UDP 区分**：
   - 后端 `warpTunnelTransport` 与 `scoutStatus` 区分 `MASQUE TCP`、`MASQUE UDP` 与 `WireGuard UDP`，跨协议切换时清理其他协议残留 `current` 标记，并为每条候选记录补齐 `protocol` 与 `transport`，同时支持跨协议批量 `scan`。
   - 前端「WARP 隧道管理 → 隧道类型」直接显示 `MASQUE TCP` / `MASQUE UDP` / `WireGuard UDP`；「候选端点」列表合并展示各协议已发现候选，新增「隧道类型」列，支持列头筛选、排序及按行/跨协议复测与切换。

## 构建、自动化测试与 UI 验证

| 验证项 | 结果与范围 |
| --- | --- |
| Go 单元测试 | Linux `go -C backend test ./... -count=1` 全包通过 |
| Go 竞态检测 | Linux `go -C backend test -race ./internal/gateway`（WARP 传输分类、候选状态、DNS 与观测策略）通过 |
| Python 升级与回退测试 | Linux `python3 -m unittest discover -s tests -v` 42 项（39 项通过，3 项历史归档脚本按既有逻辑跳过） |
| 安装脚本静态与计划检查 | `bash -n install_v0.9.247.sh` 与 `bash install_v0.9.247.sh --plan` 通过 |
| 配置同步与圆角令牌检查 | `check_config_sync_v0.9.247.mjs` 与 `check_radius_v0.9.247.mjs` 通过 |
| 正式前端构建 | `npm --prefix frontend run build`（`tsc -b` + `vite build`）通过 |
| 浏览器 UI 验收（Playwright） | 1920×1080 深色与 390×844 浅色窄屏：逐项核验 4 枚新图标渲染、WARP 设置「前往代理」跳转、防火墙与服务/版本状态卡片绿色高亮、共享规则库「标签内容预览」框外标题对齐、连接观测详情绿色超链接、WARP 隧道类型与候选端点 `MASQUE TCP` / `MASQUE UDP` 列及筛选，页面控制台零异常 |

## 生产环境滚动升级与验收顺序

本地发行包生成并校验 SHA-256 后，按既定顺序依次通过 `upgrade_v0.9.247.py`（带 300 秒独立看门狗自动回退）升级并执行实时业务验收：**先环境 2（`172.20.18.96`），验收通过后再环境 1（`192.168.1.8`）**，保持原有分流配置、接管状态及环境 1 已停用 WARP 状态不变。
