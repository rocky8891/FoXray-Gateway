"""Offline unit tests for warp_memory_watch_v0.9.321.py."""
import importlib.util
from pathlib import Path
import unittest

SCRIPT = Path(__file__).resolve().parent.parent / "warp_memory_watch_v0.9.321.py"
SPEC = importlib.util.spec_from_file_location("warp_memory_watch_v0_9_321", SCRIPT)
MOD = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MOD)


class WarpMemoryWatchV321Tests(unittest.TestCase):
    def test_parsers(self):
        rss, pss, anon, thp = MOD.parse_smaps_rollup(
            "Rss: 109452 kB\nPss: 106292 kB\nPss_Anon: 59564 kB\nAnonHugePages: 0 kB\n"
        )
        self.assertEqual((rss, pss, anon, thp), (109452 * 1024, 106292 * 1024, 59564 * 1024, 0))
        hwm, thp_en = MOD.parse_status_hwm_and_thp("VmHWM:\t  112840 kB\nTHP_enabled:\t0\n")
        self.assertEqual((hwm, thp_en), (112840 * 1024, 0))
        maps = (
            "7f1e48000000-7f1e48300000 rw-p 00000000 00:00 0\n"
            "7f1e4c000000-7f1e4c010000 rw-p 00000000 00:00 0\n"
            "7f1e50000000-7f1e50400000 rw-p 00000000 00:00 0 /lib64/libc.so.6\n"
        )
        self.assertEqual(MOD.count_64m_arenas(maps), 1)

    def test_summarize_generation_isolation_and_thresholds(self):
        mib = 1024 * 1024
        now_t = 1_800_000_000.0
        rows = [
            {"t": now_t - 90 * 3600, "pid": 1, "started_us": 10, "pss_bytes": 450 * mib, "hwm_bytes": 500 * mib, "cgroup_bytes": 460 * mib, "cgroup_peak_bytes": 520 * mib, "thp_bytes": 0, "udp_sockets": 6, "arena_64m_count": 6},
            {"t": now_t - 80 * 3600, "pid": 2, "started_us": 20, "pss_bytes": 105 * mib, "hwm_bytes": 110 * mib, "cgroup_bytes": 115 * mib, "cgroup_peak_bytes": 120 * mib, "thp_bytes": 0, "udp_sockets": 2, "arena_64m_count": 1},
            {"t": now_t - 24 * 3600, "pid": 2, "started_us": 20, "pss_bytes": 215 * mib, "hwm_bytes": 230 * mib, "cgroup_bytes": 225 * mib, "cgroup_peak_bytes": 240 * mib, "thp_bytes": 0, "udp_sockets": 2, "arena_64m_count": 2},
            {"t": now_t, "pid": 2, "started_us": 20, "pss_bytes": 265 * mib, "hwm_bytes": 300 * mib, "cgroup_bytes": 275 * mib, "cgroup_peak_bytes": 310 * mib, "thp_bytes": 0, "udp_sockets": 2, "arena_64m_count": 2},
        ]
        summary = MOD.summarize_series("warp-svc", rows)
        self.assertEqual(summary["pid"], 2)
        self.assertEqual(summary["samples"], 3)
        self.assertEqual(summary["status"], "elevated")
        self.assertAlmostEqual(summary["slope_mib_per_day"], 48.0, places=1)
        self.assertAlmostEqual(summary["delta_24h_mib"], 50.0, places=1)

        high = MOD.summarize_series(
            "warp-svc",
            [{"t": now_t, "pid": 3, "started_us": 30, "pss_bytes": 520 * mib, "hwm_bytes": 560 * mib, "cgroup_bytes": 540 * mib, "cgroup_peak_bytes": 600 * mib, "thp_bytes": 0, "udp_sockets": 2, "arena_64m_count": 2}],
        )
        self.assertEqual(high["status"], "high")


if __name__ == "__main__":
    unittest.main()
