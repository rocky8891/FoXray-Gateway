# FoXray Gateway v0.9.309 部署

环境 1（192.168.1.8）从 v0.9.308 升级。按[同版升级手册](../upgrade_v0.9.309_README.md)确认没有未完成的复测，备份两库，校验包和脚本，先预演后应用。保留原配置、WARP 隧道和已有历史。回退使用本次迁移记录。见[验收](VERIFICATION_v0.9.309.md)。

## 环境 1 · 北京时间 2026-12-23 15:21:56

构建提交 `7a2cff87b2b826a5fdfe1a2e202b6de77a1c1094`。运行包 523 个文件，源码包 1719 个文件，清单验证通过。两库备份和上传文件保留于 `/opt/foxray/private/deploy-v0.9.309-6ez23wqq/`。上传三份文件均通过远程 SHA256 校验。预演确认 v0.9.308 → v0.9.309，15:21:33 应用，15:21:56 通过迁移验收。仅部署环境 1，未公开发布。

| 文件 | SHA256 |
|---|---|
| `FoXray-Gateway-v0.9.309-linux-amd64.zip` | `8cc6f027f1d16e49505ecf7f7f9c42147f84662a200f80ae01a93c359169d941` |
| `upgrade_v0.9.309.py` | `e7c0527181ba0dca9770b901f6716690425efd5a708d831e7c50a50c7ec845cd` |
| `dns_unification_v0.9.309.py` | `e22dfa17a1936cd2e3a0c37ef6aa4d3a260f848d39eda520f2cdbc2d64a0145d` |
| `foxray_v0.9.309` | `f163d9fef0ef7b2846fe0b3b56cb2296ae5bf55340abcb7e43c7fbe13c0bec5e` |
| `FoXray-Gateway-v0.9.309-source.zip` | `60226d04690846124f98fc6d58587c587a42ef751fd4059d82a3a9e659cd9e8e` |

如需回退到 v0.9.308，在环境 1 使用本次记录（本次未执行）：

```sh
python3 -I -S /opt/foxray/private/deploy-v0.9.309-6ez23wqq/upgrade_v0.9.309.py --rollback /opt/foxray/private/migration-v0.9.309-20261223-072133.json --apply
```

回退后复核管理和独立 DNS 版本、网页、DNS 双协议、网络出口、WARP 和监控续写。
