# WARP 进程内存优化脚本离线单元测试 v0.9.322

适用 FoXray Gateway v0.9.322，测试脚本 `tests/test_warp_memory_v0.9.322.py`，对应产品脚本 `warp_memory_v0.9.322.py`，Python 3.9+（Windows/Linux 均可离线执行，不触碰真实 systemd、`/etc` 或网络）。

- 运行：`python tests/test_warp_memory_v0.9.322.py -v`

覆盖场景：
1. 受管清单兼容 `v0.9.291–v0.9.320` 旧版 THP-only 片段与 `v0.9.322`（THP + `MALLOC_ARENA_MAX=2`）片段。
2. 从 `v0.9.291` 旧片段平滑升级，验证 `--rollback` 精准还原原 THP 片段而非删除。
3. 全新安装后 `--rollback` 删除片段。
4. 重启健康检查失败时自动回退至原片段。
5. 检测到手工篡改片段时拒绝覆盖。
6. `--reclaim-memory` 的下限保护（≥ 128 MiB）、未达门槛跳过重启与达标重启后 PSS 下降校验。
