# v0.9.326 部署与回退

目标环境：环境 1（192.168.1.8）。环境 2（172.20.18.96）不操作。

## 发布前

- 使用 `build_release_v0.9.326.py` 生成 Linux amd64 在线安装包。
- 升级前备份 `latency-history.sqlite3`、`operation-history.sqlite3`、当前配置并执行 SQLite `quick_check`。
- 预演 `upgrade_v0.9.326.py`，确认只替换 FoXray 管理程序、独立 DNS 程序和网页资源，不重启 Xray、WARP、WireGuard、dnsmasq 或 Komari。

## 环境 1

1. 记录当前版本、服务状态、管理 HTTPS、DNS 53/1053/1057 UDP/TCP、代理和 WARP 业务基线。
2. 运行 `upgrade_v0.9.326.py --archive FoXray-Gateway-v0.9.326-linux-amd64.zip --sha256 <包摘要> --apply`。
3. 验证 `/api/health` 版本、`/api/network/dns/observations`、`/api/proxy/observations` 和 `/api/system/service-memory`。
4. 使用正式构建检查实时拓扑标题单行摘要、悬停/键盘详情、异常常显，以及连接记录搜索框与快捷筛选的宽度和窄屏换行。
5. 记录 Xray/WARP/WireGuard/dnsmasq/Komari PID 是否保持、数据库写入及业务连通性。

## 回退

使用升级生成的迁移记录：

```sh
python3 upgrade_v0.9.326.py --rollback /opt/foxray/private/migration-v0.9.326-<时间>.json --apply
```

回退后再次核对管理 HTTPS、DNS 双协议、Xray/WARP/WireGuard、网页资源和实时拓扑。此次变更只影响展示层，不覆盖观测历史表。

## 实际执行结果

待环境 1 实际部署后补充迁移记录、健康接口、服务状态、DNS 双协议和浏览器验收证据。环境 2 不操作。
