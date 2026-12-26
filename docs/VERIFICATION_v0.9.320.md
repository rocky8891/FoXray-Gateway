# v0.9.320 验收

## 本地验证

- `npm run build`（frontend）：通过，包含圆角规范、TypeScript 和 Vite 正式构建。
- `node frontend/scripts/check_config_sync_v0.9.320.mjs`：通过；覆盖写入、部分草稿、规范化值、任务完成、回退和过期提示。
- `python -m unittest discover -s tests`：239 项运行，120 项跳过，无失败。
- `git diff --check`：通过。
- Go 正式 Linux amd64 二进制已使用 Go 1.27.4、`CGO_ENABLED=0` 构建；本轮未把长时间全量 Go 测试结果作为验收依据。

重点检查：DNS 和代理实时拓扑中选中路径的颜色仍可辨识，选中连线与普通连线线宽一致；未改变节点、箭头、记录、筛选、分页、采集和服务状态。

## 环境 1（192.168.1.8）

- 2026-12-26 14:35:51（北京时间）升级至 `v0.9.320`，包 SHA256 为 `0aa96634f787dc95301cbade27461aa22cfe51ca7e91400d4d8c90273e470131`；迁移记录 `migration-v0.9.320-20261226-063551.json` 标记 `verified:true`。
- `https://192.168.1.8:18443/api/health` 返回 `{"backend":"Go","dns_ready":true,"ok":true,"version":"0.9.320"}`；网页资源目录为 `/opt/foxray/releases/v0.9.320-migration-20261226-063551/web`。
- `foxray.service`、`foxray-dns.service`、`foxray-engine.service`、`warp-svc.service`、`dnsmasq.service`、`komari.service` 均 `active/enabled`；18443、18880、1053、1057 监听正常；升级回退 timer 已解除。
- 浏览器实测（环境 1 DNS 实时拓扑，桌面宽度）：普通路径和选中路径均为细线，选中路径颜色变为强调色且节点出现选中底色，未出现线宽加粗；页面页脚显示 `0.9.320`。代理拓扑样式由同一公共规则覆盖，CSS 中选中路径未再设置 `stroke-width:3.5`。
- 线上 CSS 资源 `assets/index-Bs64kPQr.css` 含拓扑连线 `stroke-width:1.4px`，未含 `stroke-width:3.5`；其他图标和摘要环的线宽不属于拓扑连线规则。
- 本轮未修改数据库、采集策略、规则、出口或服务配置；SQLite quick_check 未重复执行（本版本不涉及数据库写入）。

环境 2（172.20.18.96）不操作。
