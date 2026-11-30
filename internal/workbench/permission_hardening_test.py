"""Offline contract tests for the guest launch boundary and bundled workspace tool."""
import builtins
import contextlib
import json
import subprocess
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import os
from pathlib import Path
import runpy
import sys
import tempfile
import types
import unittest
import uuid
from unittest.mock import Mock, patch

HERE = Path(__file__).resolve().parent


class GuestOS:
    name = "posix"

    def __init__(self, env):
        self.environ = dict(env)
        self.execvpe = Mock()

    def __getattr__(self, name):
        return getattr(os, name)


def linux_channel(home):
    # The host may be Windows. Only OS locks and the final exec are replaced;
    # the production channel assembles its actual request, hooks and argv.
    guest_os = GuestOS({"HOME": str(home)})
    def guest_import(name, *args, **kwargs):
        if name == "os":
            return guest_os
        if name == "fcntl" and os.name == "nt":
            return types.SimpleNamespace()
        return builtins.__import__(name, *args, **kwargs)
    source = HERE / "cli_channel.py"
    ns = {"__file__": str(source), "__name__": "channel_fixture",
          "__builtins__": {**vars(builtins), "__import__": guest_import}}
    exec(compile(source.read_bytes(), str(source), "exec"), ns)
    ns["ROOT"] = home / "state" / "channels"
    ns["client_runtime"] = lambda: {"trusted_cli":lambda _:str(home/"bin/claude"),"default_provider_data":dict}
    return ns


class PermissionHardeningTests(unittest.TestCase):
    def test_active_and_handoff_use_installed_provider_and_cli(self):
        with tempfile.TemporaryDirectory() as tmp:
            home = Path(tmp)
            channel = linux_channel(home)
            system = home / "system"
            script = system / "lib/cage-cli-channel" / ("a" * 64 + ".py")
            script.parent.mkdir(parents=True)
            channel["__file__"] = str(script)
            channel["client_runtime"] = lambda: {"trusted_cli": lambda _: str(system.resolve()/"bin/claude"),"default_provider_data":dict}
            provider = script.with_suffix(".provider.py")
            provider.write_text(
                "import tempfile\ninteractive_settings_file = tempfile.TemporaryFile\n"
                "def interactive_snapshot(env, profile, settings, file, seal):\n"
                "    return {}, ['--settings', 'fixture']\n", encoding="utf8")
            cache = home / ".local/share/cage/cli-channel-code"
            cache.mkdir(parents=True)
            (cache / provider.name).write_text("invalid old cache", encoding="utf8")
            run = Mock(return_value=types.SimpleNamespace(returncode=0, stdout="[]"))
            channel["subprocess"] = types.SimpleNamespace(run=run)
            request = {"cli_id":str(uuid.uuid4()), "workspace":str(home), "config":str(home/".claude")}
            self.assertFalse(channel["active_session_state"](request["cli_id"],request["config"])["running"])
            self.assertFalse(channel["handoff_session"](request)["running"])
            self.assertEqual(run.call_count, 2)
            for call in run.call_args_list:
                self.assertEqual(call.args[0], [str(system.resolve() / "bin/claude"), "--settings", "fixture", "agents", "--json"])
            provider.unlink()
            with self.assertRaises(FileNotFoundError):
                channel["active_session_state"](request["cli_id"],request["config"])
            self.assertEqual(run.call_count, 2)

    def test_plugin_cannot_change_mode_or_inject_launcher(self):
        ns = runpy.run_path(str(HERE.parent / "hostbridge/defaults/use-cage/server.py"))
        self.assertEqual(ns["TOOLS"], json.loads((HERE.parent / "hostbridge/use_cage_tools.json").read_text(encoding="utf8")))
        call = ns["handle_tool_call"]
        api = Mock(return_value=(True, {}))
        schema = next(t for t in ns["TOOLS"] if t["name"] == "workspace_update_preferences")
        with patch.dict(call.__globals__, {"api_call": api}):
            for key in ("claude_permission_mode", "claude_terminal_command"):
                self.assertNotIn(key, schema["inputSchema"]["properties"])
                self.assertTrue(call("workspace_update_preferences", {key: "bypassPermissions"})["isError"])
            api.assert_not_called()
            call("workspace_update_preferences", {"clock_12_hour": True})
            api.assert_called_once()

    def test_isolated_builtin_stdio_can_use_only_its_control_bridge(self):
        received = []
        class Handler(BaseHTTPRequestHandler):
            def do_GET(self):
                received.append((self.path, self.headers.get("Authorization")))
                self.send_response(200)
                self.end_headers()
                self.wfile.write(b'{"status":"fixture"}')
            def log_message(self, *args):
                pass
        server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever)
        thread.start()
        try:
            source = (HERE.parent / "hostbridge/defaults/use-cage/server.py").read_text(encoding="utf8")
            env = {k: os.environ[k] for k in ("SystemRoot","WINDIR","TMP","TEMP") if k in os.environ}
            env.update(WORKSPACE_CONTROL_TOKEN="test-capability",
                       WORKSPACE_CONTROL_URL="http://127.0.0.1:"+str(server.server_port))
            call = {"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"workspace_get_status","arguments":{}}}
            run = subprocess.run([sys.executable,"-I","-S","-X","utf8","-u","-c",source], env=env,
                                 input=json.dumps(call)+"\n", text=True, capture_output=True, timeout=5, check=True)
            self.assertEqual(received, [("/status","Bearer test-capability")])
            self.assertIn("fixture", run.stdout)
        finally:
            server.shutdown()
            thread.join()
            server.server_close()

    def test_account_launch_and_handoff_keep_prefix_and_pending_decision(self):
        with tempfile.TemporaryDirectory() as tmp:
            home = Path(tmp)
            ns = linux_channel(home)
            history_root = ns["ROOT"].parent / "cli-account-switches"
            account_helper = home / "cage-claude-account"
            account_helper.write_text("FROZEN_TERMINAL_VERSION = 2\ndef profile(name): return name\ndef has_status_line(_): return True\n", encoding="utf8")
            ns.update(client_runtime=lambda: {"trusted_cli":lambda _:str(home/"claude"), "SYSTEM_BIN":home, "protected_program":str, "command_text": lambda *_: "fixture",
                "command": lambda *_: ["fixture"], "path": str, "environment": dict},
                migrate_cage_policy=lambda: True, process_birth=lambda _: "fixture",
                subprocess=types.SimpleNamespace(run=Mock(return_value=types.SimpleNamespace(returncode=0,stdout="[]"))),
                active_session=lambda _: False, terminal_status=lambda _: "exited",
                connection_for=lambda *_: ("", {}), config_directory=lambda name: home / name,
                handoff_receipt=lambda *_: home / "no-receipt",
                state_file=lambda _: contextlib.nullcontext({}))
            for mode in ("default","acceptEdits","plan","auto","bypassPermissions"):
                for resumed in (False, True):
                    account = "b"*24 if resumed else "a"*24
                    sid, connection = str(uuid.uuid4()), str(uuid.uuid4())
                    prefix = ["env", "CAGE_CLAUDE_SUBJECT="+"1"*64, str(account_helper), "run", account]
                    req = {"id": connection, "session_id": sid, "prefix": prefix, "permission_mode": mode}
                    if resumed:
                        folder = history_root / connection
                        folder.mkdir(parents=True)
                        history = folder/"history.jsonl"
                        history.write_text("", encoding="utf8")
                        (folder/"receipt.json").write_text('{"permission_mode":"manual"}', encoding="utf8")
                        req.update(switch_id=connection, resume_transcript=str(history), continue_after_switch=True)
                    ns["launch"](req)
                    cmd = ns["os"].execvpe.call_args.args[1]
                    self.assertEqual(cmd[:8], ["/usr/bin/env",prefix[1],sys.executable,"-I",prefix[2],"run",account,"--cage-frozen-interactive"])
                    self.assertEqual(cmd[cmd.index("--permission-mode")+1], "manual" if resumed else mode)
                    self.assertEqual(cmd.count("--permission-mode"), 1)
                    self.assertIn("--allow-dangerously-skip-permissions", cmd)
                    if resumed:
                        self.assertIn("--fork-session", cmd)
                    self.assertIn("--session-id", cmd)
                    self.assertIn("--mcp-config", cmd)
            with self.assertRaises(ValueError):
                ns["interactive_permission_args"]("--unexpected", "")

    def test_quota_probe_never_receives_terminal_permission_mode(self):
        account = HERE.parent / "cage/claude-account.py"
        # This function invokes the external binary through subprocess.run;
        # capture that call, without loading a platform credential store.
        import ast
        module = ast.parse(account.read_text(encoding="utf8"))
        func = next(n for n in module.body if isinstance(n,ast.FunctionDef) and n.name=="invoke_usage")
        runner = Mock()
        runner.run.return_value = types.SimpleNamespace(stdout=b"",returncode=1)
        namespace = {"_runtime":{"path":str},"subprocess":runner,"json":json}
        exec(compile(ast.Module(body=[func],type_ignores=[]),str(account),"exec"),namespace)
        with self.assertRaisesRegex(ValueError, "usage command failed"):
            namespace["invoke_usage"]("fixture",{},".",[],1)
        cmd = runner.run.call_args.args[0]
        self.assertEqual(cmd[cmd.index("--tools")+1], "")
        self.assertIn("--no-session-persistence",cmd)
        self.assertNotIn("--permission-mode",cmd)
        self.assertNotIn("--dangerously-skip-permissions",cmd)
        self.assertEqual(json.loads(runner.run.call_args.kwargs["input"])["request"]["subtype"],"get_usage")

    def test_upgrade_migrates_both_owned_templates_only(self):
        with tempfile.TemporaryDirectory() as tmp:
            home = Path(tmp)
            ns = linux_channel(home)
            policy = home / "managed-settings.json"
            target = "/etc/claude-code/managed-settings.json"
            ns["Path"] = lambda p: policy if str(p)==target else Path(p)
            ns["sys"] = types.SimpleNamespace(platform="linux")
            def migrate(argv, **_):
                source = argv[-1].replace(repr(target), repr(str(policy)))
                exec(compile(source, "<owned-policy-migration>", "exec"), {})
            old = {"permissions":{"defaultMode":"bypassPermissions"},"tui":"fullscreen"}
            with patch.object(ns["subprocess"], "run", side_effect=migrate) as run:
                for settings in (old,{**old,"channelsEnabled":True}):
                    policy.write_text(json.dumps(settings), encoding="utf8")
                    self.assertTrue(ns["migrate_cage_policy"]())
                    self.assertEqual(json.loads(policy.read_text()), {"tui":"fullscreen","channelsEnabled":True})
                    ns["migrate_cage_policy"]()
                for settings in ({**old,"channelsEnabled":False},{**old,"organization":"fixture"}):
                    policy.write_text(json.dumps(settings), encoding="utf8")
                    ns["migrate_cage_policy"]()
                    self.assertEqual(json.loads(policy.read_text()), settings)
                self.assertEqual(run.call_count,2)
            policy.write_text(json.dumps(old), encoding="utf8")
            with patch.object(ns["subprocess"],"run",side_effect=OSError("fixture denying sudo")):
                with self.assertRaisesRegex(ValueError,"权限策略"):
                    ns["migrate_cage_policy"]()
            self.assertEqual(json.loads(policy.read_text()), old)

    def test_only_cage_template_can_rebind_existing_mobile_history(self):
        with tempfile.TemporaryDirectory() as tmp:
            home = Path(tmp)
            main = home / "managed-settings.json"
            ns = runpy.run_path(str(HERE / "mobile_cli_identity.py"))
            policies, bind = ns["managed_settings"], ns["bind"]
            old = {"permissions":{"defaultMode":"bypassPermissions"}, "tui":"fullscreen"}
            template = {"tui":"fullscreen", "channelsEnabled":True}
            sid = str(uuid.uuid4())
            paths = lambda p: home if str(p)=="/etc/claude-code" else Path(p)
            with patch.dict(policies.__globals__, {"Path":paths,"sys":types.SimpleNamespace(platform="linux"),"os":GuestOS({}),"windows_registry_settings":lambda: []}):
                main.write_text(json.dumps(old), encoding="utf8")
                before = policies()
                main.write_text(json.dumps(template), encoding="utf8")
                after = policies()
            with patch.dict(os.environ, {"HOME":tmp, "USERPROFILE":tmp,"CAGE_CLI_STATE_ROOT":str(home/"channels")}):
                bind(sid, False, ["provider-A", before])
                with self.assertRaises(ns["Changed"]):
                    bind(sid, True, ["provider-B", after])
                bind(sid, True, ["provider-A", after])
                bind(sid, True, ["provider-A", after])
                with self.assertRaises(ns["Changed"]):
                    bind(sid, True, ["provider-A", before])


if __name__ == "__main__":
    unittest.main()
