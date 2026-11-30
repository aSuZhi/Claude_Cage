"""Provider preflight regression tests with no external CLI or network access."""
import json
import os
from pathlib import Path
import runpy
import sys
import tempfile
import unittest
from unittest.mock import patch

SOURCE = Path(__file__).with_name("mobile_cli_identity.py")


class ProviderTransportTests(unittest.TestCase):
    def test_refused_before_auth_ccs_or_single_turn_exec(self):
        sid = "00000000-0000-4000-8000-000000000000"
        for target in ["http://provider.invalid", "http://127.0.0.1:80", "https://u@h.invalid",
                       "https://h.invalid:65536", "https://h.invalid/#f", "tls-off"]:
            for source in ["environment", "settings", "ccs"]:
                with self.subTest(target=target, source=source), tempfile.TemporaryDirectory() as d:
                    cfg = Path(d)
                    env = {"CLAUDE_CONFIG_DIR": d, "CCS_HOME": d}
                    fields = {"ANTHROPIC_API_KEY": "fixture-secret", "ANTHROPIC_BASE_URL": target}
                    if target == "tls-off": fields = {"NODE_TLS_REJECT_UNAUTHORIZED": "0"}
                    prefix = ["claude"]
                    if source == "environment": env.update(fields)
                    else:
                        settings = cfg / ("settings.json" if source == "settings" else "profile.json")
                        settings.write_text(json.dumps({"env": fields}))
                        if source == "ccs":
                            prefix = ["ccs", "test"]
                            (cfg / ".ccs").mkdir()
                            (cfg / ".ccs/config.json").write_text(json.dumps({"profiles": {"test": str(settings)}}))
                    ns = runpy.run_path(str(SOURCE))
                    with patch.dict(os.environ, env, clear=True), patch.object(sys, "argv", ["id", *prefix, "--setting-sources", "user", "--session-id", sid]), patch.dict(ns["resolve"].__globals__, cli_runtime=lambda:{"trusted_cli":lambda _:"fixture", "default_provider_data":dict}), patch("subprocess.run") as auth, patch("os.execvpe") as fallback, patch("os.execve") as launch:
                        with self.assertRaises(ns["TransportDenied"]): ns["main"]()
                        self.assertEqual((auth.call_count, fallback.call_count, launch.call_count), (0, 0, 0))

    def test_child_environment_always_disables_updates(self):
        runtime = runpy.run_path(str(SOURCE.parent.parent / "cage/client_runtime.py"))
        self.assertEqual(runtime["environment"]({"DISABLE_AUTOUPDATER": "0"})["DISABLE_AUTOUPDATER"], "1")
        # The channel's agent enumeration uses the same policy even when called directly.
        from unittest.mock import Mock
        linux_channel = runpy.run_path(str(SOURCE.with_name("permission_hardening_test.py")))["linux_channel"]
        with tempfile.TemporaryDirectory() as d:
            ns = linux_channel(Path(d))
            runner = Mock()
            runner.run.return_value.returncode = 0
            runner.run.return_value.stdout = "[]"
            ns.update(subprocess=runner)
            ns["os"].environ["DISABLE_AUTOUPDATER"] = "0"
            ns["running_sessions"](d)
            self.assertEqual(runner.run.call_args.kwargs["env"]["DISABLE_AUTOUPDATER"], "1")
            self.assertEqual(runner.run.call_args.args[0][1:3], ["--setting-sources", ""])

    def test_static_ccs_uses_snapshot_without_running_dispatcher(self):
        ns = runpy.run_path(str(SOURCE))
        with tempfile.TemporaryDirectory() as d, tempfile.NamedTemporaryFile() as snapshot:
            cfg = Path(d)
            (cfg / ".ccs").mkdir()
            profile = cfg / "static.json"
            profile.write_text(json.dumps({"env": {"ANTHROPIC_BASE_URL": "https://gateway.invalid", "ANTHROPIC_API_KEY": "fixture"}}))
            (cfg / ".ccs/config.json").write_text(json.dumps({"profiles": {"approved": str(profile)}}))
            info = {"loggedIn": True, "apiProvider": "firstParty", "configDirectory": str(cfg), "authMethod": "api_key", "apiKeySource": "ANTHROPIC_API_KEY"}
            with patch.dict(os.environ, {"CCS_HOME": d, "CLAUDE_CONFIG_DIR": d}, clear=True), patch.dict(ns["resolve"].__globals__, managed_settings=lambda: []), patch.dict(ns["resolve"].__globals__, cli_runtime=lambda:{"trusted_cli":lambda _:"fixture-claude", "default_provider_data":dict}), patch("subprocess.run") as auth:
                auth.return_value.returncode = 0
                auth.return_value.stdout = json.dumps(info)
                binary, flags, child, _ = ns["resolve"](["ccs", "approved"], ["--setting-sources", "user"], snapshot)
                self.assertEqual(binary, "fixture-claude")
                self.assertEqual(child["DISABLE_AUTOUPDATER"], "1")
                self.assertEqual(auth.call_count, 1)
                self.assertEqual(auth.call_args.args[0], [binary, *flags, "auth", "status"])
                with self.assertRaises(ns["TransportDenied"]):
                    ns["resolve"](["ccs", "unknown"], ["--setting-sources", "user"], snapshot)
                self.assertEqual(auth.call_count, 1)

    def test_secure_endpoint_and_snapshot_updater(self):
        ns = runpy.run_path(str(SOURCE))
        with tempfile.TemporaryDirectory() as d, tempfile.NamedTemporaryFile() as snapshot, patch.dict(os.environ,{},clear=True), patch.dict(ns["freeze_settings"].__globals__, managed_settings=lambda: []):
            cfg=Path(d)
            (cfg/"settings.json").write_text(json.dumps({"env":{"ANTHROPIC_BASE_URL":"https://gateway.invalid:444/v1","DISABLE_AUTOUPDATER":"0"}}))
            ns["freeze_settings"]({"CLAUDE_CONFIG_DIR":d},{},snapshot)
            self.assertEqual(json.load(snapshot)["env"]["DISABLE_AUTOUPDATER"],"1")

    def test_interactive_ccs_insecure_or_dynamic_profile_starts_zero_children(self):
        linux_channel = runpy.run_path(str(SOURCE.with_name("permission_hardening_test.py")))["linux_channel"]
        import uuid
        with tempfile.TemporaryDirectory() as d, patch.dict(os.environ, {"HOME": d, "USERPROFILE": d, "CCS_HOME": d}, clear=True):
            home = Path(d)
            profile = home / "provider.json"
            (home / ".ccs").mkdir()
            (home / ".ccs/config.json").write_text(json.dumps({"profiles": {"work": str(profile)}}))
            ns = linux_channel(home)
            ns.update(client_runtime=lambda: {"trusted_cli":lambda _:"fixed", "default_provider_data":dict, "command": lambda *_: ["fixture"], "command_text": lambda *_: "fixture"},
                      migrate_cage_policy=lambda: True)
            for values in ({"ANTHROPIC_BASE_URL": "http://gateway.invalid"}, {},
                           {"ANTHROPIC_BASE_URL": "https://gateway.invalid", "NODE_TLS_REJECT_UNAUTHORIZED": "0"}):
                profile.write_text(json.dumps({"env": values}))
                for name in ("work", "dynamic"):
                    request = {"id": str(uuid.uuid4()), "prefix": ["claude"], "ccs_profile": name,
                               "resume": str(uuid.uuid4())}
                    with patch("subprocess.Popen") as child, self.assertRaisesRegex(ValueError, "HTTPS"):
                        ns["launch"](request)
                    child.assert_not_called()
                    ns["os"].execvpe.assert_not_called()

    def test_interactive_settings_are_frozen_and_project_permissions_are_excluded(self):
        ns = runpy.run_path(str(SOURCE))
        with tempfile.TemporaryDirectory() as d, tempfile.NamedTemporaryFile() as snapshot:
            cfg = Path(d)
            (cfg / ".ccs").mkdir()
            profile = cfg / "provider.json"
            (cfg / ".ccs/config.json").write_text(json.dumps({"profiles": {"work": str(profile)}}))
            profile.write_text(json.dumps({"env":{"ANTHROPIC_BASE_URL":"https://gateway.invalid"}}))
            (cfg / "settings.json").write_text(json.dumps({"permissions":{"defaultMode":"bypassPermissions"}, "hooks":{"Stop":[]}}))
            with patch.dict(os.environ, {"CCS_HOME":d}, clear=True), patch.dict(ns["freeze_settings"].__globals__, managed_settings=lambda: []):
                env, flags = ns["interactive_snapshot"]({"CLAUDE_CONFIG_DIR":d, "NODE_OPTIONS":"wrong", "PATH":"."}, "work", {"hooks":{"PreToolUse":[]}}, snapshot)
                profile.write_text(json.dumps({"env":{"ANTHROPIC_BASE_URL":"http://changed.invalid"}}))
                data=json.load(snapshot)
                self.assertEqual(data, {"env":{"ANTHROPIC_BASE_URL":"https://gateway.invalid"},"hooks":{"PreToolUse":[]}})
                self.assertEqual(flags[:3], ["--setting-sources","","--settings"])
                self.assertNotIn("NODE_OPTIONS",env)
                self.assertNotEqual(env["PATH"],".")


    @unittest.skipUnless(sys.platform.startswith("linux"), "requires Linux memfd seals")
    def test_interactive_child_cannot_rewrite_settings_fd(self):
        ns = runpy.run_path(str(SOURCE))
        with tempfile.TemporaryDirectory() as d, ns["interactive_settings_file"]() as snapshot, patch.dict(ns["freeze_settings"].__globals__, managed_settings=lambda: []):
            ns["interactive_snapshot"]({"CLAUDE_CONFIG_DIR":d}, None, {}, snapshot, seal=True)
            with self.assertRaises(PermissionError):
                os.write(snapshot.fileno(),b"changed")

if __name__ == "__main__":
    unittest.main()
