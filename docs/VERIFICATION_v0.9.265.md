# FoXray Gateway v0.9.265 验证记录

## 验证范围

1. **吸顶顶边平头与零抖动**：
   - 验证 `.section-shortcuts.is-stuck` 计算样式中 `border-top-width` 为 `0px`，且吸顶前后容器总高度严格相等（桌面 `50 px`、移动端 `46 px`），右上/左上角边框为笔直 90° 平头，无 45° 斜切缺角。
2. **构建与单测**：
   - 前端 `npm run build`、`check_config_sync_v0.9.265.mjs`、WSL `install_v0.9.265.sh --plan`、60 项 Python 单测及 `go vet` 全部通过。
3. **双机顺序升级验收**：
   - 先部署并验收环境 2（`172.20.18.96`），验收通过后再部署并验收环境 1（`192.168.1.8`）。
