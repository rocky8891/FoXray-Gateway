# v0.9.321 部署与回退

本版目标环境：环境 1（192.168.1.8）。环境 2（172.20.18.96）不操作。

本版包含 WARP 状态/设置缓存分层减频、分服务 5 分钟内存采集（`service_memory_samples`）与只读接口 `GET /api/system/service-memory`，以及新版受管内存脚本 `warp_memory_v0.9.321.py`（支持 `MALLOC_ARENA_MAX=2` 与 `jemalloc` 双模式、`--reclaim-memory`）与巡检脚本 `warp_memory_watch_v0.9.321.py`。正式升级使用 `upgrade_v0.9.321.py`，保留 v0.9.320 作为直接回退点。

## 回退

```sh
python3 upgrade_v0.9.321.py --rollback /opt/foxray/private/migration-v0.9.321-<时间>/migration.json --apply
```

回退后重新核对 `/api/health`、管理 HTTPS、DNS 双协议、Xray/WARP/dnsmasq 状态和网页资源链接。环境 2 不执行本次变更。
