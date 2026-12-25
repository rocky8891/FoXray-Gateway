# v0.9.318 部署与回退

本版只部署环境 1（192.168.1.8），环境 2 未操作。改动为 WARP 候选清理资格和候选表末页高度，不替换 Xray、WARP 或 WireGuard，不迁移业务配置。

2026-12-25 北京时间 13:09:47，环境 1 从 v0.9.317 升级到 v0.9.318。使用运行包 `FoXray-Gateway-v0.9.318-linux-amd64.zip`，SHA256：`51f7bc23a222957031bcd92ced4559b0084a118ea7fd20d7da0623d08c068e59`。升级前健康接口为 v0.9.317，五个关键服务均 active，无 armed 或 awaiting_confirmation 网络计划；预演通过。

升级脚本返回 `updated:true`、`verified:true`、`forwarding_semantics_unchanged:true`，核心遥测未迁移，未重启 Xray、WARP 或 dnsmasq。迁移记录：`/opt/foxray/private/migration-v0.9.318-20261225-050947.json`；升级捕获记录：`/opt/foxray/private/capture-upgrade-v0.9.318-20261225-050947.json`；监控设置备份：`/opt/foxray/private/migration-v0.9.318-20261225-050947.monitor-items-backup`；独立 DNS 策略备份：`/opt/foxray/private/migration-v0.9.318-20261225-050947.dns-policy-backup`。回退目标仍为 `/opt/foxray/releases/v0.9.317-migration-20261224-070537/`。

升级后管理与独立 DNS 健康接口均返回 v0.9.318、`dns_ready:true`；`foxray.service`、`foxray-dns.service`、`foxray-engine.service`、`warp-svc.service`、`dnsmasq.service` 均 active。Xray PID 1106244、WARP PID 220322、dnsmasq PID 963 保持；独立 DNS PID 1267494，监听 1053/1057。53、1053、1057 的 UDP/TCP 检查共 12/12 成功，普通 HTTPS 业务检查通过，HTTPS 管理入口 18443 返回 200。

前端正式资源 178 个，页面资源包含失败端点清理和末页高度修复。监控库 `latency-history.sqlite3` quick_check=ok，操作库 `operation-history.sqlite3` quick_check=ok；WAL 仍在更新。系统错误级日志为 0。升级后回退定时器均已解除，未执行回退。

回退命令（仅适用于没有后续升级或配置变更时）：

```sh
python3 -I -S /opt/foxray/private/deploy-v0.9.318-<目录>/upgrade_v0.9.318.py --rollback /opt/foxray/private/migration-v0.9.318-20261225-050947.json --apply
```
