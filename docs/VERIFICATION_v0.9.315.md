# FoXray Gateway v0.9.315 验收

验证快速握手 13/19 后直连失败但独立复核成功、无可用对照、复核失败与任务取消。检查任务详情在深浅主题及小屏的布局、复制、展开、收起、返回和跨日时间。上线后核验服务、接管、DNS、候选数据和前端文件。

- 2026-12-24 构建 0035cee。正式前端构建、圆角、配置同步、两份 shell 语法、Chromium 模拟 API 1440/390/320 px（模拟复制反馈）均通过。Python 221 项，218 通过、3 跳过。Linux Go 1.27.4 全量在隔离用户空间仅 TestDNSDiagnosticPacketSocketMatchesThisQuery 失败：AF_PACKET 创建返回 EPERM。独立用户和网络空间 unshare -Urn 启用回环后，原用例单独通过。
- 北京时间 13:47:08 环境 1 两个运行程序哈希符合安装包，管理和 DNS 均为 0.9.315，8 项 DNS、12 项业务和接管核验通过。Xray 969149、WARP 220322、dnsmasq 963 保持原 PID，WARP Connected / healthy。WARP 8 份文件与备份逐字节相同，MASQUE UDP 19、TCP 2。无生产端点复测、切换或断网模拟，实际任务复核效果待后续触发。
- 网页 178/178 个文件与安装包匹配。HTTPS 监听在管理地址 18443，非回环。实测页面加载的 index-Br2j2PDQ.js、index-BRZl96mN.css 与包内一致，包含日志展开和明细分组，匿名候选接口 401。
- 截至 13:47:55，13:46:47 后新增主机样本 1、流量 6、业务采样 11，5 行延迟统计更新；升级后管理、DNS 错误级日志 0。见[回退记录](DEPLOYMENT_v0.9.315.md)。
