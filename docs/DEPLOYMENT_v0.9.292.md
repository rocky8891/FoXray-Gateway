# FoXray Gateway v0.9.292 双环境部署与回退

适用 v0.9.291 → v0.9.292 的管理程序、独立 DNS、网页升级。[操作步骤](../upgrade_v0.9.292_README.md) · [验收](VERIFICATION_v0.9.292.md)。

1. 核对旧版本、WARP 协议、管理与 DNS 就绪状态、HTTPS 和接管。私有目录内备份两份 SQLite 和 WARP 优选相关状态，核对摘要、预演。
2. 一次一台，使用同版升级脚本 --apply，保留原有 DNS、WARP 策略、外部核心和探测工具。独立 DNS 交接可能短暂中断。失败由脚本回退；迁移记录未确认或业务检查未通过时暂停下一台。
3. 需要手动回退时，按本机 migration 记录运行同版升级工具 --rollback 加 --apply，核对原管理、DNS、网页、接管、WARP 和 HTTPS。不覆盖新增监控或日志记录。

## 构建与环境 1

本地提交 4feefe8a3aab45262f3ac8aad9b7ee77bf521d05。Linux amd64 在线包 18,622,544 字节；应用文件 507 个，另有成员摘要清单；104 个依赖许可文件与上一版路径对应。未对外发布。

| 文件 | SHA256 |
|---|---|
| 运行包 | 5065ad5dc3c0c93909843284b7070f7ac948678523e0c7ec2edf2d58f070158a |
| 源码包 | 3e21ae5dd0c077d654b031f58ee1182c6fbfd681c718d8eb2be1f5ee4f0a1657 |
| 管理与独立 DNS 程序 | 6be874b7231813655f942b4851a6720425317ece6a39d1159ca093be9b087967 |
| 升级脚本 | 13bfaacb3c949502f6a0c81883e6acb7a1eec25894f4a07dac6d5e0e85cc4cff |
| DNS 助手 | 284beeeec006353cd66a9ed3d1b403e5ab10eb1945e001f560f0d78b9b5056b4 |

2026-12-19 北京时间 16:12:59–16:13:23，192.168.1.8。私有部署目录中 pre-292-operation-history.sqlite3 和 pre-292-latency-history.sqlite3 分别 4,829,184 / 1,011,388,416 字节，quick_check 通过；同时备份已有管理、WARP 相关状态。脚本验证成功，保留本机旧程序、页面、DNS 策略与接管检查点。仅需回退时在环境 1 运行：

~~~sh
python3 /opt/foxray/private/deploy-v0.9.292-m3pv5z27/upgrade_v0.9.292.py --rollback /opt/foxray/private/migration-v0.9.292-20261219-081259.json --apply
~~~

## 环境 2

2026-12-19 北京时间 16:16:21–16:16:32，172.20.18.96。同一构建和安装包，私有目录下 pre-292-operation-history.sqlite3 和 pre-292-latency-history.sqlite3 分别 241,664 / 373,788,672 字节，quick_check 通过；同时备份已有管理和 WARP 相关状态。首次采样包装命令因字符串换行在 Python 语法解析阶段停止，未运行升级。修正并确认旧版本和无新版迁移记录后执行成功。仅需回退时在环境 2 运行：

~~~sh
python3 /opt/foxray/private/deploy-v0.9.292-2qod7bh2/upgrade_v0.9.292.py --rollback /opt/foxray/private/migration-v0.9.292-20261219-161622.json --apply
~~~

两台迁移记录均 verified=true，无回退定时器遗留，均有旧程序、旧页面、DNS 策略和接管记录可供恢复。未执行生产回退。
