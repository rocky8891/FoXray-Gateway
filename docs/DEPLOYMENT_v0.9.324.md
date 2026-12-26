## 本轮专项补齐

仅部署环境 1（192.168.1.8），环境 2 未操作。除前版 WARP 隔离与缓存策略外，本版增加：DNS 与代理快捷筛选、多级记录操作菜单（详情、命中规则、域名识别依据、分流模拟、DNS 诊断、复制连接信息）、拓扑页大小 500、查询并发上限 2、点数与响应字节预算字段以及统一响应字节头。菜单中的分流模拟复用详情内现有推演，不连接目标或应用配置。

# v0.9.324 部署与回退

目标环境：环境 1（192.168.1.8）。环境 2（172.20.18.96）不操作。

## 发布前

- 使用 `build_release_v0.9.324.py` 生成 Linux amd64 包。
- 升级前备份 `latency-history.sqlite3`、`operation-history.sqlite3` 和当前配置，执行 SQLite `quick_check`。
- 预演 `upgrade_v0.9.324.py`，确认只替换 FoXray 管理程序、独立 DNS 程序和网页资源，不重启 Xray、WARP、WireGuard、dnsmasq 或 Komari。

## 环境 1

1. 记录当前版本、服务状态、管理 HTTPS、DNS 53/1053/1057 UDP/TCP、代理和 WARP 业务基线。
2. 运行 `upgrade_v0.9.324.py --archive FoXray-Gateway-v0.9.324-linux-amd64.zip --sha256 <包摘要> --apply`。
3. 验证 `/api/health` 版本、`/api/network/dns/observations`、`/api/proxy/observations`、`/api/system/service-memory`。
4. 验证实时拓扑总开关、两类独立开关、质量统计、临时排障采集及自动恢复。
5. 记录 Xray/WARP/WireGuard/dnsmasq/Komari PID 是否保持、数据库写入及业务连通性。

## 回退

使用升级生成的迁移记录：

```sh
python3 upgrade_v0.9.324.py --rollback /opt/foxray/private/migration-v0.9.324-<时间>.json --apply
```

回退后再次核对管理 HTTPS、DNS 双协议、Xray/WARP/WireGuard、网页资源和实时拓扑。实时拓扑扩展字段只读展示，不覆盖原历史表。

## 本次最终变更补充

- 分流决策和 DNS 广告阻断的规则展示统一为“优先级 · 规则名”。代理/WARP、直连、阻断、证据不足和中性状态分别使用蓝、绿、红、橙、灰语义色。
- 规则顺序只在详情中显示为“核心匹配顺序”，不再与“规则顺序”重复，也不把“第 N 条”拼入列表名称。
- 本次仍只部署环境 1（192.168.1.8），环境 2（172.20.18.96）不操作。

## 2026-12-26 实际执行结果

- 构建包 SHA256：`6f9ca2dd6213fa8ee1dac9cdf0920f03454c506031d7a7b026b227ceab94c29e`。
- 环境 1 预演与应用均返回 `verified=true`，迁移记录为 `/opt/foxray/private/migration-v0.9.324-20261226-134707.json`；应用后管理健康为 `ok=true`、`dns_ready=true`、`version=0.9.324`。
- 六个受管服务均为 `active/enabled`；DNS 53、1053、1057 的 UDP/TCP 查询通过，管理 HTTPS 返回 200，现有 Xray、WARP、dnsmasq、Komari 进程未被替换或停止。
