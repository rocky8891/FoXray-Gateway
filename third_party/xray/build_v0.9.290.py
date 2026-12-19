#!/usr/bin/env python3
"""Build the isolated Linux Xray candidate for FoXray v0.9.290. Never installs it."""
import argparse
import hashlib
import io
import os
from pathlib import Path
import subprocess
import tempfile
import urllib.request
import zipfile

REV = "676eaf66f8f05d4d558ee7a74b4736623d3feeb9"
SHA256 = "05623c5394d82870edcfdd9355169b05453da133544355012b2cd1874e67f100"
PATCH = Path(__file__).with_name("xray-26.11.9-foxray.patch")
BUILD = "676eaf6-foxray.0.9.290"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source-zip", type=Path)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    if args.output.exists() or args.output.is_symlink():
        parser.error("output must be a new file")
    if args.source_zip:
        archive = args.source_zip.read_bytes()
    else:
        with urllib.request.urlopen("https://codeload.github.com/XTLS/Xray-core/zip/" + REV, timeout=60) as src:
            archive = src.read(16 << 20)
    if hashlib.sha256(archive).hexdigest() != SHA256:
        raise SystemExit("Unexpected Xray source archive; review before rebasing")
    with tempfile.TemporaryDirectory(prefix="foxray-core-") as tmp:
        with zipfile.ZipFile(io.BytesIO(archive)) as source:
            source.extractall(tmp)
        root = Path(tmp) / ("Xray-core-" + REV)
        subprocess.run(["patch", "--batch", "--forward", "--fuzz=0", "-p1"],
                       cwd=root, input=PATCH.read_text().encode(), check=True)
        env = dict(os.environ, CGO_ENABLED="0", GOOS="linux", GOWORK="off")
        subprocess.run(["go", "test", "-mod=readonly", "-run", "^TestFoXrayDialBudget$",
                        "./transport/internet/hysteria"], cwd=root, env=env, check=True)
        binary = Path(tmp) / "xray"
        subprocess.run(["go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false",
                        "-ldflags=-s -w -X github.com/xtls/xray-core/core.build=" + BUILD,
                        "-o", binary, "./main"], cwd=root, env=env, check=True)
        version = subprocess.check_output([binary, "version"], text=True)
        if BUILD not in version:
            raise SystemExit("missing FoXray build ID")
        payload = binary.read_bytes()
        with args.output.open("xb") as dest:
            dest.write(payload)
        args.output.chmod(0o755)
        print(version.splitlines()[0], hashlib.sha256(payload).hexdigest())


if __name__ == "__main__":
    main()
