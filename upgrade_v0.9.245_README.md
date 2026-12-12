# FoXray v0.9.245 升级与回退

适用完整脚本：upgrade_v0.9.245.py，配套 dns_unification_v0.9.245.py 与 v0.9.245 在线包放在同目录。已有安装使用版本化程序与 web 符号链接。需要 Linux amd64、root、systemd、Python 3、curl、nft、iproute2。

```sh
python3 upgrade_v0.9.245.py --archive FoXray-Gateway-v0.9.245-linux-amd64.zip --sha256 <安装包SHA256>
python3 upgrade_v0.9.245.py --archive FoXray-Gateway-v0.9.245-linux-amd64.zip --sha256 <安装包SHA256> --apply
```

先校验 SHA256 与包内清单。执行分两阶段：暂停旧管理进程，建立私有检查点，恢复已保存接管并验证 DNS 和普通 HTTPS；预修复成功后形成独立可用基线，再切换新程序与前端。只有 FoXray 观测回调需要更新时才校验和重载核心，其他转发条件、顺序、DNS 和出口均保留。

两阶段分别由独立 300 秒 systemd 看门狗保护。看门狗核对进程身份后终止超时工作进程，再恢复旧入口、核心配置及接管；最终验证版本、管理连接、接管范围与规则内容、策略路由、DNS 和普通 HTTPS。失败或超时自动回退，回退验证失败保留记录与看门狗，不声称恢复成功。不要同时编辑配置或运行另一升级。

仅 vpm-tun.rp_filter 设置为 2；新增专用 sysctl 和核心 ExecStartPost drop-in，保留原服务钩子。助手不启用接管。此修复需要随回退版本保留，避免回到已确认不可用的严格校验状态。

私有升级记录位于 /opt/foxray/private/migration-v0.9.245-<时间>.json，预修复记录为 pre-repair-v0.9.245-<时间>.json。手动重试回退：

```sh
python3 upgrade_v0.9.245.py --rollback /opt/foxray/private/migration-v0.9.245-<时间>.json --apply
```

root-only 维护 CLI（不启动第二个管理服务）：

```sh
/opt/foxray/foxray --base /opt/foxray --capture-maintenance checkpoint --capture-record /opt/foxray/private/capture-manual.json
/opt/foxray/foxray --base /opt/foxray --capture-maintenance reconcile --capture-record /opt/foxray/private/capture-manual.json
/opt/foxray/foxray --base /opt/foxray --capture-maintenance verify --capture-record /opt/foxray/private/capture-manual.json
/opt/foxray/foxray --base /opt/foxray --capture-maintenance commit --capture-record /opt/foxray/private/capture-manual.json
```

reconcile 恢复保存状态；verify 只核验；rollback 在外部恢复版本/配置后恢复并核验接管。检查点必须位于 root 私有目录。普通维护命令不提供独立网络业务确认，升级脚本负责该验证和看门狗。保存关闭时不会自动开启。

维护检查点额外保存当时的 nft 接管规则。核心重建后按原规则恢复节点直连排除地址及顺序，避免恢复阶段重新解析节点导致排除项变化；普通用户保存配置仍按正常流程生成新规则。

系统 DNS 和 WARP 专用 DNS 保持原配置；本次升级不要传旧环境迁移选项 --retire-legacy-dns 或 --warp-gfw-default。环境 2 先升级，最终 Xray 本机+LAN、WARP 出口；环境 1 后升级，恢复保存节点，WARP 停用。不安排整机重启。

## v0.9.245 DNS 传输修复

直连 DNS 使用 UDP 优先、截断转 TCP；代理 DNS 仍通过核心所选出口的 TCP 转发。现有上游地址与规则不变。直连网络过滤 TCP 53 时，不再先逐一等待 TCP 超时。
