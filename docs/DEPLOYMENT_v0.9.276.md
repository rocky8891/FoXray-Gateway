# FoXray Gateway v0.9.276 部署与验收

2026-12-17 环境 1 单独增加 GoHome IPv4 监听。dnsmasq 使用独立的 91-foxray-wg-home.conf。systemd 启动前通过 91-foxray-gohome.conf 载入 /etc/nftables/foxray-gohome-dns.nft。启动前加载失败会阻止服务启动。只允许 wg-home 的 VPN 子网访问新地址的 UDP/TCP 53，原 LAN 入口保持。防护同时在重定向前和本机输入时检查。对同一规则用临时网络命名空间验证非 VPN 接口和不受信来源均被拒绝。

备份与独立回退脚本位于环境 1 的 /var/tmp/foxray-gohome-dns-20261217，回退需以 root 执行该目录下的 rollback.sh。先撤销监听并重启 dnsmasq，核对新监听已关闭，再移除专用规则。此项与应用升级独立，不随版本自动回退。通用安装包未内置现场地址或自动开放监听。
