"""FoXray v0.9.321: read-only per-service memory sampler and slope reporter.

See warp_memory_watch_v0.9.321_README.md.
"""
import argparse
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time

VERSION = "0.9.321"
DEFAULT_LOG = Path("/opt/foxray/private/service-memory-watch.jsonl")
SERVICES = ("warp-svc", "foxray-engine", "foxray", "foxray-dns", "dnsmasq")
MIB = 1024.0 * 1024.0

ELEVATED_PSS_MIB = 384.0
HIGH_PSS_MIB = 512.0
HIGH_CGROUP_PEAK_MIB = 768.0
SLOPE_WARN_MIB_DAY = 40.0
SLOPE_MIN_HOURS = 6.0
SLOPE_WARN_HOURS = 72.0


def run_cmd(*cmd, timeout=10):
    return subprocess.check_output(
        cmd, text=True, timeout=timeout, stderr=subprocess.DEVNULL
    ).strip()


def parse_smaps_rollup(raw: str):
    rss = pss = anon = thp = 0
    for line in raw.splitlines():
        parts = line.split()
        if len(parts) < 2:
            continue
        try:
            kib = int(parts[1])
        except ValueError:
            continue
        if parts[0] == "Rss:":
            rss = kib * 1024
        elif parts[0] == "Pss:":
            pss = kib * 1024
        elif parts[0] == "Pss_Anon:":
            anon = kib * 1024
        elif parts[0] == "AnonHugePages:":
            thp = kib * 1024
    return rss, pss, anon, thp


def parse_status_hwm_and_thp(raw: str):
    hwm = 0
    thp_enabled = None
    for line in raw.splitlines():
        if line.startswith("VmHWM:"):
            parts = line.split()
            if len(parts) >= 2 and parts[1].isdigit():
                hwm = int(parts[1]) * 1024
        elif line.startswith("THP_enabled:"):
            parts = line.split()
            if len(parts) >= 2 and parts[1].isdigit():
                thp_enabled = int(parts[1])
    return hwm, thp_enabled


def count_64m_arenas(maps_raw: str) -> int:
    align = 64 * 1024 * 1024
    seen = set()
    for line in maps_raw.splitlines():
        parts = line.split()
        if len(parts) < 2 or parts[1] != "rw-p":
            continue
        if len(parts) >= 6 and parts[5] != "[anon]":
            continue
        bounds = parts[0].split("-", 1)
        if len(bounds) != 2:
            continue
        try:
            start = int(bounds[0], 16)
            end = int(bounds[1], 16)
        except ValueError:
            continue
        if end > start and start % align == 0 and (end - start) >= 1024 * 1024:
            seen.add(start)
    return len(seen)


def count_udp_sockets(pid: str) -> int:
    fd_dir = Path("/proc", pid, "fd")
    owned = set()
    try:
        for entry in fd_dir.iterdir():
            try:
                target = os.readlink(entry)
            except OSError:
                continue
            if target.startswith("socket:[") and target.endswith("]"):
                owned.add(target[8:-1])
    except OSError:
        return 0
    if not owned:
        return 0
    total = 0
    for proto in ("udp", "udp6"):
        p = Path("/proc", pid, "net", proto)
        try:
            lines = p.read_text().splitlines()[1:]
        except OSError:
            continue
        for line in lines:
            cols = line.split()
            if len(cols) >= 10 and cols[9] in owned:
                total += 1
    return total


def sample_service(service: str, ts: float):
    try:
        raw = run_cmd(
            "systemctl",
            "show",
            f"{service}.service",
            "-p",
            "MainPID",
            "-p",
            "ActiveState",
            "-p",
            "ControlGroup",
            "-p",
            "ExecMainStartTimestampMonotonic",
        )
    except subprocess.SubprocessError:
        return None
    props = dict(line.split("=", 1) for line in raw.splitlines() if "=" in line)
    if props.get("ActiveState") != "active":
        return None
    pid = props.get("MainPID", "0")
    if not pid.isdigit() or pid == "0":
        return None
    started_us = int(props.get("ExecMainStartTimestampMonotonic", "0") or "0")
    proc = Path("/proc", pid)
    try:
        rss, pss, anon, thp = parse_smaps_rollup((proc / "smaps_rollup").read_text())
    except OSError:
        return None
    try:
        hwm, thp_enabled = parse_status_hwm_and_thp((proc / "status").read_text())
    except OSError:
        hwm, thp_enabled = 0, None
    try:
        arenas = count_64m_arenas((proc / "maps").read_text())
    except OSError:
        arenas = 0
    arena_env = False
    try:
        arena_env = b"MALLOC_ARENA_MAX=2" in (proc / "environ").read_bytes().split(b"\x00")
    except OSError:
        pass
    cg_cur = cg_peak = 0
    cg = props.get("ControlGroup", "")
    if cg.startswith("/"):
        cg_dir = Path("/sys/fs/cgroup", cg.lstrip("/"))
        for fname, key in (("memory.current", "cur"), ("memory.peak", "peak")):
            try:
                val = int((cg_dir / fname).read_text().strip())
                if key == "cur":
                    cg_cur = val
                else:
                    cg_peak = val
            except (OSError, ValueError):
                pass
    return {
        "t": round(ts, 3),
        "utc": datetime.fromtimestamp(ts, tz=timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "service": service,
        "pid": int(pid),
        "started_us": started_us,
        "rss_bytes": rss,
        "pss_bytes": pss,
        "anon_bytes": anon,
        "thp_bytes": thp,
        "hwm_bytes": hwm,
        "thp_enabled": thp_enabled,
        "malloc_arena_max_2": arena_env,
        "cgroup_bytes": cg_cur,
        "cgroup_peak_bytes": cg_peak,
        "udp_sockets": count_udp_sockets(pid),
        "arena_64m_count": arenas,
    }


def summarize_series(service: str, rows: list):
    ordered = sorted(rows, key=lambda r: r["t"])
    latest = ordered[-1]
    gen = [
        r
        for r in ordered
        if r["pid"] == latest["pid"] and r.get("started_us", 0) == latest.get("started_us", 0)
    ]
    first = gen[0]
    obs_h = max(0.0, (latest["t"] - first["t"]) / 3600.0)
    pss_mib = latest["pss_bytes"] / MIB
    cg_peak_mib = latest["cgroup_peak_bytes"] / MIB
    slope = None
    if obs_h >= SLOPE_MIN_HOURS:
        slope = round(((latest["pss_bytes"] - first["pss_bytes"]) / MIB) / (obs_h / 24.0), 2)

    def delta_window(hours: float):
        if first["t"] > latest["t"] - (hours * 0.5) * 3600:
            return None
        cutoff = latest["t"] - hours * 3600
        ref = next((r for r in gen if r["t"] >= cutoff), first)
        if latest["t"] - ref["t"] < 3600:
            return None
        return round((latest["pss_bytes"] - ref["pss_bytes"]) / MIB, 2)

    status = "normal"
    reasons = []
    if pss_mib >= HIGH_PSS_MIB:
        status = "high"
        reasons.append("PSS >= 512 MiB")
    if cg_peak_mib >= HIGH_CGROUP_PEAK_MIB:
        status = "high"
        reasons.append("cgroup peak >= 768 MiB")
    if status != "high":
        if pss_mib >= ELEVATED_PSS_MIB:
            status = "elevated"
            reasons.append("PSS >= 384 MiB")
        if slope is not None and obs_h >= SLOPE_WARN_HOURS and slope >= SLOPE_WARN_MIB_DAY:
            status = "elevated"
            reasons.append(f"slope {slope} MiB/day over {obs_h:.1f}h")

    return {
        "service": service,
        "pid": latest["pid"],
        "samples": len(gen),
        "observed_hours": round(obs_h, 2),
        "pss_mib": round(pss_mib, 2),
        "hwm_mib": round(latest["hwm_bytes"] / MIB, 2),
        "cgroup_mib": round(latest["cgroup_bytes"] / MIB, 2),
        "cgroup_peak_mib": round(cg_peak_mib, 2),
        "thp_mib": round(latest["thp_bytes"] / MIB, 2),
        "udp_sockets": latest["udp_sockets"],
        "arena_64m_count": latest["arena_64m_count"],
        "slope_mib_per_day": slope,
        "delta_24h_mib": delta_window(24),
        "delta_72h_mib": delta_window(72),
        "delta_7d_mib": delta_window(168),
        "status": status,
        "reasons": reasons,
    }


def record_once(log_path: Path):
    ts = time.time()
    log_path.parent.mkdir(parents=True, exist_ok=True)
    rows = []
    for svc in SERVICES:
        row = sample_service(svc, ts)
        if row is not None:
            rows.append(row)
    with log_path.open("a", encoding="utf-8", newline="\n") as f:
        for row in rows:
            f.write(json.dumps(row, sort_keys=True) + "\n")
    return rows


def load_rows(log_path: Path, hours: float):
    if not log_path.exists():
        return {}
    cutoff = time.time() - hours * 3600
    grouped = {}
    with log_path.open("r", encoding="utf-8") as f:
        for line in f:
            line = line.strip()
            if not line:
                continue
            try:
                row = json.loads(line)
            except json.JSONDecodeError:
                continue
            if row.get("t", 0) >= cutoff and "service" in row:
                grouped.setdefault(row["service"], []).append(row)
    return grouped


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--log", type=Path, default=DEFAULT_LOG)
    p.add_argument("--record", action="store_true", help="Record one snapshot for tracked services")
    p.add_argument("--report", action="store_true", help="Print slope and watermark summary")
    p.add_argument("--hours", type=float, default=168.0)
    args = p.parse_args()
    if not args.record and not args.report:
        args.record = True
        args.report = True
    if args.record:
        if sys.platform != "linux" or os.geteuid() != 0:
            p.error("--record requires Linux root")
        recorded = record_once(args.log)
        print(f"recorded {len(recorded)} services -> {args.log}")
    if args.report:
        grouped = load_rows(args.log, args.hours)
        summaries = [
            summarize_series(svc, grouped[svc])
            for svc in SERVICES
            if svc in grouped and grouped[svc]
        ]
        print(json.dumps({"version": VERSION, "hours": args.hours, "services": summaries}, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
