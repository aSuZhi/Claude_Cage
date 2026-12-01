"""Read or conditionally publish the stopped Desktop's encrypted GNOME login collection."""
import fcntl
import hashlib
import os
import re
import secrets
import stat
import subprocess
import sys

LIMIT = 16 << 20
NAME = "login.keyring"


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


def directory(relative):
    flags = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
    fd = os.open(os.environ["HOME"], flags)
    try:
        for part in relative.split("/"):
            child = os.open(part, flags, dir_fd=fd)
            os.close(fd)
            fd = child
        return fd
    except BaseException:
        os.close(fd)
        raise


def snapshot(fd):
    n = os.open(NAME, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=fd)
    with os.fdopen(n, "rb") as f:
        st = os.fstat(n)
        if not stat.S_ISREG(st.st_mode) or st.st_uid != os.getuid() or not 0 < st.st_size <= LIMIT:
            raise ValueError("unsafe keyring file")
        raw = f.read(LIMIT + 1)
        if len(raw) != st.st_size:
            raise ValueError("keyring changed during read")
        return raw


def exchange(scope, expected, source, reply):
    unit, relative = target(scope)
    result = subprocess.run(["/usr/bin/systemctl", "show", "--property=ActiveState", "--value", unit + ".service"],
                            stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, timeout=5)
    if result.returncode not in (0, 4) or result.stdout.strip() not in (b"inactive", b"failed"):
        raise ValueError("close the Desktop before migrating its keyring")
    try:
        fd = directory(relative)
    except FileNotFoundError:
        if expected != "read":
            raise
        reply.write(b"0")
        return
    try:
        fcntl.flock(fd, fcntl.LOCK_EX)
        try:
            raw = snapshot(fd)
        except FileNotFoundError:
            if expected != "read":
                raise
            reply.write(b"0")
            return
        if expected != "read":
            if hashlib.sha256(raw).hexdigest() != expected:
                raise ValueError("keyring changed before publish")
            data = source.read(LIMIT + 1)
            if len(data) != len(raw):
                raise ValueError("invalid replacement")
            name = ".cage-keyring-" + secrets.token_hex(16)
            stage = os.open(name, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600, dir_fd=fd)
            try:
                with os.fdopen(stage, "wb") as f:
                    f.write(data)
                    f.flush()
                    os.fsync(f.fileno())
                if snapshot(fd) != raw:
                    raise ValueError("keyring changed during migration")
                os.replace(name, NAME, src_dir_fd=fd, dst_dir_fd=fd)
                os.fsync(fd)
                raw = snapshot(fd)
            finally:
                try:
                    os.unlink(name, dir_fd=fd)
                except FileNotFoundError:
                    pass
        reply.write(b"1" + raw)
    finally:
        os.close(fd)


if __name__ == "__main__":
    exchange(sys.argv[1], sys.argv[2], sys.stdin.buffer, sys.stdout.buffer)
