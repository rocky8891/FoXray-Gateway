# 管理程序与 DNS 更新工具 v0.9.240

适用完整脚本：upgrade_v0.9.240.py，配套模块 dns_unification_v0.9.240.py，必须放在同一目录。Linux amd64、systemd、Python 3.9+。

先与 Release 的 SHA256SUMS.txt 核对发行包，解压后执行：

    python3 upgrade_v0.9.240.py --archive /tmp/FoXray-Gateway-v0.9.240-linux-amd64.zip --sha256 <可信SHA256> --apply

现有安装必须使用 /opt/foxray/foxray 与 /opt/foxray/web 符号链接。只重启管理服务，检查配置哈希、Xray/WARP PID、接口、路由、DNS 和 nft 表。检查失败自动回退。检查原 DNS 服务失败时停止升级。

停用旧独立 DNS 清单的环境追加 --retire-legacy-dns。将 90-split-dns.conf、91-china-domains.conf、原更新脚本及任务完整备份到 /opt/foxray/private/dns-v0.9.240-时间戳；不迁移域名条件。保留监听、缓存和其他独立例外，默认上游改为 127.0.0.1:1057。旧更新任务永久禁用并屏蔽，执行脚本移入备份。已统一的环境无需此选项。

升级前后测试两个域名的 UDP/TCP 查询；独立 systemd 回退计时器在 240 秒后检查是否成功，部署进程意外退出仍可恢复。验证成功后取消计时器。回退记录与恢复脚本保留在 private 目录：

    python3 upgrade_v0.9.240.py --rollback /opt/foxray/private/migration-v0.9.240-时间戳.json --apply

回退恢复上一版程序、DNS 文件与旧更新任务状态。备份可能包含内部配置，只留本机私有目录。输出 updated:true、version:0.9.240、baseline_unchanged:true 表示验证成功。


已完成统一 DNS 的环境使用常规 --apply，无需再次传入 --retire-legacy-dns。v0.9.240 按活动规则重建仅 WARP 接管的 IPv4 TCP/UDP/ICMP 分流及 DNS 地址集合；Xray 接管行为保持原样。

第二套仅 WARP 环境追加 --warp-gfw-default：保留原规则集，新增并选择“WARP GFW 分流”，默认直连。迁移前保存原规则集、活动选择和基础模式到私有回退记录，失败或手动回退恢复原值。Xray 已启用时拒绝此选项。重复迁移拒绝执行。

域名分流依赖 FoXray DNS 应答，最长缓存 10 分钟；共享 IP 按规则优先级匹配。客户端 DoH/DoT 和未经过 FoXray 的缓存不在域名分流保证范围。IPv6、GRE、ESP 保持原有路径。
