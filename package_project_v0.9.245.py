"""Assemble FoXray v0.9.245 project delivery; see package_project_v0.9.245_README.md."""
import hashlib
import json
from pathlib import Path
import re
import zipfile

ROOT = Path(__file__).resolve().parent
VERSION = "0.9.245"


def digest(raw):
    return hashlib.sha256(raw).hexdigest()


def main():
    output = ROOT / "output"
    source_name = f"FoXray-Gateway-v{VERSION}-source.zip"
    runtime_name = f"FoXray-Gateway-v{VERSION}-linux-amd64.zip"
    names = (runtime_name, source_name)
    sums = (output / "SHA256SUMS.txt").read_text(encoding="utf8")
    files = {}
    for name in names:
        raw = (output / name).read_bytes()
        if f"{digest(raw)}  {name}" not in sums.splitlines():
            raise ValueError("release checksum mismatch: " + name)
        files["release/" + name] = raw
        with zipfile.ZipFile(output / name) as archive:
            manifest = json.loads(archive.read("MANIFEST_SHA256.json"))
            if set(manifest) != set(archive.namelist()) - {"MANIFEST_SHA256.json"}:
                raise ValueError("release member list mismatch")
            for member, expected in manifest.items():
                if digest(archive.read(member)) != expected:
                    raise ValueError("release member mismatch: " + member)
                if member.startswith(("assets/", "private/", ".git/")) or "node_modules/" in member:
                    raise ValueError("unexpected private or user-owned member")
    files["release/SHA256SUMS.txt"] = sums.encode()
    with zipfile.ZipFile(output / source_name) as archive:
        for member in archive.namelist():
            if member == "MANIFEST_SHA256.json" or member.endswith("/"):
                continue
            older = re.search(r"v(0\.9\.[0-9]+)", member)
            if older and older.group(1) != VERSION:
                continue
            if member.startswith("docs/") or member in {"LICENSE", "README.md", "CHANGELOG.md", "ACKNOWLEDGEMENTS.md", "CONTRIBUTING.md", "SECURITY.md"}:
                files[member] = archive.read(member)
            elif member.endswith(".md") or ("/" not in member and member.endswith((".py", ".sh"))):
                files[member] = archive.read(member)
    files["START_HERE_v0.9.245.md"] = ("# FoXray Gateway v0.9.245 完整项目资料\n\n先读 [项目总览与资料索引](docs/PROJECT_GUIDE_v0.9.245.md)，再读 [验收结果](docs/VERIFICATION_v0.9.245.md)。\n\n完整源码位于 release/FoXray-Gateway-v0.9.245-source.zip；在线安装包、校验文件也在 release/。当前工具及同版本手册保留原目录结构，相对链接可直接使用。需要构建时先解压完整源码包。\n").encode()
    # Only explicit synthetic UI evidence, never enumerate output or runtime data.
    for source, target in [("v244-recovery-dark.png", "recovery-dark-synthetic.png"), ("v244-recovery-light-mobile.png", "recovery-light-mobile-synthetic.png")]:
        path = output / "playwright" / source
        if path.is_file():
            files["evidence/" + target] = path.read_bytes()
    for name in ["verification-regression-v0.9.245.txt", "verification-race-v0.9.245.txt", "verification-race-capture-v0.9.245.txt", "verification-python-v0.9.245.txt", "verification-kernel-v0.9.245.txt"]:
        files["evidence/" + name] = (output / name).read_bytes()
    files["evidence/README.md"] = ("# UI 验证截图\n\n截图来自 v0.9.244 正式前端的合成故障场景，展示恢复失败状态、深色及浅色窄屏布局；v0.9.245 未修改该 UI。截图中的故障为测试数据，不表示两套部署环境的最终状态。\n").encode()
    manifest = {name: digest(raw) for name, raw in sorted(files.items())}
    files["MANIFEST_SHA256.json"] = json.dumps(manifest, indent=2, sort_keys=True).encode()
    package = output / f"FoXray-Gateway-v{VERSION}-complete-project.zip"
    with zipfile.ZipFile(package, "w", zipfile.ZIP_DEFLATED, compresslevel=6) as archive:
        for name, raw in sorted(files.items()):
            info = zipfile.ZipInfo(name)
            info.compress_type = zipfile.ZIP_DEFLATED
            info.external_attr = 0o100644 << 16
            archive.writestr(info, raw)
    with zipfile.ZipFile(package) as archive:
        if archive.testzip() is not None:
            raise ValueError("ZIP CRC failure")
        for name, expected in manifest.items():
            if digest(archive.read(name)) != expected:
                raise ValueError("project member mismatch: " + name)
    sha = digest(package.read_bytes())
    (output / "PROJECT-SHA256SUMS.txt").write_text(f"{sha}  {package.name}\n", encoding="utf8", newline="\n")
    print(json.dumps({"package": str(package), "files": len(files), "bytes": package.stat().st_size, "sha256": sha, "verified": True}))


if __name__ == "__main__":
    main()
