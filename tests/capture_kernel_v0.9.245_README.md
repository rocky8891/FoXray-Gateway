# FoXray TUN 内核回归测试 v0.9.245

适用脚本：`capture_kernel_v0.9.245.py`。在 Linux 上使用 root 执行：

```sh
python3 tests/capture_kernel_v0.9.245.py
```

脚本先进入独立网络命名空间，再创建用户态 TUN 和模拟对端。验证严格反向路径校验丢弃 TCP、UDP 返回包，接口值改为 2 后恢复，重建接口后再次验证。全局、默认值和模拟物理接口始终为 1。命名空间退出后自动释放，不修改宿主网络。需要 iproute2、sysctl、Python 3 和 `/dev/net/tun`。
