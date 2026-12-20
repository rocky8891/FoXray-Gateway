# FoXray Gateway v0.9.303 部署

本次范围为环境 1（192.168.1.8），回退基线 v0.9.302。变更为前端卡片标题排版，无数据库结构变更或代理规则迁移。按[升级手册](../upgrade_v0.9.303_README.md)确认服务、出口及转发基线，在线备份监控库和操作日志库，核验升级包与两个配套脚本摘要，通过预演后执行带看门狗的升级流程。

核对管理与独立 DNS 运行文件、网页清单、HTTPS 资源、解析及出口状态，复核规则、监控设置与历史采集。结果见[验收记录](VERIFICATION_v0.9.303.md)。

## 环境 1 · 北京时间 2026-12-20 11:20:41

本地构建提交 `b6c6112`。私有目录中的两个 SQLite 在线备份均通过 quick_check。预演和应用前分别校验安装包、升级入口与 DNS 配套脚本。升级器确认 v0.9.302 → v0.9.303，转发语义保持，未迁移核心遥测。环境 2 未操作。

| 文件 | SHA256 |
|---|---|
| FoXray-Gateway-v0.9.303-linux-amd64.zip | `8e4060074b893c0baaa8238265a40b9d2b02322f7c7df987ffd79a15ec657bb0` |
| upgrade_v0.9.303.py | `afc2ffa3656bb64a6503b854452049516a2330ec7dff28feb8f6af1884689620` |
| dns_unification_v0.9.303.py | `e8e359783a67b393ca9b91692de8ce979853ead65a81035ad1d751bba0d34ecf` |
| foxray_v0.9.303 | `bf8b8898a368f8248f3e5d0c45d20be94c7a45374e215ee1224d22eceef507d8` |
| FoXray-Gateway-v0.9.303-source.zip | `478ae93893895b34a8647ebd8051566cb4fb469f55d23a3e41a6a4a936664d7b` |

需要回退至 v0.9.302 时，在环境 1 执行：

~~~sh
python3 -I -S /opt/foxray/private/deploy-v0.9.303-hl1eyblt/upgrade_v0.9.303.py --rollback /opt/foxray/private/migration-v0.9.303-20261220-032023.json --apply
~~~

回退后核对管理、独立 DNS、网页版本、出口与监控续写。
