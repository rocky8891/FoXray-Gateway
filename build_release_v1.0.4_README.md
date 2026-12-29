# 从源码构建 · FoXray Gateway v1.0.4

适用脚本：`build_release_v1.0.4.py`。使用干净的 Git 工作树、Linux amd64、Go 1.27、Node.js 24、npm 与 Python 3.10+。构建工具从 `git archive HEAD` 取得对应源码，不能在缺少 Git 元数据的 ZIP 解压目录直接打包。

## 构建与检查

```bash
set -e
git clone --branch v1.0.4 --single-branch https://github.com/rocky8891/FoXray-Gateway.git
cd FoXray-Gateway
mkdir -p output
go -C backend vet ./...
python3 -m unittest discover -s tests -v
bash -n install_v1.0.4.sh
bash install_v1.0.4.sh --plan
npm --prefix frontend ci
node frontend/scripts/check_config_sync_v1.0.4.mjs
npm --prefix frontend run build
CGO_ENABLED=0 go -C backend build -buildvcs=false -trimpath -ldflags='-s -w' -o ../output/foxray_v1.0.4 ./cmd/foxray
```

在可信、可丢弃的 Linux 测试机上运行 `sudo "$(command -v go)" -C backend test -timeout 12m ./...`。网络回退用例要求计划文件归 root 所有。完整内核检查需要网络命名空间、iproute2、nftables 和相应的内核模块；具体命令见仓库 `.github/workflows/validate.yml`。

## 生成发行文件

```bash
python3 build_release_v1.0.4.py --go "$(command -v go)"
cd output
sha256sum --check SHA256SUMS.txt
```

脚本检查版本一致性、依赖与 Linux amd64 ELF，收集第三方许可，回读 ZIP 并按 `MANIFEST_SHA256.json` 验证内容。运行包和源码包分别使用 `-linux-amd64.zip` 与 `-source.zip` 后缀。安装只使用运行包；源码包供审阅及构建。构建工具不向 GitHub 上传文件，也不修改运行实例。
