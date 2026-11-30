"""Keep controller state outside the environment passed to external programs."""
import hashlib
import json
import re
import os
from pathlib import Path
import runpy
import shlex
import stat
import subprocess
import sys
import tempfile
import time
from urllib.parse import urlsplit
import uuid
import threading

_KEYS = ("CAGE_CLI_STATE_ROOT", "CAGE_CLI_ACCOUNT_ROOT", "CAGE_CLI_SHARED_ROOT",
         "CAGE_CLI_ACCOUNT_HELPER", "CAGE_CLI_BINARY", "CAGE_CLAUDE_SUBJECT", "CAGE_REMOTE_APP_CONTAINER",
         "CAGE_LOGIN_OWNER", "CAGE_ACCOUNT_BROWSER")

_context = {**os.environ, **globals().get("_controller_context", {})}
_remote_windows = os.name == "nt" and _context.get("CAGE_REMOTE_APP_CONTAINER") == "1"
# Python 3.13's Windows 0700 ACL omits the package SID. Inherit the existing
# package-private ACL instead; this does not grant access to any other identity.
PRIVATE_MODE = 0o777 if _remote_windows else 0o700


# These are installation locations, never entries from the work user's PATH.
SYSTEM_BIN = Path("/usr/local/libexec/cage-cli/bin" if sys.platform == "darwin" else "/usr/local/bin")
SYSTEM_PATH = "/usr/local/bin:/usr/bin:/bin"


def protected_program(path):
    if not path.is_absolute():
        raise ValueError("Expected an absolute system path")

    def verified(p, links=0):
        if links > 32:
            raise ValueError("Invalid system program link")
        if p == p.parent:
            return p
        parent = verified(p.parent, links)
        current = parent / p.name
        info = current.lstat()
        if info.st_uid != 0:
            raise ValueError("System program must be owned by root")
        if stat.S_ISLNK(info.st_mode):
            return verified(parent / os.readlink(current), links + 1)
        if info.st_mode & 0o022:
            raise ValueError("System program must not be writable by other users")
        return current

    candidate = verified(path)
    if not candidate.is_file() or not os.access(candidate, os.X_OK):
        raise ValueError("System program is not executable")
    # Preserve argv[0] for trusted multi-call entry points (notably cage-open).
    return str(path)


def trusted_cli(context):
    if os.name != "nt":
        return protected_program(SYSTEM_BIN / "claude")
    value = context.get("CAGE_CLI_BINARY")
    if not isinstance(value, str) or not value:
        raise ValueError("Controller CLI path is missing")
    path = Path(value)
    if (not path.is_absolute() or not re.fullmatch("[a-zA-Z]:", path.drive) or ".." in path.parts
            or path.suffix.lower() != ".exe" or any(":" in part for part in path.parts[1:])):
        raise ValueError("Invalid controller CLI path")
    info = path.lstat()
    if not stat.S_ISREG(info.st_mode) or getattr(info, "st_file_attributes", 0) & stat.FILE_ATTRIBUTE_REPARSE_POINT:
        raise ValueError("Expected a regular controller CLI executable")
    return str(path)


def cli_search_path():
    if os.name != "nt":
        return SYSTEM_PATH
    import ctypes
    directory = ctypes.create_unicode_buffer(32768)
    if not 0 < ctypes.windll.kernel32.GetSystemDirectoryW(directory, len(directory)) < len(directory):
        raise ValueError("System directory unavailable")
    return directory.value


# Accept only literal dotenv assignments. Unsupported shell syntax makes the
# provider unknown. Never substitute a command, source a file, or import PATH.
_PROVIDER_DATA = {"CLAUDE_CONFIG_DIR", "ANTHROPIC_BASE_URL", "ANTHROPIC_API_KEY",
                  "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN", "CLAUDE_CODE_USE_BEDROCK",
                  "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY", "CLAUDE_CODE_USE_GATEWAY",
                  "ANTHROPIC_PROFILE", "ANTHROPIC_CONFIG_DIR", "ANTHROPIC_FEDERATION_RULE_ID",
                  "NODE_TLS_REJECT_UNAUTHORIZED"}


def _read_provider_file(path):
    try:
        fd = os.open(path, os.O_RDONLY | os.O_NONBLOCK | os.O_NOFOLLOW)
    except FileNotFoundError:
        return b""
    with os.fdopen(fd, "rb") as stream:
        info = os.fstat(fd)
        if not stat.S_ISREG(info.st_mode) or info.st_size > 1 << 20:
            raise ValueError("Invalid provider configuration file")
        raw = stream.read((1 << 20) + 1)
    if len(raw) > 1 << 20 or b"\x00" in raw:
        raise ValueError("Invalid provider configuration file")
    return raw


def _literal_provider_environment(text):
    # Cage's env writer uses adjacent quoted literals, including multiline
    # single quotes. Accept comments only between records or after a space.
    blank = re.compile(r"[ \t]*(?:#[^\n]*)?(?:\n|\Z)")
    assignment = re.compile(r"[ \t]*(?:export[ \t]+)?([A-Za-z_][A-Za-z_0-9]*)=")
    part = re.compile(r"""'([^']*)'|"([^"\\]*)"|([^\s'"\\;&|<>()]+)""")
    result = {}
    pos = 0
    while pos < len(text):
        empty = blank.match(text, pos)
        if empty:
            pos = empty.end()
            continue
        record = assignment.match(text, pos)
        if not record:
            raise ValueError("Expected a literal provider assignment")
        key = record[1]
        pos = record.end()
        parts = []
        while token := part.match(text, pos):
            single, double, bare = token.groups()
            if single is not None:
                literal = single
            else:
                literal = double if double is not None else bare
                if key == "CLAUDE_CONFIG_DIR" and not parts:
                    prefixes = ("$HOME", "${HOME}") if double is not None else ("$HOME", "${HOME}", "~")
                    for prefix in prefixes:
                        if literal == prefix or literal.startswith(prefix + "/"):
                            literal = str(Path.home()) + literal[len(prefix):]
                            break
                if "$" in literal or "`" in literal or bare and literal.startswith("~"):
                    raise ValueError("Dynamic provider environment is not supported")
            parts.append(literal)
            pos = token.end()
        if pos < len(text):
            if text[pos] not in " \t\n" or not (end := blank.match(text, pos)):
                raise ValueError("Unexpected command in provider environment")
            pos = end.end()
        if key in _PROVIDER_DATA:
            result[key] = "".join(parts)
    return result


def default_provider_data():
    if os.name == "nt":
        return {}
    raw = _read_provider_file(Path.home() / ".agent-vm.env")
    values = _literal_provider_environment(raw.decode("utf-8").replace("\r\n", "\n"))
    settings = _read_provider_file(Path.home() / ".claude/settings.json")
    if settings:
        conf = json.loads(settings)
        if not isinstance(conf, dict) or not isinstance(conf.get("env", {}), dict):
            raise ValueError("Invalid provider settings")
        if any(conf.get(k) for k in ("apiKeyHelper", "awsAuthRefresh", "awsCredentialExport", "otelHeadersHelper")):
            raise ValueError("Dynamic provider identity cannot be verified as data")
        for key, value in conf.get("env", {}).items():
            if key in _PROVIDER_DATA:
                if not isinstance(value, str):
                    raise ValueError("Invalid provider setting")
                if key in values and values[key] != value:
                    raise ValueError("Conflicting provider settings")
                values[key] = value
    if any(ord(c) < 32 or ord(c) == 127 for value in values.values() for c in value):
        raise ValueError("Invalid provider setting")
    endpoint = values.get("ANTHROPIC_BASE_URL")
    if endpoint:
        url = urlsplit(endpoint)
        if (url.scheme != "https" or not url.hostname or url.port == 0 or url.username is not None or
                url.password is not None or url.netloc.endswith(":") or "\\" in endpoint or "?" in endpoint or "#" in endpoint or
                any(ord(c) <= 32 or ord(c) == 127 for c in endpoint)):
            raise ValueError("Unapproved provider transport")
    if values.get("NODE_TLS_REJECT_UNAUTHORIZED") == "0":
        raise ValueError("Unapproved provider transport")
    directory = values.get("CLAUDE_CONFIG_DIR")
    if directory and not Path(directory).is_absolute():
        raise ValueError("Expected absolute Claude configuration directory")
    return values


class RuntimePathConflict(ValueError):
    def __init__(self, alias, target):
        super().__init__("Runtime path is already in use")
        self.alias, self.target = alias, target


def login_marker(config):
    name = hashlib.sha256(str(config.resolve()).encode()).hexdigest()
    return root() / ("auth-" + name)


def record_login_open(config, connection, args):
    """Record only which trusted terminal started the official authorization."""
    import fcntl
    if len(args) != 1:
        return
    url = urlsplit(args[0])
    hosts = ("claude.ai", "claude.com", "console.anthropic.com", "platform.claude.com", "platform.anthropic.com")
    if url.scheme != "https" or url.netloc not in hosts or url.path.rstrip("/") not in ("/oauth/authorize", "/cai/oauth/authorize"):
        return
    marker = login_marker(Path(config))
    subject = changed_login(Path(config), "").get("subject", "")
    with marker.open("a+") as f:
        fcntl.flock(f, fcntl.LOCK_EX)
        f.seek(0)
        try:
            previous = json.load(f)
        except ValueError:
            previous = {}
        # Two outstanding browser flows for the same physical profile cannot
        # establish which terminal committed the new token first.
        if previous.get("subject") == subject and previous.get("owner") != connection and time.time() < previous.get("until", 0):
            connection = "ambiguous"
        f.seek(0)
        f.truncate()
        json.dump({"owner": connection, "subject": subject, "until": time.time() + 900}, f)
        f.flush()


def changed_login(config, previous):
    # A login changes the official account metadata. Send only a change hint;
    # the controller checks auth status before archiving or rebinding a session.
    meta = config / ".claude.json"
    if not meta.is_file() and config == (Path.home() / ".claude").resolve():
        meta = Path.home() / ".claude.json"
    try:
        info = meta.stat()
        stamp = f"{info.st_ino}:{info.st_mtime_ns}:{info.st_size}"
        if stamp == previous or info.st_size > 16 << 20:
            return {"stamp": stamp}
        with meta.open("rb") as stream:
            body = stream.read((16 << 20) + 1)
        if len(body) > 16 << 20:
            return {"stamp": stamp}
        account = json.loads(body).get("oauthAccount") or {}
        email = (account.get("emailAddress") or "").strip().lower()
        org = (account.get("organizationUuid") or "").strip()
        subject = hashlib.sha256(f"{email}\n{org}".encode()).hexdigest() if email else ""
        try:
            marker = json.loads(login_marker(config).read_text())
            owner = marker["owner"] if time.time() <= marker["until"] else ""
        except (OSError, ValueError, KeyError, TypeError):
            owner = ""
        return {"stamp": stamp, "subject": subject, "owner": owner}
    except (OSError, ValueError, AttributeError):
        return {}


def changed_prompt_login(state):
    expected = state.get("login_subject")
    if not expected:
        return False
    hint = changed_login(Path(state["config"]), state.get("login_check", ""))
    if hint.get("stamp") and hint["stamp"] != state.get("login_check"):
        state["login_check"] = hint["stamp"]
        state["login_identity"] = hint.get("subject", "")
    return bool(state.get("login_identity")) and state["login_identity"] != expected


def root():
    owner = hashlib.sha256(str(Path.home()).encode()).hexdigest()[:16]
    temporary = Path.home() / "Temp" if _remote_windows else Path(tempfile.gettempdir())
    directory = temporary / ("runtime-" + owner)
    directory.mkdir(mode=PRIVATE_MODE, exist_ok=True)
    info = directory.lstat()
    if not stat.S_ISDIR(info.st_mode) or os.name != "nt" and (info.st_uid != os.getuid() or info.st_mode & 0o077):
        raise ValueError("Private runtime directory unavailable")
    return directory


def path(value):
    """Alias an existing owned integration path without moving its contents."""
    target = Path(value)
    if _remote_windows:
        return str(target)
    if "cage" not in str(target).lower():
        return str(target)
    if not target.exists():
        return str(Path(path(target.parent)) / target.name) if target.parent != target else str(target)
    if os.name == "nt" and target.is_file() and "cage" not in target.name.lower():
        return str(Path(path(target.parent)) / target.name)
    directory = root() / "paths"
    directory.mkdir(mode=PRIVATE_MODE, exist_ok=True)
    name = hashlib.sha256(str(target.absolute()).encode()).hexdigest()[:32]
    if target.is_file() and target.suffix.lower() in (".exe", ".dll", ".json", ".jsonl", ".py"):
        name += target.suffix.lower()
    alias = directory / name
    if not alias.exists():
        try:
            if os.name == "nt":
                platform = runpy.run_path(Path(__file__).with_name("windows_cli_platform.py"))
                platform["resource_link"](alias, target)
            else:
                alias.symlink_to(target.absolute(), target_is_directory=target.is_dir())
        except FileExistsError:
            pass
    if alias.resolve() != target.resolve() and not (os.name == "nt" and alias.is_file() and os.path.samefile(alias, target)):
        raise RuntimePathConflict(alias, target)
    return str(alias)


def python():
    # A directory junction preserves Python's adjacent DLLs and standard library.
    return str(Path(path(Path(sys.executable).parent)) / Path(sys.executable).name)


def launcher(script, *, executable=False, arguments=(), login_config=None):
    context = globals().get("_controller_context", os.environ)
    internal = {key: context[key] for key in _KEYS if key in context}
    target = str(Path(script).absolute())
    body = ("#!" + python() + " -I\nimport os,runpy,sys\n" +
            ("os.execv(" + repr(target) + ", [" + repr(target) + ", *" + repr(list(arguments)) + ", *sys.argv[1:]])\n" if executable else
             "sys.argv[0]=" + repr(target) + "\nrunpy.run_path(" + repr(target) +
             ",run_name='__main__',init_globals={'_controller_context':" + repr(internal) + "})\n"))
    connection = os.environ.get("CAGE_LOGIN_CONNECTION", "")
    if executable and login_config and connection and os.name != "nt":
        invoke = ("runpy.run_path(" + repr(str(Path(__file__).resolve())) + ")['record_login_open']("
                  + repr(str(login_config)) + "," + repr(connection) + ",sys.argv[1:])\n")
        body = body.replace("os.execv(", invoke + "os.execv(", 1)
    destination = root() / (hashlib.sha256(body.encode()).hexdigest() + ".py")
    if not destination.exists():
        with tempfile.NamedTemporaryFile(dir=destination.parent, delete=False) as stream:
            stream.write(body.encode())
            temporary = stream.name
        os.chmod(temporary, 0o700)
        os.replace(temporary, destination)
    elif destination.is_symlink() or destination.read_text() != body:
        raise ValueError("Runtime launcher is already in use")
    return str(destination)


def command(script, args=()):
    return [python(), "-I", launcher(script), *args]


def command_text(script, args=()):
    argv = command(script, args)
    return subprocess.list2cmdline(argv) if os.name == "nt" else shlex.join(argv)


def environment(values, *, managed=False):
    clean = {key: value for key, value in values.items() if not key.upper().startswith("CAGE_")}
    clean["DISABLE_AUTOUPDATER"] = "1"
    if managed:
        # Applies to the account CLI, its post-exit shell and secondary system
        # tools. A caller's loader hooks must not survive a fixed binary path.
        denied = {"BASH_ENV", "ENV", "SHELLOPTS", "BASHOPTS", "PROMPT_COMMAND", "CDPATH",
                  "NODE_OPTIONS", "NODE_PATH", "BROWSER", "TERMINAL_LOGIN_ID", "TERMINAL_ACCOUNT_ID",
                  "TERMINAL_ROUTE_ID", "TERMINAL_LOGIN_CONNECTION"}
        clean = {key: value for key, value in clean.items()
                 if key.upper() not in denied and not key.upper().startswith(("LD_", "DYLD_", "PYTHON", "BASH_FUNC_"))}
        clean["PATH"] = cli_search_path()
        if os.name == "nt":
            clean["NoDefaultCurrentDirectoryInExePath"] = "1"
        else:
            clean["SHELL"] = "/bin/sh"
    elif "PATH" in clean:
        clean["PATH"] = os.pathsep.join(path(entry) if entry else entry for entry in clean["PATH"].split(os.pathsep))
    for key in ("CLAUDE_CONFIG_DIR", "CLAUDE_CODE_GIT_BASH_PATH", "XDG_RUNTIME_DIR", "XAUTHORITY"):
        if clean.get(key):
            clean[key] = path(clean[key])
    browser = clean.get("BROWSER", "")
    connection = values.get("CAGE_LOGIN_CONNECTION")
    if not managed and connection and not browser and os.name != "nt":
        browser = "/usr/local/libexec/cage-cli/bin/cage-open" if sys.platform == "darwin" else "/usr/local/bin/cage-open"
    if not managed and browser and (connection or "cage" in browser.lower()) and Path(browser).is_file():
        clean["BROWSER"] = launcher(browser, executable=True, login_config=clean.get("CLAUDE_CONFIG_DIR") or Path.home() / ".claude")
    for key, prefix in (("PULSE_SERVER", "unix:"), ("IBUS_ADDRESS", "unix:path=")):
        value = clean.get(key, "")
        if value.startswith(prefix):
            clean[key] = prefix + path(value[len(prefix):])
    return clean


class CodexMailbox:
    """One Claude terminal's outbound task and its last answer."""

    tools = [
        {
            "name": "send_to_codex",
            "description": "Send a task or follow-up to your dedicated Codex conversation. Read the result before sending another message.",
            "inputSchema": {
                "type": "object",
                "properties": {"message": {"type": "string", "maxLength": 8192}},
                "required": ["message"],
                "additionalProperties": False,
            },
        },
        {
            "name": "codex_result",
            "description": "Read the status and final answer for your most recent Codex request.",
            "inputSchema": {
                "type": "object",
                "properties": {"request_id": {"type": "string"}},
                "required": ["request_id"],
                "additionalProperties": False,
            },
        },
    ]

    def __init__(self):
        self.changed = threading.Condition()
        self.request = {}
        self.deadline = 0.0

    def call(self, params):
        args = params.get("arguments", {})
        if not isinstance(args, dict):
            raise ValueError("Expected a tool arguments object.")
        with self.changed:
            if self.request.get("status") == "pending" and time.monotonic() >= self.deadline:
                self.request.update(status="failed", answer="No reply was received. Check the project before repeating a task.")
            if params.get("name") == "send_to_codex" and set(args) == {"message"}:
                message = args["message"]
                if not isinstance(message, str) or not message.strip() or len(message.encode()) > 8192:
                    raise ValueError("Provide a message of at most 8192 UTF-8 bytes.")
                if self.request.get("status") == "pending":
                    raise ValueError("A request is pending. Read its result before sending another.")
                self.deadline = time.monotonic() + 360
                self.request.clear()
                self.request.update(id=str(uuid.uuid4()), message=message, status="pending")
                self.changed.notify_all()
            elif params.get("name") == "codex_result" and set(args) == {"request_id"} and self.request.get("id") == args["request_id"] and self.request:
                self.changed.wait_for(lambda: self.request["status"] != "pending", timeout=2)
            else:
                raise ValueError("Unknown request or invalid arguments.")
            return {key: value for key, value in self.request.items() if key != "message"}

    def exchange(self, request):
        with self.changed:
            if request["action"] == "codex-read":
                self.changed.wait_for(lambda: self.request.get("status") == "pending", timeout=9)
                if self.request.get("status") == "pending":
                    return {"id": self.request["id"], "message": self.request["message"]}
            elif self.request and self.request["id"] == request["id"]:
                self.request.update(status=request["status"], answer=request["answer"])
                self.changed.notify_all()
            return {"ok": True}


def account_browser(args, env):
    if len(args) != 1:
        raise ValueError("Invalid browser request")
    owner = env.get("TERMINAL_ACCOUNT_ID", "")
    login = env.get("TERMINAL_LOGIN_ID", "")
    route = env.get("TERMINAL_ROUTE_ID", "")
    if any(not re.fullmatch("[0-9a-f]{24}", value) for value in (owner, login, route) if value):
        raise ValueError("Invalid account browser binding")
    opener = SYSTEM_BIN / "cage-open"
    if route:
        opener = Path("/usr/local/lib/account-routes") / route / "open"
    argv = (["--account-id", owner] if owner else []) + (["--login-id", login] if login else [])
    if env.get("TERMINAL_LOGIN_CONNECTION") and not login:
        config = Path(env.get("CLAUDE_CONFIG_DIR") or Path.home() / ".claude")
        record_login_open(config, env["TERMINAL_LOGIN_CONNECTION"], args)
    program = protected_program(opener)
    os.execve(program, [program, *argv, *args], {**env,"PATH":cli_search_path()})


if __name__ == "__main__":
    if sys.argv[1:2] == ["--account-browser"]:
        account_browser(sys.argv[2:], os.environ)
    elif sys.argv[1:2] == ["--official-cli"]:
        program = trusted_cli(_context)
        env = environment({**os.environ, **default_provider_data()}, managed=True)
        args = sys.argv[2:]
        if args[:1] == ["auth"]:
            args = ["--setting-sources", "", "--settings", '{"disableAllHooks":true}', *args]
        os.execve(program, [program, *args], env)
    else:
        os.execvpe(sys.argv[1], sys.argv[1:], environment(os.environ))
