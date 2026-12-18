# FoXray Gateway v0.9.284 部署与回退

按[升级手册](../upgrade_v0.9.284_README.md)先备份两份数据库，核验安装包与工具并预演。逐台验证管理服务、独立 DNS、转发服务、监控参数和新写入记录。回退使用本机对应的迁移文件。

## 2026-12-18 双环境升级

本地标签 v0.9.284 对应 72344e5。在线包 FoXray-Gateway-v0.9.284-linux-amd64.zip 共 18600825 字节，SHA256 为 62743a565761da154103c759da91b8cb2d5dab5379f8efc3f4e70d4b1691aab4。两机分别核验安装包与两份升级工具，完成预演和正式切换。迁移文件均已确认 verified=true，旧二进制、旧网页和接管检查点存在。

| 环境 | 首次核对新监控记录（北京时间） | 管理入口 | /opt/foxray/private/ 中的回退记录 |
| --- | --- | --- | --- |
| 1 | 10:56:16 | LAN HTTPS 18443 | migration-v0.9.284-20261218-025453.json |
| 2 | 10:58:16 | 回环 HTTP 18880 | migration-v0.9.284-20261218-105709.json |

回退时从本机 /var/tmp/foxray-v0.9.284-20261218 使用升级手册命令，指定本机上述记录。两机 private 目录内的 pre-284-operation-history.sqlite3、pre-284-latency-history.sqlite3 权限均为 0600，SQLite quick_check 通过。环境 1 依次为 4829184、1011388416 字节，环境 2 依次为 241664、367087616 字节。未执行回退。
