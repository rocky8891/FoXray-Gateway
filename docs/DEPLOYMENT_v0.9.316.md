# v0.9.316 部署与回退

环境 1 从 v0.9.315 升级。先备份并核验，按[升级手册](../upgrade_v0.9.316_README.md)预演和应用，完成后独立预览并迁移旧预置。程序和业务规则检查点分别保留。见[验收](VERIFICATION_v0.9.316.md)。


2026-12-24 北京时间。环境 1，构建 be38d76。14:38:54 完成 /opt/foxray/private/deploy-v0.9.316-mddhrb7q/backup 下 18 个文件和两份 SQLite 备份，操作库 4,829,184 字节，监控库 1,011,388,416 字节，权限 0600，quick_check 通过。升级工具、DNS 脚本、运行包均由服务器重算 SHA256。首个临时单元因标准输出权限在执行程序前退出，已确认无记录、服务仍为旧版；改用独立进程和私有日志启动。

14:43:28–14:43:49 升级预修复和切换均 verified，保护定时器已解除，原配置和引擎文件逐字节不变。迁移记录 /opt/foxray/private/migration-v0.9.316-20261224-064328.json。14:44:56–14:45:09 另行应用已核对指纹的默认规则。单独保留 /opt/foxray/private/preset-v0.9.316.json，内容与备份的三集原规则一致，规则回退的预期 after 为 665b55f863912987ea5b9aa6ede5765f48e167aa9c44af8e7767d2fd3e620623。回退时不得覆盖之后的变更；按升级手册先回退规则并启回管理，复验后如需再用 /opt/foxray/private/deploy-v0.9.316-mddhrb7q/upgrade_v0.9.316.py --rollback /opt/foxray/private/migration-v0.9.316-20261224-064328.json --apply。未执行回退。仅环境 1，未发布到公网。

| 文件 | SHA256 |
|---|---|
| upgrade_v0.9.316.py | 35dbdd38c757e9320c0b0036dd62287825b4d6637b79cb6747ff4a3f8256ee57 |
| dns_unification_v0.9.316.py | 756f8e0fb7bfb0b1d04c3e608dcb33b480f21d6059704993c2fe4b162eeb6de8 |
| FoXray-Gateway-v0.9.316-linux-amd64.zip | 80c7ae309fb514ad80478b2ff2e7049f06d284a1b73ddbd6d08f8e1f61636fc1 |
| FoXray-Gateway-v0.9.316-source.zip | 3629b8010be3ccadf12d273d5483c93e0c4295c8e0ec014d17a4aeee1f8bb12a |
| foxray_v0.9.316 | da3fe5218ca36be0b4ec8bb75df98c6bb09941c7b63b88e5b43657dcb1df899c |
