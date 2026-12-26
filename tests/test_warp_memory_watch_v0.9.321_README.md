# 服务内存长周期采样脚本单元测试 v0.9.321

适用 FoXray Gateway v0.9.321，测试脚本 `tests/test_warp_memory_watch_v0.9.321.py`，对应产品脚本 `warp_memory_watch_v0.9.321.py`，Python 3.9+。

- 运行：`python tests/test_warp_memory_watch_v0.9.321.py -v`

覆盖 `/proc` 解析（`smaps_rollup`、`VmHWM`/`THP_enabled`、64 MiB arena 统计）、跨进程代次隔离斜率计算与 `elevated`/`high` 双门槛判定。
