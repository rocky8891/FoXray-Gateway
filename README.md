# FoXray Gateway

自托管的 Linux 网络网关。用一个 Web 控制台管理 DNS、代理分流和 VPN，追踪一次访问从域名解析到出口选择的全过程。

**v1.0.8** · Linux x86_64 · Go + React · [GPL-3.0-only](LICENSE)

[下载正式版](https://github.com/rocky8891/FoXray-Gateway/releases/tag/v1.0.8) · [部署手册](install_v1.0.8_README.md) · [使用手册](docs/USER_GUIDE.md) · [升级与回退](upgrade_v1.0.8_README.md) · [常见问题](docs/HELP.md)

## 可以用它做什么

| 需求 | 控制台中的操作 |
| --- | --- |
| 为不同目的地选择出口 | 管理 Xray 节点和订阅，按优先级将流量交给代理、WARP、直连或阻断 |
| 减少重复 DNS 外发 | 在「代理 → DNS配置 → DNS 缓存」分别设置直连和代理的容量与有效期，查看命中率和记录 |
| 解释某次访问 | 在分流模拟中检查规则，联动 DNS 诊断，再用实时拓扑核对实际连接 |
| 管理远程接入 | 配置 WireGuard 接口和对端，检查握手、路由、转发与防火墙 |
| 比较线路质量 | 查看分节点的连接复用延迟、首次访问、成功率和流量，复测 WARP 候选端点 |
| 维护网关 | 查看主机资源、管理备份和更新，核对网络变更计划及回退状态 |

FoXray 使用独立 DNS 进程。管理服务常规重启时，DNS 可继续使用已保存策略。Xray、WARP 和 WireGuard 按需启用；Komari 仅连接已有服务。项目适用于由可信管理员维护的单一网络。

## 首次安装

准备一台使用 systemd、有明确 IPv4 默认出口的 Linux x86_64 主机。需要联网获取系统依赖和所选组件。以下命令仅下载、校验、解压并预览，不修改系统服务。

```bash
set -e
base=https://github.com/rocky8891/FoXray-Gateway/releases/download/v1.0.8
pkg=FoXray-Gateway-v1.0.8-linux-amd64.zip
curl -fLO "$base/$pkg"
curl -fLO "$base/SHA256SUMS.txt"
sha256sum --check --ignore-missing SHA256SUMS.txt
unzip -q "$pkg" -d foxray-1.0.8
cd foxray-1.0.8
bash install_v1.0.8.sh --plan --listen 127.0.0.1:18880
```

按[部署手册](install_v1.0.8_README.md)确认端口、DNS 和管理通道后再安装。已有实例请直接看[升级与回退](upgrade_v1.0.8_README.md)。先让一台测试客户端验证解析和出口，再调整全网网关。

## 发行文件

| 文件 | 用途 |
| --- | --- |
| `FoXray-Gateway-v1.0.8-linux-amd64.zip` | 在线安装包，含 Linux 程序、网页、安装及升级工具 |
| `FoXray-Gateway-v1.0.8-source.zip` | 对应源码、依赖锁、测试和构建工具，供审阅或自行构建 |
| `SHA256SUMS.txt` | 上述两个 ZIP 的摘要 |

GitHub 自动生成的 Source code 归档不含预编译程序。项目仅维护当前正式版，升级前请自行保留上一个可用版本和受保护的备份。

[发行说明](release-notes/v1.0.8.md) · [运维](docs/OPERATIONS.md) · [产品架构](docs/ARCHITECTURE.md) · [源码构建](build_release_v1.0.8_README.md) · [贡献指南](CONTRIBUTING.md) · [安全报告](SECURITY.md) · [第三方来源](ACKNOWLEDGEMENTS.md)
