# FoXray Gateway v0.9.315 部署与回退

环境 1 从 v0.9.314 升级。按[升级手册](../upgrade_v0.9.315_README.md)备份候选、策略、日志和监控库，校验包摘要，预演成功后应用。确认独立 DNS、业务、管理入口、静态资源、监控续写和候选数据。无新增表或策略迁移；回退用本次迁移记录恢复旧入口，不覆盖后续监控。见[验收记录](VERIFICATION_v0.9.315.md)。

2026-12-24（北京时间），构建 0035cee，运行包 529 个文件、源码包 1875 个文件。13:43:00–13:43:26 在 /opt/foxray/private/deploy-v0.9.315-gelnromx/ 备份 8 份 WARP 文件和 SQLite 操作库、监控库（分别 4,829,184、1,011,388,416 字节，0600，quick_check 均通过）。服务器校验运行包、升级和 DNS 脚本摘要并预演通过。13:46:30–13:46:52 应用；迁移记录 verified=true，未回退，两个保护定时器均已解除。无核心迁移，转发语义保持。仅环境 1，未公开发布。

| 文件 | SHA256 |
|---|---|
| upgrade_v0.9.315.py | 43dbedfb82a7d088a4854b5a0ecce853860b95c1914f5631a3857982ee1e5298 |
| dns_unification_v0.9.315.py | e6bb3b7fdf4bb5f95fbac1267fb6b1953e96d188730b28f535633304e2857fb8 |
| FoXray-Gateway-v0.9.315-linux-amd64.zip | 36fd11264981fdc6689d8e67cc5d4eaff4da50228f627d84f5c30678aa4f6195 |
| FoXray-Gateway-v0.9.315-source.zip | c4d015d4360b71401b1fc17748c1d8baf6fce40cfdb64c485a03f4607972d3d8 |
| foxray_v0.9.315 | b2ff127573b1385923fa42c9f4047a249f45d25791f9e3c457fadd2bcc2cf394 |

回退至 v0.9.314 时使用下列命令（未执行）：

```sh
python3 -I -S /opt/foxray/private/deploy-v0.9.315-gelnromx/upgrade_v0.9.315.py --rollback /opt/foxray/private/migration-v0.9.315-20261224-054630.json --apply
```
