

# FoXray Gateway v0.9.294 双环境部署

从 v0.9.293 升级。先私有备份两库并 quick_check，核验包摘要、执行预演，然后按环境 1、环境 2 顺序使用 [同版本升级工具](../upgrade_v0.9.294_README.md)。保留现有 THP 及原转发配置。回退使用相应部署目录下同版本脚本及该机迁移记录。

构建 45cbe85（功能 ef1535b）。Linux amd64 在线包 18,667,822 字节，清单 508 项。两个目标上传后 SHA256 校验与预演通过，各自私有目录中两份 SQLite 备份 quick_check 通过。未对外发布。

| 对象 | SHA256 |
|---|---|
| 在线包 | a0a312e149f402367e6445b39f8ea5df669b7d3b8ecde95af13fcf027998be74 |
| 源码包 | 5c7e9ed398ceed25f657afe97c7a88a6b1f24317ea08ea4ec00c5bce85993328 |
| 管理与 DNS 程序 | 4d0bd3116f3697666013097b909550ed43de17cd13b66992e53389abe9cd2ee0 |
| 升级工具 | 422c635bb81a579a5255e139c9612adcf36bb385a49748e2a6fc3050fc35e7de |
| DNS 助手 | beb180929032395c08859752b71f0c4a38284cd61ada2a82f2bf0b3650c45567 |

两机均于 2026-12-19 验证通过。以下命令仅用于必要时按机回退到 v0.9.293，不要依次执行。回退后需复核旧版 WARP 探测和自动优选策略，已关闭的连接不会恢复。

环境 1 · 北京时间 23:03:13：

~~~sh
python3 -I -S /opt/foxray/private/deploy-v0.9.294-j8gysvp5/upgrade_v0.9.294.py --rollback /opt/foxray/private/migration-v0.9.294-20261219-150257.json --apply
~~~

环境 2 · 北京时间 23:05:34：

~~~sh
python3 -I -S /opt/foxray/private/deploy-v0.9.294-af2h3ou9/upgrade_v0.9.294.py --rollback /opt/foxray/private/migration-v0.9.294-20261219-230523.json --apply
~~~

验收见[核验记录](VERIFICATION_v0.9.294.md)。
