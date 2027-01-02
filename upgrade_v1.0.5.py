"""FoXray Gateway 1.0.5 management deployment with validated core telemetry migration; see upgrade_v1.0.5_README.md."""
import argparse
from contextlib import contextmanager
import hashlib
import importlib.util
import shutil
import sys
import io
import json
import os
import signal
from pathlib import Path, PurePosixPath
import platform
import subprocess
import time
import urllib.request
import zipfile

VERSION = "1.0.5"
_spec = importlib.util.spec_from_file_location("dns_unification", Path(__file__).with_name("dns_unification_v1.0.5.py"))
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


def capture(base, record, action):
    output = command(record["new_binary"], "--base", str(base),
        "--capture-maintenance", action, "--capture-record", record["capture_record"])
    return json.loads(output) if output else {}


def verify_business(base):
    config = json.loads((base / "config.json").read_text())
    checks = dns.validate_dns((53, 1057))
    if config.get("enabled") and config.get("lan_dns_intercept"):
        checks += dns.validate_dns((1053,))
    # Ordinary sockets must traverse the configured capture, never bind WARP.
    addresses = ["https://www.baidu.com/"]
    managed_path = base / "private/network-managed.json"
    managed = json.loads(managed_path.read_text()) if managed_path.exists() else {}
    if config.get("enabled") and config.get("capture_host") or managed.get("warp-host"):
        addresses.append("https://www.google.com/generate_204")
    for address in addresses:
        probe = subprocess.run(["curl", "--noproxy", "*", "-4", "--connect-timeout", "5",
            "--max-time", "15", "--retry", "1", "--fail", "--silent", "--output", "/dev/null", address],
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=40)
        if probe.returncode:
            raise RuntimeError("ordinary capture HTTPS verification failed: " + address.split('/')[2])
    return checks


def recover_capture(base, record):
    # Even a failed/unfinished checkpoint must not leave the old manager down.
    # Failure still propagates: a running manager is not a verified baseline.
    try:
        capture(base, record, "rollback")
    finally:
        command("systemctl", "restart", "foxray.service")
    verify_business(base)


def stage_dns_worker(base, record):
    # Always use the versioned helper, including after switching links back.
    command(record["new_binary"], "--base", str(base), "--dns-worker-unit", "install")
    command("systemctl", "daemon-reload")
    command("systemctl", "enable", "foxray-dns.service")
    command("systemctl", "restart", "foxray-dns.service")

def save_monitor_settings(base, record, record_path):
    path = base / "monitoring-items.json"
    if path.is_symlink():
        raise RuntimeError("monitor settings symlink refused")
    record["monitor_settings"] = {"present": path.is_file()}
    if path.is_file():
        raw = path.read_bytes()
        backup = record_path.with_suffix(".monitor-items-backup")
        with backup.open("xb") as output:
            os.fchmod(output.fileno(), 0o600)
            output.write(raw)
        record["monitor_settings"].update(backup=str(backup), sha256=digest(raw))


def restore_monitor_settings(base, record):
    saved = record.get("monitor_settings")
    if saved is None or record.get("verified"):
        return
    path = base / "monitoring-items.json"
    if path.is_symlink():
        raise RuntimeError("monitor settings symlink refused")
    if not saved["present"]:
        path.unlink(missing_ok=True)
        return
    raw = Path(saved["backup"]).read_bytes()
    if digest(raw) != saved["sha256"]:
        raise RuntimeError("monitor settings backup checksum mismatch")
    if path.is_file() and path.read_bytes() == raw:
        return
    temp = path.with_suffix(".restore")
    with temp.open("xb") as output:
        os.fchmod(output.fileno(), 0o600)
        output.write(raw)
    temp.replace(path)


def restore_dns_worker(base, record):
    if not record.get("dns_transition"):
        return
    command("systemctl", "stop", "foxray.service")
    if record.get("previous_dns_worker"):
        backup = Path(record["dns_policy_backup"])
        raw = backup.read_bytes()
        if digest(raw) != record["dns_policy_sha256"]:
            raise RuntimeError("DNS policy backup checksum mismatch")
        policy = base / "private/dns-policy-v1.json"
        tmp = policy.with_suffix(".restore")
        with tmp.open("xb") as output:
            os.fchmod(output.fileno(), 0o600)
            output.write(raw)
        tmp.replace(policy)
        command("systemctl", "restart", "foxray-dns.service")
    elif (base / "private/dns-worker.enabled").is_file():
        command("systemctl", "disable", "--now", "foxray-dns.service")
        command(record["new_binary"], "--base", str(base), "--dns-worker-unit", "remove")
        command("systemctl", "daemon-reload")
        (base / "private/dns-policy-v1.json").unlink(missing_ok=True)
    restore_monitor_settings(base, record)


def check_dns_worker(base, record):
    output = command(record["new_binary"], "--base", str(base), "--dns-worker-status")
    status = json.loads(output)
    if (status["version"] != VERSION or status["pid"] <= 1 or
            str(status["pid"]) != command("systemctl", "show", "foxray-dns.service", "-p", "MainPID", "--value")):
        raise RuntimeError("DNS worker PID or version mismatch")
    if not {1057}.issubset(status["ports"]):
        raise RuntimeError("system DNS listener not ready")
    expected = set(status["ports"])
    for flag in ("-lntp4", "-lnup4"):
        output = command("ss", "-H", flag)
        seen = set()
        for line in output.splitlines():
            columns = line.split()
            if len(columns) < 5:
                continue
            port = columns[3].rsplit(":", 1)[-1]
            if not port.isdigit() or int(port) not in expected:
                continue
            if int(port) in seen or "pid=" + str(status["pid"]) + "," not in line:
                raise RuntimeError("DNS listener ownership mismatch")
            seen.add(int(port))
        if seen != expected:
            raise RuntimeError("missing DNS TCP or UDP listener")
    return status


def fence_worker(record):
    """Stop the original worker before watchdog rollback, with PID reuse guard."""
    pid = record.get("worker_pid", 0)
    if not pid or pid == os.getpid():
        return
    try:
        start = Path('/proc/' + str(pid) + '/stat').read_text().rsplit(')', 1)[1].split()[19]
        if start != record.get("worker_start"):
            return
        if os.getpgid(pid) != pid:
            raise RuntimeError("upgrade worker group identity changed")
        os.killpg(pid, signal.SIGKILL)
    except ProcessLookupError:
        pass
    except FileNotFoundError:
        pass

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


@contextmanager
def decision_lock(path):
    import fcntl
    with path.with_suffix(".lock").open("a") as stream:
        fcntl.flock(stream, fcntl.LOCK_EX)
        yield


def arm_watchdog(base, record_path, health, name):
    recovery = record_path.with_suffix(".recovery")
    recovery.mkdir(mode=0o700)
    for filename in [Path(__file__).name, "dns_unification_v1.0.5.py"]:
        shutil.copyfile(Path(__file__).with_name(filename), recovery / filename)
        (recovery / filename).chmod(0o600)
    command("systemd-run", "--unit=" + name, "--on-active=300s", sys.executable,
            str(recovery / Path(__file__).name), "--base", str(base), "--health", health,
            "--rollback", str(record_path), "--apply", "--watchdog")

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


ENGINE_DROP = Path("/etc/systemd/system/foxray-engine.service.d/95-foxray-thp.conf")
ENGINE_UNIT = "foxray-engine.service"
ENGINE_ARGS = "/opt/foxray/xray run -c /opt/foxray/engine.json"
ENGINE_START = """# FoXray v1.0.5: scope THP to this process only
[Service]
ExecStart=
ExecStart=/usr/bin/python3 -I -S -c "import ctypes,os; ctypes.CDLL(None).prctl(41,1,0,0,0); os.execv('/opt/foxray/xray',['/opt/foxray/xray','run','-c','/opt/foxray/engine.json'])"
"""


SESSION_DROP = ENGINE_DROP.with_name("96-foxray-session.conf")
SESSION_LOG = SESSION_DROP.with_suffix(".json")
SESSION_CONTENT = '{"log":{"access":"none","loglevel":"info"}}\n'
SESSION_START = """# FoXray v1.0.5: isolated, bounded Xray session telemetry
[Service]
StandardOutput=null
StandardError=null
ExecStart=
ExecStart=/usr/bin/python3 -I -S -c "import ctypes,os; ctypes.CDLL(None).prctl(41,1,0,0,0); r,w=os.pipe2(os.O_NONBLOCK); os.dup2(r,0); os.dup2(w,1); os.execv('/opt/foxray/xray',['/opt/foxray/xray','run','-c','/opt/foxray/engine.json','-c','/etc/systemd/system/foxray-engine.service.d/96-foxray-session.json'])"
"""


def session_preflight(base):
    import tempfile
    pid = engine_pid(base)
    directory = ENGINE_DROP.parent
    if (directory.resolve() != directory or directory.stat().st_uid or directory.stat().st_mode & 0o022
            or not ENGINE_DROP.is_file() or ENGINE_DROP.is_symlink()
            or ENGINE_DROP.read_text().splitlines()[1:] != ENGINE_START.splitlines()[1:]
            or any(p.exists() or p.is_symlink() for p in [SESSION_DROP, SESSION_LOG])
            or "THP_enabled:\t0" not in (Path("/proc") / pid / "status").read_text().splitlines()):
        raise RuntimeError("requires unmodified FoXray per-process THP unit and unused telemetry paths")
    current = command("systemctl", "show", "-p", "ExecStart", "--value", ENGINE_UNIT)
    if "argv[]=" + ENGINE_START.split("ExecStart=")[-1].strip().replace('"', "") + " ;" not in current:
        raise RuntimeError("refusing to replace unknown Xray startup settings")
    engine = base / "engine.json"
    if json.loads(engine.read_bytes()).get("log") != {"access":"none", "error":"none", "loglevel":"none"}:
        raise RuntimeError("custom Xray logging found")
    with tempfile.TemporaryDirectory(dir=base / "private") as tmp:
        test = Path(tmp) / SESSION_LOG.name
        test.write_text(SESSION_CONTENT)
        args = [str(base / "xray"), "run", "-c", str(engine)]
        def merged(extra):
            result = subprocess.run(args + extra + ["-dump"], stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, timeout=20)
            try:
                data = json.loads(result.stdout)
            except ValueError:
                raise RuntimeError("cannot verify core overlay") from None
            if result.returncode or not isinstance(data, dict):
                raise RuntimeError("cannot verify core configuration")
            return data
        before, after = merged([]), merged(["-c", str(test)])
        # Xray -dump normalizes field casing and emits the dnsLog default.
        if before.get("log") != dict(access="none", error="none", logLevel="none", dnsLog=False):
            raise RuntimeError("unsupported core logging representation")
        before["log"] = dict(access="none", logLevel="info", dnsLog=False)
        if before != after or subprocess.run(args + ["-c", str(test), "-test"], stdout=subprocess.DEVNULL,
                                              stderr=subprocess.DEVNULL, timeout=25).returncode:
            raise RuntimeError("core rejected logging overlay or changed forwarding configuration")
    return pid


def verify_session_pipe(base, previous):
    pid = engine_pid(base, session=True)
    proc = Path("/proc") / pid
    pipe = os.readlink(proc / "fd/0")
    if (pid == previous or not pipe.startswith("pipe:[") or os.readlink(proc / "fd/1") != pipe
            or "THP_enabled:\t0" not in (proc / "status").read_text().splitlines()
            or SESSION_LOG.read_text() != SESSION_CONTENT or SESSION_DROP.read_text() != SESSION_START):
        raise RuntimeError("anonymous session pipe not active")
    return pid


def activate_session_pipe(base, record, record_path, old_pid):
    if record.get("engine_telemetry") or session_preflight(base) != old_pid:
        raise RuntimeError("keep core migration separate from session telemetry activation")
    record["engine_session"] = {"previous_pid": old_pid}
    write_record(record_path, record)
    for path, content in [(SESSION_LOG, SESSION_CONTENT), (SESSION_DROP, SESSION_START)]:
        staging = path.with_suffix(".tmp-" + str(os.getpid()))
        with staging.open("x") as stream:
            stream.write(content)
            os.fchmod(stream.fileno(), 0o644)
        try:
            os.link(staging, path)
        finally:
            staging.unlink()
    command("systemctl", "daemon-reload")
    command("systemd-analyze", "verify", ENGINE_UNIT)
    command("systemctl", "restart", ENGINE_UNIT)
    deadline = time.monotonic() + 12
    while time.monotonic() < deadline:
        time.sleep(0.5)
        try:
            record["engine_session"]["pid"] = verify_session_pipe(base, old_pid)
            return
        except (RuntimeError, OSError):
            pass
    raise RuntimeError("core session telemetry startup failed")


def restore_session_pipe(record):
    if not record.get("engine_session"):
        return
    paths = [(SESSION_DROP, SESSION_START), (SESSION_LOG, SESSION_CONTENT)]
    for path, content in paths:
        if path.is_symlink() or (path.exists() and path.read_text() != content):
            raise RuntimeError("changed session settings; refusing overwrite")
    for path, content in paths:
        path.unlink(missing_ok=True)
    command("systemctl", "daemon-reload")
    command("systemctl", "restart", ENGINE_UNIT)


def engine_pid(base, *, original=False, session=False):
    args = ENGINE_ARGS + (" -c " + str(SESSION_LOG) if session else "")
    props = dict(line.split("=", 1) for line in command(
        "systemctl", "show", ENGINE_UNIT, "-p", "ActiveState,Type,User,ExecStart,MainPID").splitlines())
    pid = props["MainPID"]
    proc = Path("/proc") / pid
    if (base != Path("/opt/foxray") or props["Type"] != "simple" or props["User"] != "vpm-engine"
            or props["ActiveState"] != "active" or pid == "0"
            or (original and "argv[]=" + ENGINE_ARGS + " ;" not in props["ExecStart"])
            or not os.path.samefile(proc / "exe", base / "xray")
            or (proc / "cmdline").read_bytes() != (args.replace(" ", "\0")+"\0").encode()):
        raise RuntimeError("refusing nonstandard or inactive Xray unit")
    return pid


def memory_preflight(base):
    pid = engine_pid(base, original=True)
    directory = ENGINE_DROP.parent
    if (directory.resolve() != directory or directory.stat().st_uid != 0 or directory.stat().st_mode & 0o022
            or ENGINE_DROP.exists() or ENGINE_DROP.is_symlink()):
        raise RuntimeError("unsafe or occupied Xray drop-in")
    command("/usr/bin/python3", "-I", "-S", "-c", "import ctypes,sys; sys.exit(ctypes.CDLL(None).prctl(41,1,0,0,0)!=0)")
    return pid


def verify_engine_memory(base, previous):
    pid = engine_pid(base)
    if pid == previous or "THP_enabled:\t0" not in (Path("/proc") / pid / "status").read_text().splitlines():
        raise RuntimeError("Xray did not inherit per-process THP setting")
    return pid


def activate_engine_memory(base, record, record_path, old_pid):
    if record.get("engine_telemetry") or memory_preflight(base) != old_pid:
        raise RuntimeError("keep core migration and memory tuning separate")
    record["engine_memory"] = {"previous_pid": old_pid}
    write_record(record_path, record)
    # Publish a complete file without overwriting another administrator's drop-in.
    tmp = ENGINE_DROP.with_suffix(".tmp-" + str(os.getpid()))
    with tmp.open("x") as f:
        f.write(ENGINE_START)
    try:
        os.link(tmp, ENGINE_DROP)
    finally:
        tmp.unlink()
    command("systemctl", "daemon-reload")
    command("systemd-analyze", "verify", ENGINE_UNIT)
    command("systemctl", "restart", ENGINE_UNIT)
    deadline = time.monotonic() + 12
    while time.monotonic() < deadline:
        time.sleep(0.5)
        try:
            record["engine_memory"]["pid"] = verify_engine_memory(base, old_pid)
            return
        except (OSError, RuntimeError):
            pass
    raise RuntimeError("Xray memory activation failed")


def restore_engine_memory(record):
    if not record.get("engine_memory"):
        return
    if ENGINE_DROP.is_symlink() or (ENGINE_DROP.exists() and ENGINE_DROP.read_text() != ENGINE_START):
        raise RuntimeError("Xray override changed; refusing to overwrite")
    ENGINE_DROP.unlink(missing_ok=True)
    command("systemctl", "daemon-reload")
    command("systemctl", "restart", ENGINE_UNIT)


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
    restore_session_pipe(record)
    restore_engine_memory(record)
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
    if record.get("engine_memory"):
        tune = record["engine_memory"]
        if verify_engine_memory(base, tune["previous_pid"]) != tune["pid"]:
            raise RuntimeError("unexpected Xray restart")
    if record.get("engine_session"):
        session = record["engine_session"]
        if verify_session_pipe(base, session["previous_pid"]) != session["pid"]:
            raise RuntimeError("unexpected Xray session restart")
    if row or record.get("engine_memory") or record.get("engine_session"):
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
    parser.add_argument("--warp-session", action="store_true", help="enable isolated Xray session correlation on a managed THP unit")
    parser.add_argument("--engine-no-thp", action="store_true", help="restart the standard Xray unit with THP disabled for that process")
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
        import fcntl
        transaction_lock = args.rollback.with_suffix(".lock").open("a")
        fcntl.flock(transaction_lock, fcntl.LOCK_EX)
        record = json.loads(args.rollback.read_text(encoding="utf8"))
        if record.get("version") != VERSION or record.get("base") != str(base):
            parser.error("rollback record does not match installation")
        if args.watchdog and record.get("verified"):
            return
        if record.get("rolled_back"):
            return
        if args.watchdog:
            fence_worker(record)
        destinations = [Path(record[k]).resolve() for k in ["previous_binary", "previous_web"]]
        if not all(path.exists() and path.is_relative_to(base) for path in destinations):
            parser.error("rollback targets unavailable")
        if record.get("verified") and (record.get("engine_memory") or record.get("engine_session")):
            record["capture_record"] = str(args.rollback.with_suffix(".rollback-capture.json"))
            capture(base, record, "checkpoint")
            write_record(args.rollback, record)
        restore_engine_telemetry(base, record)
        restore_routing(base, record)
        switch_link(destinations[0], binary); switch_link(destinations[1], web)
        restore_dns_worker(base, record)
        command("systemctl", "restart", "foxray.service")
        if record.get("dns_backup"):
            dns.restore_legacy(record["dns_backup"])
        if not healthy(args.health, record["previous_version"]):
            raise RuntimeError("rollback health check failed")
        recover_capture(base, record)
        command("systemctl", "restart", "foxray.service")
        record["rolled_back"] = True
        write_record(args.rollback, record)
        print(json.dumps({"rolled_back": True, "version": record["previous_version"]}))
        return
    if not args.archive or not args.sha256:
        parser.error("--archive and --sha256 are required")
    files = verify_archive(args.archive.read_bytes(), args.sha256)
    current = get_json(args.health.removesuffix("/api/health"), "/api/health")["version"]
    if args.warp_session and args.engine_no_thp:
        parser.error("apply session correlation separately from THP tuning")
    session_pid = session_preflight(base) if args.warp_session else None
    old_engine = memory_preflight(base) if args.engine_no_thp else None
    print(json.dumps({"verified": True, "engine_no_thp": bool(old_engine), "warp_session": bool(session_pid), "current": current, "target": VERSION, "apply": args.apply}))
    if not args.apply:
        return
    if os.geteuid() != 0:
        parser.error("--apply requires root")
    if os.getpgrp() != os.getpid():
        os.setpgid(0, 0)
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
    record["worker_pid"] = os.getpid()
    record["worker_start"] = Path('/proc/self/stat').read_text().rsplit(')', 1)[1].split()[19]
    record_path = private / ("migration-v" + VERSION + "-" + stamp + ".json")
    # Refuse foreign units before interrupting the old manager.
    command(record["new_binary"], "--base", str(base), "--dns-worker-unit", "check")
    record["capture_record"] = str(private / ("capture-v" + VERSION + "-" + stamp + ".json"))
    # Repair is separate from upgrade. Never accept a damaged retry baseline.
    repair_path = record_path.with_name("pre-repair-v" + VERSION + "-" + stamp + ".json")
    write_record(repair_path, record)
    repair_watchdog = "foxray-pre-repair-" + stamp
    arm_watchdog(base, repair_path, args.health, repair_watchdog)
    try:
        command("systemctl", "stop", "foxray.service")
        capture(base, record, "checkpoint")
        command(record["new_binary"], "--base", str(base), "--install-capture-lifecycle")
        capture(base, record, "reconcile")
        command("systemctl", "restart", "foxray.service")
        if not healthy(args.health, current):
            raise RuntimeError("pre-repair manager failed health check")
        capture(base, record, "verify")
        verify_business(base)
        with decision_lock(repair_path):
            if json.loads(repair_path.read_text()).get("rolled_back"):
                raise RuntimeError("pre-repair watchdog rolled back")
            capture(base, record, "commit")
            record["verified"] = True
            write_record(repair_path, record)
        command("systemctl", "stop", repair_watchdog + ".timer")
    except Exception:
        with decision_lock(repair_path):
            try:
                recover_capture(base, record)
                if not healthy(args.health, current):
                    raise RuntimeError("old manager unavailable")
                record["rolled_back"] = True
                write_record(repair_path, record)
                command("systemctl", "stop", repair_watchdog + ".timer")
            except Exception:
                record["rollback_failed"] = True
                write_record(repair_path, record)
                raise RuntimeError("pre-repair failed; recovery not verified, watchdog retained; upgrade was not started") from None
        raise RuntimeError("pre-repair failed; saved capture restored and verified; upgrade was not started") from None
    before = dns.protected_snapshot(base, include_dns=not args.retire_legacy_dns)
    record["baseline"] = before
    record["verified"] = False
    record["capture_record"] = str(private / ("capture-upgrade-v" + VERSION + "-" + stamp + ".json"))
    record["previous_dns_worker"] = (private / "dns-worker.enabled").is_file()
    save_monitor_settings(base, record, record_path)
    if record["previous_dns_worker"]:
        raw = (private / "dns-policy-v1.json").read_bytes()
        backup = record_path.with_suffix(".dns-policy-backup")
        with backup.open("xb") as output:
            os.fchmod(output.fileno(), 0o600)
            output.write(raw)
        record.update(dns_policy_backup=str(backup), dns_policy_sha256=digest(raw))
    elif (private / "dns-policy-v1.json").exists():
        raise RuntimeError("unexpected inactive DNS policy file")
    if args.retire_legacy_dns:
        record["dns_backup"] = dns.backup_legacy(private / ("dns-v" + VERSION + "-" + stamp))
    write_record(record_path, record)
    watchdog = "foxray-rollback-" + stamp
    arm_watchdog(base, record_path, args.health, watchdog)
    try:
        command("systemctl", "stop", "foxray.service")
        capture(base, record, "checkpoint")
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
        record["dns_transition"] = True
        write_record(record_path, record)
        switch_link(record["new_binary"], binary); switch_link(record["new_web"], web)
        stage_dns_worker(base, record)
        command("systemctl", "restart", "foxray.service")
        if not healthy(args.health, VERSION):
            raise RuntimeError("new management service failed health check")
        if old_engine:
            activate_engine_memory(base, record, record_path, old_engine)
        if session_pid:
            activate_session_pipe(base, record, record_path, session_pid)
        activate_engine_telemetry(base, record)
        capture(base, record, "reconcile")
        worker = check_dns_worker(base, record)
        command("systemctl", "restart", "foxray.service")
        wait_for_settled_baseline(base, record)
        if not healthy(args.health, VERSION):
            raise RuntimeError("management health check failed after DNS isolation restart")
        record["dns_worker"] = check_dns_worker(base, record)
        if record["dns_worker"]["pid"] != worker["pid"]:
            raise RuntimeError("DNS worker restarted during management restart")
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
        capture(base, record, "verify")
        record["business_checks"] = verify_business(base)
        with decision_lock(record_path):
            if json.loads(record_path.read_text()).get("rolled_back"):
                raise RuntimeError("independent watchdog already rolled back")
            capture(base, record, "commit")
            record["verified"] = True; record["after"] = after
            write_record(record_path, record)
        command("systemctl", "stop", watchdog + ".timer")
    except Exception:
        with decision_lock(record_path):
            record["verified"] = False
            restore_engine_telemetry(base, record)
            restore_routing(base, record)
            switch_link(previous_binary, binary); switch_link(previous_web, web)
            restore_dns_worker(base, record)
            command("systemctl", "restart", "foxray.service")
            if record.get("dns_backup"):
                dns.restore_legacy(record["dns_backup"])
            recover_capture(base, record)
            record["rolled_back"] = healthy(args.health, current)
            write_record(record_path, record)
            if record["rolled_back"]:
                command("systemctl", "stop", watchdog + ".timer")
        raise
    print(json.dumps({"updated": True, "version": VERSION, "warp_session": bool(record.get("engine_session")), "forwarding_semantics_unchanged": True, "core_telemetry_migrated": bool(record.get("engine_telemetry")), "record": str(record_path)}))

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
