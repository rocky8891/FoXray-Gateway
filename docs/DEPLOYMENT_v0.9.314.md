# FoXray Gateway v0.9.314 部署与回退

环境 1 从 v0.9.313 升级。按[同版升级手册](../upgrade_v0.9.314_README.md)核对安装包、预演并应用，完成后核验独立 DNS、核心、WARP、候选、网页和监控。保留旧程序、网页及本次私有备份。回退使用本次生成的迁移记录，避免覆盖升级后历史。无数据库结构变更；旧程序忽略轮换文件。

2026-12-24 北京时间 13:14:47 至 13:15:28 已在环境 1 私有目录备份候选、策略、独立实测和官方结果，备份操作库和监控库均通过 SQLite quick_check。见[验收记录](VERIFICATION_v0.9.314.md)。

## 环境 1 · 2026-12-24 北京时间

构建提交 6514f4f，运行包 528 个文件，源码包 1,850 个文件。备份目录 /opt/foxray/private/deploy-v0.9.314-gg9i1pkb/，操作库 4,829,184 字节、监控库 1,011,388,416 字节，权限 0600。13:18:20 预演通过，13:18:36 开始应用，13:19:01 完成。迁移记录 verified=true、未回退，旧程序与网页仍保留，回退定时器已解除。无核心迁移，转发语义保持。仅部署环境 1，未公开发布。

| 文件 | SHA256 |
|---|---|
| FoXray-Gateway-v0.9.314-linux-amd64.zip | 1d856423c96dff7f2580108920ef84ae90800a91fb7bdf8e92dad0750272290d |
| upgrade_v0.9.314.py | ba2a8d1c3f6cfacb5bad49398ec3cbfc25eac18e0fd75d38e737c0bdd3c5d55d |
| dns_unification_v0.9.314.py | ff88d6e3f426b388cf90ae7c99fb45076b3a425e0858dfe8b33ed67635cdf363 |
| foxray_v0.9.314 | 25cedf930959700a982350d593a9c03ebaa521ba751ed0c110ee17d92189f5a7 |
| FoXray-Gateway-v0.9.314-source.zip | e71216ce67dfadf5d897b4ba30524d5ed433b2552aa3b29624235d89fb3d8470 |

需要回退至 v0.9.313 时使用本次记录（未执行）：

```sh
python3 -I -S /opt/foxray/private/deploy-v0.9.314-gg9i1pkb/upgrade_v0.9.314.py --rollback /opt/foxray/private/migration-v0.9.314-20261224-051836.json --apply
```
