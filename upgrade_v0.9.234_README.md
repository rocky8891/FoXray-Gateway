# 管理程序与 DNS 更新工具 v0.9.234

适用完整脚本：upgrade_v0.9.234.py，配套模块 dns_unification_v0.9.234.py，必须放在同一目录。Linux amd64、systemd、Python 3.9+。

先与 Release 的 SHA256SUMS.txt 核对发行包，解压后执行：

    python3 upgrade_v0.9.234.py --archive /tmp/FoXray-Gateway-v0.9.234-linux-amd64.zip --sha256 <可信SHA256> --apply

现有安装必须使用 /opt/foxray/foxray 与 /opt/foxray/web 符号链接。只重启管理服务，检查配置哈希、Xray/WARP PID、接口、路由、DNS 和 nft 表。检查失败自动回退。检查原 DNS 服务失败时停止升级。

停用旧独立 DNS 清单的环境追加 --retire-legacy-dns。将 90-split-dns.conf、91-china-domains.conf、原更新脚本及任务完整备份到 /opt/foxray/private/dns-v0.9.234-时间戳；不迁移域名条件。保留监听、缓存和其他独立例外，默认上游改为 127.0.0.1:1057。旧更新任务永久禁用并屏蔽，执行脚本移入备份。已统一的环境无需此选项。

升级前后测试两个域名的 UDP/TCP 查询；独立 systemd 回退计时器在 240 秒后检查是否成功，部署进程意外退出仍可恢复。验证成功后取消计时器。回退记录与恢复脚本保留在 private 目录：

    python3 upgrade_v0.9.234.py --rollback /opt/foxray/private/migration-v0.9.234-时间戳.json --apply

回退恢复上一版程序、DNS 文件与旧更新任务状态。备份可能包含内部配置，只留本机私有目录。输出 updated:true、version:0.9.234、baseline_unchanged:true 表示验证成功。


v0.9.234 为界面优化；已完成统一 DNS 的环境使用常规 --apply，无需再次传入 --retire-legacy-dns。升级仍检查 DNS、业务配置和转发服务，失败自动回退。
