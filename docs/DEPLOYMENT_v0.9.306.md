# FoXray Gateway v0.9.306 部署

环境 1（192.168.1.8），回退基线 v0.9.305。按[升级与回退](../upgrade_v0.9.306_README.md)备份两库，核对包、脚本和版本，预演通过后应用。保持原有接管、独立 DNS、WARP 正式连接和订阅。使用双阶段看门狗，出现异常检查回退记录、DNS、网络出口及监控续写。详见[验收记录](VERIFICATION_v0.9.306.md)。

## 环境 1 · 北京时间 2026-12-23 13:25:22

构建提交 `341491e`。仅在 192.168.1.8 部署。监控与日志两库的在线备份、运行包和两个升级脚本位于 `/opt/foxray/private/deploy-v0.9.306-6_72i_we/`。三项上传文件已在服务器复核 SHA256。预演 v0.9.305 → v0.9.306 通过，13:25:06 应用，13:25:22 迁移记录校验通过。转发语义未变，无核心遥测迁移。管理与独立 DNS 使用新版；没有切换 WARP、改动订阅、部署环境 2 或公开发行。

| 文件 | SHA256 |
|---|---|
| `FoXray-Gateway-v0.9.306-linux-amd64.zip` | `764c13c5e89c80bab003c88d8ccf414b10bf6241aa3d16e4e4b1c199020337fa` |
| `upgrade_v0.9.306.py` | `a34a2ccf69cc4f063f4e30d3516e85ea3ac5939c726cafd169e17f8eadc30e39` |
| `dns_unification_v0.9.306.py` | `3a7c80f06da6876985cca8bbc6b116af66cf5acbe9eee47703191d1923a4775d` |
| `foxray_v0.9.306` | `a615cbfd0ee5c14854c3dc15484d357cd6b5e6a4356d8f29207b11dc803d4593` |
| `FoXray-Gateway-v0.9.306-source.zip` | `6947e1ed7d04578ced4c7a2efa3d07b5bddbefa28fb3831da6090eb36ea583e7` |

如需回退到 v0.9.305，在环境 1 使用本次记录（本次未执行）：

```sh
python3 -I -S /opt/foxray/private/deploy-v0.9.306-6_72i_we/upgrade_v0.9.306.py --rollback /opt/foxray/private/migration-v0.9.306-20261223-052506.json --apply
```

回退后复查管理与独立 DNS 版本、网页资源、DNS 双协议、网络出口、WARP 和监控续写。
