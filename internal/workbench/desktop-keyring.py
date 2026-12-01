"""Conditionally rewrap a stopped GNOME collection. Only durable snapshots receive a receipt."""
from contextlib import ExitStack, contextmanager
import ctypes
import fcntl
import hashlib
import os
import re
import secrets
import signal
import stat
import subprocess
import sys

LIMIT = 16 << 20
NAME = "login.keyring"
BACKUP = ".cage-rekey-"
class Conflict(ValueError):
    """An observed writer or changed name precludes a migration receipt."""


DIR_FLAGS = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
FILE_FLAGS = os.O_RDONLY | os.O_NONBLOCK | os.O_NOFOLLOW


def target(scope):
    if scope == "default":
        return "cage-claude-desktop", ".local/share/keyrings"
    kind, sep, instance = scope.partition(":")
    if not sep or not re.fullmatch("[0-9a-f]{24}", instance):
        raise ValueError("invalid Desktop instance")
    if kind == "account":
        path = f".local/share/desktop-profiles/{instance}/home/.local/share/keyrings"
    elif kind == "app":
        path = f".local/share/desktop-apps/{instance}/keyring/keyrings"
    else:
        raise ValueError("invalid Desktop kind")
    return "desktop-" + instance, path


def lifecycle(unit):
    base = "/run/cage-desktop-locks"
    parent = os.open(base, DIR_FLAGS)
    try:
        gid = os.getgid()  # fixed control worker runs with the work account's primary GID
        def protected(st):
            return stat.S_ISDIR(st.st_mode) and st.st_uid == 0 and st.st_gid == gid and stat.S_IMODE(st.st_mode) == 0o750
        if not protected(os.fstat(parent)):
            raise ValueError("invalid Desktop lock directory")
        for fd, name, mode in [(7, "all", fcntl.LOCK_SH), (8, unit, fcntl.LOCK_EX)]:
            st = os.fstat(fd)
            if not protected(st) or not os.path.samestat(st, os.stat(name, dir_fd=parent, follow_symlinks=False)):
                raise ValueError("invalid Desktop lifecycle lock")
            fcntl.flock(fd, mode | fcntl.LOCK_NB)
    finally:
        os.close(parent)


def stopped(unit):
    result = subprocess.run(["/usr/bin/systemctl", "show", "--property=ActiveState", "--value", unit + ".service"],
                            stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, timeout=5)
    if result.returncode not in (0, 4) or result.stdout.strip() not in (b"inactive", b"failed"):
        raise Conflict("close the Desktop before migrating its keyring")


def no_users(path, fds):
    ids = []
    for fd in fds:
        st = os.fstat(fd)
        ids.append(f"{st.st_dev}:{st.st_ino}")
    # WRITER_CHECK is immutable source prepended by the embedding controller.
    subprocess.run(["/usr/bin/sudo", "-n", "/usr/bin/env", "-C", "/", "/usr/bin/python3", "-I", "-c",
                    WRITER_CHECK, path, str(os.getpid()), *ids],
                   stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, check=True, timeout=8)


def same_name(fd, parent, name):
    if not os.path.samestat(os.fstat(fd), os.stat(name, dir_fd=parent, follow_symlinks=False)):
        raise Conflict("collection path changed")


def absent(parent, name):
    try:
        os.stat(name, dir_fd=parent, follow_symlinks=False)
    except FileNotFoundError:
        return
    raise Conflict("a missing collection entry appeared")


def sync_path(chain):
    # Persist the nearest existing directory and the entries that lead to it.
    for parent, name, fd in reversed(chain):
        os.fsync(fd)
        same_name(fd, parent, name)


def stamp(st):
    return (st.st_dev, st.st_ino, st.st_size, st.st_mtime_ns, st.st_ctime_ns)


@contextmanager
def collection(fd, name):
    n = os.open(name, FILE_FLAGS, dir_fd=fd)
    with os.fdopen(n, "rb") as file:
        st = os.fstat(n)
        if not stat.S_ISREG(st.st_mode) or st.st_uid != os.getuid() or not 0 < st.st_size <= LIMIT:
            raise ValueError("unsafe keyring file")
        # A read lease also excludes uncooperative in-place writers. If the
        # filesystem cannot guarantee this, leave the old material pending.
        fcntl.fcntl(n, fcntl.F_SETLEASE, fcntl.F_RDLCK)
        same_name(n, fd, name)
        yield file


def snapshot(file):
    fd = file.fileno()
    before = stamp(os.fstat(fd))
    file.seek(0)
    raw = file.read(LIMIT + 1)
    if len(raw) != before[2] or before != stamp(os.fstat(fd)) or fcntl.fcntl(fd, fcntl.F_GETLEASE) != fcntl.F_RDLCK:
        raise Conflict("keyring changed during read")
    identity = hashlib.sha256(repr(before).encode("ascii")).hexdigest()
    return identity + "." + hashlib.sha256(raw).hexdigest(), raw


def rename_new(fd, source, dest):
    # Never overwrite an intervening save. Both names are in one pinned
    # directory. Debian's libc exposes the kernel's RENAME_NOREPLACE.
    rename = ctypes.CDLL(None, use_errno=True).renameat2
    if rename(fd, os.fsencode(source), fd, os.fsencode(dest), 1) != 0:
        error = ctypes.get_errno()
        raise OSError(error, os.strerror(error))


def settle_backup(fd, chain, path):
    # Moving the old name first preserves exactly the inode displaced at the
    # commit boundary. Its name records both hashes for crash recovery.
    backups = [e for e in os.listdir(fd) if e.startswith(BACKUP)]
    if not backups:
        return
    if len(backups) != 1 or not re.fullmatch(BACKUP + r"[0-9a-f]{64}\.[0-9a-f]{64}", backups[0]):
        raise Conflict("conflicting keyring backups; retained both versions")
    backup = backups[0]
    old_hash, new_hash = backup[len(BACKUP):].split(".")
    with collection(fd, backup) as previous, ExitStack() as stack:
        try:
            current = stack.enter_context(collection(fd, NAME))
        except FileNotFoundError:
            no_users(path, [fd, previous.fileno()])
            same_name(previous.fileno(), fd, backup)
            rename_new(fd, backup, NAME)
            os.fsync(previous.fileno())
            sync_path(chain)
            same_name(previous.fileno(), fd, NAME)
            return
        no_users(path, [fd, current.fileno(), previous.fileno()])
        if snapshot(current)[0].split(".")[1] != new_hash or snapshot(previous)[0].split(".")[1] != old_hash:
            raise Conflict("concurrent save; retained collection and its backup")
        os.fsync(current.fileno())
        sync_path(chain)
        same_name(current.fileno(), fd, NAME)
        same_name(previous.fileno(), fd, backup)
        os.unlink(backup, dir_fd=fd)
        os.fsync(fd)


def publish(stack, fd, chain, path, original, expected, raw, data):
    if len(data) != len(raw):
        raise ValueError("invalid replacement")
    stage = ".cage-keyring-" + secrets.token_hex(16)
    backup = BACKUP + expected.split(".")[1] + "." + hashlib.sha256(data).hexdigest()
    n = os.open(stage, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600, dir_fd=fd)
    try:
        with os.fdopen(n, "wb") as out:
            out.write(data)
            out.flush()
            os.fsync(out.fileno())
            staged = os.fstat(out.fileno())
        candidate = stack.enter_context(collection(fd, stage))
        if not os.path.samestat(staged, os.fstat(candidate.fileno())) or snapshot(candidate)[1] != data:
            raise Conflict("staged collection changed")
        same_name(original.fileno(), fd, NAME)
        if snapshot(original)[0] != expected:
            raise Conflict("concurrent keyring change")
        rename_new(fd, NAME, backup)
        try:
            os.fsync(fd)
            same_name(original.fileno(), fd, backup)
            if snapshot(original)[1] != raw:
                raise Conflict("concurrent keyring save")
            rename_new(fd, stage, NAME)
        except BaseException:
            # If another writer won NAME, retain both names for recovery.
            try:
                rename_new(fd, backup, NAME)
            except FileExistsError:
                pass
            os.fsync(fd)
            raise
        same_name(candidate.fileno(), fd, NAME)
        settle_backup(fd, chain, path)
        return candidate
    finally:
        try:
            os.unlink(stage, dir_fd=fd)
        except FileNotFoundError:
            pass


def exchange(scope, expected, source, reply):
    unit, relative = target(scope)
    lifecycle(unit)
    stopped(unit)
    home = os.environ["HOME"]
    path = os.path.join(home, relative)
    with ExitStack() as stack:
        chain = []
        parent = None
        missing = None
        for name in [home, *relative.split("/")]:
            try:
                fd = os.open(name, DIR_FLAGS, dir_fd=parent)
            except FileNotFoundError:
                if parent is None:
                    raise
                missing = name
                break
            stack.callback(os.close, fd)
            chain.append((parent, name, fd))
            parent = fd
        fcntl.flock(parent, fcntl.LOCK_EX | fcntl.LOCK_NB)
        if missing is None:
            settle_backup(parent, chain, path)
            try:
                original = stack.enter_context(collection(parent, NAME))
            except FileNotFoundError:
                missing = NAME
        if missing is not None:
            if expected != "read":
                raise Conflict("collection disappeared")
            no_users(path, [parent] if missing == NAME else [])
            absent(parent, missing)
            sync_path(chain)
            absent(parent, missing)
            receipt, raw = "absent", b""
        else:
            no_users(path, [parent, original.fileno()])
            receipt, raw = snapshot(original)
            if expected != "read":
                if expected != receipt:
                    raise Conflict("source identity or digest changed")
                data = source.read(LIMIT + 1)
                original = publish(stack, parent, chain, path, original, expected, raw, data)
                receipt, raw = snapshot(original)
                if raw != data:
                    raise Conflict("published keyring changed")
            os.fsync(original.fileno())
            sync_path(chain)
            same_name(original.fileno(), parent, NAME)
            if snapshot(original)[0] != receipt:
                raise Conflict("keyring changed before durability receipt")
        # The lock excludes managed launchers. Recheck the actual unit and
        # namespace too, before accepting data from a pre-upgrade instance.
        stopped(unit)
        for ancestor, name, fd in chain:
            same_name(fd, ancestor, name)
        if missing is not None:
            absent(parent, missing)
        else:
            same_name(original.fileno(), parent, NAME)
        reply.write(f"CAGE-KEYRING/2 {scope} {receipt}\n".encode("ascii") + raw)


if __name__ == "__main__":
    signal.signal(signal.SIGIO, signal.SIG_IGN)
    try:
        exchange(sys.argv[1], sys.argv[2], sys.stdin.buffer, sys.stdout.buffer)
    except (Conflict, FileExistsError, BlockingIOError, subprocess.CalledProcessError):
        sys.exit("CAGE_KEYRING_CONFLICT")
