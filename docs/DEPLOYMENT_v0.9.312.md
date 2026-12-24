# FoXray Gateway v0.9.312 部署与回退

仅环境 1（192.168.1.8）由 v0.9.311 升级至 v0.9.312，构建提交 8bd8374。按[更新工具](../upgrade_v0.9.312_README.md)切换网页、管理程序及独立 DNS。无数据库迁移，未替换 WarpScout、复测或清理端点、切换隧道。未部署环境 2，未公开发布。

## 环境 1 · 2026-12-24 北京时间

私有目录 /opt/foxray/private/deploy-v0.9.312-h1fpkqd5/，保存候选、端点及官方结果等四份文件的原件副本、配置摘要和两份 SQLite 在线备份。操作库 4829184 字节，监控库 1011388416 字节。初次备份命令等待校验结果超时，11:43:29 独立打开两库副本复核 quick_check、页数与文件大小、权限 0600 和表数据均通过，监控库含 11:42:02 主机样本。

运行包 526 个文件，源码包 1797 个文件。清单、上传的运行包及同版两份脚本 SHA256 一致。11:43:26 预演通过，11:43:41 正式应用，11:44:03 返回成功。见[线上验收](VERIFICATION_v0.9.312.md)。

| 文件 | SHA256 |
|---|---|
| FoXray-Gateway-v0.9.312-linux-amd64.zip | 3a3f91f35cf91b51ec2877da37436ee5731377e62328d6dd256282d29a55e799 |
| upgrade_v0.9.312.py | b90dfda2d10a14142c3c092005a1f9d774d3e16e20921e8b32ab0d628861c6ef |
| dns_unification_v0.9.312.py | 0571b838f2e2710c4c517edb7ed4b037e649b74b3f2be9cf906859eb0c0fbe8b |
| foxray_v0.9.312 | 0de2a425eef0a8f48407e2fc52ea9be76de0c5ae75aeb91dbd1bc9cd907bb19c |
| FoXray-Gateway-v0.9.312-source.zip | db8234084a0437bfea113254f37f7e5f5db3664aa10b0d312116ad936a22d6a7 |

已确认原网页和程序仍在。按需回退至 v0.9.311（未执行），完成后复核 DNS、接管、业务和监控续写：

```sh
python3 -I -S /opt/foxray/private/deploy-v0.9.312-h1fpkqd5/upgrade_v0.9.312.py --rollback /opt/foxray/private/migration-v0.9.312-20261224-034342.json --apply
```

程序回退不会恢复手动移除的地址；「恢复上次候选列表」针对上次发现快照，并非清理撤销。
