# FoXray Gateway v0.9.292 双环境部署与回退

适用 v0.9.291 → v0.9.292 的管理程序、独立 DNS、网页升级。[操作步骤](../upgrade_v0.9.292_README.md) · [验收](VERIFICATION_v0.9.292.md)。

1. 核对旧版本、WARP 协议、管理与 DNS 就绪状态、HTTPS 和接管。私有目录内备份两份 SQLite 和 WARP 优选相关状态，核对摘要、预演。
2. 一次一台，使用同版升级脚本 --apply，保留原有 DNS、WARP 策略、外部核心和探测工具。独立 DNS 交接可能短暂中断。失败由脚本回退；迁移记录未确认或业务检查未通过时暂停下一台。
3. 需要手动回退时，按本机 migration 记录运行同版升级工具 --rollback 加 --apply，核对原管理、DNS、网页、接管、WARP 和 HTTPS。不覆盖新增监控或日志记录。
