# FoXray Gateway v0.9.311 部署

仅环境 1，v0.9.310 → v0.9.311。按[升级与回退](../upgrade_v0.9.311_README.md)执行两库在线备份、摘要校验、预演及正式应用，核对 DNS、业务、监控与进程。无日志表迁移。若回退，旧版会按原始分类显示历史记录。

## 环境 1 · 2026-12-24 北京时间

构建提交 8ec7e13。10:14:52 操作库与监控库在线备份完成，分别为 4829184 和 1011388416 字节，quick_check 均通过。目录 /opt/foxray/private/deploy-v0.9.311-p5hdp8x6/。运行包 525 个文件，源码包 1770 个文件，清单与上传摘要通过。10:18:23 预演通过，10:18:39 开始应用，10:19:04 返回成功。未部署环境 2，未公开发布。

| 文件 | SHA256 |
|---|---|
| FoXray-Gateway-v0.9.311-linux-amd64.zip | c60bccef56f30ad66102f81dcc612a4ac6d33e2266d80b15fdcacfa2782d620f |
| upgrade_v0.9.311.py | b6c32ea1303679da1f531550a2abb89ac97411e024e551912421cfec9fd7740d |
| dns_unification_v0.9.311.py | eb9d57d3406774a45a1c348135a7e1ddf492651a85ec5a02068c75a1d9cc4457 |
| foxray_v0.9.311 | 6e7c276deea31824f7bf46e62c6eeda409eb7694ce0d0a178bddefd8d7cf4941 |
| FoXray-Gateway-v0.9.311-source.zip | 65f0bc7962cd4fd16af69756ede4b04683451be37d6dfbae861f03fc0ff35171 |

按需回退 v0.9.310（未执行），完成后核对业务、DNS、接管与历史续写：

```sh
python3 -I -S /opt/foxray/private/deploy-v0.9.311-p5hdp8x6/upgrade_v0.9.311.py --rollback /opt/foxray/private/migration-v0.9.311-20261224-021840.json --apply
```
