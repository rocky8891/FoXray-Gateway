# v0.9.320 部署与回退

本版目标环境：环境 1（192.168.1.8）。环境 2（172.20.18.96）不操作。

本版为前端与设计规范修复。变更范围仅包括 DNS/代理实时拓扑连线高亮线宽和 UI 设计规范；不修改采集、存储、规则、出口、服务配置或外部核心。正式升级使用 `upgrade_v0.9.320.py`，保留 v0.9.319 作为直接回退点。

部署前先运行升级预演，核对归档 SHA256、当前健康接口、DNS worker、核心服务和业务 HTTPS；应用时创建 v0.9.319 回退记录。除管理服务和前端资源外，不主动重启 Xray、WARP、dnsmasq 或 Komari。

## 环境 1 部署记录

（部署完成后填写北京时间、在线包 SHA256、迁移记录路径和验收结果。）

## 回退

```sh
python3 upgrade_v0.9.320.py --rollback /opt/foxray/private/migration-v0.9.320-<时间>/migration.json --apply
```

回退后重新核对 `/api/health`、管理 HTTPS、DNS 双协议、Xray/WARP/dnsmasq 状态和网页资源链接。环境 2 不执行本次变更。
