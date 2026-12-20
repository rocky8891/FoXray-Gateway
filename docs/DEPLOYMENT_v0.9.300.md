
# FoXray Gateway v0.9.300 部署

环境 1（192.168.1.8）由 v0.9.299 升级。按[升级手册](../upgrade_v0.9.300_README.md)在线备份监控和操作日志数据库，校验程序与升级入口，预演通过后应用。使用内置看门狗，验收管理与 DNS 运行文件、网页资源、直连、代理、WARP、历史续写及策略摘要。无需手工重建规则和迁移业务数据。

## 北京时间 2026-12-20 10:06:18 · 环境 1

本地构建提交 `293dca8`。升级前对监控及操作日志数据库做 SQLite 在线备份并通过 quick_check。运行包和两个 Python 文件在预演和应用前分别核对 SHA256。管理程序与独立 DNS 升级至 v0.9.300，无核心迁移或 THP 调整。环境 2 未部署。

| 文件 | SHA256 |
|---|---|
| FoXray-Gateway-v0.9.300-linux-amd64.zip | `d33861a79dc91626dde7963440a5802406d023a11acf8acf8045bdabbfbed661` |
| upgrade_v0.9.300.py | `3dec2a19ffe56c9d17e795d69ce4a1b093db75a9bef4cf1f61f83f2053a3c248` |
| dns_unification_v0.9.300.py | `29667cc3126ce9c54412934ea36e8ffc11d4f5d59a4b3643393bf2676a8ab881` |
| foxray_v0.9.300 | `703293e975f81dbdbb9069cc1234e90676bebbaac3d424f60cc4aca2a65f2dda` |
| FoXray-Gateway-v0.9.300-source.zip | `42458db32e0495b87879af53da19663712f07d962ee1297c400ab6d3a2d948fc` |

仅在需要回退时，于环境 1 执行：

~~~sh
python3 -I -S /opt/foxray/private/deploy-v0.9.300-8nwsgb9m/upgrade_v0.9.300.py --rollback /opt/foxray/private/migration-v0.9.300-20261220-020603.json --apply
~~~

数据库备份位于同一私有部署目录。本版没有变更监控库结构。回退后确认健康接口、管理网页、DNS、业务出口和历史记录。详见[验收](VERIFICATION_v0.9.300.md)。
