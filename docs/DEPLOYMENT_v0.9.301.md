# FoXray Gateway v0.9.301 部署

环境 1（192.168.1.8）从 v0.9.300 升级。按[升级手册](../upgrade_v0.9.301_README.md)核对版本、服务、转发和网络基线，在线备份监控及操作日志数据库并检查完整性。验证安装包和两个 Python 入口的 SHA256，预演后通过带自动回退的升级入口应用。

本版调整界面。无需重建分流规则或迁移数据库。检查管理及 DNS 运行程序、线上网页资源、DNS 和业务出口、保存的策略和历史采集。手动回退使用本次升级实际生成的私有迁移记录，复验方法见[验收](VERIFICATION_v0.9.301.md)。

## 环境 1 · 北京时间 2026-12-20 10:36:17

本地构建提交 `45851d1`。升级前在私有部署目录完成监控和操作日志两库的 SQLite 在线备份，quick_check 均通过。安装包与两个 Python 文件在预演和应用前分别核验 SHA256。升级器确认转发语义保持，未迁移核心遥测或调整 THP。管理进程和独立 DNS 运行 v0.9.301。环境 2 未部署。

| 文件 | SHA256 |
|---|---|
| FoXray-Gateway-v0.9.301-linux-amd64.zip | `30b82c0e5b282d29a767cd741adfd81620292997ae570c82647debfbf99c9c6d` |
| upgrade_v0.9.301.py | `ce35d464b89935f4cc57ddb2c7393519be25df23c336129f6f6fc48d38dc19fe` |
| dns_unification_v0.9.301.py | `24408f6755618498fa832639826d14781f85caaf8bb68ee7aa35f63c322734f1` |
| foxray_v0.9.301 | `de5ec1d4f323fbadfd4e8bf0340fdb320b155a531ab58903ce495edf8dba6c04` |
| FoXray-Gateway-v0.9.301-source.zip | `28d2f4dd993947d0fee3a5e0d5fda3fe8efdbeb8fff2d2d6f84c81d5deb44508` |

仅在需要回退至 v0.9.300 时，在环境 1 执行：

~~~sh
python3 -I -S /opt/foxray/private/deploy-v0.9.301-3sn9m1ul/upgrade_v0.9.301.py --rollback /opt/foxray/private/migration-v0.9.301-20261220-023558.json --apply
~~~

本版未改变数据库结构。回退后核对管理和 DNS 健康状态、网页资源、出口与监控历史续写。
