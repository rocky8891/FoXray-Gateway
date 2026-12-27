# v0.9.327 部署与回退

目标环境：环境 1（192.168.1.8）。环境 2（172.20.18.96）不操作。

## 发布前

- 使用 `build_release_v0.9.327.py` 生成 Linux amd64 在线安装包。
- 升级前备份 `latency-history.sqlite3`、`operation-history.sqlite3`、当前配置并执行 SQLite `quick_check`。
- 预演 `upgrade_v0.9.327.py`，确认只替换 FoXray 管理程序、独立 DNS 程序和网页资源，不重启 Xray、WARP、WireGuard、dnsmasq 或 Komari。

## 环境 1

1. 记录当前版本、服务状态、管理 HTTPS、DNS 53/1053/1057 UDP/TCP、代理和 WARP 业务基线。
2. 运行 `upgrade_v0.9.327.py --archive FoXray-Gateway-v0.9.327-linux-amd64.zip --sha256 <包摘要> --apply`。
3. 验证 `/api/health` 版本、`/api/network/dns/observations`、`/api/proxy/observations` 和 `/api/system/service-memory`。
4. 使用正式构建检查实时拓扑标题单行摘要、悬停/键盘详情、异常常显，以及连接记录搜索框与快捷筛选的宽度和窄屏换行。
5. 记录 Xray/WARP/WireGuard/dnsmasq/Komari PID 是否保持、数据库写入及业务连通性。

## 回退

使用升级生成的迁移记录：

```sh
python3 upgrade_v0.9.327.py --rollback /opt/foxray/private/migration-v0.9.327-<时间>.json --apply
```

回退后再次核对管理 HTTPS、DNS 双协议、Xray/WARP/WireGuard、网页资源和实时拓扑。此次变更只影响展示层，不覆盖观测历史表。

## 实际执行结果

- 环境 1（192.168.1.8）已于北京时间 2026-12-27 10:46 左右完成 v0.9.325 → v0.9.327 升级，迁移记录为 `/opt/foxray/private/migration-v0.9.327-20261227-024625.json`，`verified=true`；包 SHA256 为 `007fed8f2fbd72a92fc3dc4876f4adc9cdabb52a939c61209c4818f762ba5409`。
- `http://127.0.0.1:18880/api/health` 与 `https://192.168.1.8:18443/api/health` 均返回 `HTTP 200`、`ok=true`、`dns_ready=true`、`version=0.9.327`。
- `foxray.service`、`foxray-dns.service`、`foxray-engine.service`、`warp-svc.service`、`dnsmasq.service`、`komari.service` 均为 `active/enabled`，`systemctl --failed` 为 0。Xray PID `1106244`、WARP PID `1469126`、dnsmasq PID `963`、Komari PID `1072` 保持，管理与 DNS worker 按升级流程更新。
- 管理 HTTPS 18443、HTTP 18880 监听正常；DNS 53、1053、1057 的 UDP/TCP `dig example.com A` 均取得应答。首页静态资源通过 HTTPS `HTTP/2 200` 返回。
- 连接记录搜索框和快捷筛选的正式构建样式已纳入包并通过构建检查；拓扑摘要与工具栏的生产真实数据视觉复核受当前管理页面需要登录及 HTTPS 证书名称不匹配限制，未修改现场认证或证书配置。源码构建、定向 Go 回归、包清单与升级后接口验收通过。
- 环境 2（172.20.18.96）未操作。
