# v0.9.321 验收

## 本地验证

- `npm run build`（frontend）：通过，包含 `check_radius_v0.9.321.mjs`、TypeScript 和 Vite 正式构建。
- `node frontend/scripts/check_config_sync_v0.9.321.mjs`：通过；覆盖写入、部分草稿、规范化值、任务完成、回退和过期提示。
- `python3 -m unittest discover -s tests`（WSL Linux）：239 项通过（3 项跳过，0 失败）；`tests/test_warp_memory_v0.9.321.py`（9/9）与 `tests/test_warp_memory_watch_v0.9.321.py`（2/2）通过。
- WSL Go `go vet ./...`、`-race` 专项单测、`TestWarp|TestHost|TestMonitor|TestServiceMemory|TestHistory` 回归与 Linux amd64 正式构建：通过。
- `git diff --check`：通过。
