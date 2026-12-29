# 运维手册 · FoXray Gateway v1.0.3

## 健康检查

使用安装时选择的本机监听地址。以下命令只读取状态：

```bash
curl --noproxy '*' -fsS http://127.0.0.1:18880/api/health
systemctl is-active foxray.service foxray-dns.service dnsmasq.service
sudo /opt/foxray/foxray --base /opt/foxray --dns-worker-status
readlink -f /opt/foxray/foxray
readlink -f /opt/foxray/web
df -h /opt/foxray
df -i /opt/foxray
```

| 检查对象 | 正常信号 | 异常时优先检查 |
| --- | --- | --- |
| 管理进程 `foxray.service` | 健康接口返回 `ok: true`、`version: "1.0.3"` | 监听地址、端口、协议和符号链接 |
| 独立 DNS `foxray-dns.service` | `dns_ready: true`，工作进程版本一致，PID 与 systemd 一致 | LAN 地址、端口冲突、已保存的策略和上游 |
| dnsmasq | 服务活动，客户端 UDP/TCP 均可解析 | 53 端口、监听范围、转发路径和防火墙 |
| Xray、WARP、WireGuard | 按已启用的组件检查真实访问、握手、连接和计数 | 系统时间、默认路由、接管状态、排除范围和出口健康 |

查询最近的启动日志：

```bash
sudo journalctl -b -u foxray.service -u foxray-dns.service -u dnsmasq.service --no-pager -n 100
sudo journalctl -b -u foxray-engine.service -u warp-svc.service --no-pager -n 60
```

第二条只适用于启用了相应组件的主机。管理进程常规重启与安装、升级的 DNS 联动范围不同。遇到单一模块异常，先保留现场证据。

## 备份与恢复

1. 导出管理配置并记录软件版本、程序和网页链接目标、已启用的服务、DNS 与网络入口。保留旧程序、网页和本次升级的私有记录。
2. 如需保留监控及操作历史，使用 SQLite 在线备份接口创建一致性副本。不要直接复制仍有写入的单个数据库文件。以下示例要求已安装 sqlite3，在受保护的 root 终端运行：

```bash
set -e
umask 077
dest=$(mktemp -d /var/backups/foxray-XXXXXXXX)
for db in latency-history.sqlite3 operation-history.sqlite3; do
  src="/opt/foxray/$db"
  test -f "$src" || continue
  sqlite3 -readonly "$src" ".backup '$dest/$db'"
  test "$(sqlite3 -readonly "$dest/$db" 'PRAGMA quick_check;')" = ok
done
printf '备份目录：%s\n' "$dest"
```

3. 将备份转存到受控位置，在隔离环境演练恢复。配置恢复、数据库恢复和[程序回退](../upgrade_v1.0.3_README.md)是三类不同的操作。
4. 验收新版本后再清理已失效的临时文件。不要删除当前符号链接指向的目录、回退所需目录、正在使用的 SQLite WAL、密钥或 `private/`。

## 验收一次变更

用相同客户端对比变更前后的 UDP/TCP DNS、常用直连目的地、指定分流目标、管理网页和 VPN 回程。记录时间、版本、规则名和结果。无法确认网络变更时不要提前确认计划。故障排查见[帮助中心](HELP.md)。
