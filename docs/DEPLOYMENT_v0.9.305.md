# FoXray Gateway v0.9.305 部署

目标环境 1（192.168.1.8），回退基线 v0.9.304。按[升级与回退](../upgrade_v0.9.305_README.md)在服务器本地在线备份两库并执行 quick_check，核对运行包及脚本 SHA256，先预演再应用。保留接管、核心、DNS 配置、正式 WARP 隧道和既有订阅。使用两阶段看门狗，若需人工回退，以本次 migration 记录执行 --rollback 并复查网页、DNS、出口和监控。详见[验收记录](VERIFICATION_v0.9.305.md)。
