# FoXray Gateway v0.9.288 部署与回退

按[升级手册](../upgrade_v0.9.288_README.md)核对 v0.9.287 基线、备份操作及监控数据库，检查安装包与两份工具，预演后逐台切换。确认进程、网页摘要、管理入口、DNS、转发和监控写入，使用本机的迁移记录回退。

## 2026-12-18 环境 1

v0.9.287 → v0.9.288，构建提交 d4b3b0b。安装包 FoXray-Gateway-v0.9.288-linux-amd64.zip，SHA256 ea2ec370b9782ce1805d90ea4961d6de4f1c27e6079ee10154d6b96ffae6fcb0。备份 pre-288-operation-history.sqlite3、pre-288-latency-history.sqlite3 均为 0600，quick_check 正常。两份工具与包校验通过。回退记录 /opt/foxray/private/migration-v0.9.288-20261218-133708.json 已验证，旧程序、网页及检查点存在，按升级手册回退。环境 1 单独启用了 warp-svc 自启；需恢复原自启偏好时单独 disable（不带 --now）。新增的排序文件 /etc/systemd/system/foxray.service.d/foxray-capture-order.conf 独立于程序链接，回退程序不会自动撤销该顺序。

北京时间 21:37:35 迁移验收提交。管理与 DNS 程序及 178 个网页文件摘要正确，LAN HTTPS、回环 DNS 两域名双协议及普通 HTTPS 通过，WARP 隔离隧道实测有效。接管 PID 匹配，核心、WARP 和 dnsmasq PID 未变。七项关键单元启用且运行，systemd-analyze verify 通过。21:38:36 主机、流量、业务和延迟表分别新增 1、5、9、1 行。未代用户重启，冷启动待验。

### 22:08 用户重启后的本机修复

环境 1 仍为 v0.9.288。以下两项在安装包之外，程序版本回退不会撤销。未修改环境 2。

1. 网络就绪后重启 foxray-dns.service，LAN 解析恢复。新增 /etc/systemd/system/foxray-dns.service.d/40-foxray-network-online.conf，在 [Unit] 对 network-online.target 同时设置 Wants 和 After。NetworkManager-wait-online 已启用，校验、daemon-reload 和生效依赖检查通过，未修改受管主单元。回退时仅撤该片段并执行 systemctl daemon-reload；下一次启动会恢复原有时序风险。
2. 按原 tmpfiles 规则恢复 /run/foxray-wireguard（0700、root:root、foxray_wireguard_runtime_t）并启动两个已启用的 wg-quick 实例。保留 SELinux Enforcing，在 /etc/selinux/local/ 安装 foxray_wireguard_tmpfiles_v0.9.288.cil，配套 foxray_wireguard_tmpfiles_v0.9.288_README.md。只增加 systemd_tmpfiles_t 对该类型目录的 create、getattr、setattr、search，不授予文件权限。空目录隔离复验通过。回退仅执行 `semodule -r foxray_wireguard_tmpfiles_v0.9.288`，保留原 runtime 模块及正在使用的目录；先确认下次启动有可用的目录创建机制。

22:35–22:38 在线复核：系统 running，无失败单元，9 个相关单元 active/enabled，VPN 地址的 53 端口双协议监听已恢复。LAN PC 指定网关 DNS 两轮均 8/8，管理页、网关出站、接管及监控新增写入正常。下次计划重启后检查 DNS 是否在 LAN 地址就绪后启动、运行目录标签与两个接口能否自动恢复。另需在实际以该机为网关的 PC 上复测网页，并从 VPN 客户端核验握手及 DNS。证据与内存对照见[架构检查记录](ARCHITECTURE_REVIEWS.md)。
