# FoXray Gateway v0.9.264 验证记录

## 验证范围

1. **胶囊圆角与吸顶零缝隙**：
   - 验证 `.section-shortcut-pill` 与 `.section-shortcuts-drafts > summary` 的 `border-radius` 为 `4px`（`var(--radius-xs)`）。
   - 验证滚动后 `.section-shortcuts` 获得 `.is-stuck` 类，贴顶偏移 `0 px`（相对 `.page-scroll` 顶部），顶部圆角为 `0px`，保留 `96%` 半透明背景与毛玻璃效果，上方 0 缝隙不漏出下层内容；滚回顶部后自动撤销 `.is-stuck` 恢复卡片圆角。
2. **构建与单测**：
   - 前端 `npm run build`、`check_config_sync_v0.9.264.mjs`、WSL `install_v0.9.264.sh --plan`、60 项 Python 单测及 `go vet` 全部通过。
3. **双机顺序升级验收**：
   - 先部署并验收环境 2（`172.20.18.96`），验收通过后再部署并验收环境 1（`192.168.1.8`）。
