# FoXray Gateway v0.9.279 部署与回退

从 v0.9.278 按[升级手册](../upgrade_v0.9.279_README.md)逐台升级。各机先做两库在线备份、校验升级包和工具，再预演、切换并核验运行版本、Web 文件、DNS 和转发服务。回退使用该机对应的 migration 记录。

## 2026 年 12 月 17 日双环境升级

基于提交 26b2903 的在线包 FoXray-Gateway-v0.9.279-linux-amd64.zip，SHA256 为 74ba4c935a06e694c151f51077b16b30fd48b0db30a6758a7e4c8decaf837831。本地标签 v0.9.279，未向 GitHub 发布。按环境 1、环境 2 顺序由 v0.9.278 升级。两台均已验证包和工具的 SHA256，预演 verified=true，迁移记录 verified=true。

| 环境 | 完成时间（北京时间） | 管理入口 | /opt/foxray/private/ 下的回退记录 |
| --- | --- | --- | --- |
| 1 | 21:15:20 | LAN HTTPS 18443 | migration-v0.9.279-20261217-131500.json |
| 2 | 21:16:35 | 回环 HTTP 18880 | migration-v0.9.279-20261217-211621.json |

各机私有目录中的 pre-279-operation-history.sqlite3 与 pre-279-latency-history.sqlite3 由 SQLite 在线备份生成，权限 0600，quick_check 通过。安装包与两个升级工具位于 /var/tmp/foxray-v0.9.279-20261217。需要回退时按升级手册使用本机对应记录。未在线执行回退。

两台运行中的管理程序和独立 DNS 可执行文件、各 178 个 Web 文件与清单相符。实际管理入口返回的首页引用 index-BF9zYsMm.js 和 index-Cu54rcWY.css，两项内容均经摘要核验。Xray、WARP 和 dnsmasq 进程号保持。各机向回环 53 对两个域名发起 UDP、TCP 查询，各 4 次均收到有效应答。此验证未覆盖切换瞬间和终端全链路。
