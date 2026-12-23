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

spec = importlib.util.spec_from_file_location("upgrade_current", Path(__file__).parents[1] / "upgrade_v0.9.309.py")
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
    def test_worker_owns_both_transports(self):
        status = json.dumps({"version":m.VERSION, "pid":912, "ports":[1053,1057]})
        sockets = "\n".join("LISTEN 0 200 127.0.0.1:%s 0.0.0.0:* users:((pid=912,fd=3))" % p for p in [1053,1057])
        with patch.object(m,"command",side_effect=[status,"912",sockets,sockets]):
            self.assertEqual(m.check_dns_worker(Path("."),{"new_binary":"fixture"})["pid"],912)
        for bad in [sockets.replace("pid=912","pid=312"),sockets.splitlines()[0],sockets+"\n"+sockets]:
            with patch.object(m,"command",side_effect=[status,"912",sockets,bad]), self.assertRaises(RuntimeError):
                m.check_dns_worker(Path("."),{"new_binary":"fixture"})

    @unittest.skipIf(os.name == "nt", "Linux permissions")
    def test_worker_rollback_restores_embedded_and_settings(self):
        with tempfile.TemporaryDirectory() as directory:
            base=Path(directory)
            private=base/"private"
            private.mkdir()
            (private/"dns-worker.enabled").write_text("1")
            (private/"dns-policy-v1.json").write_text("{}")
            path=base/"monitoring-items.json"
            record={"new_binary":"fixture","dns_transition":True}
            m.save_monitor_settings(base,record,private/"upgrade.json")
            path.write_text('{"host":{}}')
            with patch.object(m,"command") as commands:
                m.restore_dns_worker(base,record)
                commands.assert_any_call("systemctl","disable","--now","foxray-dns.service")
                commands.assert_any_call("fixture","--base",str(base),"--dns-worker-unit","remove")
            self.assertFalse(path.exists())
            self.assertFalse((private/"dns-policy-v1.json").exists())
            path.write_text('{"xray":{"connections":false}}')
            m.save_monitor_settings(base,record,private/"upgrade.json")
            path.write_text('{}')
            m.restore_monitor_settings(base,record)
            self.assertFalse(json.loads(path.read_text())["xray"]["connections"])
            self.assertEqual(path.stat().st_mode & 0o777,0o600)

    def test_failed_checkpoint_rollback_always_restarts_old_manager(self):
        with patch.object(m, "capture", side_effect=RuntimeError("checkpoint unavailable")), patch.object(m, "command") as commands, patch.object(m, "verify_business") as verify:
            with self.assertRaisesRegex(RuntimeError, "checkpoint unavailable"):
                m.recover_capture(Path("."), {})
            commands.assert_called_once_with("systemctl", "restart", "foxray.service")
            verify.assert_not_called()
    def test_settling_requires_consecutive_dns_and_baseline_success(self):
        with patch.object(m.time, "monotonic", side_effect=range(20)), patch.object(m.time, "sleep"), patch.object(m.dns, "validate_dns", side_effect=[RuntimeError("starting"), [], [], [], [], []]) as checks, patch.object(m.dns, "protected_snapshot", side_effect=[{"routes":"changing"},{"routes":"stable"},{"routes":"changing"},{"routes":"stable"},{"routes":"stable"}]):
            m.wait_for_settled_baseline(Path("."), {"baseline":{"routes":"stable"}}, timeout=15)
            self.assertEqual(checks.call_count, 6)
    def test_settling_fails_without_weakening_baseline(self):
        with patch.object(m.time, "monotonic", side_effect=range(20)), patch.object(m.time, "sleep"), patch.object(m.dns, "validate_dns", return_value=[]), patch.object(m.dns, "protected_snapshot", return_value={"routes":"changed"}):
            with self.assertRaisesRegex(RuntimeError, "did not settle"):
                m.wait_for_settled_baseline(Path("."), {"baseline":{"routes":"original"}}, timeout=5)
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
    def scenario(self, fail, migrate=False, telemetry=False):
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
            engine_path = base / "engine.json"
            engine_before = {"routing":{"rules":[{"type":"field","port":"443","outboundTag":"direct","webhook":{"url":str(base / "run/routing.sock")+":/routing"}}]},"outbounds":[{"tag":"direct","protocol":"freedom"}]}
            if telemetry:
                engine_path.write_text(json.dumps(engine_before))
                (base / "xray").write_bytes(b"fixture")
            baseline = {"configuration": "same", "core_pid": 123}
            def run(*args):
                if "--prepare-routing-telemetry" in args:
                    candidate=json.loads(engine_path.read_text())
                    candidate["routing"]["rules"][0]["webhook"]={"url":str(base / "run/routing.sock")+":/routing/"+"1"*16+"/"+"2"*16,"deduplication":0}
                    Path(args[-1]).write_text(json.dumps(candidate))
                return "active" if "is-active" in args else ""
            dns_calls = [0]
            def validate(*args):
                dns_calls[0] += 1
                if telemetry and fail and dns_calls[0] == 2: raise RuntimeError("DNS validation failed after core activation")
                return []
            def snapshot(*args, **kwargs):
                if telemetry: return {"files":{str(engine_path):m.digest(engine_path.read_bytes())},"services":{"foxray-engine":"MainPID=123\nActiveState=active\nUnitFileState=enabled"}}
                return {"files":{str(config_path):m.digest(config_path.read_bytes())},"core_pid":123} if migrate else baseline
            with patch("sys.argv", args), patch.object(m, "get_json", return_value={"version":"0.9.0"}), patch.object(m, "check_dns_worker",return_value={"pid":123}), \
                 patch.object(m.dns, "protected_snapshot", side_effect=snapshot), patch.object(m.dns, "validate_dns", side_effect=validate), patch.object(m, "command", side_effect=run), patch.object(m.subprocess,"run",return_value=type("Result",(),{"returncode":0})()), \
                 patch.object(m, "healthy", side_effect=[True,True,True] if telemetry and fail else [True,False,True] if fail else [True,True,True]), patch.object(m, "wait_for_settled_baseline", side_effect=RuntimeError("baseline unstable") if telemetry and fail else None), \
                 patch.object(m.os, "geteuid", return_value=0), contextlib.redirect_stdout(io.StringIO()):
                if fail:
                    with self.assertRaises(RuntimeError): m.main()
                    self.assertEqual((base / "foxray").resolve(), binary)
                    self.assertEqual((base / "web").resolve(), old / "web")
                    self.assertEqual(json.loads(config_path.read_text()), original)
                    if telemetry: self.assertEqual(json.loads(engine_path.read_text()),engine_before)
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
    def test_telemetry_migration(self): self.scenario(False, telemetry=True)
    def test_core_rollback_after_dns_failure(self): self.scenario(True, telemetry=True)
    def test_success_switch(self): self.scenario(False)
    def test_health_failure_rolls_back(self): self.scenario(True)
    def test_warp_migration_preserves_original(self): self.scenario(False, True)
    def test_warp_migration_rolls_back(self): self.scenario(True, True)

class ProcessMemoryTests(unittest.TestCase):
    def test_only_owned_drop_rolled_back(self):
        with tempfile.TemporaryDirectory() as tmp:
            target = Path(tmp) / "drop.conf"
            with patch.object(m,"ENGINE_DROP",target),patch.object(m,"command") as command:
                record={"engine_memory":{"previous_pid":"777"}}
                target.write_text("operator change")
                with self.assertRaises(RuntimeError):
                    m.restore_engine_memory(record)
                self.assertEqual(target.read_text(),"operator change")
                command.assert_not_called()
                target.write_text(m.ENGINE_START)
                m.restore_engine_memory(record)
                self.assertFalse(target.exists())
                command.assert_called_with("systemctl","restart",m.ENGINE_UNIT)

    def test_engine_generation_and_recovery_record(self):
        with tempfile.TemporaryDirectory() as tmp:
            base=Path(tmp)
            target=base/"drop.conf"
            record={}
            with patch.object(m,"ENGINE_DROP",target),patch.object(m,"command"),patch.object(m,"memory_preflight",return_value="123"),patch.object(m,"verify_engine_memory",return_value="456"):
                m.activate_engine_memory(base,record,base/"record.json","123")
                self.assertEqual(json.loads((base/"record.json").read_text())["engine_memory"]["previous_pid"],"123")
                self.assertEqual(record["engine_memory"]["pid"],"456")
                self.assertEqual(target.read_text(),m.ENGINE_START)
                self.assertIn(m.ENGINE_ARGS.split()[0],target.read_text())
                m.restore_engine_memory(record)
                self.assertFalse(target.exists())

    def test_warp_only_same_persistent_sockets(self):
        spec=importlib.util.spec_from_file_location("warp_mem",Path(__file__).parents[1]/"warp_memory_v0.9.309.py")
        warp=importlib.util.module_from_spec(spec)
        spec.loader.exec_module(warp)
        self.assertFalse(warp.retained([(300,set(range(i,i+300))) for i in (0,100,200)]))
        self.assertFalse(warp.retained([(500,set(range(300)))]*3))
        self.assertFalse(warp.retained([(3,set(range(3)))]*3))
        self.assertTrue(warp.retained([(353,set(range(352)))]*3))

if __name__ == "__main__": unittest.main()
