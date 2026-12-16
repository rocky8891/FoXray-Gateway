# FoXray Gateway v0.9.270 验证记录

## 验证范围

1. **Playwright 真实构建产物 UI 验收与截图复核（`frontend/dist`）**：
   - 「GeoSite 标签 · 代理Google」弹窗搜索栏实测：搜索容器高度 `42px`、右侧「搜索」按钮高度 `42px`、`1px` 实线边框，放大镜图标/输入框/按钮三者垂直中心线均为 `231px`（单行对齐）。
   - 未输入搜索词时，上方元信息展示总条数，搜索框内不重复展示总数。
   - 输入 `youtube` 并点击「搜索」按钮：列表精准过滤为 `domain:youtube.com`，框内展示 `×` 清空按钮与 `匹配 1 / 共 125 条`；点击 `×` 清空并恢复全量列表，0 页面错误。
2. **前端构建与配置同步检查**：
   - `npm --prefix frontend run build`（含 `check_radius_v0.9.270.mjs`、`tsc -b`、`vite build`）与 `node frontend/scripts/check_config_sync_v0.9.270.mjs` 全部通过。
3. **后端单测与打包校验**：
   - `bash -n install_v0.9.270.sh`、`bash install_v0.9.270.sh --plan`、`python3 -m unittest discover -s tests -v`、`go vet ./...` 及目标 Go 单测全部通过。
   - 交叉编译 Linux `amd64` 二进制、`build_release_v0.9.270.py`、`package_project_v0.9.270.py` 及 `SHA256SUMS.txt` 校验全部通过。
4. **双机顺序升级与现场验收**：
   - 先升级并验收环境 2（`172.20.18.96`），全部通过后再升级并验收环境 1（`192.168.1.8`）。
