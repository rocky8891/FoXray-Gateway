"""Offline unit tests for warp_memory_v1.0.0.py (no host systemd or network touched)."""
import importlib.util
from pathlib import Path
import tempfile
import unittest
from unittest import mock

SCRIPT = Path(__file__).resolve().parent.parent / "warp_memory_v1.0.0.py"
SPEC = importlib.util.spec_from_file_location("warp_memory_v0_9_321", SCRIPT)
MOD = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(MOD)


class WarpMemoryTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        root = Path(self.tmp.name)
        self.drop = root / "95-foxray-memory.conf"
        self.prev = root / "warp-memory-v1.0.0-prev.conf"
        self.patchers = [
            mock.patch.object(MOD, "DROP", self.drop),
            mock.patch.object(MOD, "PREV_BACKUP", self.prev),
        ]
        for p in self.patchers:
            p.start()

    def tearDown(self):
        for p in reversed(self.patchers):
            p.stop()
        self.tmp.cleanup()

    def test_managed_recognizes_legacy_v291_to_v320_and_v321(self):
        for template in (MOD.CONTENT_GLIBC, MOD.CONTENT_JEMALLOC):
            previous = template.replace("FoXray v1.0.0", "FoXray v0.9.327", 1)
            self.assertIn(previous, MOD.MANAGED)
            self.assertNotIn(previous + "# edited", MOD.MANAGED)
        self.assertEqual(len(MOD.LEGACY_MANAGED), 30)
        self.assertIn("# Managed by FoXray v0.9.291\n", MOD.LEGACY_MANAGED[0])
        self.assertIn("# Managed by FoXray v0.9.320\n", MOD.LEGACY_MANAGED[-1])
        self.assertIn("Environment=MALLOC_ARENA_MAX=2\n", MOD.CONTENT)
        self.assertIn(MOD.CONTENT, MOD.MANAGED)
        self.assertNotIn(MOD.CONTENT, MOD.LEGACY_MANAGED)

    def test_apply_upgrades_legacy_dropin_and_rollback_restores_legacy(self):
        legacy_291 = MOD.LEGACY_MANAGED[0]
        self.drop.write_text(legacy_291, encoding="utf-8", newline="\n")

        pids = iter(["100", "200", "200"])
        with (
            mock.patch.object(MOD, "check", return_value="100"),
            mock.patch.object(MOD, "healthy", return_value=True),
            mock.patch.object(MOD, "has_thp_disabled", return_value=True),
            mock.patch.object(MOD, "has_arena_env", return_value=True),
            mock.patch.object(MOD, "isolation_ok", return_value=True),
            mock.patch.object(MOD, "pss_kib", return_value=112 * 1024),
            mock.patch.object(MOD, "state", side_effect=lambda: {"MainPID": next(pids)}),
            mock.patch.object(MOD, "run", return_value="") as m_run,
            mock.patch.object(MOD.subprocess, "run"),
            mock.patch.object(MOD.time, "sleep"),
        ):
            MOD.apply()

        self.assertEqual(self.drop.read_text(encoding="utf-8"), MOD.CONTENT)
        self.assertTrue(self.prev.exists())
        self.assertEqual(self.prev.read_text(encoding="utf-8"), legacy_291)
        # Verify rollback restores v0.9.291 instead of deleting THP protection
        with mock.patch.object(MOD, "run", return_value="") as m_rev:
            MOD.revert()
        self.assertTrue(self.drop.exists())
        self.assertEqual(self.drop.read_text(encoding="utf-8"), legacy_291)
        self.assertFalse(self.prev.exists())
        self.assertTrue(any("restart" in c.args for c in m_rev.call_args_list))
        self.assertTrue(any("systemd-run" in c.args for c in m_run.call_args_list))

    def test_fresh_install_and_rollback_removes_dropin(self):
        pids = iter(["100", "201", "201"])
        with (
            mock.patch.object(MOD, "check", return_value="100"),
            mock.patch.object(MOD, "healthy", return_value=True),
            mock.patch.object(MOD, "has_thp_disabled", return_value=True),
            mock.patch.object(MOD, "has_arena_env", return_value=True),
            mock.patch.object(MOD, "isolation_ok", return_value=True),
            mock.patch.object(MOD, "pss_kib", return_value=110 * 1024),
            mock.patch.object(MOD, "state", side_effect=lambda: {"MainPID": next(pids)}),
            mock.patch.object(MOD, "run", return_value=""),
            mock.patch.object(MOD.subprocess, "run"),
            mock.patch.object(MOD.time, "sleep"),
        ):
            MOD.apply()

        self.assertEqual(self.drop.read_text(encoding="utf-8"), MOD.CONTENT)
        self.assertFalse(self.prev.exists())
        with mock.patch.object(MOD, "run", return_value=""):
            MOD.revert()
        self.assertFalse(self.drop.exists())

    def test_apply_rolls_back_automatically_on_health_failure(self):
        legacy_291 = MOD.LEGACY_MANAGED[0]
        self.drop.write_text(legacy_291, encoding="utf-8", newline="\n")
        # Healthy before restart, unhealthy after restart
        health_seq = iter([True, False, False])
        t = [0.0]

        def fake_mono():
            t[0] += 40.0
            return t[0]

        with (
            mock.patch.object(MOD, "check", return_value="100"),
            mock.patch.object(MOD, "healthy", side_effect=lambda: next(health_seq, False)),
            mock.patch.object(MOD, "has_thp_disabled", return_value=True),
            mock.patch.object(MOD, "has_arena_env", return_value=True),
            mock.patch.object(MOD, "isolation_ok", return_value=True),
            mock.patch.object(MOD, "state", return_value={"MainPID": "205"}),
            mock.patch.object(MOD, "run", return_value=""),
            mock.patch.object(MOD.subprocess, "run"),
            mock.patch.object(MOD.time, "sleep"),
            mock.patch.object(MOD.time, "monotonic", side_effect=fake_mono),
        ):
            with self.assertRaisesRegex(RuntimeError, "WARP health check failed"):
                MOD.apply()
        self.assertEqual(self.drop.read_text(encoding="utf-8"), legacy_291)
        self.assertFalse(self.prev.exists())

    def test_revert_refuses_tampered_dropin(self):
        self.drop.write_text("# modified manually\n", encoding="utf-8")
        with self.assertRaisesRegex(RuntimeError, "Refusing to overwrite"):
            MOD.revert()

    def test_reclaim_memory_respects_threshold_and_verifies_drop(self):
        self.drop.write_text(MOD.CONTENT, encoding="utf-8", newline="\n")
        # Below threshold -> no restart
        with (
            mock.patch.object(MOD, "acquire_lock"),
            mock.patch.object(MOD, "check", return_value="100"),
            mock.patch.object(MOD, "healthy", return_value=True),
            mock.patch.object(MOD, "pss_kib", side_effect=[400 * 1024, 410 * 1024]),
            mock.patch.object(MOD, "run") as m_run,
            mock.patch.object(MOD.time, "sleep"),
        ):
            MOD.reclaim_memory("100", 512)
            m_run.assert_not_called()

        # Above threshold -> restarts and confirms lower PSS
        check_seq = iter(["100", "100", "300"])
        pss_seq = iter([520 * 1024, 525 * 1024, 115 * 1024])
        with (
            mock.patch.object(MOD, "acquire_lock"),
            mock.patch.object(MOD, "check", side_effect=lambda: next(check_seq)),
            mock.patch.object(MOD, "healthy", return_value=True),
            mock.patch.object(MOD, "pss_kib", side_effect=lambda _: next(pss_seq)),
            mock.patch.object(MOD, "has_thp_disabled", return_value=True),
            mock.patch.object(MOD, "has_arena_env", return_value=True),
            mock.patch.object(MOD, "state", return_value={"MainPID": "300"}),
            mock.patch.object(MOD, "run", return_value="") as m_run,
            mock.patch.object(MOD.time, "sleep"),
        ):
            MOD.reclaim_memory("100", 512)
            m_run.assert_called_with("systemctl", "restart", MOD.UNIT, timeout=65)

    def test_reclaim_memory_rejects_too_low_threshold(self):
        with self.assertRaisesRegex(RuntimeError, "at least 128 MiB"):
            MOD.reclaim_memory("100", 64)

    def test_apply_jemalloc_from_glibc_and_rollback_restores_glibc(self):
        self.drop.write_text(MOD.CONTENT_GLIBC, encoding="utf-8", newline="\n")
        fake_lib = Path(self.tmp.name) / "libjemalloc.so.2"
        fake_lib.write_bytes(b"ELF")
        pids = iter(["100", "210", "210"])
        with (
            mock.patch.object(MOD, "JEMALLOC_LIB", fake_lib),
            mock.patch.object(MOD, "check", return_value="100"),
            mock.patch.object(MOD, "healthy", return_value=True),
            mock.patch.object(MOD, "has_thp_disabled", return_value=True),
            mock.patch.object(MOD, "has_jemalloc_loaded", return_value=True),
            mock.patch.object(MOD, "isolation_ok", return_value=True),
            mock.patch.object(MOD, "pss_kib", return_value=95 * 1024),
            mock.patch.object(MOD, "state", side_effect=lambda: {"MainPID": next(pids)}),
            mock.patch.object(MOD, "run", return_value=""),
            mock.patch.object(MOD.subprocess, "run"),
            mock.patch.object(MOD.time, "sleep"),
        ):
            MOD.apply("jemalloc")

        self.assertEqual(self.drop.read_text(encoding="utf-8"), MOD.CONTENT_JEMALLOC)
        self.assertEqual(self.prev.read_text(encoding="utf-8"), MOD.CONTENT_GLIBC)
        with mock.patch.object(MOD, "run", return_value=""):
            MOD.revert()
        self.assertEqual(self.drop.read_text(encoding="utf-8"), MOD.CONTENT_GLIBC)
        self.assertFalse(self.prev.exists())

    def test_apply_jemalloc_fails_if_library_missing(self):
        missing = Path(self.tmp.name) / "missing-jemalloc.so"
        with mock.patch.object(MOD, "JEMALLOC_LIB", missing):
            with self.assertRaisesRegex(RuntimeError, "jemalloc library not installed"):
                MOD.apply("jemalloc")


if __name__ == "__main__":
    unittest.main()
