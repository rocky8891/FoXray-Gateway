# v0.9.319 部署与回退

本版目标环境：环境 1（192.168.1.8）。环境 2（172.20.18.96）不操作。

部署前基线：环境 1 管理健康接口为 v0.9.318，foxray、独立 DNS、Xray、WARP、dnsmasq、Komari 均 active；磁盘可用空间约 61 GiB。

部署动作：使用 `upgrade_v0.9.319.py` 先预演，再创建 v0.9.318 回退点和 SQLite 备份，确认管理、DNS、普通 HTTPS 与转发状态后应用。除管理程序和前端资源外，不重启 Xray、WARP、dnsmasq，不修改业务规则和外部核心。

部署结果与时间、包 SHA256、迁移记录、服务状态、DNS 双协议、管理入口和业务验收将在完成后追加。

回退命令：

```sh
python3 upgrade_v0.9.319.py --rollback /opt/foxray/private/migration-v0.9.319-<目录>/migration.json --apply
```