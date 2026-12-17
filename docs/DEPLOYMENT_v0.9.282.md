# FoXray Gateway v0.9.282 部署与回退

从 v0.9.281 按[升级手册](../upgrade_v0.9.282_README.md)依次升级环境 1、环境 2。切换前在线备份并检查两个数据库，核对程序包和工具摘要，预演成功后切换。逐台验证管理入口、Web 资源、DNS 和转发服务。回退使用各机私有目录中的对应迁移记录。

## 2026-12-17 双环境升级

本地标签 v0.9.282 对应构建提交 f46c8b4。两台使用同一个 FoXray-Gateway-v0.9.282-linux-amd64.zip，大小 18593626 字节，SHA256 为 `3d5d844e156ee6ae3419d4a8ad466d4a3cc02bda23d985cb22fe186a7bbebd9c`。本地复核 530 个成员摘要，目标机复核整包和升级脚本，预演结果均为 verified=true、apply=false。正式切换完成后，各机迁移记录 verified=true，升级前后保护项一致。

| 环境 | 核验完成时间（北京时间） | 管理入口 | /opt/foxray/private/ 下的回退记录 |
| --- | --- | --- | --- |
| 1 | 23:24:20 | LAN HTTPS 18443 | migration-v0.9.282-20261217-152356.json |
| 2 | 23:26:02 | 回环 HTTP 18880 | migration-v0.9.282-20261217-232552.json |

各机 /opt/foxray/private/ 目录中的 pre-282-operation-history.sqlite3 和 pre-282-latency-history.sqlite3 已通过 SQLite quick_check，权限均为 0600。两份备份大小按上述顺序，环境 1 为 4829184、1011388416 字节，环境 2 为 241664、357593088 字节。已核对旧程序、旧 Web 目录与接管检查点存在。按升级手册回退时使用本机记录和 /var/tmp/foxray-v0.9.282-20261217 下的工具。本次未执行回退。

两机健康接口均返回 ok=true 和 0.9.282，管理和独立 DNS 进程可执行文件、各 178 个 Web 文件、通过管理入口返回的 index-B5X1hR9c.js 与 index-78-ZK5L4.css 均匹配清单。Xray、WARP、dnsmasq 的 PID 均未变化。升级脚本中 DNS 和普通 HTTPS 校验通过。切换后各机本地 53 端口另测两个域名的 UDP 和 TCP 查询，各 4/4 有效应答。未连续监测切换瞬间。监控与客户端覆盖范围见[验证记录](VERIFICATION_v0.9.282.md)。
