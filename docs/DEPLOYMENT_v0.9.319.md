# v0.9.319 部署与回退

本版目标环境：环境 1（192.168.1.8）。环境 2（172.20.18.96）不操作。

部署前基线：环境 1 管理健康接口为 v0.9.318，foxray、独立 DNS、Xray、WARP、dnsmasq、Komari 均 active；磁盘可用空间约 61 GiB。

部署动作：使用 `upgrade_v0.9.319.py` 先预演，再创建 v0.9.318 回退点和 SQLite 备份，确认管理、DNS、普通 HTTPS 与转发状态后应用。除管理程序和前端资源外，不重启 Xray、WARP、dnsmasq，不修改业务规则和外部核心。

部署结果（北京时间 2026-12-26 12:43:05）：升级脚本预演与正式应用均通过，返回 `updated:true`、`verified:true`、`forwarding_semantics_unchanged:true`、`core_telemetry_migrated:false`。在线包 SHA256 为 `1b8fdb5733125363bc32a84483584fe2eb4c287f43c05e74ac3bf51c050d7e17`。迁移记录为 `/opt/foxray/private/migration-v0.9.319-20261226-044305.json`，保留 v0.9.318 回退目录。

回退命令：

```sh
python3 upgrade_v0.9.319.py --rollback /opt/foxray/private/migration-v0.9.319-<目录>/migration.json --apply
```

## 环境 1 实测结果

- `/api/health` 返回 `ok:true`、`version:0.9.319`、`dns_ready:true`。
- `foxray.service`、`foxray-dns.service`、`foxray-engine.service`、`warp-svc.service`、`dnsmasq.service`、`komari.service` 均 active 且 enabled。
- Xray PID 1106244、WARP PID 220322、dnsmasq PID 963 未变化；管理 PID 1439183，DNS worker PID 1439068。
- DNS worker 1053/1057 监听正常；dnsmasq 53 的 127.0.0.1、192.168.1.8、10.24.255.1 UDP/TCP 监听保留。
- 管理 HTTPS `https://192.168.1.8:18443/api/health` 返回 200；未登录的观测接口返回 401。
- `latency-history.sqlite3` 与 `operation-history.sqlite3` 的 `PRAGMA quick_check` 均为 `ok`；升级保护 timer 已 inactive。
- `/opt/foxray/web` 指向 v0.9.319 release，包含 178 个前端资源；静态资源包含 `DNS 推断`、`快捷筛选` 和 `100000` 容量标记。
- 现场未修改规则、节点、DNS 策略、Xray、WARP 或 WireGuard；环境 2 未操作。