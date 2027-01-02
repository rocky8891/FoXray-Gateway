# 升级与回退 · FoXray Gateway v1.0.5

适用脚本：`upgrade_v1.0.5.py` 和同目录的 `dns_unification_v1.0.5.py`。用于已有的 Linux amd64、systemd、版本化安装。新装见[在线部署](install_v1.0.5_README.md)。

## 升级前

1. 准备 Python 3.9+、curl、iproute、nftables、systemd-run 与独立控制台。确认 `/opt/foxray/foxray`、`/opt/foxray/web` 是指向安装目录内的符号链接。非标准布局请先规划迁移，不要直接覆盖。
2. 保留旧程序和网页目标，保存受保护的配置、DNS 文件及数据库一致性备份。确认没有待确认的网络计划或其他升级任务。提前验证 DNS 和普通 HTTPS 可用。
3. 按[部署手册第 2 步](install_v1.0.5_README.md)下载、校验和解压在线包。以下从含 ZIP、校验文件和 `foxray-1.0.5/` 的父目录执行。网页更新和脚本升级只选一种。

## 预演并执行

```bash
set -e
pkg=FoXray-Gateway-v1.0.5-linux-amd64.zip
sha256sum --check --ignore-missing SHA256SUMS.txt
sha=$(awk -v pkg="$pkg" '$2 == pkg {print $1}' SHA256SUMS.txt)
test "${#sha}" = 64
health=http://127.0.0.1:18880/api/health
sudo python3 foxray-1.0.5/upgrade_v1.0.5.py --archive "$pkg" --sha256 "$sha" --health "$health"
```

若原监听不同，使用可信的本机 HTTP 健康地址，路径必须以 `/api/health` 结尾。确认 `verified: true`、当前版本、目标 `1.0.5` 和 `apply: false`。预演验证归档、版本和现有入口，不执行完整的网络切换。在同一终端的维护窗口运行：

```bash
sudo python3 foxray-1.0.5/upgrade_v1.0.5.py --archive "$pkg" --sha256 "$sha" --health "$health" --apply
```

工具核对受保护配置和网络基线，保存检查点，切换程序和网页，联动独立 DNS。需要更新核心观测标识时可能重载引擎。升级不替换独立 Xray 核心。常规升级不要额外添加 `--retire-legacy-dns`、`--warp-gfw-default` 或 `--engine-no-thp`；它们分别改变旧 DNS 管理、分流选择或引擎进程设置。

### v1.0.5 同版补丁：WARP 会话归因（可选）

只在已启用受管单进程 THP 设置、使用默认关闭日志的标准 Xray 服务上，首次安装时给上述预演和执行命令同时追加 `--warp-session`。不可与 THP 或核心回调迁移同轮执行。后续升级保留已安装配置，勿重复追加。预演对比核心合并配置并执行校验；执行阶段创建 `96-foxray-session.conf` 和只含日志设置的同名 JSON，重启 Xray 一次，会短暂中断现有连接。管理进程只读取匿名管道，不生成访问日志文件。若需撤销，使用本次脚本和记录执行下方回退，工具会核验并撤下两个本次新增文件，恢复原启动方式。

核对路由套接字的 `/status` 中 `rule_snapshots.warp_session_pipe`；使用真实 WARP 短连接检查 `warp_exact`（逐条核对）、`warp_group`（分组确认）和 `warp_duplicates`（折叠条数）。这些是当前观测窗口计数，`warp_dials` 则为管理进程本轮累计解析数。

## 验证和回退

保留成功输出的 `record` 路径。按[运维手册](docs/OPERATIONS.md)检查管理端和 DNS 版本、页面、客户端解析、选中出口及 VPN。独立看门狗保护切换阶段；若命令失败或连接中断，先检查服务和记录中的回退状态，避免并发重试。

手工回退必须使用**这次升级**的记录及同版脚本。将变量改为实际路径，保留原健康地址：

```bash
record=/opt/foxray/private/migration-v1.0.5-实际时间.json
sudo python3 foxray-1.0.5/upgrade_v1.0.5.py --health "$health" --rollback "$record" --apply
```

回退依赖服务器上之前的程序、网页和私有记录。回退后核对原版本、DNS、接管状态与客户端业务。程序回退不能恢复用户后来变更的所有配置或删除的监控数据。
