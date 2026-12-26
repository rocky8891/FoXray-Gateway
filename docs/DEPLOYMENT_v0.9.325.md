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

- 环境 1（192.168.1.8）已完成 v0.9.324 → v0.9.325 升级，迁移记录为 `/opt/foxray/private/migration-v0.9.325-20261226-143112.json`，`verified=true`，`previous_version=0.9.324`，`version=0.9.325`。
- 北京时间 2026-12-26 22:42 现场复核：`https://192.168.1.8:18443/api/health` 返回 `HTTP 200`、`ok=true`、`dns_ready=true`、`version=0.9.325`；HTTP 18880 健康接口同样返回 `HTTP 200`。
- `foxray.service`、`foxray-dns.service`、`foxray-engine.service`、`warp-svc.service`、`dnsmasq.service`、`komari.service` 均为 `active/enabled`。Xray、WARP、dnsmasq、Komari 进程继续运行，未重启整机或替换 Xray 核心。
- DNS 53、1053、1057 的 UDP/TCP 查询均取得 A 记录应答；管理 HTTPS 18443、HTTP 18880 监听正常。
- 浏览器视觉验收使用正式前端静态包配合隔离合成接口，未向现场写入业务记录。宽屏 1440×900 与窄屏 390×900 均通过：实时拓扑标题区为固定上下两行、统一信息蓝、桌面右边界对齐，窄屏自动换行且横向溢出为 0；截图见 `output/playwright/v0.9.325-topology-1440.png`、`output/playwright/v0.9.325-topology-390.png`。
- 诊断结果视觉验收同样通过：字段值和路径正文为 13px/22px，字段标签为 12px/18px，窄屏横向溢出为 0；截图见 `output/playwright/v0.9.325-diagnostic-1440.png`、`output/playwright/v0.9.325-diagnostic-390.png`。
- 环境 2（172.20.18.96）不操作。
