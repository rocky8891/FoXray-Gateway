# v0.9.321 验收

## 本地验证

- `npm run build`（frontend）：通过，包含 `check_radius_v0.9.321.mjs`、TypeScript 和 Vite 正式构建。
- `node frontend/scripts/check_config_sync_v0.9.321.mjs`：通过；覆盖写入、部分草稿、规范化值、任务完成、回退和过期提示。
- `python3 -m unittest discover -s tests`（WSL Linux）：239 项通过（3 项跳过，0 失败）；`tests/test_warp_memory_v0.9.321.py`（9/9，含 glibc/jemalloc 双模式与回退校验）与 `tests/test_warp_memory_watch_v0.9.321.py`（2/2）通过。
- WSL Go（`Go 1.27.4`）`go vet ./...`、`-race` 专项单测、`TestWarp|TestHost|TestMonitor|TestServiceMemory|TestHistory` 回归与 `CGO_ENABLED=0` Linux amd64 正式构建：通过。
- 打包产物校验：运行包 `output/FoXray-Gateway-v0.9.321-linux-amd64.zip` SHA256 `ac90c17668625d44112e3cf4c3d9d1d56c368776e82731f448bc04b973f522a9`（535 文件）；源码包 `output/FoXray-Gateway-v0.9.321-source.zip` SHA256 `cfadc819a6e24694aa82bb1ee2e8f86796cb1141309cfa68bd348bb0b3ca17d6`（2034 文件）。
- `git diff --check`：通过。

## 环境 1（192.168.1.8）现场验收

- **FoXray Gateway `v0.9.321`（Phase 3）**：
  - 北京时间 2026-12-26 15:36:07 完成升级，迁移记录 `/opt/foxray/private/migration-v0.9.321-20261226-073607.json` 标记 `verified: true`；SQLite 在线备份均通过 `quick_check=ok`。
  - `https://192.168.1.8:18443/api/health` 返回 `{"backend":"Go","dns_ready":true,"ok":true,"version":"0.9.321"}`；`/opt/foxray/foxray --dns-worker-status` 返回 `version: "0.9.321"`、`pid: 1467168`、`ports: [1053, 1057]`、`trips: 0`、`open: 0`。
  - `foxray`（`1467282`）、`foxray-dns`（`1467168`）、`foxray-engine`（`1106244`）、`warp-svc`（`1469126`）、`dnsmasq`（`963`）、`komari`（`1072`）全部 `active/running`，`NRestarts=0`。
  - 分服务 5 分钟内存表 `service_memory_samples` 实测连续写入 2 轮（`07:37:36Z`、`07:42:36Z`，共 10 行，覆盖 5 项服务并准确识别 `warp-svc` 的 PID 换代 `1467744 → 1469126`）。
  - `warp-cli` IPC 减频核对（`cfwarp_service_log.txt`）：升级前 `07:20–07:35 UTC`（15 分钟）累计 `50` 次新连接、`15` 次 `GetConfigSources`（1.0 次/分）；升级后 `07:36:15–07:44:30 UTC`（约 8 分钟，含 2 次 `warp-svc` PID 变更强制失效与手动检查）仅 `20` 次新连接、`4` 次 `GetConfigSources`（稳态下 5 分钟 TTL 将 `settings` 查询降频 80%）。
- **Phase 4.1（journald D-Bus 降噪）**：
  - `90-log-info.conf` 使用 `LogFilterPatterns=~network_info::linux::power_notifier.*dbus connection failed, trying again in` 并通过 `systemd-analyze verify warp-svc.service`。
  - `PID=1469126` 连续运行 2.5 分钟（>50 次 3 秒 D-Bus 重试）期间，`journalctl -u warp-svc _PID=1469126` 录得 `590` 行常规 INFO/WARN 日志，其中 `dbus connection failed` 为 **`0` 行**；同期 `cfwarp_service_log.txt` 正常记录、`/proc/1469126/root/run/dbus/system_bus_socket` 不存在（隔离未放宽）。
- **Phase 4.2（`jemalloc` 验证与业务验通）**：
  - `PID=1469126` 校验：`LD_PRELOAD=/usr/lib64/libjemalloc.so.2`、`MALLOC_CONF=dirty_decay_ms:5000,muzzy_decay_ms:5000,narenas:2`、`/proc/1469126/maps` 已映射 `/usr/lib64/libjemalloc.so.2`、`THP_enabled=0`、`AnonHugePages=0`、`/run/netns/foxray-warp` 与 `/proc/1469126/ns/net` inode 同为 `4026532668`、180 秒恢复定时器已停止（`inactive`）。
  - 10 MB WARP 隧道下载（HTTP 200，`720.7 KB/s`）及 12 秒衰减对照：`PSS` 从 `112.33 MiB` 升至 `112.90 MiB`，12 秒后稳在 `112.93 MiB`，`VmHWM=116.04 MiB`。
  - 首个完整 2 分钟 `upload_stats` 周期（`07:44:07.292Z`，`close time.busy=453µs`）结束后 23 秒：`PSS=112.78 MiB`、`VmRSS=115.85 MiB`、`VmHWM=116.04 MiB`、`RssAnon=64.10 MiB`、cgroup `MemoryCurrent=66.42 MiB` / `MemoryPeak=69.27 MiB`、`NRestarts=0`、`warp=on`（`Colo: LAX`，`loss=0.00%`）。
  - 整机可用内存 `2,457 MiB / 3,648 MiB`（较 Phase 0 基线 `2,098 MiB` 释放 `+359 MiB`），Swap `0`、OOM `0`。
  - 业务验通：直连 HTTPS `200`、代理 HTTPS（`127.0.0.1:16100`）`204`、WARP 出口 `warp=on`、LAN/本机 DNS `53/1053/1057` UDP+TCP 6/6 全通。
  - 已执行 `warp_memory_watch_v0.9.321.py` 为 `PID=1469126` 写入 T+0h 基线至 `/opt/foxray/private/service-memory-watch.jsonl`。

## 未验证与长周期跟踪项

- `2026.9.3927.0 + jemalloc` 在 24h / 72h / 7d 长周期运行下的 `PSS` 斜率、cgroup 峰值与每 2 分钟 `upload_stats` 尖峰演化需通过 `GET /api/system/service-memory` 与 `warp_memory_watch_v0.9.321.py --report` 后续复核。
- 环境 2（172.20.18.96）不操作；本次未向 GitHub 推送代码或发布 Release。
