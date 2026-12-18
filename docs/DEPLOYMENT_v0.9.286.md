# FoXray Gateway v0.9.286 部署与回退

按[升级手册](../upgrade_v0.9.286_README.md)核对 v0.9.285 基线、备份操作及监控数据库，检查安装包与两份工具，预演后逐台切换。确认进程、网页摘要、管理入口、DNS、转发和监控写入，使用本机的迁移记录回退。

## 2026-12-18 升级实测

本地构建提交及标签 v0.9.286 为 7b00733。在线包 FoXray-Gateway-v0.9.286-linux-amd64.zip 共 18636512 字节，SHA256 为 233ed0a2460f0c32e26f7b2da0bb3f8edfc6356c12d2acd7cb1d9240e50b3f8a。逐台核对安装包和两份工具 SHA256，预演后由 v0.9.285 升级。环境 1 在初次备份连接时 GoHome 失联，先完成可达的环境 2。

| 环境 | 确认新监控记录（北京时间） | 管理入口 | /opt/foxray/private/ 下的回退记录 |
| --- | --- | --- | --- |
| 2 | 12:46:20 | 回环 HTTP 18880 | migration-v0.9.286-20261218-124506.json |

已核对迁移记录 verified=true，旧程序、网页和接管检查点均存在。本机 /opt/foxray/private/ 的 pre-286-operation-history.sqlite3、pre-286-latency-history.sqlite3 权限 0600，SQLite quick_check 通过。回退时按[升级手册](../upgrade_v0.9.286_README.md)在本机 /var/tmp/foxray-v0.9.286-20261218 执行回退命令，传入上表对应记录的完整路径。未执行回退。

## 环境 1 待部署

初检 v0.9.285。后续备份调用未收到有效回执，SSH、管理端口超时。未上传或应用新版本。恢复 GoHome 后先复核版本、配置摘要、私有备份及暂存目录；若存在旧备份须确认完整性，禁止覆盖。验收使用同一安装包，环境 2 无需重复升级。
