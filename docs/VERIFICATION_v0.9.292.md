# FoXray Gateway v0.9.292 验收 · 2026-12-19

[部署与回退](DEPLOYMENT_v0.9.292.md) · [产品架构](ARCHITECTURE.md)

- Linux amd64，Go 1.27.4，CGO_ENABLED=0 构建。Linux root 全量测试 144.935 秒通过；go vet 通过。WARP 无端口测量、协议变化、冷却、成功重置及排名相关竞态测试通过。Python 80 项中 77 通过、3 跳过。升级脚本和 DNS 助手相对 v0.9.291 仅替换版本号。
- 配置同步检查和正式构建通过，保留原大包提示。Chromium 合成数据验证 320、390、768、1600 px 下任务中心阅读、详情、翻页与按钮，四个底部按钮均高 32 px，无溢出。候选状态在标题区，工具栏上下 12 px；无端口与暂停场景验证对比按钮禁用、独立检测可用。证据见开发目录 output/playwright/verify-warp292.cjs、verify-task-heading.cjs 及对应图片。
- 线上验收按两台分别进行。没有在生产执行新的指定端点切换，不据此判断 MASQUE TCP 握手恢复。
