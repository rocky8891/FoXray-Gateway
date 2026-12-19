# WARP 进程内存优化 v0.9.291

适用 FoXray Gateway v0.9.291，脚本 warp_memory_v0.9.291.py，Linux x86_64、systemd、Python 3.9+。仅用于以 /bin/warp-svc 无额外参数启动、运行于 /run/netns/foxray-warp 的独立服务。脚本和父目录须由 root 控制。和管理升级分别操作，先备份、预检，逐机执行。需要短暂重启 WARP，避免与管理升级、候选验证或其他网络变更并行。

- 预检：python3 -I -S warp_memory_v0.9.291.py
- 启用：python3 -I -S warp_memory_v0.9.291.py --apply
- 撤销：python3 -I -S warp_memory_v0.9.291.py --rollback

先确认当前官方隧道 warp=on，设置 180 秒独立回退定时器，再写入受管片段 95-foxray-memory.conf。启动时仅本进程执行 PR_SET_THP_DISABLE，然后 exec 原厂程序。确认新 PID、THP_enabled=0 和隧道出口后停止回退定时器。保留脚本直到验收完成。撤销仅删除内容完全匹配的片段并重启客户端，复核原服务与出口。系统全局透明大页、其他服务、注册及端点选择不变。厂商修改启动命令后需复审此覆盖项。

复测观察 /proc/PID/smaps_rollup 中 Pss、AnonHugePages 和同进程句柄，比较相同业务负载下的长期趋势。重启后短期差值不能证明客户端重连套接字已根治。不根据 FD 数量触发自动重启。
