# FoXray Gateway v0.9.283 验证记录

上版基线的出口合并实测见[架构检查记录](ARCHITECTURE_REVIEWS.md)。本版采用[浏览器回归](../tests/ui_regression_v0.9.283_README.md)与后端观测测试，现场证据见[部署与回退](DEPLOYMENT_v0.9.283.md)。

2026-12-18 正式前端构建、配置同步、完整浏览器回归、Go vet、Linux amd64 编译、隔离网络命名空间内双栈 TCP、UDP 和重定向负例通过。Linux Python 用例 60 项中通过 57 项，跳过 3 项。安装脚本语法检查及预演通过。
