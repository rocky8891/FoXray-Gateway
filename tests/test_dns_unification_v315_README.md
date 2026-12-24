# FoXray Gateway v0.9.315 DNS 升级回归

适用 `test_dns_unification_v315.py`、`upgrade_v0.9.315.py`、`dns_unification_v0.9.315.py`。在仓库根目录用 Linux Python 3.9+ 运行 `python3 -m unittest discover -s tests -p test_dns_unification_v315.py`。仅在临时目录和模拟环境检查迁移及恢复。结果为 OK 才通过；失败时按用例核对同版脚本和依赖，不执行现场升级。生产升级另按[升级手册](../upgrade_v0.9.315_README.md)预演、备份和验证。
