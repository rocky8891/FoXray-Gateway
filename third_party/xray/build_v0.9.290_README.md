# FoXray v0.9.290 · Xray 26.11.9 Linux 候选构建

适用 `build_v0.9.290.py` 与 `xray-26.11.9-foxray.patch`。这是 FoXray 修改构建，不能视为上游官方二进制。FoXray 的 DNS 保护不依赖该补丁；只有实际换用这个构建的核心才具备本次 Hysteria 等待上限与进程 THP 行为。

## 可复核的构建

在仓库根目录、Linux 原生架构、非生产目录运行。需要 Python 3.9+、GNU patch、Go 1.27.4、上游模块缓存或可访问 Go 模块源。已验证 linux/amd64。源码固定为 [XTLS/Xray-core 676eaf6](https://github.com/XTLS/Xray-core/tree/676eaf66f8f05d4d558ee7a74b4736623d3feeb9)，对应 26.11.9。codeload ZIP 的 SHA256 为 `05623c5394d82870edcfdd9355169b05453da133544355012b2cd1874e67f100`。下载结果或本地输入校验不符即停止，不跳过验证。

```bash
mkdir -p output
python3 third_party/xray/build_v0.9.290.py --output output/xray-guarded
output/xray-guarded version
sha256sum output/xray-guarded
```

已有源码压缩包时，构建命令加 `--source-zip /path/to/core.zip`。不覆盖已有输出。脚本在临时目录解压、零模糊匹配打补丁、执行 TCP/UDP 拨号预算测试、以 CGO_ENABLED=0 构建、核验标识 `676eaf6-foxray.0.9.290`，不安装、不启动服务。更新上游要重新检查锁、HTTP/3 RoundTrip 的退出和清理，以及 TCP/UDP 获得流后的上下文生命周期。按[回环验收](loopback_v0.9.290_README.md)比较同源未修改构建。

## 使用边界与回退

- Hysteria 客户端在途拨号共 64 个，包括当前持锁者，超限即返回错误。普通建立阶段上限 10 秒；smartdns-proxy 和 probe-* 入口的目标端口 53 为 850 毫秒。调用方更早取消仍有效。未缩短已建立流的寿命。高延迟冷握手、登录突发及其他协议需另行验收。
- Linux 初始化时尝试 PR_SET_THP_DISABLE，不写全局设置。失败只向标准错误提示；需看进程 /proc/PID/status 中 THP_enabled。仅对核心设置 FOXRAY_XRAY_THP=inherit 并在计划切换时重启该进程，可保留拨号修正并恢复继承。此开关不主动回收旧进程内存。
- 现场切换须另行授权。先确认 foxray-engine.service 的实际 ExecStart、当前核心路径、文件或符号链接、属主权限与安全上下文，保存原件和摘要。将候选放到独立暂存路径，用服务身份执行候选的 `run -test -c /opt/foxray/engine.json`，确认运行配置兼容和可回退后再走受管接管维护流程，原子切换核心文件。不能直接覆盖运行中程序、跟随符号链接写系统二进制或只重启引擎而忽略 nft 接管恢复。
- 核对实际进程的 /proc/PID/exe 文件摘要、版本标识、THP_enabled、接管、UDP/TCP DNS、普通连接及各出口；异常时按维护检查点恢复原核心文件或原链接、原策略及接管，再作同样复验。默认安装和后续官方核心升级不会自动带上此补丁，须重新核对。FoXray 管理和独立 DNS 必须同版；回退 v0.9.289 必须一起恢复对应 DNS 策略快照。
- 源码及修改文件沿用上游 [MPL-2.0](https://github.com/XTLS/Xray-core/blob/676eaf66f8f05d4d558ee7a74b4736623d3feeb9/LICENSE)。对外分发前，应提供对应版本的完整可获得修改源、许可证、修改说明及依赖许可，保留原声明。此处仅提供本地构建和验证入口。
