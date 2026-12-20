"""FoXray v0.9.300: opt-in per-process WARP memory tuning. See warp_memory_v0.9.300_README.md."""
import argparse
import ctypes
import os
from pathlib import Path
import subprocess
import time
import sys

UNIT = "warp-svc.service"
DROP = Path("/etc/systemd/system/warp-svc.service.d/95-foxray-memory.conf")
TIMER = "foxray-warp-memory-291-recovery"
CONTENT = """# Managed by FoXray v0.9.300
[Service]
ExecStart=
ExecStart=/usr/bin/python3 -I -S -c "import ctypes,os; ctypes.CDLL(None).prctl(41,1,0,0,0); os.execv('/bin/warp-svc',['/bin/warp-svc'])"
"""

MANAGED = tuple(CONTENT.replace("0.9.300", v) for v in ("0.9.291", "0.9.292", "0.9.300"))

def run(*cmd, timeout=20):
    return subprocess.check_output(cmd, text=True,timeout=timeout,stderr=subprocess.DEVNULL).strip()

def state():
    return dict(x.split("=",1) for x in run("systemctl","show",UNIT,"-p",
        "MainPID,ActiveState,NetworkNamespacePath,Type,ExecStart").splitlines())

def check():
    s = state()
    pid = s["MainPID"]
    if (s["ActiveState"] != "active" or s["Type"] != "simple" or
        s["NetworkNamespacePath"] != "/run/netns/foxray-warp" or
        Path("/proc",pid,"cmdline").read_bytes()!=b"/bin/warp-svc\x00" or
        not os.path.samefile("/proc/"+pid+"/exe","/bin/warp-svc")):
        raise RuntimeError("Unexpected WARP service. No changes.")
    if not DROP.exists() and "argv[]=/bin/warp-svc ;" not in s["ExecStart"]:
        raise RuntimeError("Nonstandard WARP service arguments")
    if DROP.is_symlink() or (DROP.exists() and DROP.read_text() not in MANAGED):
        raise RuntimeError("Unmanaged drop-in present")
    if ctypes.CDLL(None).prctl(41,1,0,0,0)!=0:
        raise RuntimeError("Kernel cannot disable process THP")
    return pid

def healthy():
    try:
        return "warp=on" in run("ip","netns","exec","foxray-warp","curl",
            "--interface","CloudflareWARP","-4fsS","--max-time","6",
            "https://www.cloudflare.com/cdn-cgi/trace",timeout=9).splitlines()
    except subprocess.SubprocessError:
        return False

def revert():
    if DROP.is_symlink() or DROP.read_text() != CONTENT:
        raise RuntimeError("Refusing to overwrite concurrent changes")
    DROP.unlink()
    run("systemctl","daemon-reload")
    run("systemctl","restart",UNIT,timeout=65)
    print("restored original WARP unit")

def apply():
    old=check()
    if DROP.exists():
        raise RuntimeError("Already installed")
    if not healthy():
        raise RuntimeError("Cannot establish healthy WARP baseline")
    run("systemd-run","--quiet","--unit="+TIMER,"--on-active=180s",
        "/usr/bin/python3","-I","-S",str(Path(__file__).resolve()),"--rollback")
    try:
        with DROP.open("x") as f:
            f.write(CONTENT)
        run("systemctl","daemon-reload")
        run("systemd-analyze","verify",UNIT)
        run("systemctl","restart",UNIT,timeout=60)
        end=time.monotonic()+70
        while time.monotonic()<end:
            time.sleep(2)
            pid=state()["MainPID"]
            if pid in ("0",old):
                continue
            status=Path("/proc",pid,"status").read_text().splitlines()
            if "THP_enabled:\t0" in status and healthy() and state()["MainPID"]==pid:
                run("systemctl","stop",TIMER+".timer")
                print("WARP verified",pid,"THP=0, tunnel healthy")
                return
        raise RuntimeError("WARP health check failed")
    except Exception:
        if DROP.exists() and DROP.read_text()==CONTENT:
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


def reclaim(expected):
    # Explicit maintenance only. Queues alone cannot prove a leak.
    import fcntl
    lock = os.open("/run/foxray-warp-reclaim.lock", os.O_WRONLY | os.O_CREAT | os.O_NOFOLLOW, 0o600)
    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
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
    print("maintenance: UDP before", samples[-1][0], "stable empty",
          len(set.intersection(*(quiet for _, quiet in samples))), flush=True)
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
    raise RuntimeError("WARP exit not verified; check original service, no further automatic restarts")


if __name__=="__main__":
    p=argparse.ArgumentParser()
    mode=p.add_mutually_exclusive_group()
    mode.add_argument("--apply",action="store_true")
    mode.add_argument("--rollback",action="store_true")
    mode.add_argument("--reclaim", metavar="EXPECTED_PID")
    args=p.parse_args()
    if os.geteuid()!=0 or sys.platform!="linux":
        p.error("requires Linux root")
    if args.reclaim:
        reclaim(args.reclaim)
    elif args.rollback:
        if DROP.exists():
            revert()
    elif args.apply:
        apply()
    else:
        print("preflight OK, main PID",check(),"drop-in",DROP.exists())
