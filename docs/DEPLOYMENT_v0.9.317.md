# v0.9.317 部署与回退

环境 1 从 v0.9.316 升级。按[升级手册](../upgrade_v0.9.317_README.md)备份、校验和预演，再应用。无需预置迁移或可选网络参数。异常时使用本版升级记录回退至 v0.9.316。见[验收](VERIFICATION_v0.9.317.md)。

2026-12-24 北京时间，构建提交 1986a5a。环境 1 在 15:02:17 完成 20 个文件和两份 SQLite 在线备份，位于 /opt/foxray/private/deploy-v0.9.317-vblhuqfk/backup。操作库 4,829,184 字节，监控库 1,011,388,416 字节，quick_check 均通过。备份后首页服务卡片的显示设置与控制状态时间戳变化，切换前在同级 at-switch 目录补存这两份文件。未用早期副本覆盖现场。

服务器重算两份升级脚本与运行包的 SHA256，包内二进制与脚本也与本地一致。15:04:30 预演成功。15:05:36–15:06:01 执行标准升级，预修复和迁移均 verified，两个保护定时器均已解除。未执行旧预置迁移或手动切换端点。环境 2 未操作，未公开发布。

回退入口已核对，未执行回退。仅适用于本次 v0.9.317 升级，执行前确认没有后续升级或其他并发操作：

```sh
python3 -I -S /opt/foxray/private/deploy-v0.9.317-vblhuqfk/upgrade_v0.9.317.py --rollback /opt/foxray/private/migration-v0.9.317-20261224-070537.json --apply
```

| 文件 | SHA256 |
|---|---|
| upgrade_v0.9.317.py | a05199081258a8eba418c0ecdad86e4abba95e834f8cd041e6d82577da0dcb5f |
| dns_unification_v0.9.317.py | c7b3b6a8543fa8296735f4ccbe41ba90664094d3ee9f899a8a75ad924dbd24e1 |
| FoXray-Gateway-v0.9.317-linux-amd64.zip | 3b0768d8b41241acbdf00cf66f35fec2203b26581542de31a0e07d2cdc5df303 |
| FoXray-Gateway-v0.9.317-source.zip | b0b5aece1be955ba0a40a88d65fd32f7a1cb517d43b6f44806529557cacb1868 |
| foxray_v0.9.317 | 133c352f6bc0cd6da7d63bf239bb544dbc5ba15359d60a09137e88491d87ed86 |
