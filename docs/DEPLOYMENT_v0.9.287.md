# FoXray Gateway v0.9.287 部署与回退

按[升级手册](../upgrade_v0.9.287_README.md)核对 v0.9.286 基线、备份操作及监控数据库，检查安装包与两份工具，预演后逐台切换。确认进程、网页摘要、管理入口、DNS、转发和监控写入，使用本机的迁移记录回退。

## 2026-12-18 升级实测

两套环境分别从 v0.9.286 现场备份、上传、校验、预演和升级。构建提交及本地标签 v0.9.287 为 334aeba。两台使用同一在线包 FoXray-Gateway-v0.9.287-linux-amd64.zip（18637055 字节，SHA256 ca8ddaac42d1822d9a9a5659798a0e394a0d6d342e6d980e930e173eb643078a），升级脚本和 DNS 助手均与包内摘要一致。

| 环境 | 管理入口 | /opt/foxray/private/ 下的回退记录 |
| --- | --- | --- |
| 1 | LAN HTTPS 18443 | migration-v0.9.287-20261218-121405.json |
| 2 | 回环 HTTP 18880 | migration-v0.9.287-20261218-201652.json |

每台的迁移记录 verified=true，旧程序、旧网页目录和接管检查点均存在。升级前备份位于各自 /opt/foxray/private/ 下：pre-287-operation-history.sqlite3、pre-287-latency-history.sqlite3（0600、quick_check 通过），以及仅含旧分区字段的 pre-287-monitor-layout.json。回退时在对应主机 /var/tmp/foxray-v0.9.287-20261218 按[升级手册](../upgrade_v0.9.287_README.md)传入本机回退记录的完整路径。未执行回退，勿直接覆盖新增监控和日志数据。
