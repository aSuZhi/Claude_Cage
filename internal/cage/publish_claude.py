"""Publish only the standalone Linux executable from two verified npm archives."""
import contextlib
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import sys
import tarfile
import tempfile


@contextlib.contextmanager
def verified_archive(path, digest):
    # Work on a private immutable snapshot of the guest user's download cache.
    with tempfile.TemporaryFile() as snapshot, open(path, "rb") as source:
        shutil.copyfileobj(source, snapshot)
        snapshot.seek(0)
        if hashlib.file_digest(snapshot, "sha512").hexdigest() != digest:
            raise ValueError("Claude archive SHA-512 mismatch")
        snapshot.seek(0)
        with tarfile.open(fileobj=snapshot, mode="r:gz") as archive:
            yield archive


def manifest(archive, name, version):
    entries = [m for m in archive.getmembers() if m.name == "package/package.json"]
    if len(entries) != 1 or not entries[0].isfile() or entries[0].size > 1 << 20:
        raise ValueError("invalid Claude package manifest")
    data = json.load(archive.extractfile(entries[0]))
    if data.get("name") != name or data.get("version") != version or data.get("dependencies"):
        raise ValueError("unexpected Claude package, version or runtime dependency")
    return data


def publish(version, arch, main, main_sum, native, native_sum, prefix):
    if (not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version) or arch not in ("arm64", "x64")
            or not all(re.fullmatch(r"[0-9a-f]{128}", s) for s in (main_sum, native_sum))):
        raise ValueError("invalid Claude lock")
    name = "@anthropic-ai/claude-code-linux-" + arch
    with verified_archive(main, main_sum) as archive:
        data = manifest(archive, "@anthropic-ai/claude-code", version)
        if data.get("optionalDependencies", {}).get(name) != version:
            raise ValueError("main package does not select the locked architecture package")
    with verified_archive(native, native_sum) as archive:
        data = manifest(archive, name, version)
        if data.get("optionalDependencies") or arch not in data.get("cpu", [arch]) or "linux" not in data.get("os", ["linux"]):
            raise ValueError("unexpected native package architecture or dependencies")
        names = {"package/claude", "package/claude.exe", "package/bin/claude", "package/bin/claude.exe"}
        members = [m for m in archive.getmembers() if m.name in names]
        if len(members) != 1 or not members[0].isfile():
            raise ValueError("unrecognized native Claude archive layout")
        stream = archive.extractfile(members[0])
        header = stream.read(20)
        machine = 62 if arch == "x64" else 183
        if header[:6] != b"\x7fELF\x02\x01" or int.from_bytes(header[18:20], "little") != machine:
            raise ValueError("native Claude binary architecture mismatch")
        release = prefix / "lib/cage-claude" / (version + "-" + native_sum)
        release.mkdir(mode=0o755, parents=True, exist_ok=True)
        target = release / "claude"
        with tempfile.NamedTemporaryFile(dir=release, delete=False) as temp:
            stage = Path(temp.name)
            try:
                temp.write(header)
                shutil.copyfileobj(stream, temp)
                temp.flush()
                os.fsync(temp.fileno())
            except BaseException:
                temp.close()
                stage.unlink()
                raise
        try:
            def checksum(path):
                with path.open("rb") as f:
                    return hashlib.file_digest(f, "sha512").digest()
            if target.is_symlink() or not target.is_file() or checksum(target) != checksum(stage):
                stage.chmod(0o755)
                os.replace(stage, target)
            else:
                target.chmod(0o755)
        finally:
            stage.unlink(missing_ok=True)
    bindir = prefix / "bin"
    bindir.mkdir(exist_ok=True, parents=True)
    # Root-owned wrapper also covers non-login shells that override their env.
    body = '#!/bin/sh\nexport DISABLE_AUTOUPDATER=1\nexec "' + str(target) + '" "$@"\n'
    with tempfile.NamedTemporaryFile(dir=bindir, delete=False) as f:
        stage = Path(f.name)
        f.write(body.encode())
    try:
        stage.chmod(0o755)
        os.replace(stage, bindir / "claude")
    finally:
        stage.unlink(missing_ok=True)


if __name__ == "__main__":
    publish(*sys.argv[1:], prefix=Path("/usr/local"))
