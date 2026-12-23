# FoXray Gateway v0.9.305 部署

目标环境 1（192.168.1.8），回退基线 v0.9.304。按[升级与回退](../upgrade_v0.9.305_README.md)在服务器本地在线备份两库并执行 quick_check，核对运行包及脚本 SHA256，先预演再应用。保留接管、核心、DNS 配置、正式 WARP 隧道和既有订阅。使用两阶段看门狗，若需人工回退，以本次 migration 记录执行 --rollback 并复查网页、DNS、出口和监控。详见[验收记录](VERIFICATION_v0.9.305.md)。

## 环境 1 · 北京时间 2026-12-23 11:30:10

构建提交 `3c5fd7d`。两库备份位于 `/opt/foxray/private/deploy-v0.9.305-vomhc8m_/`，服务器已核对运行包及两个配套脚本摘要。预演确认 v0.9.304 → v0.9.305，应用成功，转发语义不变、无核心遥测迁移。环境 2 未操作，未发布公共版本。

| 文件 | SHA256 |
|---|---|
| `FoXray-Gateway-v0.9.305-linux-amd64.zip` | `6067aeea117ae37d84541f00d18916f75ae7ded08a29b18d5068135fce107acc` |
| `upgrade_v0.9.305.py` | `8196dfc4bc85566b38b5a0e6f94e4ba486d9945691e7f12543fed11d16bfbcf0` |
| `dns_unification_v0.9.305.py` | `1bc49a13a867ed548b01793131851589a062c1aa6ee89672c7bf6f9be3a21da0` |
| `foxray_v0.9.305` | `6977d02715cf72591a7979b3189231614eb8997e5586a4e96a10562ccf785b12` |
| `FoXray-Gateway-v0.9.305-source.zip` | `57738b186d0f89e842099979c753af38bd715a8d9a5e97d22cd08602c145ccf6` |

如需回退到 v0.9.304，在环境 1 使用本次记录（本次未执行）：

```sh
python3 -I -S /opt/foxray/private/deploy-v0.9.305-vomhc8m_/upgrade_v0.9.305.py --rollback /opt/foxray/private/migration-v0.9.305-20261223-032956.json --apply
```

回退后复查管理与 DNS 版本、网页资源、网络出口及监控续写。
