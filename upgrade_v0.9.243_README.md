# FoXray v0.9.243 升级与回退

本手册仅适用于 upgrade_v0.9.243.py，须与 dns_unification_v0.9.243.py 放在同一目录。

~~~sh
sudo python3 upgrade_v0.9.243.py --archive FoXray-Gateway-v0.9.243-linux-amd64.zip --sha256 <安装包SHA256> --apply
~~~

先运行不带 --apply 的命令校验包。升级保留配置、数据库和模块；已有 engine.json 会生成私有候选，仅替换属于 FoXray 的观测回调，不增加、删除或重排分流规则，不修改条件与出口。候选由现有 /opt/foxray/xray run -test 校验，并验证所有非回调字段相同。候选与原配置相同时不重载核心。原核心已运行时才重载，原 WARP 状态保持。

管理服务、核心、DNS 校验与受保护基线比较全部成功后取消 240 秒独立回退看门狗。失败自动恢复旧程序、前端及核心配置；私有备份不输出至日志。回退拒绝覆盖期间人工修改的核心配置。

~~~sh
sudo python3 upgrade_v0.9.243.py --rollback /opt/foxray/private/migration-v0.9.243-<时间>.json --apply
~~~

连接规则字段来自核心当时的专属回调。旧记录不会补造历史命中信息。迁移重载可能中断现有代理连接，客户端重连后生成新记录。系统级 DNS、路由或策略无额外迁移需求时不要使用 --retire-legacy-dns 或 --warp-gfw-default；这些兼容选项仅用于已明确授权的旧环境迁移。

v0.9.243 在管理服务／核心切换后最多等待 50 秒，要求 DNS 与受保护基线连续两次成功（间隔 2 秒），再进行最终 DNS 与配置验证。超时按原流程回退，未放宽任何基线校验。
