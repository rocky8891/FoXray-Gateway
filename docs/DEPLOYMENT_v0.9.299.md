# FoXray Gateway v0.9.299 部署

环境 1（192.168.1.8）从 v0.9.298 升级。记录服务、出口和监控开关基线，在线备份监控和操作日志数据库并执行 quick_check。按[升级与回退](../upgrade_v0.9.299_README.md)核验安装包、升级脚本和 DNS 模块，预演通过后应用。

本次调整监控界面和吸顶栏样式，不迁移监控数据或偏好。核对程序及静态资源、DNS、转发、服务状态和历史续写。

## 部署记录 · 北京时间 2026-12-20

构建提交 `3f63e74`，使用 Linux amd64 包。环境 1 升级前在线备份两库，quick_check 通过。安装包与两个入口脚本在预演和执行时分别验证 SHA256。未执行核心遥测迁移或调整 THP。

| 文件 | SHA256 |
|---|---|
| FoXray-Gateway-v0.9.299-linux-amd64.zip | `3c45f398068a8ab1d216e3a4b66b2fb0a06c9b2b3822048da79bae27cfdc03f4` |
| upgrade_v0.9.299.py | `ef3070e5262fa6a74f4c91f5a1a972ff2687b5cea60b59e2df7a309e5b61653b` |
| dns_unification_v0.9.299.py | `606958501a1a3aa7377dab6aa06c33f5b26ae0feb0882b1da5c5c3160b1eb951` |
| foxray_v0.9.299 | `f362909cb3d837a04c19086fa8a28e3e87224553b0e2fa1903c1d1f0f7bf7efb` |
| FoXray-Gateway-v0.9.299-source.zip | `625baad04c23514e653f39dfa522eb3a0c2b4b72227f708466c62bbd9a0afeb7` |

下列回退命令仅在需要时于对应主机执行。数据库备份在本次升级脚本所在的私有目录，升级后无需还原数据库。回退后复核健康状态、网页、DNS、出口和历史记录。

环境 1 · 09:20:18 升级确认

~~~sh
python3 -I -S /opt/foxray/private/deploy-v0.9.299-x8qfe0ig/upgrade_v0.9.299.py --rollback /opt/foxray/private/migration-v0.9.299-20261220-012003.json --apply
~~~

验证结果见[验收记录](VERIFICATION_v0.9.299.md)。
