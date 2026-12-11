# 配置同步检查 v0.9.237

适用完整脚本：`check_config_sync_v0.9.237.mjs`，适用 FoXray v0.9.237。使用前先在 frontend 安装项目锁定依赖。

在 frontend 目录执行 `node scripts/check_config_sync_v0.9.237.mjs`。检查配置写入与预览的分类、局部保存保留其他草稿、服务端规范化值、异步任务结束、网络回退及并发读取反馈；仅运行本地内存验证，不连接或修改生产环境。
