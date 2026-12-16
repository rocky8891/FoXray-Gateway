# FoXray Gateway v0.9.269 验证记录

## 验证范围

1. **Go 后端单测与静态检查（WSL `go vet` + `go test`）**：
   - `TestDNSObservationRecordsDecisionAndNXDOMAIN`、`TestDNSObservationPrioritySnapshotAndWireRoundTrip`：验证禁用规则与 `geoip` 规则过滤不偏移后续 `P<n>` 优先级编号、版本化快照不可变隔离、`dnsRuleWire` 经 worker 编译与主进程接收端回挂快照全链路正确、`DNS例外` 与 `default` 兜底展示准确。
   - `TestGeoViewQueryPaginationAndSearch`：验证 `GET /api/rulesets/geo` 的 `kind`/`tag`/`q`/`page`/`page_size` 分页过滤、大小写不敏感子串搜索、未知标签返回 `tag_found=false` 与规则库未安装返回 `installed=false`。
   - 同步回归 `TestGeoSharedStrategy`、`TestGeoTransfer`、`TestProxyRuleSnapshot`、`TestWarpAttribution`、`TestDNSWorkerProjection`、`TestV2rayNG`，全部通过。
2. **前端构建与配置同步检查**：
   - `npm --prefix frontend run build`（含 `check_radius_v0.9.269.mjs`、`tsc -b`、`vite build`）与 `node frontend/scripts/check_config_sync_v0.9.269.mjs` 全部通过，0 报错。
3. **Playwright 真实构建产物 UI 验收（`frontend/dist`）**：
   - **DNS 命中规则详情弹窗**：点击 `P1 · 规则分流 · 代理Google` 按钮直接打开「命中规则详情」，展示 `GeoSite 标签 (google)` 与上游分流目标；点击「返回查询详情」可切回完整查询详情。
   - **GeoSite 标签联动弹窗**：点击规则表中的 `google` 标签打开联动弹窗，实时展示共享规则库展开后的实际域名列表与总条数，搜索 `youtube` 触发 `GET /api/rulesets/geo?kind=geosite&tag=google&q=youtube&page=1&page_size=50` 并精准过滤。
   - **全局设置胶囊目录栏**：实测 `.section-shortcut-pill` 高度 `42px`、带 `1px` 实线边框与实体按钮底色，与「DNS分流」按钮高度及视觉完全对齐，截图复核无错位或裁切。
   - **服务监控 3 子页面胶囊目录栏**：进入「监控 → Xray」确认顶部显示 `流量监控` / `延迟监控` / `活动连接` 三枚 `42px` 胶囊按钮且无旧「监控视图」下拉框，点击各胶囊准确切换对应子页面，0 页面错误。
4. **本地发版校验与打包**：
   - `bash -n install_v0.9.269.sh`、`bash install_v0.9.269.sh --plan`、`python3 -m unittest discover -s tests -v`、交叉编译 Linux `amd64` 二进制、`build_release_v0.9.269.py`、`package_project_v0.9.269.py` 及 `SHA256SUMS.txt` 校验全部通过。
5. **双机顺序升级与现场验收**：
   - 严格先升级并 100% 验收环境 2（`172.20.18.96`），全部通过后再升级并验收环境 1（`192.168.1.8`）。
