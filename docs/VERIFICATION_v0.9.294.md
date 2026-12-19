

# FoXray Gateway v0.9.294 验收

WSL Go 全量通过；Python unittest 95 项，92 通过、3 跳过。真实 HTTP 本地断连测试：首请求关闭连接，第二次重建，第三次确实复用但 HTTP 503，只有第三次计为复用尝试。覆盖重启迁移、在途结果、老数据、跨窗口查询和删除。正式前端构建、配置同步检查通过；Chromium 模拟 API 验证 1440/390 px 双曲线图例、提示、无样本、旧点、分节点、ICMP 与 WARP 设置保存。见 [部署记录](DEPLOYMENT_v0.9.294.md)。
