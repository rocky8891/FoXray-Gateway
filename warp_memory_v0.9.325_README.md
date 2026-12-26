# WARP 进程内存优化 v0.9.325

适用 FoXray Gateway v0.9.325，脚本 `warp_memory_v0.9.325.py`，Linux x86_64、systemd、Python 3.9+。仅用于以 `/bin/warp-svc` 无额外参数启动、运行于 `/run/netns/foxray-warp` 且保持 `/run/dbus` 隔离的独立服务。脚本和父目录须由 root 控制。和管理升级分别操作，先备份、预检，逐机执行。需要短暂重启 WARP（约 5–15 秒中断），避免与管理升级、候选验证或其他网络变更并行。

- 预检：`python3 -I -S warp_memory_v0.9.325.py`
- 启用 glibc 模式（`THP_enabled=0` + `MALLOC_ARENA_MAX=2`）：`python3 -I -S warp_memory_v0.9.325.py --apply`
- 启用 jemalloc 模式（`THP_enabled=0` + `libjemalloc.so.2` 5 秒脏页归还，需先安装 EPEL `jemalloc`）：`python3 -I -S warp_memory_v0.9.325.py --apply --allocator jemalloc`
- 撤销（还原至升级前原受管片段，或全新安装时删除片段）：`python3 -I -S warp_memory_v0.9.325.py --rollback`

## 变更内容与回退保护

1. **glibc 模式（默认）**：在既有进程级 `PR_SET_THP_DISABLE`（`THP_enabled=0`）基础上，向 `/etc/systemd/system/warp-svc.service.d/95-foxray-memory.conf` 写入 `Environment=MALLOC_ARENA_MAX=2`，将 glibc `ptmalloc2` 64 MiB arena 上限从默认 16 个压降至 2 个。
2. **jemalloc 模式（Phase 4 进阶）**：通过前置 Python 包装器在 `os.execve('/bin/warp-svc', ...)` 时仅向 `warp-svc` 进程注入 `LD_PRELOAD=/usr/lib64/libjemalloc.so.2` 与 `MALLOC_CONF=dirty_decay_ms:5000,muzzy_decay_ms:5000,narenas:2`（不影响前置 Python 进程及其他系统服务），使释放后的脏页每 5 秒主动归还内核，并校验 `/proc/PID/maps` 确实加载 `libjemalloc.so`。
3. **平滑升级与回退**：兼容识别 `v0.9.291–v0.9.320` 旧 THP 片段及 `v0.9.325` 两种受管片段；每次切换前自动备份当前受管片段至 `/opt/foxray/private/warp-memory-v0.9.325-prev.conf`。`--apply` 前核验 `warp=on` 与隔离状态，注册 180 秒独立回退定时器（`foxray-warp-memory-321-recovery`）；重启后核验新 `MainPID`、`THP_enabled=0`、目标分配器生效、网络命名空间匹配、`/run/dbus/system_bus_socket` 不存在及 `CloudflareWARP` 出口 `warp=on`，全部通过后停止回退定时器。系统全局 THP、其他服务、注册与端点选择不变。

复测按 1 小时、24 小时、72 小时和 7 天观察 `/proc/PID/smaps_rollup` 的 `Pss`、`AnonHugePages`、`/proc/PID/status` 的 `VmHWM` 与 cgroup `memory.current`/`memory.peak`。不根据 FD 数量或低 `MemoryMax` 触发无人值守强杀。

## v0.9.325 一次性受控回收

仅在允许短时中断 WARP 隧道的维护窗口显式执行，无自动计划，不改端点、注册或受管片段：

1. **断网 UDP 留存回收**（沿用 v0.9.293–v0.9.320 逻辑）：
   `python3 -I -S warp_memory_v0.9.325.py --reclaim 当前MainPID`
2. **高内存水位显式回收**（v0.9.325 新增）：
   `python3 -I -S warp_memory_v0.9.325.py --reclaim-memory 当前MainPID --min-pss-mib 512`
   下限不低于 128 MiB；加 `/run/foxray-warp-reclaim.lock` 独占锁，间隔 10 秒两次核验 `Pss` 均达到门槛、PID 未变且出口健康时重启一次，复核新进程分配器/THP 状态、出口 `warp=on` 且 `Pss` 确实下降。
