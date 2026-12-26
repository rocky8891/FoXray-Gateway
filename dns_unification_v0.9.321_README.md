# DNS 统一辅助模块 v0.9.321

适用完整脚本：dns_unification_v0.9.321.py，由 upgrade_v0.9.321.py 加载，不单独执行。

升级使用 --retire-legacy-dns 时，将旧 dnsmasq 配置、国内域名条件、更新脚本和 systemd 任务按原始字节备份到 /opt/foxray/private 的版本目录；不导入域名条件。保留缓存、监听地址和独立 rebind 例外，只把上游改为 127.0.0.1:1057，复用 FoXray 已保存分流策略。更新任务永久禁用并屏蔽，原更新脚本从执行目录移入备份。

升级前后验证 UDP/TCP DNS。失败时恢复程序符号链接、原 DNS 文件及任务启用状态。备份权限为 0600，目录为 0700。升级器另有独立 systemd 回退计时器，SSH 或部署进程中断后仍能恢复。


v0.9.321 升级保护：首次环境 1 自动回退后，以相同字段重算接口摘要，仅将 vpm-tun 从索引 10 移回 7 即匹配升级前摘要。protected_snapshot 改为按接口名排序再核对，保留数量、名称、flags、MTU、operstate、地址及独立路由与接管核验。复验见 test_dns_unification_v318.py。
