# FoXray Gateway v0.9.295 部署

从 v0.9.294 按环境 1、环境 2 顺序升级。每台先在本机私有目录备份监控、日志两个 SQLite 数据库并 quick_check，校验包 SHA256 和成员，使用[同版工具](../upgrade_v0.9.295_README.md)预演并应用，核对版本、DNS、接管、出口、网页及历史新写入。保留原 Xray 核心及 THP 设置。回退仅对目标机器用对应迁移记录执行，回退后复核旧版自动切换与历史策略。

构建提交 9d5ed53。两台均在本机私有目录备份两库并通过 quick_check；同一安装包上传后核验 SHA256、509 项清单和预演。两份迁移记录 verified=true。未对外发布。

| 对象 | SHA256 |
|---|---|
| FoXray-Gateway-v0.9.295-linux-amd64.zip | 04cadab76ac072c36b07ada96d6817623e981422a6a6a0b4ea23b376af2dfc06 |
| FoXray-Gateway-v0.9.295-source.zip | fc496d8e01c9e29b39a4bab3754916d7a2cf92634cce7e773b87726282514df4 |
| upgrade_v0.9.295.py | 21d0e07d234c219d956368de1f410f16d9083fd674e196b931af38a1e556fbe7 |
| foxray_v0.9.295 | 0b12c763f74dfa80c11a4b61c7a9cfec5cb605b22c2202ed6bc97804ce94c042 |
| dns_unification_v0.9.295.py | cef38a40345e53025f399da123581a6baa64887bcfecb45420c5539f871855a3 |

以下只在需要回退到 v0.9.294 时按机器单独使用。

环境 1 · 北京时间 2026-12-19 23:58:48：

~~~sh
python3 -I -S /opt/foxray/private/deploy-v0.9.295-vb3b06yk/upgrade_v0.9.295.py --rollback /opt/foxray/private/migration-v0.9.295-20261219-155832.json --apply
~~~

环境 2 · 北京时间 2026-12-20 00:01:19：

~~~sh
python3 -I -S /opt/foxray/private/deploy-v0.9.295-2kfooom8/upgrade_v0.9.295.py --rollback /opt/foxray/private/migration-v0.9.295-20261220-000108.json --apply
~~~

详见[验收](VERIFICATION_v0.9.295.md)。
