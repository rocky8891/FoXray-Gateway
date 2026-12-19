# FoXray Gateway v0.9.290 双环境部署与回退

2026-12-19，北京时间。构建提交 `d1fbfbc3ed5c0defd13b2983e1c480304065c03c`。两台顺序升级；[升级手册](../upgrade_v0.9.290_README.md)、[验收记录](VERIFICATION_v0.9.290.md)。未推送或创建对外发行版。

- FoXray-Gateway-v0.9.290-linux-amd64.zip，18,589,376 字节，SHA256 `9a960992e240e1ab58a1652d28ce8d574b37d4f62d428a928177bb78c1eac998`。两端核对包、506 个清单成员和配套升级脚本。运行中的管理和 DNS 二进制 SHA256 `ac3fc280ead45a9465b1c14d557e63cb8d6804ac7f507695de2350275ae2e6dc`。
- 两台均先执行 SQLite 在线备份及 quick_check，另备份管理设置。目录 0700，备份 0600。核对预演、旧版本、无待确认变更、原有接管与连通性，再执行同包 upgrade_v0.9.290.py --apply。未使用旧域名迁移或 WARP 默认规则参数。

| 环境 | 旧版 | 切换窗口 | 私有目录（相对 /opt/foxray/private/） | 迁移记录（同一父目录） |
| --- | --- | --- | --- | --- |
| 1 · 192.168.1.8 | 0.9.289 | 12:09:18–12:09:38 | deploy-v0.9.290-Mar6ilHE | migration-v0.9.290-20261219-040918.json |
| 2 · 172.20.18.96 | 0.9.287 | 12:10:58–12:11:07 | deploy-v0.9.290-L9p19n1f | migration-v0.9.290-20261219-121058.json |

环境 1 的文件名用 UTC，环境 2 用北京时间。私有目录中 pre-290-operation-history.sqlite3 和 pre-290-latency-history.sqlite3 分别为 4,829,184 / 1,011,388,416 字节和 241,664 / 373,313,536 字节，另有 pre-290-manager-settings.json。两端迁移记录 verified=true，受保护基线一致，自动回退计时器已停止，旧程序、页面、接管检查点存在，原 DNS 策略备份摘要通过。

仅需回退时，在对应环境以 root 使用下列对应的一条命令。不可混用记录或单独降级管理端。回退后复验原版本、DNS 双协议、接管和 HTTPS；不要用数据库备份直接覆盖升级后的新增记录。

```sh
# 环境 1
python3 /opt/foxray/private/deploy-v0.9.290-Mar6ilHE/upgrade_v0.9.290.py --rollback /opt/foxray/private/migration-v0.9.290-20261219-040918.json --apply
# 环境 2
python3 /opt/foxray/private/deploy-v0.9.290-L9p19n1f/upgrade_v0.9.290.py --rollback /opt/foxray/private/migration-v0.9.290-20261219-121058.json --apply
```

本次已部署防火墙状态和 FoXray DNS 保护。Xray 26.11.9 仍为原核心，独立 Hysteria 拨号和进程 THP 补丁不在运行程序中。WARP 未重启或变更。未切换网关模式、未重载防火墙、未持久化 WireGuard 临时规则。
