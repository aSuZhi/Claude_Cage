"""Install a manifest-pinned desktop release from the ordinary user's stdin."""
from contextlib import contextmanager
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import posixpath
import re
import shutil
import stat
import sys
import tarfile
import tempfile


@contextmanager
def verified_snapshot(stream, private, pin):
    if not re.fullmatch(r"[0-9a-f]{64}", pin):
        raise ValueError("missing trusted archive SHA-256")
    with tempfile.TemporaryFile(dir=private) as snapshot:
        for chunk in iter(lambda: stream.read(1 << 20), b""):
            if snapshot.tell() + len(chunk) > 2 << 30:
                raise ValueError("archive exceeds 2 GiB")
            snapshot.write(chunk)
        snapshot.seek(0)
        if hashlib.file_digest(snapshot, "sha256").hexdigest() != pin:
            raise ValueError("archive SHA-256 mismatch")
        snapshot.seek(0)
        yield snapshot


def member_path(name):
    path = PurePosixPath(name)
    if not name or path.is_absolute() or ".." in path.parts or "\\" in name or "\x00" in name:
        raise ValueError("invalid archive member path")
    return path


def unpack(snapshot, tree, command, executables, sandbox):
    # Validate the full tree, including its layout after removing a vendor's
    # outer folder, before creating files. Never import tar ownership or modes.
    with tarfile.open(fileobj=snapshot, mode="r:*") as archive:
        entries, size = {}, 0
        for member in archive:
            name = member_path(member.name)
            if name == PurePosixPath(".") and member.isdir():
                continue
            if (name == PurePosixPath(".") or name in entries or
                    not (member.isdir() or member.issym() or member.islnk() or
                         member.type in (tarfile.REGTYPE, tarfile.AREGTYPE))):
                raise ValueError("unsupported or duplicate archive member")
            size += member.size
            if member.size < 0 or size > 8 << 30 or len(entries) >= 100000:
                raise ValueError("archive contents too large")
            entries[name] = member
        for name in entries:
            if any(p in entries and not entries[p].isdir() for p in name.parents):
                raise ValueError("archive member has a non-directory parent")
        dirs = {p for name in entries for p in name.parents} | {name for name, member in entries.items() if member.isdir()}
        tops = {PurePosixPath(name.parts[0]) for name in entries}
        prefix = next(iter(tops)) if len(tops) == 1 and tops <= dirs else PurePosixPath(".")
        links = {}
        for name, member in entries.items():
            if not (member.issym() or member.islnk()):
                continue
            raw = PurePosixPath(member.linkname)
            if not member.linkname or raw.is_absolute() or "\\" in member.linkname or "\x00" in member.linkname:
                raise ValueError("invalid archive link")
            # Tar hardlinks name archive members; symlinks are relative to their parent.
            target = PurePosixPath(posixpath.normpath((name.parent / raw if member.issym() else raw).as_posix()))
            regular = target in entries and entries[target].isfile()
            if (".." in target.parts or not target.is_relative_to(prefix) or
                    not (regular or member.issym() and target in dirs)):
                raise ValueError("archive link must name a file or directory inside the release")
            if member.islnk():
                size += entries[target].size
                if size > 8 << 30:
                    raise ValueError("archive contents too large")
            links[name] = target
        tree.mkdir()
        for name, member in entries.items():
            if name in links:
                continue
            target = tree.joinpath(*name.parts)
            if member.isdir():
                target.mkdir(parents=True, exist_ok=True)
                continue
            target.parent.mkdir(parents=True, exist_ok=True)
            with archive.extractfile(member) as source, target.open("xb") as dest:
                shutil.copyfileobj(source, dest)
            target.chmod(0o644)
    for name, target in links.items():
        dest, source = tree.joinpath(*name.parts), tree.joinpath(*target.parts)
        dest.parent.mkdir(parents=True, exist_ok=True)
        if entries[name].issym():
            dest.symlink_to(os.path.relpath(source, dest.parent), target_is_directory=target in dirs)
        else:
            # Distinct inodes keep permission grants bound to the approved paths.
            shutil.copyfile(source, dest)
            dest.chmod(0o644)
    release = tree.joinpath(*prefix.parts)
    modes = {name: 0o755 for name in [command, *executables]}
    if sandbox:
        if member_path(sandbox).name != "chrome-sandbox":
            raise ValueError("invalid sandbox name")
        modes[sandbox] = 0o4755
    for name, mode in modes.items():
        path = member_path(name)
        member = entries.get(prefix / path)
        if member is None or not (member.isfile() or member.islnk()):
            raise ValueError("declared archive executable missing")
        release.joinpath(*path.parts).chmod(mode)
    return release


def publish(stream, app_id, version, review, pin, command, executables, sandbox):
    import fcntl
    if (os.geteuid() != 0 or not re.fullmatch("[0-9a-f]{24}", app_id) or
            not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9.+_~-]{0,63}", version) or
            not re.fullmatch("[0-9a-f]{64}", review) or not re.fullmatch("[0-9a-f]{64}", pin)):
        raise ValueError("invalid archive installation target")
    os.umask(0o022)
    base = Path("/opt/desktop-apps")
    root = base / app_id
    releases = root / "releases"
    for directory in (base, root, releases):
        directory.mkdir(exist_ok=True)
        st = directory.lstat()
        if not stat.S_ISDIR(st.st_mode) or st.st_uid != 0 or st.st_mode & 0o022:
            raise ValueError("untrusted desktop release directory")
    name = f"{version}-{review}-{pin}"
    current = root / "current"
    with (root / "archive.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        previous = os.readlink(current) if current.is_symlink() else ""
        with tempfile.TemporaryDirectory(prefix=".install-", dir=releases) as stage:
            private = Path(stage)
            with verified_snapshot(stream, private, pin) as snapshot:
                release = unpack(snapshot, private / "tree", command, executables, sandbox)
            target = releases / name
            if not target.exists():
                release.rename(target)
            link = private / "current"
            link.symlink_to("releases/" + name)
            os.replace(link, current)
        for old in releases.iterdir():
            if old != target and "releases/" + old.name != previous and old.is_dir() and not old.is_symlink():
                shutil.rmtree(old)


if __name__ == "__main__":
    app_id, version, review, pin, command, executables, sandbox = sys.argv[1:]
    publish(sys.stdin.buffer, app_id, version, review, pin, json.loads(command)[0], json.loads(executables) or [], sandbox)
