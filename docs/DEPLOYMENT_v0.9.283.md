# FoXray Gateway v0.9.283 部署与回退

两套环境按[升级手册](../upgrade_v0.9.283_README.md)从 v0.9.282 逐台升级。切换前备份数据库，核验归档及升级工具，预演通过后实施。切换后核验程序、管理入口、DNS、转发和监控。回退时使用各机的迁移记录。

## 2026-12-18 双环境升级

本地标签 v0.9.283 对应构建提交 7f6400c。两台均使用 FoXray-Gateway-v0.9.283-linux-amd64.zip，大小 18593909 字节，SHA256 为 `b249f0793c20c995f6417e94dee5999694831c4c2edafa838b9a875af2f9818e`。本地核验 530 个运行包成员，目标机分别核验包与工具，预演及正式切换成功。两机迁移记录 verified=true，保护项与切换前一致。

| 环境 | 核验完成时间（北京时间） | 管理入口 | /opt/foxray/private/ 内的回退文件 |
| --- | --- | --- | --- |
| 1 | 09:19:44 | LAN HTTPS 18443 | migration-v0.9.283-20261218-011928.json |
| 2 | 09:21:04 | 回环 HTTP 18880 | migration-v0.9.283-20261218-092055.json |

两机 /opt/foxray/private/ 下的 pre-283-operation-history.sqlite3 和 pre-283-latency-history.sqlite3 均为 0600，SQLite quick_check 通过。备份大小按上述顺序，环境 1 为 4829184、1011388416 字节，环境 2 为 241664、366206976 字节。旧程序、Web 目录和接管检查点均存在。回退时使用本机迁移文件和 /var/tmp/foxray-v0.9.283-20261218 下的工具。未执行回退。

两机健康接口均返回 ok=true 和 0.9.283，核对运行中的管理和独立 DNS 程序及各 178 个 Web 文件，摘要匹配。管理入口返回 index-Brf9pG4a.js 和 index-78-ZK5L4.css，摘要与包一致，脚本包含新版出口说明。Xray、WARP、dnsmasq 进程号未变化。升级脚本的 DNS 和普通 HTTPS 校验通过。分别在两机本地 53 端口对两个域名测试 UDP 和 TCP 查询，各 4/4 获有效应答。未连续监测切换瞬间。监控与客户端验证见[验证记录](VERIFICATION_v0.9.283.md)。
