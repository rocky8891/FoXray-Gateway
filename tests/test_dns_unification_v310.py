import contextlib
import importlib.util
import io
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

ROOT = Path(__file__).parents[1]
spec = importlib.util.spec_from_file_location("upgrade_current_dns", ROOT / "upgrade_v0.9.310.py")
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)
d = m.dns


class DNSMigrationTest(unittest.TestCase):
    def test_recreated_tun_preserves_attributes_not_enumeration_order(self):
        tun = dict(ifname="vpm-tun", flags=["UP"], mtu=1280, operstate="UNKNOWN", address=None)
        lan = dict(ifname="ens16", flags=["UP"], mtu=1500, operstate="UP", address="00:00:00:00:00:01")
        before = d.interface_digest([tun,lan])
        self.assertEqual(before, d.interface_digest([lan,tun]))
        for change in [dict(flags=[]),dict(mtu=1400),dict(address="00:00:00:00:00:02"),dict(operstate="DOWN"),dict(ifname="other")]:
            self.assertNotEqual(before, d.interface_digest([lan,dict(tun,**change)]))
        self.assertNotEqual(before, d.interface_digest([lan]))
        self.assertNotEqual(before, d.interface_digest([lan,tun,tun]))

    def test_retirement_and_exact_restore(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            old, china, managed, exception = [root / x for x in ("90.conf", "91.conf", "80.conf", "92.conf")]
            original = b"port=53\ncache-size=10000\nlisten-address=127.0.0.1,192.0.2.1\nserver=1.1.1.1\n"
            old.write_bytes(original)
            china.write_bytes(b"server=/legacy.example/223.5.5.5\n")
            exception.write_bytes(b"rebind-domain-ok=/zstack.io/\n")
            paths = (str(old), str(china), str(managed))
            with patch.object(d, "LEGACY", paths[:2]), patch.object(d, "MANAGED", paths[2]), patch.object(d, "BACKUP_PATHS", paths), patch.object(d, "UNITS", ()), patch.object(d, "run", return_value="enabled"), patch.object(d, "Path", side_effect=lambda p: root / "updater" if p == "/usr/local/sbin/dns-split-update" else Path(p)):
                backup = d.backup_legacy(root / "backup")
                d.apply_legacy(backup)
                self.assertFalse(china.exists())
                self.assertNotIn("server=", old.read_text())
                self.assertIn("cache-size=10000", old.read_text())
                self.assertEqual(managed.read_text(), d.MANAGED_CONTENT)
                self.assertEqual(exception.read_bytes(), b"rebind-domain-ok=/zstack.io/\n")
                d.restore_legacy(backup)
                self.assertEqual(old.read_bytes(), original)
                self.assertTrue(china.exists())
                self.assertFalse(managed.exists())

    def test_changed_configuration_is_rejected(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            old = root / "90.conf"
            old.write_bytes(b"server=1.1.1.1\n")
            with patch.object(d, "BACKUP_PATHS", (str(old),)), patch.object(d, "run", return_value="disabled"):
                backup = d.backup_legacy(root / "backup")
                old.write_bytes(b"server=8.8.8.8\n")
                with self.assertRaisesRegex(RuntimeError, "changed after backup"):
                    d.apply_legacy(backup)

    def scenario(self, fail, foreign_unit=False):
        from test_upgrade import archive
        with tempfile.TemporaryDirectory() as tmp:
            base = Path(tmp)
            (base / "config.json").write_text("{}")
            old = base / "releases/old"
            (old / "web").mkdir(parents=True)
            binary = old / "foxray_previous"
            binary.write_bytes(b"old")
            try:
                (base / "foxray").symlink_to(binary)
                (base / "web").symlink_to(old / "web", target_is_directory=True)
            except OSError:
                self.skipTest("symlink privilege unavailable")
            raw, sha = archive(version=m.VERSION)
            package = base / "package.zip"
            package.write_bytes(raw)
            args = ["upgrade", "--base", str(base), "--archive", str(package), "--sha256", sha, "--apply", "--retire-legacy-dns"]
            checks = [[], [], [], RuntimeError("injected DNS failure"), []] if fail else [[], [], [], [], []]
            with patch("sys.argv", args), patch.object(m.platform, "system", return_value="Linux"), patch.object(m.platform, "machine", return_value="x86_64"), patch.object(m.os, "geteuid", return_value=0, create=True), patch.object(m, "get_json", return_value={"version":"0.9.231"}), patch.object(m, "command", return_value=""), patch.object(m, "check_dns_worker", return_value={"pid": 123}), patch.object(m, "healthy", return_value=True), patch.object(m, "wait_for_settled_baseline"), patch.object(m.subprocess, "run", return_value=type("Result",(),{"returncode":0})()), patch.object(d, "protected_snapshot", return_value={"files":"same"}), patch.object(d, "validate_dns", side_effect=checks), patch.object(d, "backup_legacy", return_value={"files":[],"units":{}}), patch.object(d, "apply_legacy") as apply, patch.object(d, "restore_legacy") as restore, contextlib.redirect_stdout(io.StringIO()):
                if foreign_unit:
                    def check_only(*args):
                        if args[-2:] == ("--dns-worker-unit", "check"):
                            raise RuntimeError("foreign DNS override")
                        self.fail("unexpected operation before checking DNS ownership: " + str(args[0]))
                    m.command.side_effect = check_only
                    with self.assertRaisesRegex(RuntimeError, "foreign DNS override"):
                        m.main()
                    self.assertEqual((base / "foxray").resolve(), binary)
                    apply.assert_not_called()
                    restore.assert_not_called()
                    return
                if fail:
                    with self.assertRaisesRegex(RuntimeError, "injected DNS failure"):
                        m.main()
                    self.assertEqual((base / "foxray").resolve(), binary)
                    restore.assert_called_once()
                else:
                    m.main()
                    self.assertEqual((base / "foxray").resolve().name, "foxray_v0.9.310")
                    restore.assert_not_called()
                apply.assert_called_once()

    @unittest.skipIf(os.name == "nt", "atomic directory symlink replacement requires Linux")
    def test_success(self):
        self.scenario(False)

    @unittest.skipIf(os.name == "nt", "atomic directory symlink replacement requires Linux")
    def test_dns_failure_restores_program_and_dns(self):
        self.scenario(True)

    @unittest.skipIf(os.name == "nt", "Linux migration preflight")
    def test_unmanaged_dns_conflict_precedes_manager_stop(self):
        self.scenario(False, foreign_unit=True)


if __name__ == "__main__":
    unittest.main()
