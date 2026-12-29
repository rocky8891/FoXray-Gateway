# FoXray Gateway v1.0.3 DNS 升级回归

适用 `test_dns_unification_v1_0_3.py`、`upgrade_v1.0.3.py`、`dns_unification_v1.0.3.py`。在仓库根目录用 Linux Python 3.9+ 运行 `python3 -m unittest discover -s tests -p test_dns_unification_v1_0_3.py`。仅在临时目录和模拟环境检查迁移及恢复。结果为 OK 才通过；失败时按用例核对同版脚本和依赖，不执行现场升级。生产升级另按[升级手册](../upgrade_v1.0.3_README.md)预演、备份和验证。
