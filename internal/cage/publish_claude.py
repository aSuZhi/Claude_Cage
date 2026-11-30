"""Publish only the standalone Linux executable from two verified npm archives."""
import contextlib
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import stat
import sys
import tarfile
import tempfile


@contextlib.contextmanager
def verified_archive(path, digest, limit):
    with tempfile.TemporaryFile() as snapshot:
        fd = os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
        with os.fdopen(fd, "rb") as source:
            info = os.fstat(fd)
            if not stat.S_ISREG(info.st_mode) or info.st_size > limit:
                raise ValueError("unexpected archive type or size")
            remaining = limit
            while block := source.read(min(1 << 20, remaining + 1)):
                remaining -= len(block)
                if remaining < 0:
                    raise ValueError("Claude archive exceeds the size limit")
                snapshot.write(block)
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


@contextlib.contextmanager
def install_directory(path, *, anchor=Path("/"), owner=0):
    flags = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
    relative = path.relative_to(anchor)
    if not anchor.is_absolute() or ".." in relative.parts:
        raise ValueError("invalid installation directory")
    with contextlib.ExitStack() as stack:
        fd = os.open(anchor, flags)
        stack.callback(os.close, fd)
        st = os.fstat(fd)
        if st.st_uid != owner or st.st_mode & 0o022:
            raise ValueError("untrusted installation root")
        for part in relative.parts:
            try:
                child = os.open(part, flags, dir_fd=fd)
            except FileNotFoundError:
                try:
                    os.mkdir(part, 0o755, dir_fd=fd)
                except FileExistsError:
                    pass
                child = os.open(part, flags, dir_fd=fd)
            stack.callback(os.close, child)
            st = os.fstat(child)
            if st.st_uid != owner or st.st_mode & 0o022:
                raise ValueError("installation directory is not exclusively root-controlled")
            fd = child
        yield fd


@contextlib.contextmanager
def publish_file(directory, name):
    with install_directory(directory) as parent:
        stage = ".cage-" + secrets.token_hex(16)
        fd = os.open(stage, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600, dir_fd=parent)
        try:
            with os.fdopen(fd, "wb") as output:
                yield output
                output.flush()
                os.fchmod(fd, 0o755)
                os.fsync(fd)
            os.replace(stage, name, src_dir_fd=parent, dst_dir_fd=parent)
        finally:
            try:
                os.unlink(stage, dir_fd=parent)
            except FileNotFoundError:
                pass


def publish(version, arch, main, main_sum, native, native_sum, prefix):
    if (not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version) or arch not in ("arm64", "x64")
            or not all(re.fullmatch(r"[0-9a-f]{128}", s) for s in (main_sum, native_sum))):
        raise ValueError("invalid Claude lock")
    name = "@anthropic-ai/claude-code-linux-" + arch
    with verified_archive(main, main_sum, 64 << 20) as archive:
        data = manifest(archive, "@anthropic-ai/claude-code", version)
        if data.get("optionalDependencies", {}).get(name) != version:
            raise ValueError("main package does not select the locked architecture package")
    with verified_archive(native, native_sum, 512 << 20) as archive:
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
        target = release / "claude"
        with publish_file(release, "claude") as output:
            output.write(header)
            shutil.copyfileobj(stream, output)
    body = '#!/bin/sh\nexport DISABLE_AUTOUPDATER=1\nexec "' + str(target) + '" "$@"\n'
    with publish_file(prefix / "bin", "claude") as output:
        output.write(body.encode())


if __name__ == "__main__":
    publish(*sys.argv[1:], prefix=Path("/usr/local"))
