"""FoXray Gateway 0.9.243 management deployment with validated core telemetry migration; see upgrade_v0.9.243_README.md."""
import argparse
import hashlib
import importlib.util
import shutil
import sys
import io
import json
import os
from pathlib import Path, PurePosixPath
import platform
import subprocess
import time
import urllib.request
import zipfile

VERSION = "0.9.243"
_spec = importlib.util.spec_from_file_location("dns_unification", Path(__file__).with_name("dns_unification_v0.9.243.py"))
dns = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(dns)

def digest(value):
    return hashlib.sha256(value).hexdigest()

def fingerprint(value):
    return digest(json.dumps(value, sort_keys=True, separators=(",", ":"), ensure_ascii=False).encode())

def verify_archive(raw, expected):
    if digest(raw) != expected:
        raise ValueError("archive SHA256 mismatch")
    result = {}
    with zipfile.ZipFile(io.BytesIO(raw)) as archive:
        total = 0
        if len(archive.infolist()) > 3000:
            raise ValueError("too many archive entries")
        for item in archive.infolist():
            name = item.filename
            path = PurePosixPath(name)
            mode = item.external_attr >> 16
            if (path.is_absolute() or ".." in path.parts or "\\" in name or ":" in name
                    or path.as_posix() != name.rstrip("/") or mode & 0o170000 == 0o120000):
                raise ValueError("unsafe archive member")
            if item.is_dir():
                continue
            if name in result:
                raise ValueError("duplicate archive member")
            total += item.file_size
            if total > 256 * 1024 * 1024 or item.file_size > 100 * 1024 * 1024:
                raise ValueError("archive too large")
            result[name] = archive.read(item)
    manifest = json.loads(result.get("MANIFEST_SHA256.json", b"{}"))
    if not manifest or set(manifest) != set(result) - {"MANIFEST_SHA256.json"}:
        raise ValueError("manifest does not match package")
    if any(digest(result[name]) != expected_hash for name, expected_hash in manifest.items()):
        raise ValueError("member SHA256 mismatch")
    if not result.get("foxray_v" + VERSION, b"").startswith(b"\x7fELF") or not result.get("web/index.html"):
        raise ValueError("missing management binary or frontend")
    return result

def command(*args):
    return subprocess.check_output(args, text=True, timeout=25).strip()

def get_json(base, path):
    with urllib.request.urlopen(base + path, timeout=25) as response:
        return json.load(response)

def switch_link(target, path):
    temporary = path.with_name(path.name + ".migration-link")
    if temporary.exists() or temporary.is_symlink():
        temporary.unlink()
    temporary.symlink_to(target)
    temporary.replace(path)

def healthy(address, expected):
    for _ in range(30):
        try:
            row = get_json(address.removesuffix("/api/health"), "/api/health")
            if row.get("ok") and row.get("version") == expected:
                return True
        except Exception:
            pass
        time.sleep(1)
    return False

def write_record(path, record):
    temporary = path.with_suffix(".tmp")
    dns.save(temporary, record)
    temporary.replace(path)

def ensure_public_rules(base, files):
    """Install the bundled public domain dataset only when absent."""
    raw = files.get("rules/gfwlist_domains.json")
    if raw is None:
        raise ValueError("package lacks public domain dataset")
    data = json.loads(raw)
    if not isinstance(data, dict) or not all(isinstance(data.get(k), list) for k in ["direct", "proxy"]):
        raise ValueError("invalid public domain dataset")
    directory = base / "rules"
    if directory.is_symlink():
        raise ValueError("rules directory must not be a symlink")
    directory.mkdir(mode=0o755, exist_ok=True)
    target = directory / "gfwlist_domains.json"
    if target.is_symlink():
        raise ValueError("public domain dataset must not be a symlink")
    try:
        with target.open("xb") as stream:
            stream.write(raw)
        target.chmod(0o644)
    except FileExistsError:
        pass

def engine_semantics(raw, base):
    engine = json.loads(raw)
    prefix = str(base / "run/routing.sock") + ":/routing"
    for rule in engine.get("routing", {}).get("rules", []):
        hook = rule.get("webhook")
        if isinstance(hook, dict) and str(hook.get("url", "")).startswith(prefix):
            rule.pop("webhook")
    return fingerprint(engine)


def prepare_engine_telemetry(base, binary, record, record_path):
    path = base / "engine.json"
    if not path.exists():
        return
    if path.is_symlink() or not (base / "xray").is_file():
        raise ValueError("existing core configuration or binary unavailable")
    original = path.read_bytes()
    if not json.loads(original).get("routing", {}).get("rules"):
        return
    candidate = record_path.with_suffix(".engine-candidate.json")
    command(str(binary), "--base", str(base), "--prepare-routing-telemetry", str(candidate))
    updated = candidate.read_bytes()
    if json.loads(original) == json.loads(updated):
        candidate.unlink()
        return
    if engine_semantics(original, base) != engine_semantics(updated, base):
        raise ValueError("telemetry migration changed forwarding semantics")
    # Core diagnostics can contain private configuration: never print them.
    test = subprocess.run([str(base / "xray"), "run", "-test", "-c", str(candidate)],
                          stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=25)
    if test.returncode:
        raise RuntimeError("existing core rejected telemetry candidate; production unchanged")
    backup = record_path.with_suffix(".engine-before.json")
    backup.write_bytes(original)
    backup.chmod(0o600)
    st = path.stat()
    record["engine_telemetry"] = {"backup":str(backup), "candidate":str(candidate),
        "before_sha256":digest(original), "after_sha256":digest(updated),
        "semantics":engine_semantics(original, base), "mode":st.st_mode & 0o777,
        "uid":st.st_uid, "gid":st.st_gid,
        "was_active":"ActiveState=active" in record["baseline"].get("services", {}).get("foxray-engine", "")}
    write_record(record_path, record)


def activate_engine_telemetry(base, record):
    row = record.get("engine_telemetry")
    if not row:
        return
    path = base / "engine.json"
    if digest(path.read_bytes()) != row["before_sha256"]:
        raise RuntimeError("core configuration changed before activation")
    candidate = Path(row["candidate"])
    candidate.chmod(row["mode"])
    os.chown(candidate, row["uid"], row["gid"])
    candidate.replace(path)
    if row["was_active"]:
        command("systemctl", "restart", "foxray-engine.service")
        if command("systemctl", "is-active", "foxray-engine.service") != "active":
            raise RuntimeError("core telemetry activation failed")


def restore_engine_telemetry(base, record):
    row = record.get("engine_telemetry")
    if not row:
        return
    path = base / "engine.json"
    actual = digest(path.read_bytes())
    if actual == row["before_sha256"]:
        return
    if actual != row["after_sha256"]:
        raise RuntimeError("concurrent core edit detected; refusing to overwrite it")
    raw = Path(row["backup"]).read_bytes()
    if digest(raw) != row["before_sha256"]:
        raise RuntimeError("core rollback backup checksum mismatch")
    temp = path.with_suffix(".telemetry-rollback")
    temp.write_bytes(raw)
    temp.chmod(row["mode"])
    os.chown(temp, row["uid"], row["gid"])
    temp.replace(path)
    if row["was_active"]:
        command("systemctl", "restart", "foxray-engine.service")


def expected_baseline(base, before, after, record):
    expected = json.loads(json.dumps(before))
    row = record.get("engine_telemetry")
    if row:
        if engine_semantics((base / "engine.json").read_bytes(), base) != row["semantics"]:
            raise RuntimeError("forwarding semantics changed during upgrade")
        expected["files"][str(base / "engine.json")] = row["after_sha256"]
        old = expected["services"]["foxray-engine"].splitlines()
        current = after["services"]["foxray-engine"].splitlines()
        if [v for v in old if not v.startswith("MainPID=")] != [v for v in current if not v.startswith("MainPID=")]:
            raise RuntimeError("core service state changed during upgrade")
        expected["services"]["foxray-engine"] = after["services"]["foxray-engine"]
    if record.get("routing_after_sha256"):
        expected["files"][str(base / "config.json")] = record["routing_after_sha256"]
    return expected


def wait_for_settled_baseline(base, record, timeout=50):
    """Require two healthy DNS and unchanged baseline samples after restart."""
    deadline, stable = time.monotonic() + timeout, 0
    while time.monotonic() < deadline:
        try:
            dns.validate_dns((1057, 53))
            after = dns.protected_snapshot(base, include_dns=not record.get("dns_backup"))
            expected = expected_baseline(base, record["baseline"], after, record)
            equal = all(expected[key] == after[key] for key in expected if key != "configuration_categories")
            stable = stable + 1 if equal else 0
        except Exception:
            stable = 0
        if stable >= 2:
            return
        time.sleep(2)
    raise RuntimeError("DNS and protected baseline did not settle after service restart")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--archive", type=Path)
    parser.add_argument("--sha256")
    parser.add_argument("--base", type=Path, default=Path("/opt/foxray"))
    parser.add_argument("--health", default="http://127.0.0.1:18880/api/health")
    parser.add_argument("--apply", action="store_true")
    parser.add_argument("--rollback", type=Path)
    parser.add_argument("--retire-legacy-dns", action="store_true")
    parser.add_argument("--warp-gfw-default", action="store_true", help="preserve existing sets and select a new GFW/direct-default set for WARP-only mode")
    parser.add_argument("--watchdog", action="store_true", help=argparse.SUPPRESS)
    args = parser.parse_args()
    if platform.system() != "Linux" or platform.machine() not in ["x86_64", "amd64"]:
        parser.error("migration requires Linux amd64")
    if not args.health.startswith("http://") or not args.health.endswith("/api/health"):
        parser.error("health must be the existing trusted local HTTP health endpoint")
    base = args.base.resolve()
    binary, web = base / "foxray", base / "web"
    if not binary.is_symlink() or not web.is_symlink():
        parser.error("existing installation must use versioned binary and web symlinks")
    previous_binary, previous_web = binary.resolve(), web.resolve()
    if not all(path.is_relative_to(base) for path in [previous_binary, previous_web]):
        parser.error("existing symlinks must stay inside base")
    if args.rollback:
        if not args.apply or os.geteuid() != 0:
            parser.error("rollback requires root and --apply")
        record = json.loads(args.rollback.read_text(encoding="utf8"))
        if record.get("version") != VERSION or record.get("base") != str(base):
            parser.error("rollback record does not match installation")
        if args.watchdog and record.get("verified"):
            return
        destinations = [Path(record[k]).resolve() for k in ["previous_binary", "previous_web"]]
        if not all(path.exists() and path.is_relative_to(base) for path in destinations):
            parser.error("rollback targets unavailable")
        restore_engine_telemetry(base, record)
        restore_routing(base, record)
        switch_link(destinations[0], binary); switch_link(destinations[1], web)
        command("systemctl", "restart", "foxray.service")
        if record.get("dns_backup"):
            dns.restore_legacy(record["dns_backup"])
        if not healthy(args.health, record["previous_version"]):
            raise RuntimeError("rollback health check failed")
        print(json.dumps({"rolled_back": True, "version": record["previous_version"]}))
        return
    if not args.archive or not args.sha256:
        parser.error("--archive and --sha256 are required")
    files = verify_archive(args.archive.read_bytes(), args.sha256)
    current = get_json(args.health.removesuffix("/api/health"), "/api/health")["version"]
    print(json.dumps({"verified": True, "current": current, "target": VERSION, "apply": args.apply}))
    if not args.apply:
        return
    if os.geteuid() != 0:
        parser.error("--apply requires root")
    if not current or not isinstance(current, str):
        parser.error("current management version is unavailable")
    pending = base / "private/manager-upgrade-plan.json"
    if pending.exists():
        parser.error("a management update plan is pending")
    for plan in (base / "private/network-plans").glob("*.json"):
        if json.loads(plan.read_text()).get("status") in ("armed", "awaiting_confirmation"):
            parser.error("network confirmation pending")
    dns.validate_dns()
    before = dns.protected_snapshot(base, include_dns=not args.retire_legacy_dns)
    private = base / "private"; private.mkdir(mode=0o700, exist_ok=True)
    stamp = time.strftime("%Y%m%d-%H%M%S")
    stage = base / ("releases/v" + VERSION + "-migration-" + stamp)
    stage.mkdir(parents=True, exist_ok=False)
    for name, data in files.items():
        if name != "foxray_v" + VERSION and not name.startswith("web/"):
            continue
        path = stage / name; path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(data); path.chmod(0o755 if name == "foxray_v" + VERSION else 0o644)
    record = {"version": VERSION, "base": str(base), "previous_version": current,
              "previous_binary": str(previous_binary), "previous_web": str(previous_web),
              "new_binary": str(stage / ("foxray_v" + VERSION)), "new_web": str(stage / "web"),
              "package_sha256": args.sha256, "baseline": before}
    record_path = private / ("migration-v" + VERSION + "-" + stamp + ".json")
    if args.retire_legacy_dns:
        record["dns_backup"] = dns.backup_legacy(private / ("dns-v" + VERSION + "-" + stamp))
    write_record(record_path, record)
    recovery = private / ("recovery-v" + VERSION + "-" + stamp)
    recovery.mkdir(mode=0o700)
    for name in [Path(__file__).name, "dns_unification_v0.9.243.py"]:
        shutil.copyfile(Path(__file__).with_name(name), recovery / name)
        (recovery / name).chmod(0o600)
    watchdog = "foxray-rollback-" + stamp
    command("systemd-run", "--unit=" + watchdog, "--on-active=240s", sys.executable,
            str(recovery / Path(__file__).name), "--base", str(base), "--health", args.health,
            "--rollback", str(record_path), "--apply", "--watchdog")
    try:
        if dns.protected_snapshot(base, include_dns=not args.retire_legacy_dns) != before:
            raise RuntimeError("protected baseline changed before activation")
        ensure_public_rules(base, files)
        if args.warp_gfw_default:
            config_path = base / "config.json"
            config = json.loads(config_path.read_text())
            if config.get("enabled"):
                raise ValueError("GFW migration is only for WARP-only mode")
            record["routing_before"] = {key: config[key] for key in ("rule_sets", "active_rule_set", "route_profile") if key in config}
            write_record(record_path, record)
            dataset = json.loads((base / "rules/gfwlist_domains.json").read_text())
            rules = []
            for action in ("direct", "proxy"):
                targets = dataset[action]
                for start in range(0, len(targets), 500):
                    rules.append({"name": "公共域名列表", "layer": "public_list", "enabled": True,
                                  "type": "domain", "network": "tcp,udp", "action": action,
                                  "port": "", "targets": targets[start:start+500]})
            if not rules:
                raise ValueError("GFW dataset is empty")
            identity = "warp_gfw_v240"
            if any(row.get("id") == identity for row in config.get("rule_sets", [])):
                raise ValueError("WARP GFW migration was already prepared")
            config["rule_sets"] = config.get("rule_sets", []) + [{"id": identity, "name": "WARP GFW 分流",
                "profile": "gfwlist", "explicit_rules": True, "default_action": "direct",
                "source": "https://raw.githubusercontent.com/gfwlist/gfwlist/master/gfwlist.txt",
                "source_format": "gfwlist-base64", "auto_update": False, "interval_hours": 24, "rules": rules}]
            config["active_rule_set"], config["route_profile"] = identity, "gfwlist"
            write_record(config_path, config)
            record["routing_after_sha256"] = digest(config_path.read_bytes())
            write_record(record_path, record)
        prepare_engine_telemetry(base, Path(record["new_binary"]), record, record_path)
        switch_link(record["new_binary"], binary); switch_link(record["new_web"], web)
        command("systemctl", "restart", "foxray.service")
        if not healthy(args.health, VERSION):
            raise RuntimeError("new management service failed health check")
        activate_engine_telemetry(base, record)
        wait_for_settled_baseline(base, record)
        record["dns_checks"] = dns.validate_dns((1057,))
        if record.get("dns_backup"):
            dns.apply_legacy(record["dns_backup"])
        record["dns_checks"] += dns.validate_dns()
        after = dns.protected_snapshot(base, include_dns=not args.retire_legacy_dns)
        expected = expected_baseline(base, before, after, record)
        changed = [key for key in expected if key != "configuration_categories" and expected[key] != after[key]]
        if changed:
            record["changed_categories"] = changed
            raise RuntimeError("post-update baseline changed: " + ", ".join(changed))
        record["verified"] = True; record["after"] = after
        write_record(record_path, record)
        command("systemctl", "stop", watchdog + ".timer")
    except Exception:
        record["verified"] = False
        restore_engine_telemetry(base, record)
        restore_routing(base, record)
        switch_link(previous_binary, binary); switch_link(previous_web, web)
        command("systemctl", "restart", "foxray.service")
        if record.get("dns_backup"):
            dns.restore_legacy(record["dns_backup"])
        record["rolled_back"] = healthy(args.health, current)
        write_record(record_path, record)
        if record["rolled_back"]:
            command("systemctl", "stop", watchdog + ".timer")
        raise
    print(json.dumps({"updated": True, "version": VERSION, "forwarding_semantics_unchanged": True, "core_telemetry_migrated": bool(record.get("engine_telemetry")), "record": str(record_path)}))

def restore_routing(base, record):
    if "routing_before" in record:
        path = base / "config.json"
        config = json.loads(path.read_text())
        for key in ("rule_sets", "active_rule_set", "route_profile"):
            config.pop(key, None)
        config.update(record["routing_before"])
        write_record(path, config)

if __name__ == "__main__":
    main()
