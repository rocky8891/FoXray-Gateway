# FoXray Gateway v0.9.296 部署

从 v0.9.295 升级，先环境 1，验证后再环境 2。各机在私有目录备份两库并 quick_check，校验同版在线包和脚本，按[升级与回退](../upgrade_v0.9.296_README.md)先预演后应用。保留原监控策略、转发与 Xray 核心。回退使用该机的 migration 记录。新旧样本表结构兼容，无需改写历史。

构建提交 `8d4ac6a`，两机使用同一 Linux amd64 包，按环境 1 → 环境 2 顺序执行，程序切换前逐机在线备份监控及操作日志库、核对 quick_check、三份上传文件的 SHA256 与版本预演。数据库备份保存在各机下述 deploy 私有目录。未变更转发配置或触发核心遥测迁移。

| 构建文件 | SHA256 |
| --- | --- |
| FoXray-Gateway-v0.9.296-linux-amd64.zip | `3b1f7d4c72294c4a56a70c955d041d25c2f81ac29ea83c3c808996e99c09865e` |
| upgrade_v0.9.296.py | `b3d3a6a958f2e9d66a4acb756f2db653c6bef2525d1c6342ad394a3f0bd61add` |
| dns_unification_v0.9.296.py | `0cb042db2200833298cf76e98c881fdff9f03dc6f874481ef35992d7f479bde7` |
| foxray_v0.9.296 | `935558d3f82063f5412d90548307e4a10216262edde777efce3cdd5915b44715` |
| FoXray-Gateway-v0.9.296-source.zip | `ffe95b57b2d3861f977b4ccbac27059402046de812a2555dc1975a6dfc261a54` |

仅在需要回退时，按机器在该机执行对应命令，随后复核版本、业务和 DNS。

环境 1 · 2026-12-20 北京时间 00:35:25 确认升级

~~~sh
python3 -I -S /opt/foxray/private/deploy-v0.9.296-52nixukl/upgrade_v0.9.296.py --rollback /opt/foxray/private/migration-v0.9.296-20261219-163510.json --apply
~~~

环境 2 · 2026-12-20 北京时间 00:37:28 确认升级

~~~sh
python3 -I -S /opt/foxray/private/deploy-v0.9.296-hragfz9s/upgrade_v0.9.296.py --rollback /opt/foxray/private/migration-v0.9.296-20261220-003717.json --apply
~~~

两台迁移记录 verified=true，运行版本、网页及业务验证见[验收记录](VERIFICATION_v0.9.296.md)。
