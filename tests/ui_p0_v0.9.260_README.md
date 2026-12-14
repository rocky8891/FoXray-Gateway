# FoXray v0.9.260 界面回归

适用完整脚本 `tests/ui_p0_v0.9.260.cjs`。在仓库根目录运行，需要 Node.js、Playwright 和已就绪的 Chromium。若复用独立工具目录，请将 NODE_PATH 指向其 node_modules。

```sh
npm --prefix frontend run build
node tests/ui_p0_v0.9.260.cjs
```

仅使用本地 frontend/dist 和合成数据，拦截全部网络请求。检查单项和多项网络确认、切页、超时与回退，检测与操作日志加载、刷新、筛选、导出及取消，DNS 与代理搜索的慢响应、失败和恢复，桌面每阶段最多 7 项及窄屏重试。截图写入 output/playwright/p0260-*.png。断言失败返回非零退出状态。
