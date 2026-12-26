# v0.9.320 验收

## 本地验证

- `go test ./...`（backend）：通过后记录实际结果。
- `npm run build`（frontend）：通过，包含圆角规范、TypeScript 和 Vite 正式构建。
- `node frontend/scripts/check_config_sync_v0.9.320.mjs`：通过后记录实际结果。
- `python -m unittest discover -s tests`：通过后记录实际结果。
- `git diff --check`：通过。

重点检查：DNS 和代理实时拓扑中选中路径的颜色仍可辨识，选中连线与普通连线线宽一致；未改变节点、箭头、记录、筛选、分页、采集和服务状态。

## 环境 1（192.168.1.8）

（部署完成后填写版本、时间、包 SHA256、健康接口、服务状态、网页链接、SQLite quick_check 和浏览器实测结果。）

环境 2（172.20.18.96）不操作。
