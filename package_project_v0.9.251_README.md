# FoXray 完整项目资料打包 v0.9.251

适用完整脚本：`package_project_v0.9.251.py`，Python 3.9+。先提交源码并按 `build_release_v0.9.251_README.md` 生成在线包、源码包及 SHA256SUMS.txt，然后执行：

```sh
python3 package_project_v0.9.251.py
```

输出 `output/FoXray-Gateway-v0.9.251-complete-project.zip` 和 `PROJECT-SHA256SUMS.txt`。资料包包含安装包、完整源码包、当前文档、同版本工具与手册、项目总览、验收结果及本版实际生成的回归、竞态和构建记录；源码内保留最近 10 个版本的发行资料。

脚本从已校验的源码包提取文档和工具，不遍历工作目录，完全不访问用户根目录 `assets/`。不收集 `.git`、运行配置、私有目录、数据库或历史 output 内容。外部组件和操作系统依赖在线下载；这不是离线 RPM 安装整包。

脚本验证两个发行包的整体 SHA256、所有包内成员摘要，生成资料包成员清单，并重新打开 ZIP 校验 CRC 和各文件 SHA256。文档与当前工具保持源码的相对目录，解压后先读 `START_HERE_v0.9.251.md`；构建请先解压内附完整源码。
