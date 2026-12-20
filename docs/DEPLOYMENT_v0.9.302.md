# FoXray Gateway v0.9.302 部署

目标为环境 1（192.168.1.8），回退基线 v0.9.301。按[升级手册](../upgrade_v0.9.302_README.md)校验安装包、升级入口与 DNS 配套脚本，核对服务及转发基线，在线备份监控与操作历史并检查完整性。先预演，确认后使用带独立看门狗的升级流程。

本版调整卡片间距，无数据库迁移或代理规则变更。切换后核对运行二进制与网页文件、HTTPS 入口、DNS、直连、代理、WARP 和历史采集，记录本次迁移生成的回退路径。参见[验收记录](VERIFICATION_v0.9.302.md)。

## 环境 1 · 北京时间 2026-12-20 10:56:13

本地构建提交 `2478e47`。私有目录内完成两个 SQLite 在线备份并通过 quick_check。预演和应用前分别校验安装包、升级入口及 DNS 配套脚本。升级器确认 v0.9.301 → v0.9.302，转发语义保持，未迁移核心遥测。环境 2 未操作。

| 文件 | SHA256 |
|---|---|
| FoXray-Gateway-v0.9.302-linux-amd64.zip | `86374a6ad7660d475a1ef4ffb20df5b3e2da9fc03228e8e4e8cd64b9dab08b27` |
| upgrade_v0.9.302.py | `7fde5844b14cbfe23a6eb183d93ebe42a367f004da6cb97a5a7704541914c56a` |
| dns_unification_v0.9.302.py | `9d2e3e28ec9e78dd88b9dddb26a22fd0afc4bb1886c50def06fd375d8bdd0273` |
| foxray_v0.9.302 | `1169f57380e05c3515176510d797fcdb6d404c49dd5609ebb6d4f9e5292a443c` |
| FoXray-Gateway-v0.9.302-source.zip | `677a21cc2fa402b2592f4d42c9d18bf3dab6da6576c09cf62b1bf41b535b41e1` |

需要回退至 v0.9.301 时，在环境 1 执行：

~~~sh
python3 -I -S /opt/foxray/private/deploy-v0.9.302-m10solo4/upgrade_v0.9.302.py --rollback /opt/foxray/private/migration-v0.9.302-20261220-025557.json --apply
~~~

回退后确认管理与独立 DNS 程序和网页版本一致，复核解析、代理、直连和监控历史。
