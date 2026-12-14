# FoXray v0.9.261 界面回归

适用完整脚本 `tests/ui_regression_v0.9.261.cjs`。在仓库根目录运行，需要 Node.js、Playwright 和已就绪的 Chromium。若复用独立工具目录，请将 NODE_PATH 指向其 node_modules。

```sh
npm --prefix frontend run build
node tests/ui_regression_v0.9.261.cjs
```

仅使用本地 frontend/dist 和合成数据，拦截全部网络请求。检查单项和多项网络确认、切页、超时与回退，检测与操作日志加载、刷新、筛选、导出及取消，DNS 与代理搜索的慢响应、失败和恢复，桌面每阶段最多 7 项及窄屏重试。截图写入 output/playwright/ui261-*.png。断言失败返回非零退出状态。

新增场景覆盖部分失败后只重试剩余项、单项写入、离开草稿与返回、独立区域、主机 CSV 与缩放、断链和零值、无效区间与失败恢复、筛选标读、弹窗焦点与键盘切页、复选框触点、路径和 DNS 模式切换、表单纠错、四种任务组合，以及暂停超过一个刷新周期后继续查看详情并恢复查询。360、390、430、768 像素验证导航和 WireGuard 表格。测试不访问部署环境。
