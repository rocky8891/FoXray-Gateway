# FoXray Gateway v0.9.307 部署

环境 1（192.168.1.8）从 v0.9.306 升级。按[同版本升级手册](../upgrade_v0.9.307_README.md)做两库在线备份、包和脚本校验、预演、应用及回退核验。无需迁移监控数据或调整已有策略。见[验收记录](VERIFICATION_v0.9.307.md)。

## 环境 1 · 北京时间 2026-12-23 13:50:52

构建提交 `bd86cf3f79a0f6f49617a2237aa45f6e27941d63`。运行包 521 个文件、源码包 1668 个文件，清单校验通过。仅环境 1（192.168.1.8）升级；两库在线备份、运行包及配套升级和 DNS 脚本位于 `/opt/foxray/private/deploy-v0.9.307-2h3zjk5j/`。上传的三份文件均通过远端 SHA256 校验。预演 v0.9.306 → v0.9.307 通过，13:50:28 应用，13:50:52 迁移记录校验通过。转发语义未变，无核心遥测迁移。保持 WARP 手动模式和正式隧道，未部署环境 2，未公开发布。

| 文件 | SHA256 |
|---|---|
| `FoXray-Gateway-v0.9.307-linux-amd64.zip` | `f3b9b210577cccf25d4d926ecbfd7178720dfa6a7bb66edc6dc2476456526985` |
| `upgrade_v0.9.307.py` | `72e23257cf0d539586aca0d221d34bd4f9ba50aabfe90f247bba07ddd00058f2` |
| `dns_unification_v0.9.307.py` | `93c98eedf3e8b22fc2ab7201307b5a255a78792e53d5c3a27cfe07f24a34e3b5` |
| `foxray_v0.9.307` | `e175ed2b07e1c5b33630ea7e565330bf5388e5e8903514fba0d509c0c3b788a3` |
| `FoXray-Gateway-v0.9.307-source.zip` | `af6bdab00429d707d8bf3b2ccb7e7f50026e8614249bc8ff4e9632a4f092bc3b` |

如需回退到 v0.9.306，在环境 1 使用本次记录（本次未执行）：

```sh
python3 -I -S /opt/foxray/private/deploy-v0.9.307-2h3zjk5j/upgrade_v0.9.307.py --rollback /opt/foxray/private/migration-v0.9.307-20261223-055028.json --apply
```

回退后复查管理与独立 DNS 版本、网页资源、DNS 双协议、网络出口、WARP 和监控续写。
