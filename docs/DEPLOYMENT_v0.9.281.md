# FoXray Gateway v0.9.281 部署与回退

从 v0.9.280 按[升级手册](../upgrade_v0.9.281_README.md)逐台升级。先进行两库在线备份和一致性检查，核对安装包与工具摘要，预演成功再切换。逐台验证管理入口、前端资源、DNS 和转发服务。回退使用本机对应的迁移记录。

## 2026-12-17 双环境升级

构建提交 243b334，在线包 FoXray-Gateway-v0.9.281-linux-amd64.zip，SHA256 为 467bde1b18afd507b0f1d603cec43cbf651f8aee7475bd496b38e22f73d0b24e。升级前版本均为 v0.9.280，预演和切换后两台本地迁移记录均通过核验。

| 环境 | 完成时间（北京时间） | 管理入口 | /opt/foxray/private/ 下的回退记录 |
| --- | --- | --- | --- |
| 1 | 22:32:33 | LAN HTTPS 18443 | migration-v0.9.281-20261217-143213.json |
| 2 | 22:33:34 | 回环 HTTP 18880 | migration-v0.9.281-20261217-223324.json |

各机 private 目录有 pre-281-operation-history.sqlite3 与 pre-281-latency-history.sqlite3，两份备份权限均为 0600，SQLite quick_check 通过。升级包与工具位于 /var/tmp/foxray-v0.9.281-20261217。需要回退时使用本机迁移记录，未执行实际回退。

健康接口均返回 ok=true 和 0.9.281，运行中管理与独立 DNS 程序、各 178 个 Web 文件及实际返回的 index-DZIMS_ra.js 和 index-BdOYrnlF.css 匹配清单。Xray、WARP、dnsmasq 主进程号均未变。两台各向本地 53 端口发出两组 UDP 和 TCP 查询，均收到有效应答。未对切换瞬间及所有客户端端到端访问作连续监测。
