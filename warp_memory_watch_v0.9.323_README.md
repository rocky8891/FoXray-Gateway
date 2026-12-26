# 服务内存长周期只读采样与斜率报告 v0.9.323

适用 FoXray Gateway v0.9.323，脚本 `warp_memory_watch_v0.9.323.py`，Linux x86_64、systemd、Python 3.9+。纯只读采样，不修改任何服务配置、不重启进程、不输出凭据或业务明细。

## 用法

- 采样并输出汇总：`python3 -I -S warp_memory_watch_v0.9.323.py`
- 仅记录当前快照：`python3 -I -S warp_memory_watch_v0.9.323.py --record`
- 仅查看近 7 天（168 小时）斜率与水位报告：`python3 -I -S warp_memory_watch_v0.9.323.py --report --hours 168`

默认记录至 `/opt/foxray/private/service-memory-watch.jsonl`，覆盖 `warp-svc`、`foxray-engine`、`foxray`、`foxray-dns`、`dnsmasq` 五个服务。

## 判定口径

- 严格按同一 `(pid, started_us)` 进程代次计算斜率与 24h / 72h / 7d 净增，不跨重启混算。
- `elevated`：`PSS >= 384 MiB`，或同代次观测满 72 小时且日均 `PSS` 增速 `>= 40 MiB/天`。
- `high`：`PSS >= 512 MiB` 或 cgroup `memory.peak >= 768 MiB`（仅提示维护窗口核查或手工执行 `warp_memory_v0.9.323.py --reclaim-memory`，不自动强杀）。
