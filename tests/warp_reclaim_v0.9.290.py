#!/usr/bin/env python3
"""FoXray v0.9.290: read-only tracking of warp-svc UDP sockets on Linux."""
import argparse
import datetime
import json
import os
from pathlib import Path
import subprocess
import time

BJ = datetime.timezone(datetime.timedelta(hours=8))


def identity():
    pid = int(subprocess.check_output(
        ["systemctl", "show", "-p", "MainPID", "--value", "warp-svc.service"],
        text=True, timeout=3))
    if pid <= 0:
        raise RuntimeError("warp-svc is inactive")
    proc = Path("/proc") / str(pid)
    start = (proc / "stat").read_text().rsplit(")", 1)[1].split()[19]
    return proc, start, os.stat(proc / "ns/net").st_ino


def snapshot():
    key = identity()
    proc = key[0]
    fds = list((proc / "fd").iterdir())
    owned = set()
    for fd in fds:
        try:
            link = os.readlink(fd)
        except FileNotFoundError:
            continue
        if link.startswith("socket:["):
            owned.add(link[8:-1])
    sockets = {}
    for table in ["udp", "udp6"]:
        with (proc / "net" / table).open() as rows:
            next(rows)
            for line in rows:
                fields = line.split()
                if fields[9] in owned:
                    sockets[fields[9]] = tuple(int(q, 16) for q in fields[4].split(":"))
    mem = {k.rstrip(":"): int(v) for k, v, *_ in
           (line.split() for line in (proc / "smaps_rollup").read_text().splitlines()[1:])}
    cg = next(s[3:] for s in (proc / "cgroup").read_text().splitlines() if s.startswith("0::"))
    current = Path("/sys/fs/cgroup") / cg.lstrip("/") / "memory.current"
    if key != identity():
        raise RuntimeError("service changed during sample")
    data = dict(beijing=datetime.datetime.now(BJ).isoformat(timespec="seconds"),
                pid=int(proc.name), fds=len(fds), udp=len(sockets),
                empty=sum(not any(q) for q in sockets.values()),
                tx_bytes=sum(q[0] for q in sockets.values()), rx_bytes=sum(q[1] for q in sockets.values()),
                pss_mib=round(mem["Pss"]/1024, 2), anon_mib=round(mem["Pss_Anon"]/1024, 2),
                group_mib=round(int(current.read_text()) / 2**20, 2))
    return key, set(sockets), data


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--seconds", type=int, default=0)
    p.add_argument("--interval", type=int, default=30)
    args = p.parse_args()
    if not 0 <= args.seconds <= 7200 or not 5 <= args.interval <= 300:
        p.error("seconds: 0..7200; interval: 5..300")
    start = time.monotonic()
    baseline = None
    tick = 0
    while True:
        key, current, data = snapshot()
        if baseline is None:
            baseline, cohort = key, current.copy()
            initial = len(cohort)
        if baseline != key:
            raise SystemExit("service or namespace changed; start a new cohort")
        cohort.intersection_update(current)
        data.update(elapsed=round(time.monotonic()-start, 1), baseline=initial,
                    retained=len(cohort), released=initial-len(cohort))
        print(json.dumps(data, sort_keys=True), flush=True)
        if tick == args.seconds:
            break
        tick = min(args.seconds, tick + args.interval)
        time.sleep(max(0, start + tick - time.monotonic()))


if __name__ == "__main__":
    main()
