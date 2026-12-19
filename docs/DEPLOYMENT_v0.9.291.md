# FoXray Gateway v0.9.291 双环境部署与回退

2026-12-19（北京时间），本地构建 a344601277a2710b701e0aaadee20a3cbc08ec57。使用 [管理升级](../upgrade_v0.9.291_README.md) 和 [WARP 内存脚本](../warp_memory_v0.9.291_README.md)，[验收记录](VERIFICATION_v0.9.291.md)。本次为双环境部署，无对外发布。

| 环境 | 管理和独立 DNS 从 v0.9.290 切换 | 私有目录 | 迁移记录 |
|---|---|---|---|
| 1 · 192.168.1.8 | 15:21:31–15:21:52 | deploy-v0.9.291-EONqxz1Q | migration-v0.9.291-20261219-072132.json |
| 2 · 172.20.18.96 | 15:24:21–15:24:34 | deploy-v0.9.291-fi4p9Amr | migration-v0.9.291-20261219-152422.json |

以上目录及文件均相对 /opt/foxray/private/。环境 1 文件名为 UTC，环境 2 为北京时间。管理切换前，两台逐一应用独立的 warp-svc.service.d/95-foxray-memory.conf，确认出口、THP、新 PID 后解除 180 秒回退。环境 1 首次出口预检未通过，未写入，复查后重试。管理升级时不再重启 WARP。未更换 Xray、未调整全局 THP 或自动选优开关。

两台先在线备份数据库并执行 quick_check。pre-291-operation-history.sqlite3 和 pre-291-latency-history.sqlite3 环境 1 为 4,829,184 / 1,011,388,416 字节，环境 2 为 241,664 / 373,788,672 字节。私有目录另存已有管理、候选、端点策略及官方结果文件（按实际存在情况）、原版 WarpScout。

两端核对升级脚本、DNS 助手与包摘要，预演后使用 --apply，不带旧迁移参数；300 秒两阶段保护已解除。确认迁移记录 verified=true、原程序/网页/接管检查点及原 DNS 策略备份有效。无活动探测时在同一文件系统内原子替换 WarpScout，文件 root:root、0755，独立账号不变。

| 文件 | SHA256 |
|---|---|
| FoXray-Gateway-v0.9.291-linux-amd64.zip（18,609,690 字节，504 项） | 4c4e6f75bfc4145eb36a710c82bf1925da919642f795b18abd159b3808107bc5 |
| FoXray-Gateway-v0.9.291-source.zip | 3eacdf779b24baa4d357403cd42e46520d6f5c2de72f3c878eff746b6ae760f7 |
| 管理与独立 DNS | b6ee8f9dae0fb0062349b518493bfaa04923782e5861163a09a75e9779f0c77c |
| WarpScout 0.19.0 Linux amd64 发行压缩包 | 7cc3793a613c2e34bf63341c85dbe07660d07178a7abcb15b65022c400c21f37 |
| WarpScout 0.19.0 可执行文件 | 43bcae80394625ac015a202065c72083600c9686196d3955aa317d7922cebc80 |
| 原 0.16.1 可执行文件 | 6c36a29977c648d73157d9d06366d24adb0e0e82320294258744ca26e7320d75 |

## 需要回退时

按问题范围选择步骤。回退管理端时先暂停优选操作，确认无运行中的探测后，校验本机私有目录 pre-291-warpscout 摘要，按 root:root、0755 在 probe-tools 同目录暂存后原子替换回旧版。随后仅执行本机对应命令：

~~~sh
# 环境 1
python3 /opt/foxray/private/deploy-v0.9.291-EONqxz1Q/upgrade_v0.9.291.py --rollback /opt/foxray/private/migration-v0.9.291-20261219-072132.json --apply
# 环境 2
python3 /opt/foxray/private/deploy-v0.9.291-fi4p9Amr/upgrade_v0.9.291.py --rollback /opt/foxray/private/migration-v0.9.291-20261219-152422.json --apply
~~~

WARP 内存设置独立回退：仅需撤销时，在本机对应部署目录运行 python3 -I -S warp_memory_v0.9.291.py --rollback，会短暂重启 WARP。核对 DNS 双协议、原版本、管理页、接管、直连及 WARP 实际出口；不以备份覆盖新增监控记录。此次未实际执行生产回退。
