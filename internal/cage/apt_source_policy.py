"""Identify the keyrings of active APT sources before a strict guest setup."""
from pathlib import Path
import os
import shlex
import shutil
import stat
import subprocess
import tempfile
import re
import sys

DEBIAN = "/usr/share/keyrings/debian-archive-keyring.gpg"
NODE = "/etc/apt/keyrings/nodesource.asc"
DESKTOP = "/usr/share/keyrings/claude-desktop-archive-keyring.asc"
VENDORS = {
    NODE: ("https://deb.nodesource.com/node_24.x", "6F71F525282841EEDAF851B42F59B5F99B1BE0B4"),
    DESKTOP: ("https://downloads.claude.ai/claude-desktop/apt/stable", "31DDDE24DDFAB679F42D7BD2BAA929FF1A7ECACE"),
}


def stanzas(path, text):
    if path.suffix == ".sources":
        fields, key = {}, None
        for line in [*text.splitlines(), ""]:
            if line.startswith("#"):
                continue
            if not line.strip():
                if fields and fields.get("enabled", "yes").lower() != "no":
                    yield fields
                fields, key = {}, None
            elif line[0].isspace():
                if key is None:
                    raise ValueError(path)
                fields[key] += " " + line.strip()
            else:
                key, sep, value = line.partition(":")
                key = key.lower()
                if not sep or not re.fullmatch("[a-z][a-z0-9-]*", key) or key in fields:
                    raise ValueError(path)
                fields[key] = value.strip()
        return
    for line in text.splitlines():
        line = line.partition("#")[0].strip()
        if not line:
            continue
        match = re.fullmatch(r"(deb(?:-src)?)\s+\[([^]]+)\]\s+(\S+)\s+(\S+)(?:\s+(.+))?", line)
        if not match:
            raise ValueError(path)
        fields = {"types": match[1], "uris": match[3], "suites": match[4], "components": match[5] or ""}
        for option in match[2].split():
            key, sep, value = option.partition("=")
            key = {"arch": "architectures"}.get(key.lower(), key.lower())
            if not sep or key in fields:
                raise ValueError(path)
            fields[key] = value.replace(",", " ") if key == "architectures" else value
        yield fields


def source_files(main, parts):
    if main.is_file():
        yield main
    if parts.is_dir():
        yield from (p for p in sorted(parts.iterdir()) if re.fullmatch(r"[\w.-]+\.(list|sources)", p.name, re.ASCII))


def approved_ring(fields, plugin_url="", plugin_pin=""):
    keys = {"types", "uris", "suites", "components", "architectures", "signed-by", "enabled"}
    ring, uris = fields.get("signed-by", ""), fields.get("uris", "").split()
    if fields.keys() - keys or not uris or set(fields.get("types", "").split()) - {"deb", "deb-src"}:
        raise ValueError("unsupported APT source options")
    if any(any(ord(c) < 32 for c in v) for v in fields.values()):
        raise ValueError("invalid APT field")
    if ring == DEBIAN:
        if any(not uri.startswith(("http://", "https://")) and uri not in (
                "mirror+file:///etc/apt/mirrors/debian.list", "mirror+file:///etc/apt/mirrors/debian-security.list") for uri in uris):
            raise ValueError("unsupported Debian mirror")
        if any(uri.rstrip("/") in {v[0] for v in VENDORS.values()} | {plugin_url} for uri in uris):
            raise ValueError("vendor source requires its own signer")
        return ring, ""
    if ring in VENDORS and all(uri.rstrip("/") == VENDORS[ring][0] for uri in uris):
        return ring, VENDORS[ring][1]
    if (plugin_url and re.fullmatch("[A-F0-9]{40}", plugin_pin) and all(uri.rstrip("/") == plugin_url.rstrip("/") for uri in uris)
            and re.fullmatch(r"/(?:etc/apt/keyrings|usr/share/keyrings)/[A-Za-z0-9_.-]+\.(?:asc|gpg)", ring)):
        return ring, plugin_pin
    raise ValueError("unapproved APT source or signer")


def keyrings(root):
    return sorted({(ring, pin) for p in source_files(root / "sources.list", root / "sources.list.d")
                   for f in stanzas(p, p.read_text()) for ring, pin in [approved_ring(f)] if pin})


def regular_bytes(path, limit, system=False):
    fd = os.open(path, os.O_RDONLY | os.O_NONBLOCK)
    with os.fdopen(fd, "rb") as f:
        st = os.fstat(f.fileno())
        if not stat.S_ISREG(st.st_mode) or st.st_size > limit or (system and (st.st_uid != 0 or st.st_mode & 0o022)):
            raise ValueError("invalid APT input")
        data = f.read(limit + 1)
        if len(data) > limit:
            raise ValueError("APT input too large")
        return data


def effective_config(config, stage):
    # The maintenance file is writable by the guest. Parse it as data before
    # exposing even apt-config to it. Never import hooks, binaries or includes.
    options = {}
    if config != "/dev/null":
        for line in regular_bytes(config, 65536).decode().splitlines():
            if not line.strip():
                continue
            match = re.fullmatch(r'\s*([\w:-]+)\s+"([^"\x00-\x1f\\]*)";\s*', line)
            if not match:
                raise ValueError("unsupported APT_CONFIG syntax")
            key, value = match.groups()
            key = key.lower()
            if key in ("dir::etc::sourcelist", "dir::etc::sourceparts"):
                if not Path(value).is_absolute() and value != "-":
                    raise ValueError("expected absolute APT source path")
            elif key == "dir::cache::archives":
                if value != "/var/cache/apt/install-archives":
                    raise ValueError("unexpected APT cache")
            elif key in ("acquire::http::proxy", "acquire::https::proxy"):
                if not re.fullmatch(r"http://cage-install:[a-zA-Z0-9_-]+@127\.0\.0\.1:[0-9]+", value):
                    raise ValueError("unexpected maintenance proxy")
            elif key not in ("acquire::retries", "acquire::http::timeout", "acquire::https::timeout") or not value.isdecimal():
                raise ValueError("unsupported APT_CONFIG option")
            options[key] = value
    config_path = stage / "apt.conf"
    config_path.write_text("".join(f'{k} "{v}";\n' for k, v in options.items()))
    config_path.chmod(0o600)
    env = dict(os.environ, APT_CONFIG=str(config_path))
    result = subprocess.check_output(["/usr/bin/apt-config", "shell", "MAIN", "Dir::Etc::sourcelist/f",
                                      "PARTS", "Dir::Etc::sourceparts/d"], env=env, text=True)
    paths = dict(item.split("=", 1) for item in shlex.split(result))
    return config_path, Path(paths["MAIN"]), Path(paths["PARTS"])


def freeze_ring(ring, pin, stage):
    data = regular_bytes(ring, 16 << 20, system=not pin)
    dest = stage / ("ring-" + (pin or "debian") + ".gpg")
    if not pin and not data:
        raise ValueError("empty Debian archive keyring")
    if pin:
        raw = stage / "input-key"
        raw.write_bytes(data)
        gpg = ["/usr/bin/gpg", "--no-options", "--no-autostart", "--batch", "--homedir", str(stage / "gnupg")]
        rows = subprocess.check_output([*gpg, "--with-colons", "--fingerprint", "--show-keys", str(raw)], text=True)
        primary, fingerprints = False, []
        for row in rows.splitlines():
            parts = row.split(":")
            if parts[0] in ("sec", "ssb"):
                raise ValueError("expected public key")
            if parts[0] == "pub":
                fingerprints.append(None)
                primary = True
            elif parts[0] == "sub":
                primary = False
            elif parts[0] == "fpr" and primary:
                fingerprints[-1], primary = parts[9], False
        if fingerprints != [pin]:
            raise ValueError("unapproved repository primary key")
        subprocess.run([*gpg, "--import", str(raw)], check=True, stdout=subprocess.DEVNULL)
        data = subprocess.check_output([*gpg, "--export", pin])
        if not data:
            raise ValueError("approved key export failed")
    dest.write_bytes(data)
    dest.chmod(0o644)
    return dest


def snapshot(config, mode, plugin_url, plugin_pin):
    stage = Path(tempfile.mkdtemp(prefix="cage-apt.", dir="/run"))
    try:
        config_path, main, parts = effective_config(config, stage)
        (stage / "gnupg").mkdir(mode=0o700)
        (stage / "empty").mkdir(mode=0o755)
        frozen, rings, plugin_sources = [], {}, []
        for path in source_files(main, parts):
            for fields in stanzas(path, regular_bytes(path, 1 << 20).decode()):
                ring, pin = approved_ring(fields, plugin_url, plugin_pin)
                if mode == "debian" and pin:
                    continue
                if (ring, pin) not in rings:
                    rings[ring, pin] = freeze_ring(ring, pin, stage)
                if plugin_url and all(u.rstrip("/") == plugin_url.rstrip("/") for u in fields["uris"].split()):
                    plugin_sources.append(path.name + "\t" + ring)
                uris = []
                for uri in fields["uris"].split():
                    if uri.startswith("mirror+file://"):
                        mirror = Path(uri.removeprefix("mirror+file://"))
                        local = stage / mirror.name
                        local.write_bytes(regular_bytes(mirror, 65536, system=True))
                        local.chmod(0o644)
                        uri = "mirror+file://" + str(local)
                    uris.append(uri)
                fields["uris"] = " ".join(uris)
                fields["signed-by"] = str(rings[ring, pin])
                frozen.append("\n".join(f"{k}: {v}" for k, v in fields.items()))
        if plugin_sources:
            (stage / "plugin-sources").write_text("\n".join(plugin_sources) + "\n")
        if not frozen:
            raise ValueError("no approved active APT sources")
        (stage / "verified.sources").write_text("\n\n".join(frozen) + "\n")
        (stage / "verified.sources").chmod(0o644)
        with config_path.open("a") as cfg:
            if mode == "services":
                (stage / "lists").mkdir(mode=0o755)
                cfg.write(f'Dir::State::lists "{stage}/lists";\n')
            # APT_CONFIG is parsed first. Later config must not replace the verified paths.
            cfg.write(f'Dir::Etc::main "/dev/null";\nDir::Etc::parts "{stage}/empty";\n'
                      f'Dir::Etc::sourcelist "{stage}/verified.sources";\nDir::Etc::sourceparts "{stage}/empty";\n'
                      'Acquire::AllowInsecureRepositories "false";\nAPT::Get::AllowUnauthenticated "false";\n')
        stage.chmod(0o711)  # _apt reads public rings; only root can list or modify.
        return config_path
    except BaseException:
        shutil.rmtree(stage)
        raise


if __name__ == "__main__":
    try:
        print(snapshot(*sys.argv[1:]))
    except (OSError, ValueError, KeyError, subprocess.SubprocessError) as error:
        sys.exit("未核准的 APT 软件源或签名配置：" + str(error))
