# FoXray Gateway v0.9.248 验证记录

## 验证范围

1. **版本状态卡片与防火墙规则概览悬浮一致性**
   - 全局设置（FoXray）、Xray、WARP、WireGuard 的版本状态卡片默认 `background: var(--status-card-bg)`、`border: 1px solid transparent`，鼠标悬浮后仅边框切换为 `var(--line)`，与服务状态卡片一致。
   - 防火墙「规则概览」未选中统计卡默认透明边框，悬浮切换为 `var(--line)`；选中态保留主题绿边框；禁用态不触发边框变化。
2. **服务管理与版本管理卡片尺寸与字号对齐**
   - 在 Playwright 桌面（1920px 深色）与移动（390px 浅色）下核对服务管理与版本管理卡片：`min-height: 86px`、`padding: 14px`、`gap: 12px`，标签 `12px / 18px`，数值 `15px / 22px`，与「代理实时状态」卡片计算样式一致。
3. **DNS 诊断字段顺序**
   - 「网关本机」顺序：`查询域名` → `查询协议` → `DNS 服务器` → `诊断路径` → `诊断来源`。
   - 「LAN PC 模拟」顺序：`查询域名` → `查询协议` → `客户端 DNS（电脑实际填写）` → `入口接口` → `模拟源端口` → `诊断来源` → `客户端 IP`。
4. **工程完整性与双机顺序验收**
   - 前端构建（`check_radius_v0.9.248.mjs` + `tsc -b` + `vite build`）与 `check_config_sync_v0.9.248.mjs` 通过。
   - WSL Linux 下 `install_v0.9.248.sh --plan`、Python 单元测试、Go 全量测试通过。
   - 先部署并验收环境 2（`172.20.18.96`，WARP 单独接管），验收通过后再部署并验收环境 1（`192.168.1.8`，Xray 接管）。
