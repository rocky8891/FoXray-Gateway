# FoXray Gateway v0.9.311 验收

- 修复前复现同出口重置等待、任务历史无已读字段、切换无原因且耗时为零、只改代理 DNS 仍需主路由。修复后使用 [Go 隔离回归](../backend/internal/gateway/switch_audit_test.go)检查同/异出口、历史失败、字段脱敏、任务终态与数据库已读。
- 正式前端构建、圆角与配置同步检查通过。Chromium 使用 [隔离服务](../backend/internal/gateway/log_read_browser_test.go) 和临时 SQLite：1440 px 键盘进入 9 条未读失败的第二页，标记 1 条；独立浏览器在 390/320 px 筛选后标记剩余 8 条，刷新后 0 条，另 2 条成功任务保持未读。模拟分类已读写入失败、重试、数据库重新打开与独立浏览器读取，通过。修正窄屏数字越界并核对 320/390/768/1024 px 顶栏布局。
- Linux amd64 编译、go vet、两份 Shell 语法检查通过。Python 197 项，194 通过，3 跳过。
