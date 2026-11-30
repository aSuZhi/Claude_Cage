"""Offline checks of the managed-account executable and data boundary."""
import builtins
import contextlib
import io
import json
import os
from pathlib import Path
import runpy
import sys
import tempfile
import types
import unittest
from unittest.mock import Mock, patch

CAGE = Path(__file__).resolve().parents[1] / "cage"


class GuestOS:
    name = "posix"
    O_NOFOLLOW = getattr(os, "O_NOFOLLOW", 0)
    O_NONBLOCK = getattr(os, "O_NONBLOCK", 0)
    def __getattr__(self, name):
        return getattr(os, name)


def account_module():
    # Model the guest UID on Windows. Account files and dotenv parsing still
    # use real file descriptors. The platform credential store is never used.
    guest = GuestOS()
    def importer(name, *args, **kwargs):
        if name == "os":
            return guest
        if name == "fcntl" and os.name == "nt":
            return types.SimpleNamespace()
        return builtins.__import__(name, *args, **kwargs)
    file = CAGE / "claude-account.py"
    ns = {"__name__":"fixture", "__file__":str(file),
          "__builtins__":{**vars(builtins), "__import__":importer}}
    exec(compile(file.read_bytes(), str(file), "exec"), ns)
    return ns


class ManagedIdentityTest(unittest.TestCase):
    def test_default_environment_is_literal_data(self):
        runtime = runpy.run_path(str(CAGE / "client_runtime.py"))
        read = runtime["default_provider_data"]
        with tempfile.TemporaryDirectory() as tmp, patch.object(Path, "home", return_value=Path(tmp)), patch.dict(read.__globals__, os=GuestOS()):
            home = Path(tmp)
            file = home / ".agent-vm.env"
            file.write_text('PATH=/outside\nexport CLAUDE_CONFIG_DIR="$HOME/.claude"\nANTHROPIC_BASE_URL=\'https://other.invalid\'\n', encoding="utf8")
            self.assertEqual(read(), {"CLAUDE_CONFIG_DIR":str(home)+"/.claude", "ANTHROPIC_BASE_URL":"https://other.invalid"})
            marker = home / "profile-ran"
            for rc in (".bash_profile", ".bashrc", ".profile", ".zshenv"):
                (home / rc).write_text(f'echo ran > "{marker}"\n', encoding="utf8")
            file.write_text(f'ANTHROPIC_BASE_URL=$(echo ran > "{marker}")\n', encoding="utf8")
            with self.assertRaises(ValueError): read()
            file.write_bytes(b"#" * ((1 << 20) + 1))
            with self.assertRaises(ValueError): read()
            file.unlink()
            (home / ".claude").mkdir()
            (home / ".claude/settings.json").write_text('{"env":{"ANTHROPIC_BASE_URL":"http://bad.invalid"}}')
            with self.assertRaises(ValueError): read()
            self.assertFalse(marker.exists())

    def test_cli_comes_only_from_system_install_or_controller(self):
        runtime = runpy.run_path(str(CAGE / "client_runtime.py"))
        resolve = runtime["trusted_cli"]
        with tempfile.TemporaryDirectory() as tmp, patch.dict(os.environ, {"HOME":tmp, "PATH":tmp}):
            decoy = Path(tmp) / "claude"
            decoy.write_text("untrusted")
            checked = Mock(side_effect=FileNotFoundError)
            with patch.dict(resolve.__globals__, os=GuestOS(), protected_program=checked):
                with self.assertRaises(FileNotFoundError): resolve({"CAGE_CLI_BINARY": str(decoy)})
                checked.assert_called_once_with(runtime["SYSTEM_BIN"] / "claude")
            if os.name == "nt":
                for value in ("", "claude.exe", str(decoy), r"\\host\share\cli.exe"):
                    with self.assertRaises(ValueError): resolve({"CAGE_CLI_BINARY":value})
                self.assertEqual(resolve({"CAGE_CLI_BINARY":sys.executable}),sys.executable)
            else:
                decoy.chmod(0o777)
                with self.assertRaises(ValueError): runtime["protected_program"](decoy)
                self.assertTrue(Path(runtime["protected_program"](Path("/bin/sh"))).is_file())

    def test_controlled_environment_discards_shell_and_loader_hooks(self):
        runtime = runpy.run_path(str(CAGE / "client_runtime.py"))
        hostile = {key: "untrusted" for key in ("PATH", "BASH_ENV", "PROMPT_COMMAND", "LD_PRELOAD",
                  "DYLD_INSERT_LIBRARIES", "NODE_OPTIONS", "PYTHONPATH", "BROWSER", "TERMINAL_LOGIN_ID")}
        clean = runtime["environment"](hostile, managed=True)
        self.assertEqual(clean["PATH"], runtime["cli_search_path"]())
        self.assertFalse((hostile.keys() - {"PATH"}) & clean.keys())

    def test_all_credential_modes_stop_at_missing_trusted_binary(self):
        ns = account_module()
        slot = "a" * 24
        with tempfile.TemporaryDirectory() as tmp, patch.object(Path, "home", return_value=Path(tmp)):
            untrusted = Path(tmp) / ".local/bin"
            untrusted.mkdir(parents=True)
            (untrusted / "claude").write_text("untrusted")
            required = Mock(side_effect=FileNotFoundError)
            # The fixture has no Windows AppContainer path-alias service.
            # Keep the real environment filter and substitute only that mapper.
            with patch.dict(os.environ, {"PATH": str(untrusted)}), patch.dict(
                    ns["_runtime"]["environment"].__globals__, path=str), patch.dict(
                    ns["_runtime"], trusted_cli=required), patch("subprocess.Popen") as child:
                for mode in ("login", "snapshot", "usage", "recover-login", "archive-login", "statusline", "native", "run"):
                    with self.subTest(mode=mode), self.assertRaises(ns["ClaudeCLINotInstalled"]):
                        ns["main"]([mode, slot])
                self.assertEqual(required.call_count, 8)
                self.assertNotIn(str(untrusted), ns["cli_environment"](ns["profile"](slot))["PATH"])
                child.assert_not_called()

    def test_default_override_refuses_before_reading_identity(self):
        ns=account_module()
        with tempfile.TemporaryDirectory() as tmp, patch.object(Path,"home",return_value=Path(tmp)):
            (Path(tmp)/".claude").mkdir()
            with patch.dict(ns["_runtime"], default_provider_data=lambda:{"ANTHROPIC_BASE_URL":"https://other.invalid"},
                            cli_search_path=lambda:"/usr/bin:/bin", environment=lambda env,**kwargs:env,
                            trusted_cli=Mock(side_effect=AssertionError("CLI started"))):
                for mode in ("usage","snapshot"):
                    out=io.StringIO()
                    with contextlib.redirect_stdout(out):
                        self.assertEqual(ns["main"]([mode,"default"]),0)
                    self.assertFalse(json.loads(out.getvalue())["logged_in"])

if __name__ == "__main__":
    unittest.main()
