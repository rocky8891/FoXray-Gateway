import hashlib
import importlib.util
import io
import json
import contextlib
import os
import tempfile
from unittest.mock import patch
from pathlib import Path
import unittest
import zipfile

spec = importlib.util.spec_from_file_location("upgrade_current", Path(__file__).parents[1] / "upgrade_v0.9.240.py")
m = importlib.util.module_from_spec(spec)
spec.loader.exec_module(m)

def archive(extra=None, version=None):
    files = {"foxray_v" + (version or m.VERSION): b"\x7fELFfixture", "web/index.html": b"<html>test</html>",
             "rules/gfwlist_domains.json": b'{"direct":[],"proxy":["example.test"]}'}
    files.update(extra or {})
    manifest = {k: hashlib.sha256(v).hexdigest() for k, v in files.items()}
    stream = io.BytesIO()
    with zipfile.ZipFile(stream, "w") as z:
        for name, value in files.items(): z.writestr(name, value)
        z.writestr("MANIFEST_SHA256.json", json.dumps(manifest))
    raw = stream.getvalue()
    return raw, hashlib.sha256(raw).hexdigest()

class UpgradeArchiveTest(unittest.TestCase):
    def test_public_rules_are_seeded_without_overwriting_existing_data(self):
        with tempfile.TemporaryDirectory() as directory:
            base = Path(directory)
            files = {"rules/gfwlist_domains.json": b'{"direct":[],"proxy":["example.test"]}'}
            m.ensure_public_rules(base, files)
            target = base / "rules/gfwlist_domains.json"
            self.assertEqual(target.read_bytes(), files["rules/gfwlist_domains.json"])
            target.write_bytes(b"existing dataset")
            m.ensure_public_rules(base, files)
            self.assertEqual(target.read_bytes(), b"existing dataset")
    def test_valid_package(self):
        raw, sha = archive()
        self.assertIn("web/index.html", m.verify_archive(raw, sha))
    def test_wrong_digest(self):
        raw, _ = archive()
        with self.assertRaises(ValueError): m.verify_archive(raw, "0" * 64)
    def test_routing_rollback_preserves_other_configuration(self):
        with tempfile.TemporaryDirectory() as directory:
            base = Path(directory)
            config = {"rule_sets":[{"id":"new"}], "active_rule_set":"new", "route_profile":"gfwlist", "capture_lan":True}
            (base / "config.json").write_text(json.dumps(config))
            before = {"rule_sets":[{"id":"old", "rules":[{"targets":["example.test"]}]}], "active_rule_set":"old", "route_profile":"bypass_cn"}
            m.restore_routing(base, {"routing_before":before})
            actual = json.loads((base / "config.json").read_text())
            self.assertEqual({key:actual[key] for key in before}, before)
            self.assertTrue(actual["capture_lan"])
    def test_traversal(self):
        raw, sha = archive({"../escape": b"bad"})
        with self.assertRaises(ValueError): m.verify_archive(raw, sha)
    def test_missing_manifest_entry(self):
        raw, _ = archive()
        stream = io.BytesIO()
        with zipfile.ZipFile(io.BytesIO(raw)) as src, zipfile.ZipFile(stream,"w") as dst:
            for name in src.namelist(): dst.writestr(name, b"{}" if name == "MANIFEST_SHA256.json" else src.read(name))
        raw = stream.getvalue()
        with self.assertRaises(ValueError): m.verify_archive(raw,hashlib.sha256(raw).hexdigest())

@unittest.skipIf(os.name == "nt", "Linux symlink deployment test")
class UpgradeSwitchTest(unittest.TestCase):
    def scenario(self, fail, migrate=False):
        from pathlib import Path
        with tempfile.TemporaryDirectory() as directory:
            base = Path(directory)
            old = base / "releases/old"
            (old / "web").mkdir(parents=True)
            binary = old / "foxray_previous"
            binary.write_bytes(b"old")
            (base / "foxray").symlink_to(binary)
            (base / "web").symlink_to(old / "web")
            raw, sha = archive()
            package = base / "package.zip"
            package.write_bytes(raw)
            args = ["upgrade", "--base", str(base), "--archive", str(package), "--sha256", sha, "--apply"]
            original = {"enabled":False,"rule_sets":[{"id":"current","rules":[]}],"active_rule_set":"current","route_profile":"bypass_cn","capture_lan":True}
            config_path = base / "config.json"
            config_path.write_text(json.dumps(original))
            if migrate: args.append("--warp-gfw-default")
            baseline = {"configuration": "same", "core_pid": 123}
            def snapshot(*args, **kwargs):
                return {"files":{str(config_path):m.digest(config_path.read_bytes())},"core_pid":123} if migrate else baseline
            with patch("sys.argv", args), patch.object(m, "get_json", return_value={"version":"0.9.0"}), \
                 patch.object(m.dns, "protected_snapshot", side_effect=snapshot), patch.object(m.dns, "validate_dns", return_value=[]), patch.object(m, "command", return_value=""), \
                 patch.object(m, "healthy", side_effect=[False,True] if fail else [True]), \
                 patch.object(m.os, "geteuid", return_value=0), contextlib.redirect_stdout(io.StringIO()):
                if fail:
                    with self.assertRaises(RuntimeError): m.main()
                    self.assertEqual((base / "foxray").resolve(), binary)
                    self.assertEqual((base / "web").resolve(), old / "web")
                    self.assertEqual(json.loads(config_path.read_text()), original)
                else:
                    m.main()
                    self.assertEqual((base / "foxray").resolve().name, "foxray_v" + m.VERSION)
                    self.assertTrue(list((base / "private").glob("migration*.json")))
                    if migrate:
                        current = json.loads(config_path.read_text())
                        self.assertEqual(current["rule_sets"][0], original["rule_sets"][0])
                        self.assertEqual(current["active_rule_set"], "warp_gfw_v240")
                        self.assertEqual(current["rule_sets"][-1]["default_action"], "direct")
                        self.assertTrue(current["capture_lan"])
    def test_success_switch(self): self.scenario(False)
    def test_health_failure_rolls_back(self): self.scenario(True)
    def test_warp_migration_preserves_original(self): self.scenario(False, True)
    def test_warp_migration_rolls_back(self): self.scenario(True, True)

if __name__ == "__main__": unittest.main()
