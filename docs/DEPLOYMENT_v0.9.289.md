# FoXray Gateway v0.9.289 部署说明

环境 1 已升级。新装见[安装手册](../install_v0.9.289_README.md)，已有实例见[升级与回退](../upgrade_v0.9.289_README.md)。

1. 先备份数据库及运行状态，确认原管理、解析及转发基线。按手册核验包摘要，预演，确认版本与路径。
2. 切换后检查 systemd 实际依赖、两个服务的版本、DNS PID、监听和健康状态。等待网络就绪时先查地址与路由；不要放宽来源网段。环境 1 的 40-foxray-network-online.conf 可共存。
3. 用允许的 LAN 客户端对网关 53 端口分别做 UDP 和 TCP 真实域名查询，检查网页访问。管理单独重启后核对 DNS PID 不变。下次计划冷启动后再检查时序。回退只使用对应升级记录。

## 2026-12-18 环境 1（北京时间）

23:15:14–23:15:30，192.168.1.8 从 v0.9.288 升级至 v0.9.289，构建提交 b00c1e2。在线包 FoXray-Gateway-v0.9.289-linux-amd64.zip，SHA256 为 `1c39422f61b35333ce2bce86467a45823fe33a0f406cf0c1c99dea164a363bf2`。包、成员、两份脚本和预演全部通过。没有切换路由模式或迁移旧域名列表。未操作环境 2。

首次临时启动器打开指定日志被拒绝（209/STDOUT），Python 尚未执行；原版本与进程号不变。已重置该临时单元失败状态，在原 SSH 会话直接运行同包升级脚本，保留独立回退计时器机制。SELinux 保持 Enforcing。

私有目录 `/opt/foxray/private/deploy-v0.9.289-g3gpqw7N/` 中的 pre-289-operation-history.sqlite3、pre-289-latency-history.sqlite3 均为 0600，SQLite 在线备份和 quick_check 通过。迁移记录 verified=true，已确认旧程序、前端、接管检查点及 DNS 策略备份存在，备份摘要一致。按需回退时，在此目录以 root 使用原脚本：

```sh
python3 upgrade_v0.9.289.py --rollback /opt/foxray/private/migration-v0.9.289-20261218-151514.json --apply
```

本次未执行回退。回退至旧版独立 DNS 时保留兼容的启动依赖。原 40-foxray-network-online.conf 与 WireGuard 运行目录修复均独立于本包。现场证据和未测项见[验证记录](VERIFICATION_v0.9.289.md)。
