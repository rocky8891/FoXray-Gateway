# v0.9.320 部署与回退

本版目标环境：环境 1（192.168.1.8）。环境 2（172.20.18.96）不操作。

本版为前端与设计规范修复。变更范围仅包括 DNS/代理实时拓扑连线高亮线宽和 UI 设计规范；不修改采集、存储、规则、出口、服务配置或外部核心。正式升级使用 `upgrade_v0.9.320.py`，保留 v0.9.319 作为直接回退点。

部署前先运行升级预演，核对归档 SHA256、当前健康接口、DNS worker、核心服务和业务 HTTPS；应用时创建 v0.9.319 回退记录。除管理服务和前端资源外，不主动重启 Xray、WARP、dnsmasq 或 Komari。

## 环境 1 部署记录

- 北京时间 2026-12-26 14:35:51 完成从 v0.9.319 到 v0.9.320 的正式升级；环境 2（172.20.18.96）未操作。
- 在线包 SHA256：`0aa96634f787dc95301cbade27461aa22cfe51ca7e91400d4d8c90273e470131`。
- 迁移记录：`/opt/foxray/private/migration-v0.9.320-20261226-063551.json`，记录 `verified: true`，回退定时器已解除，`/opt/foxray/web` 指向 `v0.9.320-migration-20261226-063551/web`。
- `/api/health`（HTTPS 18443）返回 `ok:true`、`version:0.9.320`、`dns_ready:true`；管理 HTTPS 18443、HTTP 18880、DNS TCP/UDP 1053 和本地 TCP/UDP 1057 均在监听。
- `foxray.service`、`foxray-dns.service`、`foxray-engine.service`、`warp-svc.service`、`dnsmasq.service`、`komari.service` 均为 `active` 且 `enabled`。未重启 Xray、WARP、dnsmasq 或 Komari。
- 环境 1 页面实测 DNS 实时拓扑：普通连线与选中连线均保持细线，选中路径只使用绿色颜色/背景与路径筛选表达，没有加粗；页面显示版本 `0.9.320`。

## 回退

```sh
python3 upgrade_v0.9.320.py --rollback /opt/foxray/private/migration-v0.9.320-<时间>/migration.json --apply
```

回退后重新核对 `/api/health`、管理 HTTPS、DNS 双协议、Xray/WARP/dnsmasq 状态和网页资源链接。环境 2 不执行本次变更。
