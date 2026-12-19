# FoXray Gateway v0.9.293 部署

v0.9.292 → v0.9.293。先环境 1，验收后再到环境 2。私有目录备份数据库并核对，验证同版在线包摘要、预演、使用 --engine-no-thp 升级。[升级与回退手册](../upgrade_v0.9.293_README.md) · [验证](VERIFICATION_v0.9.293.md)。WARP 留存回收仅在有持续证据的环境单独执行。


构建提交 a1a9635（功能 fb13e69）。在线包 18,643,474 字节，校验 508 个文件与清单。两机使用完全相同的在线包。以下为包内文件摘要，Windows 工作树换行可能不同。

| 对象 | SHA256 |
|---|---|
| Linux amd64 | e476a766dc1113b52ee55b7ce2eaf0f0c662e4775fb44b6d6b9fced6c2780a86 |
| 源码包 | 22b6315e81773528b54dcf3883037674c7992879b110e7ab4bb34b091f130a48 |
| 管理与 DNS 程序 | bcfc2ca1550ef510ef1a258ae3cd9cdb0cdb6cdeb18b3769d265fccf82375651 |
| 升级工具 | 6f11d27717fcab66136d67a7a74f58fafe5756118545a3d92c3424f35956eae0 |
| DNS 助手 | eed313bd507dc11ed48f277bb4ba75609ddd84f22fefeb5079ab21424948379b |
| WARP 维护 | b454f7d156e6b6fedcfe1a9259e68ffaba7f39897e07bac7c633dc7016307199 |

环境 1 第一轮 20261219-114119，升级保护因 TUN 重建后的接口顺序改变触发，自动回退 v0.9.292 成功，复核旧版 DNS、代理 204 与 WARP。旧包 0a22368189a83fb8749199ab125f16b0e51bec9e77428716c7fa1fdfc3decd86 仅为回退记录，不作为最终部署包。重试用新目录及新备份，保留验收失败证据。

2026-12-19 环境 1：/opt/foxray/private/deploy-v0.9.293-RPo4L5lu。两份数据库备份 quick_check 通过。北京时间 19:47:44 迁移已验证。Xray 进程号 217671 → 219476，原程序与参数不变。另执行同目录 warp_memory_v0.9.293.py --reclaim 161930，原配置重启 WARP 后 PID 220322。手动退回 v0.9.292 仅在需要时执行：

~~~sh
python3 -I -S /opt/foxray/private/deploy-v0.9.293-RPo4L5lu/upgrade_v0.9.293.py --rollback /opt/foxray/private/migration-v0.9.293-20261219-114716.json --apply
~~~

2026-12-19 环境 2：/opt/foxray/private/deploy-v0.9.293-X6hGk8pp。两份数据库备份 quick_check 通过。北京时间 19:52:09 验证通过，Xray 进程号 1977474 → 3758722，WARP 保持 3718833。仅在需要时手动回退：

~~~sh
python3 -I -S /opt/foxray/private/deploy-v0.9.293-X6hGk8pp/upgrade_v0.9.293.py --rollback /opt/foxray/private/migration-v0.9.293-20261219-195152.json --apply
~~~

最终两台迁移记录 verified=true，无失败单元或升级、回退定时器遗留。回退不会还原已结束的连接。未操作对外发布。
