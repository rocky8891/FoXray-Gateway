# FoXray Gateway v0.9.271 验证记录

## 验证范围

1. **Playwright 真实构建产物 UI 验收与截图复核（`frontend/dist`）**：
   - **DNS/代理分流操作栏（`.lane-actions`）**：未吸顶 `border-radius: 6px`、`border-top-width: 1px`；滚动吸顶触发 `.is-stuck` 后 `border-radius: 0px`、`border-top-width: 0px`，内部按钮保持 `6px` 圆角；滚回顶部自动恢复 `6px`。
   - **服务监控 3 子页面目录栏（`.monitoring-module-page .section-shortcuts`）**：未吸顶 `6px`；吸顶触发 `.is-stuck` 后 `0px` 且无顶边，内部胶囊保持 `6px`；滚回顶部自动恢复。
   - **全局设置快速定位栏（`.section-shortcuts`）**：未吸顶 `6px`；吸顶触发 `.is-stuck` 后 `0px` 且无顶边，内部胶囊保持 `6px`；滚回顶部自动恢复。
   - 3 处吸顶态截图目视复核无缺角、无错位、0 页面错误。
2. **前端构建与配置同步检查**：
   - `npm --prefix frontend run build`（含 `check_radius_v0.9.271.mjs`、`tsc -b`、`vite build`）与 `node frontend/scripts/check_config_sync_v0.9.271.mjs` 全部通过。
3. **后端单测与本地打包校验**：
   - `bash -n install_v0.9.271.sh`、`bash install_v0.9.271.sh --plan`、`python3 -m unittest discover -s tests -v`、`go vet ./...` 与针对性 Go 单测全部通过；完成 Linux `amd64` 交叉编译与三包构建校验。
4. **双机顺序升级与现场验收**：
   - 先升级并验收环境 2（`172.20.18.96`），全部通过后再升级并验收环境 1（`192.168.1.8`）。
