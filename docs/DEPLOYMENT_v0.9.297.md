# FoXray Gateway v0.9.297 部署

从 v0.9.296 升级。按环境 1 → 环境 2 实施，前一台验收后再操作下一台。先在线备份监控库和操作日志库到各机的私有目录并执行 quick_check，再校验在线包、升级脚本和 DNS 模块，按[升级与回退](../upgrade_v0.9.297_README.md)预演后应用。

本次延迟图调整不涉及数据库结构或监控策略变更。原 Xray 核心、WARP 与转发设置保持。升级后核对管理及独立 DNS 进程、网页、实际出口和各自启用的监控。需要回退时使用本机本次迁移记录，不跨机复用。

## 双环境部署 · 北京时间 2026-12-20

构建提交 `bc6e917`，两机使用同一 Linux amd64 包。升级前逐机在线备份两库，quick_check 通过。安装包与两个入口脚本在预演和执行时分别验证 SHA256。未执行核心遥测迁移或调整 THP。

| 文件 | SHA256 |
|---|---|
| FoXray-Gateway-v0.9.297-linux-amd64.zip | `3e269823cf926ede2963d82d6edad64cff20d67cc47b35080e35f895242e1598` |
| upgrade_v0.9.297.py | `1ceae7322375294c69051bb0556383614c6d393f38d2f8f6dcfa1b6c3b65c1b5` |
| dns_unification_v0.9.297.py | `c24af89d6fef16bd752713ef82c45cef77b480d90487bb974f790ff656aba404` |
| foxray_v0.9.297 | `812bf77612a4298deeb4a0d96e149d913d767b7ef787422f9ca075675ec5cd27` |
| FoXray-Gateway-v0.9.297-source.zip | `3b8407cfe31c09104b897bde960c73394710bf9b0a10884939f896b06f53793b` |

下列回退命令仅在需要时于对应主机执行。数据库备份在各自升级脚本所在的私有目录，升级后无需还原数据库。回退后复核健康状态、网页、DNS、出口和历史记录。

环境 1 · 00:52:12 升级确认

~~~sh
python3 -I -S /opt/foxray/private/deploy-v0.9.297-9rs3aoqt/upgrade_v0.9.297.py --rollback /opt/foxray/private/migration-v0.9.297-20261219-165157.json --apply
~~~

环境 2 · 00:54:26 升级确认

~~~sh
python3 -I -S /opt/foxray/private/deploy-v0.9.297-1rnhkte1/upgrade_v0.9.297.py --rollback /opt/foxray/private/migration-v0.9.297-20261220-005415.json --apply
~~~

两机验证结果见[验收记录](VERIFICATION_v0.9.297.md)。
