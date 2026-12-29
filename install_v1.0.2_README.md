# 在线部署手册 · FoXray Gateway v1.0.2

适用脚本：`install_v1.0.2.sh`。以下步骤用于全新 Linux x86_64 主机。已有 FoXray 实例请使用[升级手册](upgrade_v1.0.2_README.md)。

## 1. 确认主机和网络

使用独立虚拟机或有备用管理通道的服务器。要求 systemd、root 权限、可用的 IPv4 默认路由、可访问的系统软件源，以及与所选组件对应的官方源。下载工具需要 curl、unzip 和 sha256sum。

```bash
uname -m
cat /etc/os-release
ip -br address
ip -4 route show default
ss -lntup | grep -E ':(53|1053|1057|18880)\b' || true
systemctl is-active dnsmasq || true
```

- 确认架构为 `x86_64`，记录当前网关、接口、LAN 网段和 SSH 回程。多网卡环境先核对自动识别结果。可用 `/etc/foxray/topology.json` 明确指定 `interface` 和 `lan_cidr`，填写本机真实值。
- 核对 TCP/UDP 53 的现有服务、内部 DNS 监听和管理端口。安装会配置 dnsmasq；已有解析业务时先备份并安排迁移，避免两个进程抢占同一监听地址。
- 安装器使用 dnf 或 apt-get 补齐依赖，包括 nftables、iproute、dnsmasq、Certbot 与 dns-cloudflare 插件。使用 dnf 时可能需要 EPEL。预编译包不要求服务器安装 Go 或 Node.js。

## 2. 获取并核验

在新的空目录中执行。文件应来自[本项目 v1.0.2 正式发行页](https://github.com/rocky8891/FoXray-Gateway/releases/tag/v1.0.2)。

```bash
set -e
base=https://github.com/rocky8891/FoXray-Gateway/releases/download/v1.0.2
pkg=FoXray-Gateway-v1.0.2-linux-amd64.zip
curl -fLO "$base/$pkg"
curl -fLO "$base/SHA256SUMS.txt"
sha256sum --check --ignore-missing SHA256SUMS.txt
unzip -q "$pkg" -d foxray-1.0.2
cd foxray-1.0.2
bash install_v1.0.2.sh --help
bash install_v1.0.2.sh --listen 127.0.0.1:18880 --plan
```

必须看到运行包对应的 `OK`。预演仅列出参数选择，`auto` 表示按已有组件清单或新装默认值决定。预演不会探测所有依赖、接口及端口冲突。

## 3. 安装

以下示例启用 Xray，管理端仅监听回环口。预演和执行应使用相同的组件与监听参数。

```bash
sudo bash install_v1.0.2.sh --non-interactive --listen 127.0.0.1:18880
```

| 参数 | 新装行为与可选项 |
| --- | --- |
| `--listen IPv4:port` | 默认 `0.0.0.0:18880`。若绑定管理网 IP，应先限制允许访问的来源 |
| `--with-xray` / `--without-xray` | 默认启用。仅用其他组件时可明确关闭 |
| `--with-wireguard` / `--without-wireguard` | 默认关闭。启用前确认系统内核与 WireGuard 工具可用 |
| `--with-warp` / `--without-warp` | 默认关闭。新装 WARP 需先了解并接受其服务条款，再显式加 `--accept-warp-tos` |
| `--with-komari --komari-url URL` / `--without-komari` | 默认关闭。仅检查并连接已有 Komari，不安装服务 |
| `--non-interactive` / `--plan` | 分别用于按参数执行、仅显示计划。省略时可在终端交互选择 |

程序写入 `/opt/foxray`。安装器准备组件、初始化配置，注册管理服务与独立 DNS 服务，配置并启用 dnsmasq。安装组件并不表示已选中可用节点或已接管 LAN 流量。

## 4. 首次登录与验收

在服务器上检查：

```bash
systemctl is-active foxray.service foxray-dns.service dnsmasq.service
curl --noproxy '*' -fsS http://127.0.0.1:18880/api/health
sudo /opt/foxray/foxray --base /opt/foxray --dns-worker-status
```

三项服务应为 `active`；健康结果应有 `ok: true`、`version: "1.0.2"`、`dns_ready: true`。若绑定其他地址，替换命令中的主机和端口。

使用示例的回环监听时，在**管理电脑**运行以下命令，将 `user@gateway` 换成真实 SSH 目标：

```bash
ssh -N -L 18880:127.0.0.1:18880 user@gateway
```

保持隧道开启，浏览器访问 `http://127.0.0.1:18880`，设置管理用户名、密码和确认密码，保存后重新登录。若要开放管理网访问，先完成[访问控制与证书设置](docs/USER_GUIDE.md)。最后在一台客户端验证 UDP/TCP DNS、实际业务出口及原管理通道。

安装未通过时，先查看[运维排障](docs/OPERATIONS.md)。不要连续运行安装器覆盖现场。
