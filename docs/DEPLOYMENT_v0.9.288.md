# FoXray Gateway v0.9.288 部署与回退

按[升级手册](../upgrade_v0.9.288_README.md)核对 v0.9.287 基线、备份操作及监控数据库，检查安装包与两份工具，预演后逐台切换。确认进程、网页摘要、管理入口、DNS、转发和监控写入，使用本机的迁移记录回退。

## 2026-12-18 环境 1

v0.9.287 → v0.9.288，构建提交 d4b3b0b。安装包 FoXray-Gateway-v0.9.288-linux-amd64.zip，SHA256 ea2ec370b9782ce1805d90ea4961d6de4f1c27e6079ee10154d6b96ffae6fcb0。备份 pre-288-operation-history.sqlite3、pre-288-latency-history.sqlite3 均为 0600，quick_check 正常。两份工具与包校验通过。回退记录 /opt/foxray/private/migration-v0.9.288-20261218-133708.json 已验证，旧程序、网页及检查点存在，按升级手册回退。环境 1 单独启用了 warp-svc 自启；需恢复原自启偏好时单独 disable（不带 --now）。新增的排序文件 /etc/systemd/system/foxray.service.d/foxray-capture-order.conf 独立于程序链接，回退程序不会自动撤销该顺序。

北京时间 21:37:35 迁移验收提交。管理与 DNS 程序及 178 个网页文件摘要正确，LAN HTTPS、回环 DNS 两域名双协议及普通 HTTPS 通过，WARP 隔离隧道实测有效。接管 PID 匹配，核心、WARP 和 dnsmasq PID 未变。七项关键单元启用且运行，systemd-analyze verify 通过。21:38:36 主机、流量、业务和延迟表分别新增 1、5、9、1 行。未代用户重启，冷启动待验。
