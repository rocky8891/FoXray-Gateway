"""FoXray DNS unification v0.9.298; see dns_unification_v0.9.298_README.md."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import socket
import struct
import subprocess

VERSION = "0.9.298"
LEGACY = ("/etc/dnsmasq.d/90-split-dns.conf", "/etc/dnsmasq.d/91-china-domains.conf")
MANAGED = "/etc/dnsmasq.d/80-foxray-managed.conf"
UNITS = ("dns-split-update.timer", "dns-split-update.service")
BACKUP_PATHS = LEGACY + (MANAGED, "/usr/local/sbin/dns-split-update") + tuple(
    "/etc/systemd/system/" + unit for unit in UNITS)
MANAGED_CONTENT = "# FoXray managed DNS entry\nno-resolv\nno-poll\nserver=127.0.0.1#1057\n"

def run(*args, check=True):
    p = subprocess.run(args, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, timeout=30)
    if check and p.returncode:
        raise RuntimeError("command failed: " + args[0])
    return p.stdout.strip()

def digest(raw):
    return hashlib.sha256(raw).hexdigest()

def save(path, value):
    path = Path(path)
    fd = os.open(str(path), os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    with os.fdopen(fd, "w") as stream:
        json.dump(value, stream, indent=2)
    path.chmod(0o600)

def interface_digest(rows):
    # Kernel enumeration order changes when a TUN is recreated. Preserve
    # all interface attributes and multiplicity, independent of ifindex.
    fields = ("ifname", "flags", "mtu", "operstate", "address")
    items = [{k: row.get(k) for k in fields} for row in rows]
    items.sort(key=lambda row: row["ifname"])
    return digest(json.dumps(items, sort_keys=True).encode())


def protected_snapshot(base, include_dns=True):
    base = Path(base)
    files = [base / name for name in ("config.json", "native.json", "engine.json", "manager-settings.json",
             "network-managed.json", "proxy-state.json", "warp-host-mode.json")]
    files += [Path(p) for p in ("/etc/resolv.conf", "/etc/netns/foxray-warp/resolv.conf", "/etc/dnsmasq.conf")]
    files += sorted(p for p in Path("/etc/dnsmasq.d").glob("*") if p.is_file()
                    and (include_dns or str(p) not in LEGACY + (MANAGED,)))
    return {
        "files": {str(p): digest(p.read_bytes()) if p.is_file() else None for p in files},
        "services": {u: run("systemctl", "show", u, "-p", "MainPID", "-p", "ActiveState", "-p", "UnitFileState")
                     for u in ("foxray-engine", "warp-svc")},
        "routes": {family + kind: digest(run("ip", family, kind, "show").encode())
                   for family in ("-4", "-6") for kind in ("route", "rule")},
        "interfaces": interface_digest(json.loads(run("ip", "-j", "link", "show"))),
        "nft_tables": digest(run("nft", "list", "tables").encode()),
    }

def backup_legacy(directory):
    directory = Path(directory)
    directory.mkdir(mode=0o700)
    entries = []
    for index, name in enumerate(BACKUP_PATHS):
        path = Path(name)
        if path.is_symlink():
            raise RuntimeError("DNS migration refuses a symlink: " + name)
        row = {"path": name, "exists": path.exists()}
        if path.exists():
            dest = directory / str(index)
            shutil.copyfile(path, dest)
            dest.chmod(0o600)
            row.update(backup=str(dest), mode=path.stat().st_mode & 0o777,
                       sha256=digest(path.read_bytes()))
        entries.append(row)
    units = {u: {"enabled": run("systemctl", "is-enabled", u, check=False),
                 "active": run("systemctl", "is-active", u, check=False)} for u in UNITS}
    if any(row["active"] == "active" for u, row in units.items() if u.endswith(".service")):
        raise RuntimeError("legacy DNS updater is running; wait for completion")
    result = {"files": entries, "units": units}
    save(directory / "backup.json", result)
    return result

def apply_legacy(backup):
    for row in backup["files"]:
        path = Path(row["path"])
        if (path.exists() != row["exists"] or
                path.exists() and digest(path.read_bytes()) != row["sha256"]):
            raise RuntimeError("DNS configuration changed after backup")
    for unit in UNITS:
        run("systemctl", "disable", "--now", unit)
        Path("/etc/systemd/system/" + unit).unlink(missing_ok=True)
        run("systemctl", "mask", unit)
    run("systemctl", "daemon-reload")
    Path("/usr/local/sbin/dns-split-update").unlink(missing_ok=True)
    old = Path(LEGACY[0])
    if old.exists():
        lines = old.read_text().splitlines(keepends=True)
        old.write_text("".join(line for line in lines if not line.strip().startswith("server=")))
    # A .disabled suffix is still read by conf-dir: remove it from the include directory.
    Path(LEGACY[1]).unlink(missing_ok=True)
    Path(MANAGED).write_text(MANAGED_CONTENT)
    Path(MANAGED).chmod(0o644)
    run("dnsmasq", "--test")
    run("systemctl", "restart", "dnsmasq.service")

def restore_legacy(backup):
    for unit in UNITS:
        run("systemctl", "unmask", unit, check=False)
    for row in backup["files"]:
        path = Path(row["path"])
        if path.is_symlink():
            path.unlink()
        if row["exists"]:
            raw = Path(row["backup"]).read_bytes()
            if digest(raw) != row["sha256"]:
                raise RuntimeError("DNS backup checksum mismatch")
            path.write_bytes(raw)
            path.chmod(row["mode"])
        else:
            path.unlink(missing_ok=True)
    run("systemctl", "daemon-reload")
    for unit, state in backup["units"].items():
        if state["enabled"] == "enabled":
            run("systemctl", "enable", unit)
        if state["active"] == "active":
            run("systemctl", "start", unit)
    run("dnsmasq", "--test")
    run("systemctl", "restart", "dnsmasq.service")

def query(name, port=53, tcp=False, host="127.0.0.1"):
    ident = os.urandom(2)
    labels = b"".join(bytes([len(label)]) + label.encode("ascii") for label in name.split("."))
    raw = ident + bytes([1, 0, 0, 1, 0, 0, 0, 0, 0, 0]) + labels + bytes([0, 0, 1, 0, 1])
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM if tcp else socket.SOCK_DGRAM) as sock:
        sock.settimeout(12)
        sock.connect((host, port))
        if tcp:
            sock.sendall(struct.pack("!H", len(raw)) + raw)
            def exact(count):
                result = b""
                while len(result) < count:
                    chunk = sock.recv(count - len(result))
                    if not chunk:
                        raise RuntimeError("incomplete TCP DNS reply")
                    result += chunk
                return result
            reply = exact(struct.unpack("!H", exact(2))[0])
        else:
            sock.send(raw)
            reply = sock.recv(65535)
    if (len(reply) < len(raw) or reply[:2] != ident or not reply[2] & 128
            or reply[3] & 15 or reply[6:8] == bytes([0, 0]) or reply[12:len(raw)] != raw[12:]):
        raise RuntimeError("DNS validation failed: " + name)
    return {"name": name, "port": port, "tcp": tcp, "answers": struct.unpack("!H", reply[6:8])[0]}

def validate_dns(ports=(53,)):
    return [query(name, port, tcp) for port in ports for name in ("www.baidu.com", "www.cloudflare.com")
            for tcp in (False, True)]
