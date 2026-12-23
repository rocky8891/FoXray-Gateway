# FoXray Gateway v0.9.310 部署

仅环境 1（192.168.1.8），从 v0.9.309 升级。按[同版手册](../upgrade_v0.9.310_README.md)核对无未完成的端点任务，在线备份两库，校验包与两份脚本，预演后应用。保留配置、历史与 WARP 隧道。失败按迁移记录回退。见[验收](VERIFICATION_v0.9.310.md)。

## 环境 1 · 北京时间 2026-12-23

v0.9.309 → v0.9.310，构建提交 `f2fe9cf2452a1af74751db30cdcbc259cc13a84b`，运行包 524、源码包 1744 个文件，清单校验通过。备份和上传目录 `/opt/foxray/private/deploy-v0.9.310-1u5jg0c3/`，监控及操作库在线备份 1011388416 和 4829184 字节，quick_check 通过。上传三份文件远端 SHA256 匹配，预演成功，15:58:30 开始应用，15:58:54 返回更新成功。仅环境 1，未公开发布。

| 文件 | SHA256 |
|---|---|
| `FoXray-Gateway-v0.9.310-linux-amd64.zip` | `82590d0852accf2c29b6578770201d6a6f94b7567a57cfb9442984a491a71d6e` |
| `upgrade_v0.9.310.py` | `ee8ecc5a02a51d7e6f6fc743040d57228be6af8a6ed5a24e5ace9d16d3a9f872` |
| `dns_unification_v0.9.310.py` | `5acb113e2cb84bfe24125c5e30ea2537e465c32253693d8c46494eb8621eb2fc` |
| `foxray_v0.9.310` | `bbcc152f8a9df2385c29abeea5d1c9d216b46191cf5544dbe8e946cc331e652f` |
| `FoXray-Gateway-v0.9.310-source.zip` | `fae45f256eb90e432a4f72c999849c80b2540297f05e8228a3c3ce348de3abc4` |

如需回退到 v0.9.309，在环境 1 使用本次迁移记录（未执行）：

```sh
python3 -I -S /opt/foxray/private/deploy-v0.9.310-1u5jg0c3/upgrade_v0.9.310.py --rollback /opt/foxray/private/migration-v0.9.310-20261223-075830.json --apply
```

回退后复核管理与 DNS 版本、网页、UDP/TCP 解析、业务转发、WARP 隧道和监控续写。
