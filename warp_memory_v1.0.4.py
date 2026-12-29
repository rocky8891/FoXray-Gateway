"""FoXray v1.0.4: opt-in per-process WARP memory tuning (THP + MALLOC_ARENA_MAX=2 or jemalloc) and controlled reclaim.

See warp_memory_v1.0.4_README.md.
"""
import argparse
import ctypes
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import time

VERSION = "1.0.4"
UNIT = "warp-svc.service"
DROP = Path("/etc/systemd/system/warp-svc.service.d/95-foxray-memory.conf")
PREV_BACKUP = Path("/opt/foxray/private/warp-memory-v1.0.4-prev.conf")
NETNS_PATH = Path("/run/netns/foxray-warp")
JEMALLOC_LIB = Path("/usr/lib64/libjemalloc.so.2")
JEMALLOC_CONF = "dirty_decay_ms:5000,muzzy_decay_ms:5000,narenas:2"
LOCK_PATH = "/run/foxray-warp-reclaim.lock"
TIMER = "foxray-warp-memory-321-recovery"

EXEC_START_GLIBC = (
    '/usr/bin/python3 -I -S -c "import ctypes,os; '
    'ctypes.CDLL(None).prctl(41,1,0,0,0); '
    "os.execv('/bin/warp-svc',['/bin/warp-svc'])\""
)

EXEC_START_JEMALLOC = (
    '/usr/bin/python3 -I -S -c "import ctypes,os; '
    'ctypes.CDLL(None).prctl(41,1,0,0,0); '
    "env=dict(os.environ); "
    f"env['LD_PRELOAD']='{JEMALLOC_LIB}'; "
    f"env['MALLOC_CONF']='{JEMALLOC_CONF}'; "
    "os.execve('/bin/warp-svc',['/bin/warp-svc'],env)\""
)

LEGACY_TEMPLATE = (
    "# Managed by FoXray v{ver}\n"
    "[Service]\n"
    "ExecStart=\n"
    f"ExecStart={EXEC_START_GLIBC}\n"
)

CONTENT_GLIBC = (
    f"# Managed by FoXray v{VERSION}\n"
    "[Service]\n"
    "Environment=MALLOC_ARENA_MAX=2\n"
    "ExecStart=\n"
    f"ExecStart={EXEC_START_GLIBC}\n"
)

CONTENT_JEMALLOC = (
    f"# Managed by FoXray v{VERSION} (jemalloc)\n"
    "[Service]\n"
    "ExecStart=\n"
    f"ExecStart={EXEC_START_JEMALLOC}\n"
)

# Backwards-compatible alias for glibc mode
CONTENT = CONTENT_GLIBC

LEGACY_MANAGED = tuple(
    LEGACY_TEMPLATE.format(ver=f"0.9.{patch}") for patch in range(291, 321)
)
CURRENT_MANAGED = (CONTENT_GLIBC, CONTENT_JEMALLOC)
PREVIOUS_MANAGED = tuple(
    template.replace(f"FoXray v{VERSION}", f"FoXray v0.9.{patch}", 1)
    for patch in range(321, 328) for template in CURRENT_MANAGED
)
MANAGED = LEGACY_MANAGED + PREVIOUS_MANAGED + CURRENT_MANAGED


def target_content(allocator: str) -> str:
    if allocator == "glibc":
        return CONTENT_GLIBC
    if allocator == "jemalloc":
        return CONTENT_JEMALLOC
    raise RuntimeError(f"Unsupported allocator: {allocator}")


def run(*cmd, timeout=20):
    return subprocess.check_output(
        cmd, text=True, timeout=timeout, stderr=subprocess.DEVNULL
    ).strip()


def state():
    return dict(
        x.split("=", 1)
        for x in run(
            "systemctl",
            "show",
            UNIT,
            "-p",
            "MainPID,ActiveState,NetworkNamespacePath,Type,ExecStart",
        ).splitlines()
    )


def isolation_ok(pid):
    proc_ns = Path("/proc", pid, "ns", "net")
    dbus_sock = Path("/proc", pid, "root", "run", "dbus", "system_bus_socket")
    if not NETNS_PATH.exists() or not proc_ns.exists():
        return False
    if not os.path.samefile(NETNS_PATH, proc_ns):
        return False
    if dbus_sock.exists():
        return False
    return True


def has_thp_disabled(pid):
    status = Path("/proc", pid, "status").read_text().splitlines()
    return "THP_enabled:\t0" in status


def has_arena_env(pid):
    raw = Path("/proc", pid, "environ").read_bytes()
    return b"MALLOC_ARENA_MAX=2" in raw.split(b"\x00")


def has_jemalloc_loaded(pid):
    env_items = set(Path("/proc", pid, "environ").read_bytes().split(b"\x00"))
    if f"LD_PRELOAD={JEMALLOC_LIB}".encode() not in env_items:
        return False
    if f"MALLOC_CONF={JEMALLOC_CONF}".encode() not in env_items:
        return False
    maps = Path("/proc", pid, "maps").read_text()
    return "libjemalloc.so" in maps


def allocator_active(pid, allocator: str) -> bool:
    if allocator == "jemalloc":
        return has_jemalloc_loaded(pid)
    return has_arena_env(pid)


def pss_kib(pid):
    rollup = Path("/proc", pid, "smaps_rollup").read_text().splitlines()
    for line in rollup:
        if line.startswith("Pss:"):
            val = int(line.split()[1])
            if state()["MainPID"] != pid:
                raise RuntimeError("WARP process changed while reading PSS")
            return val
    raise RuntimeError("Pss not found in smaps_rollup")


def check():
    s = state()
    pid = s["MainPID"]
    if (
        s["ActiveState"] != "active"
        or s["Type"] != "simple"
        or s["NetworkNamespacePath"] != str(NETNS_PATH)
        or not pid.isdigit()
        or pid == "0"
        or Path("/proc", pid, "cmdline").read_bytes() != b"/bin/warp-svc\x00"
        or not os.path.samefile("/proc/" + pid + "/exe", "/bin/warp-svc")
    ):
        raise RuntimeError("Unexpected WARP service. No changes.")
    if not isolation_ok(pid):
        raise RuntimeError("WARP namespace or D-Bus isolation check failed")
    if not DROP.exists() and "argv[]=/bin/warp-svc ;" not in s["ExecStart"]:
        raise RuntimeError("Nonstandard WARP service arguments")
    if DROP.is_symlink() or (DROP.exists() and DROP.read_text() not in MANAGED):
        raise RuntimeError("Unmanaged drop-in present")
    if ctypes.CDLL(None).prctl(41, 1, 0, 0, 0) != 0:
        raise RuntimeError("Kernel cannot disable process THP")
    return pid


def healthy():
    try:
        return "warp=on" in run(
            "ip",
            "netns",
            "exec",
            "foxray-warp",
            "curl",
            "--interface",
            "CloudflareWARP",
            "-4fsS",
            "--max-time",
            "6",
            "https://www.cloudflare.com/cdn-cgi/trace",
            timeout=9,
        ).splitlines()
    except subprocess.SubprocessError:
        return False


def atomic_write(path: Path, text: str, mode: int):
    path.parent.mkdir(parents=True, exist_ok=True)
    fd, tmp_name = tempfile.mkstemp(prefix=".foxray-warp-", dir=str(path.parent))
    tmp = Path(tmp_name)
    try:
        with os.fdopen(fd, "w", encoding="utf-8", newline="\n") as f:
            f.write(text)
        os.chmod(tmp, mode)
        os.replace(tmp, path)
    except Exception:
        try:
            tmp.unlink(missing_ok=True)
        except OSError:
            pass
        raise


def revert():
    if DROP.is_symlink() or not DROP.exists() or DROP.read_text() not in CURRENT_MANAGED:
        raise RuntimeError("Refusing to overwrite concurrent changes")
    restored = "original WARP unit"
    if PREV_BACKUP.exists() and not PREV_BACKUP.is_symlink():
        prev_text = PREV_BACKUP.read_text()
        if prev_text not in MANAGED:
            raise RuntimeError("Unexpected previous backup content")
        atomic_write(DROP, prev_text, 0o644)
        PREV_BACKUP.unlink()
        restored = "previous managed memory drop-in"
    else:
        DROP.unlink()
    run("systemctl", "daemon-reload")
    run("systemctl", "restart", UNIT, timeout=65)
    print(f"restored {restored}")


def apply(allocator: str = "glibc"):
    want = target_content(allocator)
    if allocator == "jemalloc" and not JEMALLOC_LIB.exists():
        raise RuntimeError(f"jemalloc library not installed: {JEMALLOC_LIB}")
    old = check()
    prev_text = None
    if DROP.exists():
        cur_text = DROP.read_text()
        if cur_text == want:
            if has_thp_disabled(old) and allocator_active(old, allocator):
                raise RuntimeError("Already installed and active")
            raise RuntimeError("Drop-in already updated; verify active process before retrying")
        if cur_text not in MANAGED:
            raise RuntimeError("Unmanaged drop-in present")
        prev_text = cur_text
    if not healthy():
        raise RuntimeError("Cannot establish healthy WARP baseline")

    if prev_text is not None:
        atomic_write(PREV_BACKUP, prev_text, 0o600)
    elif PREV_BACKUP.exists() and not PREV_BACKUP.is_symlink():
        PREV_BACKUP.unlink()

    subprocess.run(
        ["systemctl", "stop", TIMER + ".timer"],
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
    )
    subprocess.run(
        ["systemctl", "reset-failed", TIMER + ".service", TIMER + ".timer"],
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
    )
    run(
        "systemd-run",
        "--quiet",
        "--unit=" + TIMER,
        "--on-active=180s",
        "/usr/bin/python3",
        "-I",
        "-S",
        str(Path(__file__).resolve()),
        "--rollback",
    )
    try:
        atomic_write(DROP, want, 0o644)
        run("systemctl", "daemon-reload")
        run("systemd-analyze", "verify", UNIT)
        run("systemctl", "restart", UNIT, timeout=60)
        end = time.monotonic() + 70
        while time.monotonic() < end:
            time.sleep(2)
            pid = state()["MainPID"]
            if pid in ("0", old) or not pid.isdigit():
                continue
            if (
                has_thp_disabled(pid)
                and allocator_active(pid, allocator)
                and isolation_ok(pid)
                and healthy()
                and state()["MainPID"] == pid
            ):
                run("systemctl", "stop", TIMER + ".timer")
                pss_mib = pss_kib(pid) / 1024.0
                label = "jemalloc" if allocator == "jemalloc" else "MALLOC_ARENA_MAX=2"
                print(
                    f"WARP verified PID={pid} THP=0 allocator={label} "
                    f"PSS={pss_mib:.2f}MiB tunnel=healthy"
                )
                return
        raise RuntimeError("WARP health check failed")
    except Exception:
        if DROP.exists() and not DROP.is_symlink() and DROP.read_text() == want:
            revert()
        raise


def udp_sample(pid):
    proc = Path("/proc", pid)
    owned = set()
    for fd in (proc / "fd").iterdir():
        try:
            link = os.readlink(fd)
        except FileNotFoundError:
            continue
        if link.startswith("socket:["):
            owned.add(link[8:-1])
    sockets, quiet = set(), set()
    for name in ("udp", "udp6"):
        for line in (proc / "net" / name).read_text().splitlines()[1:]:
            fields = line.split()
            if fields[9] not in owned:
                continue
            sockets.add(fields[9])
            if fields[3] == "01" and fields[4] == "00000000:00000000":
                quiet.add(fields[9])
    if state()["MainPID"] != pid:
        raise RuntimeError("WARP process changed while sampling")
    return len(sockets), quiet


def retained(samples):
    stable = set.intersection(*(quiet for _, quiet in samples))
    return len(stable) >= 256 and len(stable) * 10 >= 9 * max(n for n, _ in samples)


def acquire_lock():
    import fcntl

    lock = os.open(LOCK_PATH, os.O_WRONLY | os.O_CREAT | os.O_NOFOLLOW, 0o600)
    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    return lock


def reclaim(expected):
    # Explicit maintenance only. Queues alone cannot prove a leak.
    acquire_lock()
    if expected != check() or not healthy():
        raise RuntimeError("changed PID or unhealthy WARP baseline")
    samples = []
    for i in range(3):
        if i:
            time.sleep(15)
        samples.append(udp_sample(expected))
    if not retained(samples):
        print("unchanged: insufficient persistent empty connected sockets")
        return
    if not healthy() or check() != expected:
        raise RuntimeError("WARP changed during observation")
    print(
        "maintenance: UDP before",
        samples[-1][0],
        "stable empty",
        len(set.intersection(*(quiet for _, quiet in samples))),
        flush=True,
    )
    run("systemctl", "restart", UNIT, timeout=65)
    deadline = time.monotonic() + 80
    while time.monotonic() < deadline:
        time.sleep(2)
        pid = state()["MainPID"]
        if pid not in ("0", expected) and healthy() and check() == pid:
            total, _ = udp_sample(pid)
            print("WARP verified: PID", pid, "UDP after", total)
            if total >= samples[-1][0]:
                raise RuntimeError("connected but UDP count did not decrease")
            return
    raise RuntimeError(
        "WARP exit not verified; check original service, no further automatic restarts"
    )


def reclaim_memory(expected, min_pss_mib):
    # Explicit maintenance window only; never triggered automatically.
    if min_pss_mib < 128:
        raise RuntimeError("min_pss_mib must be at least 128 MiB")
    acquire_lock()
    if expected != check() or not healthy():
        raise RuntimeError("changed PID or unhealthy WARP baseline")
    threshold_kib = min_pss_mib * 1024
    samples = []
    for i in range(2):
        if i:
            time.sleep(10)
        samples.append(pss_kib(expected))
    if min(samples) < threshold_kib:
        print(
            f"unchanged: PSS {samples[-1]/1024.0:.2f} MiB below threshold {min_pss_mib} MiB"
        )
        return
    if not healthy() or check() != expected:
        raise RuntimeError("WARP changed during observation")
    before_kib = samples[-1]
    drop_text = DROP.read_text() if (DROP.exists() and not DROP.is_symlink()) else ""
    expect_arena = drop_text == CONTENT_GLIBC
    expect_jemalloc = drop_text == CONTENT_JEMALLOC
    print(f"maintenance: PSS before {before_kib/1024.0:.2f} MiB", flush=True)
    run("systemctl", "restart", UNIT, timeout=65)
    deadline = time.monotonic() + 80
    while time.monotonic() < deadline:
        time.sleep(2)
        pid = state()["MainPID"]
        if pid in ("0", expected) or not pid.isdigit():
            continue
        if (
            healthy()
            and check() == pid
            and (not DROP.exists() or has_thp_disabled(pid))
            and (not expect_arena or has_arena_env(pid))
            and (not expect_jemalloc or has_jemalloc_loaded(pid))
        ):
            after_kib = pss_kib(pid)
            print(
                f"WARP verified: PID {pid} PSS after {after_kib/1024.0:.2f} MiB "
                f"(delta {(after_kib - before_kib)/1024.0:+.2f} MiB)"
            )
            if after_kib >= before_kib:
                raise RuntimeError("connected but PSS did not decrease")
            return
    raise RuntimeError(
        "WARP exit not verified; check original service, no further automatic restarts"
    )


def preflight_report():
    pid = check()
    drop_state = "none"
    if DROP.exists():
        txt = DROP.read_text()
        m = re.search(r"FoXray v([0-9.]+)", txt)
        ver = m.group(1) if m else "unknown"
        mode_tag = "-jemalloc" if txt == CONTENT_JEMALLOC else ("-glibc" if txt == CONTENT_GLIBC else "")
        drop_state = f"v{ver}{mode_tag}"
    pss_mib = pss_kib(pid) / 1024.0
    print(
        f"preflight OK, main PID {pid}, drop-in {drop_state}, "
        f"THP_disabled={has_thp_disabled(pid)}, MALLOC_ARENA_MAX=2={has_arena_env(pid)}, "
        f"jemalloc={has_jemalloc_loaded(pid)}, PSS={pss_mib:.2f}MiB"
    )


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    mode = p.add_mutually_exclusive_group()
    mode.add_argument("--apply", action="store_true")
    mode.add_argument("--rollback", action="store_true")
    mode.add_argument("--reclaim", metavar="EXPECTED_PID")
    mode.add_argument("--reclaim-memory", metavar="EXPECTED_PID")
    p.add_argument("--allocator", choices=("glibc", "jemalloc"), default="glibc")
    p.add_argument("--min-pss-mib", type=int, default=512)
    args = p.parse_args()
    if os.geteuid() != 0 or sys.platform != "linux":
        p.error("requires Linux root")
    if args.reclaim:
        reclaim(args.reclaim)
    elif args.reclaim_memory:
        reclaim_memory(args.reclaim_memory, args.min_pss_mib)
    elif args.rollback:
        if DROP.exists():
            revert()
    elif args.apply:
        apply(args.allocator)
    else:
        preflight_report()
