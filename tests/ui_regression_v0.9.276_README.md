# FoXray v0.9.276 界面回归

适用完整脚本 `tests/ui_regression_v0.9.276.cjs`。在仓库根目录运行，需要 Node.js、Playwright 和已就绪的 Chromium。若复用独立工具目录，请将 NODE_PATH 指向其 node_modules。

```sh
npm --prefix frontend run build
node tests/ui_regression_v0.9.276.cjs
```

仅使用本地 frontend/dist 和合成数据，拦截全部网络请求。检查单项和多项网络确认、切页、超时与回退，检测与操作日志加载、刷新、筛选、导出及取消，DNS 与代理搜索的慢响应、失败和恢复，桌面每阶段最多 7 项及窄屏重试。截图写入 output/playwright/ui262-*.png。断言失败返回非零退出状态。

新增场景覆盖部分失败后只重试剩余项、单项写入、离开草稿与返回、独立区域、主机 CSV 与缩放、断链和零值、无效区间与失败恢复、筛选标读、弹窗焦点与键盘切页、复选框触点、路径和 DNS 模式切换、表单纠错、四种任务组合，以及暂停超过一个刷新周期后继续查看详情并恢复查询。360、390、430、768 像素验证导航和 WireGuard 表格。测试不访问部署环境。

新增 DNS 和代理拓扑折叠框测试。使用 6、8、368 个隐藏选项，核对左右内边距、水平居中、文本可用宽度、右侧箭头和七项上限，并选中折叠项验证路径筛选。覆盖 390、701、768、901、1440 像素视口。

针对 v0.9.276 用户菜单和三个服务的趋势卡片，设置环境变量 `FOXRAY_MENU_ONLY=1` 后运行 `node tests/ui_regression_v0.9.276.cjs`。测试使用本地正式资源和模拟登录，不连接生产管理服务。

仅检查分流模拟和回退开关时，设置 FOXRAY_SIMULATION_ONLY=1 后执行本版本脚本。

FOXRAY_SIMULATION_ONLY=1 运行双向带入、未保存草稿、脚本一致性、导入和错误校验，截图 ui276-client-*、ui276-simulation-*。
