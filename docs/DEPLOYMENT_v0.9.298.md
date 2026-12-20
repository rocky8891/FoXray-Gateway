# FoXray Gateway v0.9.298 部署

本轮按用户确认仅在环境 1（192.168.1.8）从 v0.9.297 升级。环境 2 未部署。记录服务、出口和监控开关基线，在线备份监控与操作日志两库至本机私有目录并执行 quick_check。按[升级与回退](../upgrade_v0.9.298_README.md)校验在线包、升级脚本和 DNS 模块，预演通过后应用。

沿用真连接偏好、历史连接明细开关与数据库结构。核对管理及独立 DNS 进程、网页、实际出口、配置摘要以及启用的监控是否继续写入。回退时只使用对应主机本次的迁移记录。

## 部署记录 · 北京时间 2026-12-20

构建提交 `fc06284`，使用 Linux amd64 包。环境 1 升级前在线备份两库，quick_check 通过。安装包与两个入口脚本在预演和执行时分别验证 SHA256。未执行核心遥测迁移或调整 THP。

| 文件 | SHA256 |
|---|---|
| FoXray-Gateway-v0.9.298-linux-amd64.zip | `01a117d04f6926940c435280c77d7cc2907cc92798576555f5c32fb1a9570bf5` |
| upgrade_v0.9.298.py | `32df182ff7bb897bcdad04c3ea20b8f3703cb64cbad0fafd80971ed757ca9c3d` |
| dns_unification_v0.9.298.py | `21c7fc75f50bef77c1e3cad76eb3d024911abed75fe2b13f30766d5c2e4f9ad2` |
| foxray_v0.9.298 | `5120df285747e7236490a5162602c53df4e6ef6ca5a268a32059001f105690f3` |
| FoXray-Gateway-v0.9.298-source.zip | `8616db16ffba6a9f3bf5025482298a9deeb88a99a6e5a375c7b9f672afd63e3f` |

下列回退命令仅在需要时于对应主机执行。数据库备份在本次升级脚本所在的私有目录，升级后无需还原数据库。回退后复核健康状态、网页、DNS、出口和历史记录。

环境 1 · 09:02:50 升级确认

~~~sh
python3 -I -S /opt/foxray/private/deploy-v0.9.298-i8rr_h5u/upgrade_v0.9.298.py --rollback /opt/foxray/private/migration-v0.9.298-20261220-010232.json --apply
~~~

验证结果见[验收记录](VERIFICATION_v0.9.298.md)。
