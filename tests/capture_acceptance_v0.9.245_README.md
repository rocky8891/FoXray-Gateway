# 接管生产验收 v0.9.245

适用于 v0.9.245 的 capture_acceptance_test.go（编译为 gateway-v0.9.245.test）。必须先备份配置、建立并验证升级回退基线，停止 foxray 管理服务后，以 root 明确设置 FOXRAY_CAPTURE_ACCEPTANCE_BASE=/opt/foxray 并仅执行 TestProductionCaptureModes。普通测试默认跳过。

测试会临时关闭 Xray 接管，覆盖仅 WARP 本机、LAN 智能及强制 DNS 模式、确认和回退；使用真实监听、真实 DNS 地址集写入、独立回退助手和 HTTPS 验证。测试结束后由外部受监护的验收事务恢复原配置并执行接管 reconcile/verify，再重启管理进程验证。它不是安装入口，不单独对未知生产环境执行。真实 LAN 与模拟 LAN 的验证另行记录，不能把本机测试当作真实 LAN 验收。
