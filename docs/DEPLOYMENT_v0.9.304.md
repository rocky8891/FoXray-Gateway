# FoXray Gateway v0.9.304 部署

仅环境 1（192.168.1.8），回退基线 v0.9.303。按[升级与回退](../upgrade_v0.9.304_README.md)预先核对服务、规则与出口，在线备份监控库和操作日志库，验证文件摘要，预演通过后执行带看门狗的升级。无需变更 WireGuard 配置、历史库结构或 Xray 核心。核验见[验收记录](VERIFICATION_v0.9.304.md)。

## 环境 1 · 北京时间 2026-12-20 15:46:05

构建提交 `5d22313`。监控、操作日志两库在线备份均通过 quick_check。安装包与两份脚本校验后预演、应用成功，升级器确认转发语义保持，未迁移核心遥测。环境 2 未操作。

| 文件 | SHA256 |
|---|---|
| `FoXray-Gateway-v0.9.304-linux-amd64.zip` | `373e93122a415817799bb0c5e538478cc4c4aad348898878c8f11d8ef8a76e68` |
| `upgrade_v0.9.304.py` | `de6c3d4760ea45d015d5105625e9057e695c1e373a38a20a052c38ccebeee6e1` |
| `dns_unification_v0.9.304.py` | `35c9b521fcb5f1441d77f12dcf1d14c5c157363644aa346f89de792a28c131c5` |
| `foxray_v0.9.304` | `26946ab50ebad4f68a4c5634e57ec94ba85f7279ade0b7cad3e10762189950ce` |
| `FoXray-Gateway-v0.9.304-source.zip` | `6a142a98ef03502869d008b8bf39a1736d4a372c1186eb16455270ed81c3a262` |

如需回退到 v0.9.303，在环境 1 使用本机记录（本次未执行）：

```sh
python3 -I -S /opt/foxray/private/deploy-v0.9.304-yj6usmvv/upgrade_v0.9.304.py --rollback /opt/foxray/private/migration-v0.9.304-20261220-074548.json --apply
```

回退后核对管理、DNS、网页版本和出口，检查监控续写。
