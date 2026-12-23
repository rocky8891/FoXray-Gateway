# FoXray Gateway v0.9.308 部署

环境 1（192.168.1.8）从 v0.9.307 升级。按[同版本升级手册](../upgrade_v0.9.308_README.md)核实无未完成优选、执行两库在线备份、归档及脚本校验、预演、应用和[验收](VERIFICATION_v0.9.308.md)。保留原监控开关、选点策略和质量数据。回退使用本次迁移记录，不回灌监控库。

## 环境 1 · 北京时间 2026-12-23 14:49:01

构建提交 `143c16da2555853a1cc04a827167ad7b1db4099b`。运行包 522 个文件，源码包 1693 个文件，清单验证通过。环境 1（192.168.1.8）两库在线备份和本次运行包、升级及 DNS 脚本位于 `/opt/foxray/private/deploy-v0.9.308-9v7tatjc/`。上传三份文件均通过远程 SHA256 校验，预演确认 v0.9.307 → v0.9.308，14:48:37 应用，14:49:01 通过迁移验收。转发语义未变，无核心遥测迁移。未部署环境 2，未公开发布。

| 文件 | SHA256 |
|---|---|
| `FoXray-Gateway-v0.9.308-linux-amd64.zip` | `8b3aaece948f5ffdeb7130a2be0da141894e310dde834557acfe2e940dfe2d2b` |
| `upgrade_v0.9.308.py` | `12db77d96ec136a00ab7e17df31b075829c785b7a28afb41ee582d74df774dca` |
| `dns_unification_v0.9.308.py` | `ddbfc1f4dfb6b53eb99b703c345ff9907fdf077ee2739b5cbb9f836093bf1033` |
| `foxray_v0.9.308` | `296c79d7056eff9e8f986e9c99d908769203dcfc0aa3bf0b7c859e4ea75c601c` |
| `FoXray-Gateway-v0.9.308-source.zip` | `4da7c0bbacd323db8a4ccc6bfef581e986f14f9ca2883d7ea4a3747b9320b9d6` |

如需回退到 v0.9.307，在环境 1 使用本次记录（本次未执行）：

```sh
python3 -I -S /opt/foxray/private/deploy-v0.9.308-9v7tatjc/upgrade_v0.9.308.py --rollback /opt/foxray/private/migration-v0.9.308-20261223-064837.json --apply
```

回退后复查管理和独立 DNS 版本、网页、DNS 双协议、网络出口、WARP 及监控续写。
