# FoXray Gateway v0.9.280 部署与回退

从 v0.9.280 按[升级手册](../upgrade_v0.9.280_README.md)逐台升级。先进行两库在线备份和一致性检查，核对安装包与工具摘要，预演成功再切换。逐台验证管理入口、前端资源、DNS 和转发服务。回退使用本机对应的迁移记录。

## 2026 年 12 月 17 日双环境升级

构建提交 3525b8c，在线包 FoXray-Gateway-v0.9.280-linux-amd64.zip，SHA256 为 8f9885caaa103a96f75d91a457ae787a4885130139f33bf5cfd78278bdb47a0f。两套环境均从 v0.9.279 升级，先后完成预演、应用和核验。预演与本机迁移记录均为 verified=true。未向 GitHub 发布。

| 环境 | 完成时间（北京时间） | 管理入口 | /opt/foxray/private/ 下的回退记录 |
| --- | --- | --- | --- |
| 1 | 21:58:22 | LAN HTTPS 18443 | migration-v0.9.280-20261217-135802.json |
| 2 | 21:59:42 | 回环 HTTP 18880 | migration-v0.9.280-20261217-215930.json |

两台主机各自的 private 目录保留 pre-280-operation-history.sqlite3 和 pre-280-latency-history.sqlite3。备份权限 0600，SQLite quick_check 通过。包和升级工具位于 /var/tmp/foxray-v0.9.280-20261217，已校验摘要。如需回退，按升级手册使用本机对应记录。未实际执行回退。

管理健康检查返回 ok=true、version=0.9.280。运行中的管理程序、独立 DNS 与各 178 个 Web 文件匹配包内清单。管理入口实际返回的首页引用 index-DKdPAUIP.js 和 index-DONF9FfF.css，两个文件均核对 SHA256。两台的 Xray、WARP 和 dnsmasq 主进程号与升级前相同。两台分别向回环地址 53 端口查询两个域名，UDP、TCP 合计各 4 次均成功。未对切换瞬间或客户端访问全链路作连续监测。
