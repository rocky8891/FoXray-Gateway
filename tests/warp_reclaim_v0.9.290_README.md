# WARP 重连回收验证 · FoXray v0.9.290

适用脚本 `tests/warp_reclaim_v0.9.290.py`，也可对 FoXray v0.9.289 现场单独取证。要求 Linux、systemd、cgroup v2、Python 3.9+、可读 warp-svc 的 /proc、fd、网络命名空间、smaps_rollup 和服务组内存。只读，不切换隧道、不发探测包、不更改文件或服务。输出为逐行 JSON，时间为北京时间。

在网关的受控会话中运行。第一次命令取单点；第二次建议在**确认隧道恢复**时启动，采样至 60 分钟。长窗口需使用足以持续运行的会话。若仅允许短 SSH 调用，用第三次命令做 90 秒窗口，各窗口只能比较总数。

```bash
python3 tests/warp_reclaim_v0.9.290.py
python3 tests/warp_reclaim_v0.9.290.py --seconds 3600 --interval 30
python3 tests/warp_reclaim_v0.9.290.py --seconds 90 --interval 30
```

- 时长 0–7200 秒，间隔 5–300 秒。记录开始、间隔和结束时点。采样相对起点使用单调时钟。不能直接使用 systemd active 作为恢复时刻，须另查 WARP 实际出口、握手与重试日志。在第 10/30/60 分钟比较。
- `udp` 是当前主进程持有的唯一 UDP/UDP6 套接字数，等于 FD 指向的 socket inode 与该 PID 所在网络命名空间 UDP 表的交集。FD 可重复指向同一 socket。原始 inode、地址、端口不输出，集合仅保留在本次进程内。
- `baseline` 是起点集合大小；`retained` 是每次采样均存在的起点套接字；`released` 是中途至少一次未见的数量。采样非原子，短暂复用无法排除。主进程启动标识或命名空间变化则终止，不能把重启归为自然回收。
- `empty` 是双方队列皆空的个数；`rx_bytes`、`tx_bytes` 是当前内核队列计数，不能当作进程内存或累计流量。`pss_mib` 与 `anon_mib` 分别为进程 PSS 和其中的匿名 PSS，`group_mib` 是服务组 memory.current，不能相加。
- 若隧道恢复、旧集合不下降，记录版本和窗口，单独评估 FD 余量、PSS 与服务组趋势；总数不变不等于同一批套接字，也不足以判定泄漏或厂商内部机制。脚本不包含重启、关闭 FD 或自动修复逻辑。
