# FoXray v0.9.290 · DNS 与 Xray 26.11.9 故障回归

适用脚本 `loopback_v0.9.290.py`。仅在 Linux 本地测试机执行。需要 Python 3.9+、OpenSSL、可读自身子进程的 /proc 和可用的高位临时端口。服务端、客户端、模拟 DNS 及无响应 UDP 均只绑定 127.0.0.1；运行时生成临时自签证书，服务端只把目标重定向到本地测试 DNS。不要使用真实订阅、生产配置或生产端口。程序不需要 root。

从仓库根目录运行。先按[构建说明](build_v0.9.290_README.md)准备 `output/xray-guarded`。如需对照，解压经过核验的同一源码 ZIP 到测试目录，在其 Go 模块根目录构建未修改核心：

```bash
CGO_ENABLED=0 GOOS=linux GOWORK=off go build -mod=readonly -trimpath -buildvcs=false -ldflags="-s -w" -o /path/to/output/control-static ./main
```

回到仓库根目录。将示例输出目录替换为同一个测试目录；Go 的 -C 会切换到 backend。

```bash
go -C backend test -c -o ../output/gateway.test ./internal/gateway
python3 third_party/xray/loopback_v0.9.290.py --candidate output/xray-guarded --control output/control-static --gateway-test output/gateway.test
python3 third_party/xray/loopback_v0.9.290.py --candidate output/xray-guarded --gateway-burst output/gateway.test
python3 third_party/xray/loopback_v0.9.290.py --candidate output/xray-guarded --control output/control-static --healthy
```

- 默认场景每秒 5 次、共 600 次 HTTP CONNECT，目标为测试网段的 TCP 53。分别覆盖 smartdns-proxy 和 probe-*；对照核心应复现积压。故障末要求候选 CLOSE_WAIT 为 0、FD 回落、THP_enabled 为 0。恢复后同一条连接间隔 11 秒应仍能收发。inherit 模式对照父进程。--count 仅调整核心测试，不能缩短 Go 集成用例。
- --gateway-test 在上述场景同时运行 Go 真实解析器，默认出口按 5 次/秒持续约 120 秒；--gateway-burst 单独验证指定节点按 50 次/秒持续约 12 秒。使用两台合成上游地址，测试期间无真实公网 DNS 请求。放通后保持客户端静默，等待自动探测通过后才发最后一条业务查询。每次启动均使用全新临时目录。
- --healthy 串行比较普通请求与发送后关闭写方向的请求，分别占一半，打印连接至完整响应的 P95。回环时延用于回归，不外推生产吞吐。若测试机不支持 /proc/PID/status 的 THP_enabled 或虚拟化环境调度不稳定，先处理测试前提，不能将缺失的指标当成零。
