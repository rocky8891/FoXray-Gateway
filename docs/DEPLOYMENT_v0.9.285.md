# FoXray Gateway v0.9.285 部署与回退

按[升级手册](../upgrade_v0.9.285_README.md)核对 v0.9.284 基线、备份操作及监控数据库，检查安装包与两份工具，预演后逐台切换。确认进程、网页摘要、管理入口、DNS、转发和监控写入，使用本机的迁移记录回退。

## 2026-12-18 双环境升级

本地构建提交及标签 v0.9.285 为 597fa0b。在线包 FoXray-Gateway-v0.9.285-linux-amd64.zip 共 18602620 字节，SHA256 为 8cb89a37b055d31f20fd3cf86e4962f0957d0b3a886eccbc1ddcbebf8a3b6539。两机从 v0.9.284 升级，分别比对安装包及两份升级工具的 SHA256，先预演再应用。已核对迁移记录 verified=true，旧程序、网页目录和接管检查点均存在。

| 环境 | 确认新监控记录（北京时间） | 管理入口 | /opt/foxray/private/ 下的回退记录 |
| --- | --- | --- | --- |
| 1 | 11:34:48 | LAN HTTPS 18443 | migration-v0.9.285-20261218-033319.json |
| 2 | 11:36:40 | 回环 HTTP 18880 | migration-v0.9.285-20261218-113528.json |

两个环境的 pre-285-operation-history.sqlite3、pre-285-latency-history.sqlite3 备份均在本机 /opt/foxray/private/，权限 0600，SQLite quick_check 正常。环境 1 分别为 4829184、1011388416 字节，环境 2 分别为 241664、367276032 字节。回退时按[升级手册](../upgrade_v0.9.285_README.md)在本机 /var/tmp/foxray-v0.9.285-20261218 下执行回退命令，传入本机上表对应记录的完整路径。未执行回退。
