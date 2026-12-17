# FoXray Gateway v0.9.278 验证记录

监控用例与合成数据结果见[架构检查记录](ARCHITECTURE_REVIEWS.md)。安装验收步骤见[部署记录](DEPLOYMENT_v0.9.278.md)。

2026 年 12 月 17 日。v0.9.278 的 Windows Go 全包测试、Go vet、Linux amd64 网关测试通过。Python 测试共 60 项，通过 57 项，跳过 3 项。安装脚本语法和 --plan 通过。

正式前端构建、圆角和配置同步检查、Playwright 全套界面回归通过。额外使用模拟数据在 1440px 和 390px 验证 WARP 流量与探测筛选、Xray 连接质量、WireGuard 流量，共 8 项通过。模拟验证不代表已测量生产环境全天资源变化。

## 现场观测

2026 年 12 月 17 日北京时间，分别从新进程启动到 20:22:10。以 SQLite 只读连接核对 business_quality 无维度的模块合计，按同一时间和全部维度关联 business_peaks。两套均未发现成功采集缺少对应峰值、末值超过峰值或样本数超出原表。旧版峰值仍可读取。按迁移完成时间检查 traffic_samples，所列新行的采样秒数均大于 0、上下行字节和两个速率峰值均非负。

| 环境 | 连接观测 | 新增流量行 |
| --- | --- | --- |
| 1 | 主机、WARP、WireGuard、Xray 各 29 轮，失败和受限均为 0。Xray 29 轮均有待确认出口，已确认代理连接峰值 15，待确认峰值 229 | Xray 12、WARP 4、WireGuard 4 |
| 2 | WARP、WireGuard、Xray 各成功 14 轮。主机连接采集前 9 轮失败，补齐依赖后 5 轮成功 | WARP 2、WireGuard 2。Xray 代理未启用，节点和流量策略文件不存在，升级前后均无 Xray 流量历史 |

环境 1 路由回调 received 与 identified 均为 450，规则快照 missing 为 0。回调数量与采集到的连接数量口径不同，无法证明所有连接已有对应的出口证据。两台均存在 WireGuard 接口及 WARP 命名空间活动接口。未在生产中强制断开连接或模拟计数器重置，尚无全天负载与长连接改善比例。
