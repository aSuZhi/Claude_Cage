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
                    with patch.dict(os.environ, env, clear=True), patch.object(sys, "argv", ["id", *prefix, "--setting-sources", "user", "--session-id", sid]), patch("shutil.which", return_value="fixture"), patch("subprocess.run") as auth, patch("os.execvpe") as fallback, patch("os.execve") as launch:
                        with self.assertRaises(ns["TransportDenied"]): ns["main"]()
                        self.assertEqual((auth.call_count, fallback.call_count, launch.call_count), (0, 0, 0))

    def test_child_environment_always_disables_updates(self):
        runtime = runpy.run_path(str(SOURCE.parent.parent / "cage/client_runtime.py"))
        self.assertEqual(runtime["environment"]({"DISABLE_AUTOUPDATER": "0"})["DISABLE_AUTOUPDATER"], "1")
        # The channel's agent enumeration uses the same policy even when called directly.
        import ast
        from unittest.mock import Mock
        channel = SOURCE.with_name("cli_channel.py")
        names = ("running_sessions",)
        fn = [f for f in ast.parse(channel.read_bytes()).body if isinstance(f, ast.FunctionDef) and f.name in names]
        runner = Mock()
        runner.run.return_value.returncode = 0
        runner.run.return_value.stdout = "[]"
        ns = {"os": os, "subprocess": runner, "json": json}
        exec(compile(ast.Module(body=fn, type_ignores=[]), str(channel), "exec"), ns)
        with patch.dict(os.environ, {"DISABLE_AUTOUPDATER": "0"}):
            ns["running_sessions"]()
            self.assertEqual(runner.run.call_args.kwargs["env"]["DISABLE_AUTOUPDATER"], "1")

    def test_static_ccs_uses_snapshot_without_running_dispatcher(self):
        ns = runpy.run_path(str(SOURCE))
        with tempfile.TemporaryDirectory() as d, tempfile.NamedTemporaryFile() as snapshot:
            cfg = Path(d)
            (cfg / ".ccs").mkdir()
            profile = cfg / "static.json"
            profile.write_text(json.dumps({"env": {"ANTHROPIC_BASE_URL": "https://gateway.invalid", "ANTHROPIC_API_KEY": "fixture"}}))
            (cfg / ".ccs/config.json").write_text(json.dumps({"profiles": {"approved": str(profile)}}))
            info = {"loggedIn": True, "apiProvider": "firstParty", "configDirectory": str(cfg), "authMethod": "api_key", "apiKeySource": "ANTHROPIC_API_KEY"}
            with patch.dict(os.environ, {"CCS_HOME": d, "CLAUDE_CONFIG_DIR": d}, clear=True), patch.dict(ns["resolve"].__globals__, managed_settings=lambda: []), patch("shutil.which", return_value="fixture-claude"), patch("subprocess.run") as auth:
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

if __name__ == "__main__":
    unittest.main()
