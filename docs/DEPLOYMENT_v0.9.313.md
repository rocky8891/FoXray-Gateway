# FoXray Gateway v0.9.313 部署与回退

适用环境 1，v0.9.312 升级至 v0.9.313。按[同版升级手册](../upgrade_v0.9.313_README.md)校验、预演、升级和回退。升级前保留原程序、网页、候选及质量和操作历史的在线备份。无数据库迁移或转发策略变更。程序回退使用本次迁移记录，不覆盖升级后产生的历史数据。详见[验收记录](VERIFICATION_v0.9.313.md)。

## 环境 1 · 2026-12-24 北京时间

192.168.1.8 从 v0.9.312 更新至 v0.9.313，构建提交 cd3e895。运行包 527 个文件，源码包 1823 个文件，清单校验通过。本次未部署环境 2，未公开发布。

12:29:53 至 12:30:11 在 /opt/foxray/private/deploy-v0.9.313-ic_8c61d/ 备份候选、策略、端点测速与官方记录，保存受保护文件摘要和原程序、网页实际路径。两份 SQLite 在线备份均通过 quick_check，操作库 4829184 字节，监控库 1011388416 字节，文件权限 0600。

上传运行包、升级及 DNS 脚本并比对 SHA256 和包内成员。12:32:44 预演通过。12:32:56 正式应用，12:33:30 完成，无核心迁移或转发策略变更。迁移记录 verified=true，旧版可执行文件及网页仍在，回退定时器已解除。

| 文件 | SHA256 |
|---|---|
| FoXray-Gateway-v0.9.313-linux-amd64.zip | 1f7173da3833e03cf233880ea2ed890eb1b7bf6a7b04a4e18066c59552cf261f |
| upgrade_v0.9.313.py | 43f68f8e40472b3fec1be55ad5744a2ab9c391c09122fd1658dfc67368896f6a |
| dns_unification_v0.9.313.py | 279185ea0fbb28d6bc03b51a176b509089d4a728ac168ebaf3ab4d152b4b6ea5 |
| foxray_v0.9.313 | f4c35ae54d5435c1e00aeef175a4cf7ed5f7ceca58990cc4d28847e4b06066df |
| FoXray-Gateway-v0.9.313-source.zip | 45988ba555aa3bd57e8a5518af4408d89391239b6c3715e288fdb2c285d35924 |

如需回退至 v0.9.312（本次未执行），使用以下命令，完成后复核 DNS、转发、候选及监控续写：

```sh
python3 -I -S /opt/foxray/private/deploy-v0.9.313-ic_8c61d/upgrade_v0.9.313.py --rollback /opt/foxray/private/migration-v0.9.313-20261224-043256.json --apply
```
