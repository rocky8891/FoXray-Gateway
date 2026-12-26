# v0.9.321 部署与回退

本版目标环境：环境 1（192.168.1.8）。环境 2（172.20.18.96）不操作。

本版包含 WARP 状态/设置缓存分层减频、分服务 5 分钟内存采集（`service_memory_samples`）与只读接口 `GET /api/system/service-memory`，以及新版受管内存脚本 `warp_memory_v0.9.321.py`（支持 `MALLOC_ARENA_MAX=2` 与 `jemalloc` 双模式、`--reclaim-memory`）与巡检脚本 `warp_memory_watch_v0.9.321.py`。正式升级使用 `upgrade_v0.9.321.py`，保留 v0.9.320 作为直接回退点。

## 环境 1 部署与 Phase 0–4 执行记录

- **Phase 0（基线固化与离线预检）**：备份原 `warp-svc.service`、5 个 drop-in 与 `cloudflare-warp 2026.8.2115.0` 非 `/var` 文件归档至 `/opt/foxray/private/warp-phase0-backup-20261226/`，离线拆包确认 `2026.9.3927.0` 单元与 `warp-cli` 12 项关键词兼容。
- **Phase 1（`MALLOC_ARENA_MAX=2` 单变量）**：北京时间 2026-12-26 15:06 通过受管脚本将 `95-foxray-memory.conf` 由 `v0.9.291` 升级为 `v0.9.321` glibc 模式，`PSS` 由 `444.51 MiB` 降至 `101.55–104.01 MiB`，`THP_enabled=0`、`MALLOC_ARENA_MAX=2`、隔离与业务全通过。
- **Phase 2（`cloudflare-warp` 升级）**：北京时间 15:10 按用户授权升级至 `cloudflare-warp-2026.9.3927.0-1.el10.x86_64`，全部 5 个 drop-in 保持完整，`PID=1462104` 4 秒恢复 `warp=on`，`PSS=103.77–108.84 MiB`。
- **Phase 3（FoXray Gateway `v0.9.321` 升级）**：
  - 北京时间 2026-12-26 15:36:07（`07:36:07 UTC`）从 `v0.9.320` 升级至 `v0.9.321`（构建提交 `c2a1ca0`）。
  - 在线包：`output/FoXray-Gateway-v0.9.321-linux-amd64.zip`，SHA256：`ac90c17668625d44112e3cf4c3d9d1d56c368776e82731f448bc04b973f522a9`（535 个运行文件）；暂存与升级目录 `/var/tmp/foxray-v0.9.321-20261226/`。
  - SQLite 在线备份：`/opt/foxray/private/deploy-v0.9.321-20261226/`（`latency-history.sqlite3`、`operation-history.sqlite3`，均通过 `quick_check=ok`）。
  - 迁移记录：`/opt/foxray/private/migration-v0.9.321-20261226-073607.json`（`verified: true`，回退定时器已解除）。
  - 升级后 `foxray`（`PID=1467282`）与 `foxray-dns`（`PID=1467168`）均为 `0.9.321`，`foxray-engine`（`1106244`）、`dnsmasq`（`963`）、`komari`（`1072`）及升级时 `warp-svc` PID 未中断。
  - 同步受管脚本至 `/opt/foxray/private/warp-memory-v0.9.321/`：`warp_memory_v0.9.321.py`（SHA256 `087ea942b2fbff7f717000403563660d9a684bdc76cabebe01af7947b41fad7b`）与 `warp_memory_watch_v0.9.321.py`（SHA256 `1c2cc425379bf57ab6dfc2d9885b8ee957431974ce2f883d7dbbb4b51974636e`）。
- **Phase 4（journald 日志降噪与 `jemalloc` 验证上线）**：
  - `90-log-info.conf` 原件备份至 `/opt/foxray/private/warp-phase0-backup-20261226/90-log-info.conf.orig`，更新增加 `LogFilterPatterns=~network_info::linux::power_notifier.*dbus connection failed, trying again in`（适配 `warp-svc` 输出中的 ANSI 转义符），保持 `/run/dbus:ro` 隔离与 `verifyWarp()` 不变。
  - 安装 `jemalloc-5.3.0-10.el10_1.x86_64`（`/usr/lib64/libjemalloc.so.2`）。北京时间 15:37:22 首次应用时因外网到 `162.159.198.2` 突发 MASQUE UDP 抖动超时（同样延迟回退后的 glibc 进程 112 秒），触发脚本 70 秒自动回退回 `v0.9.321` glibc，现场验证了自动回退链路有效且无崩溃；外网恢复后于北京时间 15:42:04 重新执行 `warp_memory_v0.9.321.py --apply --allocator jemalloc`，8.9 秒一次通过（`PID=1469126`，`THP_enabled=0`，`libjemalloc.so.2` 已映射，`MALLOC_CONF=dirty_decay_ms:5000,muzzy_decay_ms:5000,narenas:2`，180 秒回退定时器已解除，上一份 `v0.9.321` glibc 配置留存于 `/opt/foxray/private/warp-memory-v0.9.321-prev.conf`）。

## 回退

1. **回退 `jemalloc` 至 `v0.9.321` glibc（`MALLOC_ARENA_MAX=2`）**：
   ```sh
   python3 -I -S /opt/foxray/private/warp-memory-v0.9.321/warp_memory_v0.9.321.py --rollback
   ```
2. **回退 `90-log-info.conf`**：
   ```sh
   cp /opt/foxray/private/warp-phase0-backup-20261226/90-log-info.conf.orig /etc/systemd/system/warp-svc.service.d/90-log-info.conf
   systemctl daemon-reload && systemctl restart warp-svc
   ```
3. **回退 FoXray Gateway `v0.9.321` 至 `v0.9.320`**：
   ```sh
   python3 /var/tmp/foxray-v0.9.321-20261226/upgrade_v0.9.321.py --rollback /opt/foxray/private/migration-v0.9.321-20261226-073607.json --apply
   ```

回退后重新核对 `/api/health`、管理 HTTPS、DNS 双协议、Xray/WARP/dnsmasq 状态、`/run/dbus` 隔离和网页资源链接。环境 2 不执行本次变更。
