# FoXray Gateway v0.9.272 验证记录

## 验证范围

1. **Playwright 真实构建产物 UI 验收与截图复核（`frontend/dist`）**：
   - **「设置 → 监控」**：确认 `.module-tab-dropdown` 数量为 `0`，顶部 `监控` 为标准标签按钮，下方展示 5 枚 `42px` 胶囊按钮（`主页` / `服务器` / `Xray` / `WARP` / `WireGuard`），点击 `Xray` 正确切换子页；滚动吸顶触发 `.is-stuck`（底层卡片 `border-radius: 0px`、`border-top-width: 0px`，内部胶囊保留 `6px` 圆角）。
   - **「监控 → 设置」**：确认同样移除下拉框并复用同一套悬浮胶囊工具栏，点击切换与吸顶样式正常，0 页面错误。
2. **前端构建与配置同步检查**：
   - `npm --prefix frontend run build`（含 `check_radius_v0.9.272.mjs`、`tsc -b`、`vite build`）与 `node frontend/scripts/check_config_sync_v0.9.272.mjs` 全部通过。
3. **后端单测与本地打包校验**：
   - `bash -n install_v0.9.272.sh`、`bash install_v0.9.272.sh --plan`、`python3 -m unittest discover -s tests -v`、`go vet ./...` 与针对性 Go 单测全部通过；完成 Linux `amd64` 交叉编译与三包构建校验。
4. **双机顺序升级与现场验收**：
   - 先升级并验收环境 2（`172.20.18.96`），全部通过后再升级并验收环境 1（`192.168.1.8`）。
