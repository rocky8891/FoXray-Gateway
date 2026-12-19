# FoXray Gateway v0.9.290 部署手册

适用完整脚本：`install_v0.9.290.sh`；对应二进制 `foxray_v0.9.290` 与前端 v0.9.290。打包脚本与手册为 `build_release_v0.9.290.py` / `build_release_v0.9.290_README.md`。

在不能访问官方源的 Rocky Linux 9 或 10 x86_64 目标机上，使用[离线安装手册](prepare_offline_v0.9.290_README.md)。

## 部署要求

- Linux amd64；正式验证环境Rocky Linux 10，使用systemd、nftables与Linux网络工具。Rocky Linux 9.7 x86_64 已现场通过拓扑预检（ens3、DHCP 默认路由）；四组件联动需安装后验收。
- root用于系统安装和网络管理。不是无特权容器应用。
- 从 IPv4 主路由表选取有效且优先级最高的默认出口。默认由出口 IPv4 地址推导 LAN，使用系统配置的非回环 DNS 作为直连引导解析器。多网卡或需要缩小 LAN 范围时可显式配置。
- 安装依赖包括curl、jq、nft、ip、ping、setpriv、unzip、tar；启用WireGuard还需相应内核/工具。WARP新安装要明确接受官方条款。
- 服务器需要访问所选组件的官方源；不要在无法恢复的唯一SSH连接上首次修改默认路由。

安装器提供apt/dnf依赖分支，不表示两个系统系列的所有组件更新操作均已验证。现有组件接管、端点扫描、透明路由等应按实际系统单独验证。无经过本版验证的Docker部署方案。

## 拓扑预检与覆盖

校验和解压发行包后执行（ZIP 解压未保留可执行位时，先运行 `chmod u+x foxray_v0.9.290`）：

```sh
./foxray_v0.9.290 --check-topology
ip -4 route show default
ss -ltn 'sport = :18880'
```

预检输出 `interface`、`lan_cidr` 和 `upstream_dns`。如果 `upstream_dns` 为空，直连引导查询使用系统 resolver 提供的服务器地址。需要覆盖探测结果时创建 `/etc/foxray/topology.json`，以下字段可逐项省略：

```json
{"interface":"ens3","lan_cidr":"172.18.0.0/16","upstream_dns":"192.0.2.53"}
```

示例 DNS 地址须替换为真实可达的解析器。新安装的 LAN 接管默认关闭，验证 LAN 范围和管理链路后再开启。改动拓扑配置后，在维护窗口重启管理服务和相关独立服务，再重新应用代理配置。已有安装需先核对新版预检结果与原有拓扑一致，保留现有明确设置的直接／代理 DNS 列表。

## 校验与安装

从官方Release下载发行包和`SHA256SUMS.txt`。不要将未知镜像源的校验值当作真实性证明。

```sh
sha256sum --ignore-missing -c SHA256SUMS.txt
unzip FoXray-Gateway-v0.9.290-linux-amd64.zip -d foxray-0.9.290
cd foxray-0.9.290
bash install_v0.9.290.sh --plan
sudo bash install_v0.9.290.sh --non-interactive --with-xray --without-wireguard --without-warp --without-komari
```

`--plan`只显示计划、不写入系统；正式安装会创建目录、安装依赖并初始化/接管所选组件。

目标目录固定为`/opt/foxray`。新安装默认监听`0.0.0.0:18880`，即全部 IPv4 网卡；浏览器使用服务器实际 IP 访问。首次安装默认启用Xray，其他组件默认不启用；已有`components.json`在未显式指定组件选项时沿用。Komari仅连接独立部署实例。

| 参数 | 含义 |
| --- | --- |
| `--plan` | 只查看安装选择，不执行 |
| `--non-interactive` | 不询问组件选择 |
| `--with-xray` / `--without-xray` | 启用/不启用Xray组件管理 |
| `--with-wireguard` / `--without-wireguard` | 启用/不启用WireGuard管理 |
| `--with-warp` / `--without-warp` | 安装/启用或不启用WARP |
| `--accept-warp-tos` | 明确接受WARP条款；新装WARP所需 |
| `--with-komari` / `--without-komari` | 连接/不连接独立Komari服务 |
| `--komari-url HTTP_URL` | 指定Komari地址并执行相应校验 |
| `--listen IPv4:port` | 设置监听地址；非回环监听需自行限制来源 |

四组件安装前确认管理端口可用，Xray 和 WARPSCOUT 下载可达，WireGuard 内核模块可用，WARP 仓库及依赖就绪。由部署者阅读并接受 WARP 条款后执行：

```sh
sudo bash install_v0.9.290.sh --non-interactive --with-xray --with-wireguard --with-warp --accept-warp-tos --without-komari --listen 0.0.0.0:18880
```

## 访问控制台

浏览器直接访问 `http://<服务器IP>:18880`。若使用 SSH 隧道：

```sh
ssh -N -L 18880:127.0.0.1:18880 admin@gateway.example
```

SSH 隧道建立后可打开`http://127.0.0.1:18880`。没有内置登录系统；仅允许回环/内网来源不是用户身份认证。需要反向代理时先部署TLS、独立认证和访问名单，再配置`FOXRAY_ALLOWED_HOSTS`允许明确的Host名称，见配置与安全手册。

不要为了省去访问控制直接将管理端口公开。若在可信内网监听其他IPv4地址，必须同步核对Host允许名单与主机防火墙。

## 安装后核验

```sh
systemctl is-active foxray.service foxray-dns.service
systemctl show foxray.service foxray-dns.service -p Wants -p After
sudo /opt/foxray/foxray --base /opt/foxray --dns-worker-status
curl -fsS http://127.0.0.1:18880/api/health
readlink -f /opt/foxray/foxray
journalctl -u foxray.service -n 60 --no-pager
```

四组件分别验证 FoXray 保存一般设置、Xray 节点实际出站、WARP 隔离出口、WireGuard 测试对端握手和双向流量。每一步核对管理连接和主路由。

健康接口应返回`ok:true`与`version:0.9.290`。已有部署可能沿用不同监听地址，替换命令中的地址。核对节点、组件服务、现有DNS、主路由、策略路由和受保护接口，再执行检测或切换。

## 升级及卸载

已有安装使用[管理程序更新工具](upgrade_v0.9.290_README.md)，不重装转发组件。后续版本可在版本管理卡片查看更新说明后确认更新。

停止管理服务不等于撤销透明接管或停止VPN。没有“一条删除目录即可安全还原网络”的卸载承诺。先通过独立管理通道恢复接管前路由/DNS/防火墙、确认业务路径，再按需停用所选组件；备份运行数据后才删除程序文件。外部组件和非FoXray规则不能无条件删除。


## v0.9.290 代理入口与 dnsmasq

代理提升到一级菜单，位于监控右侧。配置按接管与分流、接管排除、DNS、出口选择分组，Xray 设置的服务管理固定放在第一位。

部署完成会启动 dnsmasq 并开启开机自启。新安装使用 dnsmasq 本地缓存入口，连接 FoXray 的统一 DNS 策略适配器；业务流量代理仍由 Xray/WARP 执行。现有运行中的 dnsmasq 配置及域名清单保留，不自动覆盖。

安装器在启动管理服务后运行 `foxray --setup-dns`；该操作在系统 DNS 切换前验证真实应答，失败恢复原文件与服务设置。`/etc/NetworkManager/conf.d/90-foxray-local-dns.conf` 使 NetworkManager 保留受管本地解析器；上游在代理 → DNS 编辑，用户无需手动修改文件。设置备份位于运行目录 private/dns-bootstrap。升级后记录 dnsmasq_ready 状态，未完成时在升级结果中明确提示。

WARP 使用 systemd 文件系统保护并移除 CAP_SYS_ADMIN，保留网络命名空间中的网络管理能力，防止解除 DNS 文件挂载后覆盖宿主机解析器。检测到旧隔离失效时，部署步骤会修复并重连一次，验证通过才切换宿主机 DNS。

本版一起安装、启用并按顺序启动 FoXray 和策略 DNS。正常使用只需启动 `foxray.service`，它会拉起 `foxray-dns.service`，后者等待网络在线。单独停止或重启管理服务不打断已有解析。独立 DNS 仍可单独启动。受管主单元或同名片段发生冲突时安装停止，不覆盖其他服务配置。

安装器要求本机管理接口返回 `ok:true`、`dns_ready:true`，两端均为 v0.9.290，且 DNS 自检返回的进程号与 systemd 的 MainPID 一致。仅有旧策略应答不会通过验收。通过后才继续配置 dnsmasq。域名查询还需从客户端验证。详见[运维手册](docs/OPERATIONS_v0.9.290.md)。
