# FoXray Gateway v0.9.278 部署与回退

从 v0.9.277 按[升级手册](../upgrade_v0.9.278_README.md)逐台切换。核对包及工具、备份两份 SQLite 库、运行预演，再进行带看门狗的升级。核验管理页面与静态资源、运行程序、转发进程、DNS 双协议、连接质量和流量历史写入。回退使用本机对应的 migration 记录。

## 2026 年 12 月 17 日双环境切换

北京时间。构建提交 `1cab9da`，本地标签 `v0.9.278`。两台均使用在线包 `FoXray-Gateway-v0.9.278-linux-amd64.zip`，SHA256 为 `68af387e8654cd9654530f6b9f5f09d6e7c7de408f1dfae30cee835b1fd7e7f5`。安装包和两个升级脚本的校验、升级预演、接管与网络验证均通过。升级工具返回 updated=true、forwarding_semantics_unchanged=true、core_telemetry_migrated=false。两台管理程序和独立 DNS 的运行文件、178 个 Web 文件均与包内清单一致，实际首页引用的 JS 和 CSS 内容也已比对。Xray、WARP 和 dnsmasq 的 PID 均保持不变。

| 环境 | 完成时间 | 入口与实测 | 本机回退记录 |
| --- | --- | --- | --- |
| 1 | 20:17:38 | LAN HTTPS 18443。回环 DNS 53 端口 4/4。GoHome 客户端向网关 LAN 地址及 VPN 地址各查两个域名，UDP 和 TCP 共 8/8 | migration-v0.9.278-20261217-121717.json |
| 2 | 20:20:10 | 回环 HTTP 18880。回环 DNS 53、1054、1057 端口双协议共 8/8。没有接管范围内的终端实测 | migration-v0.9.278-20261217-202000.json |

每台另做 40 次 UDP 和 40 次 TCP 回环 DNS 查询，均有 A 记录。探测没有保存每次成功的绝对时刻，不能据此保证切换瞬间无中断。新 DNS 进程的观测事件丢弃计数在环境 1 为 5、环境 2 为 0，至 20:22:10 未见继续增长。计数随进程重新开始，表示拓扑事件未送达，不能换算为解析失败数。

环境 2 缺少 conntrack，旧库没有主机连接峰值。20:21:20 使用 Rocky Linux 9 系统仓库安装 conntrack-tools 1.4.7-4.el9_5 以及 libnetfilter_cthelper、libnetfilter_cttimeout、libnetfilter_queue。未启动 conntrackd。主机连接采集自动恢复，保留此前的 9 轮失败。其余现场数据见[验证记录](VERIFICATION_v0.9.278.md)。

## 回退点

两台分别保留 `/var/tmp/foxray-v0.9.278-20261217/package` 和原 v0.9.277 程序、页面。上表 migration 文件位于各自主机的 `/opt/foxray/private/`。升级前通过 SQLite backup API 在该目录创建 `pre-278-operation-history.sqlite3`、`pre-278-latency-history.sqlite3`，权限 0600，四份 quick_check 均通过。已核对迁移记录 verified 和旧版路径。按[升级手册](../upgrade_v0.9.278_README.md)使用对应记录回退。系统依赖独立于程序回退，保留新增历史和质量表。未执行线上回退。
