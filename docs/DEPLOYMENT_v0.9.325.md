# v0.9.325 部署与回退

目标环境：环境 1（192.168.1.8）。环境 2（172.20.18.96）不操作。

## 发布前

- 使用 `build_release_v0.9.325.py` 生成 Linux amd64 包。
- 升级前备份 `latency-history.sqlite3`、`operation-history.sqlite3` 和当前配置，执行 SQLite `quick_check`。
- 预演 `upgrade_v0.9.325.py`，确认只替换 FoXray 管理程序、独立 DNS 程序和网页资源，不重启 Xray、WARP、WireGuard、dnsmasq 或 Komari。

## 环境 1

1. 记录当前版本、服务状态、管理 HTTPS、DNS 53/1053/1057 UDP/TCP、代理和 WARP 业务基线。
2. 运行 `upgrade_v0.9.325.py --archive FoXray-Gateway-v0.9.325-linux-amd64.zip --sha256 <包摘要> --apply`。
3. 验证 `/api/health` 版本、`/api/network/dns/observations`、`/api/proxy/observations`、`/api/system/service-memory`。
4. 验证实时拓扑总开关、两类独立开关、质量统计、临时排障采集及自动恢复。
5. 记录 Xray/WARP/WireGuard/dnsmasq/Komari PID 是否保持、数据库写入及业务连通性。

## 回退

使用升级生成的迁移记录：

```sh
python3 upgrade_v0.9.325.py --rollback /opt/foxray/private/migration-v0.9.325-<时间>.json --apply
```

回退后再次核对管理 HTTPS、DNS 双协议、Xray/WARP/WireGuard、网页资源和实时拓扑。实时拓扑扩展字段只读展示，不覆盖原历史表。

## 本次最终变更补充

- 分流决策和 DNS 广告阻断的规则展示统一为“优先级 · 规则名”。代理/WARP、直连、阻断、证据不足和中性状态分别使用蓝、绿、红、橙、灰语义色。
- 规则顺序只在详情中显示为“核心匹配顺序”，不再与“规则顺序”重复，也不把“第 N 条”拼入列表名称。
- 本次仍只部署环境 1（192.168.1.8），环境 2（172.20.18.96）不操作。

## 实际执行结果

- 待环境 1 部署完成后补录预演、应用、健康检查、DNS 双协议和受管服务状态证据。
- 环境 2（172.20.18.96）不操作。
