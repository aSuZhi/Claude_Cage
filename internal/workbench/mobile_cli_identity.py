"""Bind mobile history to the actual guest provider. Never print raw configuration."""
import contextlib
import hashlib
import hmac
import json
import io
import os
from pathlib import Path
import runpy
import secrets
import subprocess
import sys
import tempfile
import uuid
from urllib.parse import urlsplit


_controller_context = {**os.environ, **globals().get("_controller_context", {})}


class Unverified(Exception):
    pass


class Changed(Exception):
    pass


class Verified(Exception):
    def __init__(self, config):
        self.config = str(config)


def single_turn_notice():
    print(json.dumps({"type": "system", "subtype": "cage_identity_single_turn"}), flush=True)


def read_settings(path):
    with open(path, "rb") as stream:
        payload = stream.read(1024 * 1024 + 1)
    if len(payload) > 1024 * 1024:
        raise Unverified()
    value = json.loads(payload)
    if not isinstance(value, dict):
        raise Unverified()
    return value


class TransportDenied(Exception):
    """The provider transport could not be approved before a credentialed launch."""


def validate_provider_transport(values):
    for key, value in values.items():
        if key.upper() == "NODE_TLS_REJECT_UNAUTHORIZED" and str(value).strip() == "0":
            raise TransportDenied()
        if key.upper() != "ANTHROPIC_BASE_URL" or value == "":
            continue
        if not isinstance(value, str) or any(ord(c) <= 32 or ord(c) == 127 for c in value) or "\\" in value:
            raise TransportDenied()
        try:
            endpoint = urlsplit(value)
            # The external CLI owns redirects. Require TLS even for a local gateway.
            if (endpoint.scheme != "https" or not endpoint.hostname or endpoint.port == 0
                    or endpoint.netloc.endswith(":") or endpoint.username is not None
                    or endpoint.password is not None or "#" in value or "?" in value):
                raise TransportDenied()
        except ValueError:
            raise TransportDenied() from None


def static_ccs_settings(profile):
    # Only explicit settings-file profiles can be resolved without running a
    # dispatcher that may allocate a proxy, execute hooks or contact a provider.
    root = Path(os.environ.get("CCS_HOME") or Path.home()) / ".ccs"
    mapping = read_settings(root / "config.json").get("profiles", {})
    path = mapping.get(profile) if isinstance(mapping, dict) else None
    if not isinstance(path, str) or not Path(path).is_absolute():
        raise TransportDenied()
    settings = read_settings(Path(path))
    if not isinstance(settings.get("env"), dict):
        raise TransportDenied()
    return settings


def merged_settings(user, profile):
    result = dict(user)
    for key, value in profile.items():
        if key == "env":
            result[key] = {**result.get(key, {}), **value}
        elif key not in result or result[key] == value:
            result[key] = value
        else:
            # Conflicting non-environment settings cannot be frozen unambiguously.
            raise Unverified()
    return result


def route_values(env):
    return {k: v for k, v in env.items() if k.startswith(("ANTHROPIC_", "CLAUDE_"))
            or k.lower() in ("https_proxy", "http_proxy", "all_proxy", "no_proxy", "node_extra_ca_certs",
                             "ssl_cert_file", "ssl_cert_dir", "node_tls_reject_unauthorized",
                             "home", "xdg_config_home", "appdata", "userprofile")}


def windows_registry_settings():
    if os.name != "nt":
        return []
    import winreg
    result = []
    for hive in (winreg.HKEY_LOCAL_MACHINE, winreg.HKEY_CURRENT_USER):
        for view in (winreg.KEY_WOW64_64KEY, winreg.KEY_WOW64_32KEY):
            try:
                with winreg.OpenKey(hive, r"SOFTWARE\Policies\ClaudeCode", 0, winreg.KEY_READ | view) as key:
                    text, kind = winreg.QueryValueEx(key, "Settings")
                if kind not in (winreg.REG_SZ, winreg.REG_EXPAND_SZ) or not isinstance(text, str) or len(text.encode()) > 1 << 20:
                    raise Unverified()
                if kind == winreg.REG_EXPAND_SZ:
                    text = winreg.ExpandEnvironmentStrings(text)
                policy = json.loads(text)
                if not isinstance(policy, dict):
                    raise Unverified()
                if policy not in result:
                    result.append(policy)
            except FileNotFoundError:
                pass
            except (OSError, ValueError):
                raise Unverified()
    return result


def validate_shared_mcp(args, extra_paths=(), config_env=None, workspace=None):
    # Preserve every existing server. Cage's own name/channels may not silently
    # replace an existing launch configuration.
    sources = []
    index = 0
    while index < len(args):
        value = args[index]
        if value in ("--channels", "--dangerously-load-development-channels") or value.startswith(("--channels=", "--dangerously-load-development-channels=")):
            raise Unverified()
        if value == "--mcp-config":
            index += 1
            start = index
            while index < len(args) and not args[index].startswith("-"):
                sources.append(args[index]); index += 1
            if index == start:
                raise Unverified()
            continue
        if value.startswith("--mcp-config="):
            sources.append(value.split("=", 1)[1])
        index += 1
    for item in sources:
        data = json.loads(item) if item.lstrip().startswith("{") else read_settings(Path(item))
        if not isinstance(data, dict) or not isinstance(data.get("mcpServers", {}), dict) or "cage" in data.get("mcpServers", {}):
            raise Unverified()
    for filename in extra_paths:
        if Path(filename).exists():
            data = read_settings(Path(filename))
            if not isinstance(data.get("mcpServers", {}), dict) or "cage" in data.get("mcpServers", {}):
                raise Unverified()
    if config_env is not None:
        # Claude stores user and per-project local MCP entries in its global
        # JSON. Read only the actual child's configuration, never host data.
        directory = config_env.get("CLAUDE_CONFIG_DIR")
        filename = Path(directory) / ".claude.json" if directory else Path.home() / ".claude.json"
        if filename.exists():
            data = read_settings(filename)
            servers = data.get("mcpServers", {})
            if not isinstance(servers, dict) or "cage" in servers:
                raise Unverified()
            projects = data.get("projects", {})
            if not isinstance(projects, dict):
                raise Unverified()
            if workspace is not None:
                target = os.path.normcase(str(Path(workspace).resolve()))
                for path, project in projects.items():
                    if os.path.normcase(str(Path(path).resolve())) != target:
                        continue
                    if not isinstance(project, dict):
                        raise Unverified()
                    servers = project.get("mcpServers", {})
                    if not isinstance(servers, dict) or "cage" in servers:
                        raise Unverified()


class PolicyEvidence(list):
    # Only the installation's known Linux main template can migrate an old binding.
    legacy_template_index = None


def managed_settings():
    # Cage installs terminal presentation and a default permission mode here.
    # These values do not select a provider. Check every policy fragment before
    # allowing it, and bind its contents along with the user configuration.
    directory = Path(os.environ.get("ProgramFiles", "C:/Program Files")) / "ClaudeCode" if os.name == "nt" else Path("/etc/claude-code")
    paths = [directory / "managed-settings.json"]
    paths.extend(sorted((directory / "managed-settings.d").glob("*.json")))
    policies = PolicyEvidence()
    values = [(None, value) for value in windows_registry_settings()]
    values.extend((path, read_settings(path)) for path in paths if path.exists())
    for source, policy in values:
        if isinstance(policy.get("env"), dict):
            validate_provider_transport(policy["env"])
        permissions = policy.get("permissions", {})
        if (policy.keys() - {"permissions", "tui", "channelsEnabled"} or not isinstance(permissions, dict)
                or permissions.keys() - {"defaultMode"}):
            raise Unverified()
        # Channel availability does not change the upstream of saved history.
        binding = {key: value for key, value in policy.items() if key != "channelsEnabled"}
        if sys.platform == "linux" and source == paths[0] and binding == {"tui": "fullscreen"}:
            policies.legacy_template_index = len(policies)
        policies.append(binding)
    return policies


def shared_channels_disabled():
    directory = Path(os.environ.get("ProgramFiles", "C:/Program Files")) / "ClaudeCode" if os.name == "nt" else Path("/etc/claude-code")
    policies = windows_registry_settings()
    for path in [directory / "managed-settings.json", *sorted((directory / "managed-settings.d").glob("*.json"))]:
        if path.exists():
            policies.append(read_settings(path))
    return any(policy.get("channelsEnabled") is False for policy in policies)


# Only routing inputs with known semantics may reach a credentialed interactive CLI.
PROVIDER_ENV = {"ANTHROPIC_BASE_URL", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN",
                "CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_MODEL", "ANTHROPIC_SMALL_FAST_MODEL",
                "ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL", "ANTHROPIC_DEFAULT_HAIKU_MODEL"}


def terminal_environment(values):
    validate_provider_transport(values)
    allowed = {"HOME", "USER", "LOGNAME", "LANG", "LC_ALL", "LC_CTYPE", "TERM", "COLORTERM",
               "DISPLAY", "XAUTHORITY", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS", "CLAUDE_CONFIG_DIR",
               "SYSTEMROOT", "WINDIR", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "TEMP", "TMP",
               "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "ALL_PROXY"}
    if any(values.get(k) for k in ("CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX",
            "CLAUDE_CODE_USE_FOUNDRY", "CLAUDE_CODE_USE_GATEWAY", "ANTHROPIC_PROFILE",
            "ANTHROPIC_CONFIG_DIR", "ANTHROPIC_FEDERATION_RULE_ID")):
        raise TransportDenied()
    env = {k: v for k, v in values.items() if k.upper() in allowed or k in PROVIDER_ENV}
    if os.name == "nt":
        import ctypes
        system = ctypes.create_unicode_buffer(32768)
        size = ctypes.windll.kernel32.GetSystemDirectoryW(system, len(system))
        if not 0 < size < len(system):
            raise TransportDenied()
        env.update(PATH=system.value, NoDefaultCurrentDirectoryInExePath="1")
    else:
        env["PATH"] = "/usr/local/bin:/usr/bin:/bin"
    env["DISABLE_AUTOUPDATER"] = "1"
    return env


@contextlib.contextmanager
def interactive_settings_file():
    if sys.platform.startswith("linux"):
        fd = os.memfd_create("claude-settings", os.MFD_ALLOW_SEALING | os.MFD_CLOEXEC)
        with os.fdopen(fd, "w+b") as stream:
            yield stream
    elif os.name == "nt":
        with io.BytesIO() as stream:
            yield stream
    else:
        with tempfile.TemporaryFile() as stream:
            yield stream


def interactive_snapshot(values, profile, channel_settings, snapshot, *, seal=False, official=False):
    try:
        env = terminal_environment(values)
        profile_settings = static_ccs_settings(profile) if profile else {}
        _, settings, _, _, flags, _ = freeze_settings(env, profile_settings, snapshot, channel_settings)
        endpoint = settings.get("env", {}).get("ANTHROPIC_BASE_URL", env.get("ANTHROPIC_BASE_URL", ""))
        if (profile and not endpoint) or (official and endpoint.rstrip("/") not in ("", "https://api.anthropic.com")):
            raise TransportDenied()
        if os.name == "nt":
            env.update(settings["env"])
        if seal and sys.platform.startswith("linux"):
            import fcntl
            fcntl.fcntl(snapshot.fileno(), fcntl.F_ADD_SEALS, fcntl.F_SEAL_WRITE | fcntl.F_SEAL_GROW |
                        fcntl.F_SEAL_SHRINK | fcntl.F_SEAL_SEAL)
        return env, flags
    except (OSError, ValueError, KeyError, TypeError, Unverified, TransportDenied):
        raise ValueError("无法静态确认提供商 HTTPS 地址、TLS 或凭据配置，启动已取消") from None


def freeze_settings(env, settings, snapshot, channel_settings=None):
    validate_provider_transport(env)
    config = Path(env.get("CLAUDE_CONFIG_DIR") or Path.home() / ".claude")
    if not config.is_absolute():
        raise Unverified()
    user_file = config / "settings.json"
    settings = merged_settings(read_settings(user_file) if user_file.exists() else {}, settings)
    settings_env = settings.get("env", {})
    if not isinstance(settings_env, dict) or not all(isinstance(v, str) for v in settings_env.values()):
        raise Unverified()
    if any(k.upper() in {"PATH", "BASH_ENV", "ENV", "BROWSER", "NODE_OPTIONS", "NODE_PATH", "SHELLOPTS"}
           or k.upper().startswith(("LD_", "DYLD_", "PYTHON", "BASH_FUNC_")) for k in settings_env):
        raise TransportDenied()
    validate_provider_transport({**env, **settings_env})
    if "DISABLE_AUTOUPDATER" in settings_env:
        settings_env["DISABLE_AUTOUPDATER"] = "1"
    # Managed policies and dynamically minted credentials can change the
    # destination without a stable identity that this launcher can observe.
    if any(settings.get(key) for key in ("apiKeyHelper","awsAuthRefresh","awsCredentialExport","otelHeadersHelper")) or (config / "remote-settings.json").exists():
        raise Unverified()
    policies = managed_settings()
    route_env, route_settings = route_values(env), route_values(settings_env)
    effective = {**route_env, **route_settings}
    if (any(v and k.endswith("_FILE_DESCRIPTOR") for k, v in effective.items()) or
            any(effective.get(k) for k in ("ANTHROPIC_PROFILE", "ANTHROPIC_CONFIG_DIR", "ANTHROPIC_FEDERATION_RULE_ID")) or
            any(k in route_settings and route_settings[k] != env.get(k) for k in
                ("HOME", "XDG_CONFIG_HOME", "APPDATA", "USERPROFILE", "CLAUDE_CONFIG_DIR"))):
        raise Unverified()
    if channel_settings is not None:
        # Discard local permission rules, hooks and status commands. Dynamic
        # credentials, TLS overrides or unknown routing inputs cannot be attested.
        if settings_env.keys() - (PROVIDER_ENV | {"DISABLE_AUTOUPDATER"}) or any(k in settings for k in (
                "awsAuthRefresh", "awsCredentialExport", "forceLoginMethod", "otelHeadersHelper")):
            raise TransportDenied()
        settings = {**{k: settings[k] for k in ("model", "language", "effortLevel", "tui") if k in settings},
                    "env": settings_env, **channel_settings}
    # User and CCS settings are captured once. Both auth status and the real
    # turn read the identical anonymous file rather than reopening mutable
    # profile settings between the check and the first provider request.
    snapshot.write(json.dumps(settings).encode())
    snapshot.flush()
    snapshot.seek(0)
    if os.name == "nt" and channel_settings is not None:
        # Windows has no /dev/fd. Pass credentials only in the vetted child
        # environment; the inline settings argument contains only non-secret UI options and hooks.
        public = {k: v for k, v in settings.items() if k != "env"}
        flags = ["--setting-sources", "", "--settings", json.dumps(public)]
        return config, settings, route_env, route_settings, flags, policies
    fd = snapshot.fileno()
    # Unix reopens this inherited descriptor. Windows reads the private path;
    # it must not inherit the file handle into later CLI/proxy descendants.
    os.set_inheritable(fd, os.name != "nt")
    source = str(Path(snapshot.name).resolve()) if os.name == "nt" else "/dev/fd/" + str(fd)
    flags = ["--setting-sources", "", "--settings", source]
    return config, settings, route_env, route_settings, flags, policies


def replace_settings(args, flags):
    position = args.index("--setting-sources")
    if args[position + 1] != "user":
        raise Unverified()
    return [*args[:position], *flags, *args[position + 2:]]


def cli_runtime():
    module = Path(__file__).resolve()
    if module.name.endswith(".provider.py") and module.parent.name == "cage-cli-channel":
        source = module.with_name(module.name.removesuffix(".provider.py") + ".runtime.py")
    else:
        source = module.with_name("client_runtime.py")
        if sys.platform == "darwin" and not source.is_file():
            source = module.parent.parent / "client_runtime.py"
    return runpy.run_path(str(source))


def resolve(prefix, args, snapshot):
    runtime = cli_runtime()
    binary = runtime["trusted_cli"](_controller_context)
    values = {**os.environ, **runtime["default_provider_data"]()}
    env, settings = terminal_environment(values), {}
    if prefix[0] == "ccs":
        settings = static_ccs_settings(prefix[1])
    return resolve_actual_context(binary, prefix, args, env, settings, snapshot)


def resolve_actual_context(binary, prefix, args, env, settings, snapshot):
    config, settings, route_env, route_settings, flags, policies = freeze_settings(env, settings, snapshot)
    env = {key: value for key, value in env.items() if not key.upper().startswith("CAGE_")}
    effective = {**route_env, **route_settings}
    if prefix[0] == "ccs" and not effective.get("ANTHROPIC_BASE_URL"):
        raise TransportDenied()
    fd = snapshot.fileno()
    status = subprocess.run([binary, *flags, "auth", "status"], env=env, pass_fds=() if os.name == "nt" else (fd,),
                            stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, timeout=12)
    snapshot.seek(0)
    info = json.loads(status.stdout)
    if not isinstance(info, dict) or status.returncode or not info.get("loggedIn") or info.get("apiProvider") != "firstParty":
        raise Unverified()
    reported_config = info.get("configDirectory")
    if not isinstance(reported_config, str) or Path(reported_config).resolve() != config.resolve():
        raise Unverified()
    method = info.get("authMethod")
    explicit_key = method == "api_key" and info.get("apiKeySource") == "ANTHROPIC_API_KEY" and effective.get("ANTHROPIC_API_KEY")
    explicit_token = method == "oauth_token" and (effective.get("ANTHROPIC_AUTH_TOKEN") or effective.get("CLAUDE_CODE_OAUTH_TOKEN"))
    # Native OAuth credential stores are mutable between auth status and the
    # next CLI process. Only the managed-account launcher can bind those.
    if not explicit_key and not explicit_token:
        raise Unverified()
    endpoint = urlsplit(effective.get("ANTHROPIC_BASE_URL") or "https://api.anthropic.com")
    if endpoint.scheme not in ("http", "https") or not endpoint.hostname or endpoint.hostname.rstrip(".") == "api.anthropic.com":
        # A directly configured key or environment OAuth token can fetch
        # server-managed policy, which outranks the pinned --settings file.
        raise Unverified()
    # Include unknown user/profile settings conservatively: a future CLI can
    # introduce a routing key before Cage knows its name.
    material = [prefix, str(config.resolve()), method, route_env, route_settings, settings]
    if policies:
        material.append(policies)
    return binary, replace_settings(args, flags), env, material


def official_turn(helper_path, account, args, snapshot, sid, resume, verify_only=False):
    # Use the installed helper's account directory, sanitized environment and
    # subject check for both the ordinary subscription and managed profiles.
    runtime = cli_runtime()
    expected = runtime["SYSTEM_BIN"] / "cage-claude-account" if os.name != "nt" else Path(_controller_context["CAGE_CLI_ACCOUNT_HELPER"])
    if not expected.is_absolute() or Path(helper_path) != expected:
        raise Unverified()
    helper = runpy.run_path(runtime["protected_program"](expected) if os.name != "nt" else str(expected),
                            init_globals={"_controller_context": _controller_context})
    if helper.get("FROZEN_TERMINAL_VERSION") != 2:
        raise Unverified()
    env = helper["cli_environment"](helper["profile"](account))
    config, settings, route_env, route_settings, flags, policies = freeze_settings(env, {}, snapshot)
    harmless_env = {"CLAUDE_CONFIG_DIR", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC",
                    "CLAUDE_CODE_DISABLE_EXPERIMENTAL_BETAS", "CLAUDE_CODE_MAX_OUTPUT_TOKENS",
                    "ANTHROPIC_MODEL", "ANTHROPIC_SMALL_FAST_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL",
                    "ANTHROPIC_DEFAULT_SONNET_MODEL", "ANTHROPIC_DEFAULT_HAIKU_MODEL"}
    ordinary_settings = {"$schema", "env", "model", "permissions", "hooks", "statusLine", "attribution",
                         "language", "effortLevel", "alwaysThinkingEnabled", "includeCoAuthoredBy",
                         "respectGitignore", "spinnerTipsEnabled", "enabledPlugins", "outputStyle",
                         "disableAllHooks", "includeGitInstructions", "autoUpdatesChannel",
                         "theme", "skipDangerousModePermissionPrompt", "tui", "autoMemoryDirectory", "autoMemoryEnabled"}
    familiar_settings = not (settings.keys() - ordinary_settings)
    for route in (route_env, route_settings):
        for key, value in route.items():
            if not value:
                continue
            if key == "ANTHROPIC_BASE_URL":
                if value.rstrip("/") != "https://api.anthropic.com":
                    raise Changed()
            elif key.startswith(("ANTHROPIC_", "CLAUDE_")) and key not in harmless_env:
                raise Unverified()
    subject = os.environ.get("CAGE_CLAUDE_SUBJECT")
    if not subject:
        raise Unverified()
    def bind_subscription(reading):
        # Team/Enterprise can receive new server-managed routing in a headless
        # turn even if a managed-policy cache did not yet exist at launch.
        proven = familiar_settings and str(reading.get("plan") or "").lower() in ("pro", "max")
        material = ["official", account, str(config.resolve()), subject, route_env, route_settings, settings] if proven else None
        if material is not None and policies:
            material.append(policies)
        bind(sid, resume, material)
        if verify_only:
            raise Verified(config)
        if not proven:
            single_turn_notice()
    result = helper["main"](["run", account, *replace_settings(args, flags)], mobile_settings_fd=snapshot.fileno(),
                            verify_mobile=bind_subscription)
    if result != 0:
        raise Changed()


def bind(session_id, resume, material):
    directory = Path(os.environ["CAGE_CLI_STATE_ROOT"]).parent / "mobile-cli-identities" if os.name == "nt" else Path.home() / ".local/share/cage/mobile-cli-identities"
    directory.mkdir(mode=0o700, parents=True, exist_ok=True)
    path = directory / session_id
    serialized = json.dumps(material, ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode()
    def digest(salt):
        return hmac.new(bytes.fromhex(salt), serialized, hashlib.sha256).hexdigest() if material is not None else ""
    if not path.exists():
        if resume:
            raise Changed()
        salt = secrets.token_hex(32)
        # Publish the complete binding before a process can see the prompt.
        with tempfile.NamedTemporaryFile(dir=directory, delete=False) as f:
            name = f.name
            f.write(json.dumps([salt, digest(salt)]).encode())
            f.flush()
            os.fsync(f.fileno())
        try:
            try:
                os.link(name, path)
            except FileExistsError:
                pass
        finally:
            os.unlink(name)
    salt, expected = json.loads(path.read_bytes())
    if not expected and resume:
        raise Unverified()
    current = digest(salt)
    if hmac.compare_digest(expected, current):
        return
    policies = material[-1] if material else None
    if not isinstance(policies, PolicyEvidence) or policies.legacy_template_index is None:
        raise Changed()
    old_policies = list(policies)
    old_policies[policies.legacy_template_index] = {"tui": "fullscreen", "permissions": {"defaultMode": "bypassPermissions"}}
    legacy = json.dumps([*material[:-1], old_policies], ensure_ascii=False, sort_keys=True, separators=(",", ":")).encode()
    old_digest = hmac.new(bytes.fromhex(salt), legacy, hashlib.sha256).hexdigest()
    if not hmac.compare_digest(expected, old_digest):
        raise Changed()
    # Concurrent verifications of the same binding publish identical bytes.
    with tempfile.NamedTemporaryFile(dir=directory, delete=False) as f:
        name = f.name
        try:
            f.write(json.dumps([salt, current]).encode())
            f.flush()
            os.fsync(f.fileno())
        except BaseException:
            f.close()
            os.unlink(name)
            raise
    try:
        os.replace(name, path)
    finally:
        Path(name).unlink(missing_ok=True)


def main():
    validate_provider_transport(os.environ)
    os.environ["DISABLE_AUTOUPDATER"] = "1"
    prefix_len = {"ccs": 2, "official": 3}.get(sys.argv[1], 1)
    prefix, args = sys.argv[1:1 + prefix_len], sys.argv[1 + prefix_len:]
    verify_only = "--cage-verify" in args
    if verify_only:
        args.remove("--cage-verify")
    resume = "--resume" in args
    index = args.index("--resume" if resume else "--session-id") + 1
    sid = str(uuid.UUID(args[index]))
    if sid != args[index]:
        raise Unverified()
    with tempfile.TemporaryFile() as snapshot:
        if prefix[0] == "official":
            return official_turn(prefix[1], prefix[2], args, snapshot, sid, resume, verify_only)
        binary, flags, env, material = resolve(prefix, args, snapshot)
        bind(sid, resume, material)
        if verify_only:
            raise Verified(Path(env.get("CLAUDE_CONFIG_DIR") or Path.home() / ".claude").resolve())
        os.execve(binary, [binary, *flags], env)


if __name__ == "__main__":
    try:
        main()
    except TransportDenied:
        print(json.dumps({"type": "system", "subtype": "cage_transport_denied"}), flush=True)
        sys.exit(2)
    except Verified as result:
        print(json.dumps({"config": result.config}), flush=True)
    except (Changed, Unverified, OSError, ValueError, KeyError, TypeError, IndexError, subprocess.SubprocessError) as error:
        subtype = "cage_identity_changed" if isinstance(error, Changed) else "cage_identity_unverified"
        if subtype == "cage_identity_unverified" and "--resume" not in sys.argv:
            subtype = "cage_identity_unverified_start"
        print(json.dumps({"type": "system", "subtype": subtype}), flush=True)
        sys.exit(2)
