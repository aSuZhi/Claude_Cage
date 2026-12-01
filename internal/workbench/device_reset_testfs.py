"""Exercise the Linux reset protocol on Windows with local temporary files.

Only missing POSIX fd syscalls, uid/mode metadata and directory fsync are
adapted. Linux uses the kernel implementations, including renameat2.
"""
import os
import stat
from pathlib import Path
from types import SimpleNamespace


class WindowsFDs:
    O_DIRECTORY, O_NOFOLLOW, O_NONBLOCK = 1 << 27, 1 << 28, 0
    getuid = geteuid = getgid = staticmethod(lambda: 0)

    def __init__(self):
        self.handles, self.modes, self.owners = {}, {}, {}
        self.next_fd = 100000
        self.fsuid = 0

    def __getattr__(self, name):
        return getattr(os, name)

    def lookup(self, name, fd):
        return self.handles[fd]/name if fd is not None else Path(name)

    def mkdir(self, name, mode=0o777, *, dir_fd=None):
        p = self.lookup(name, dir_fd)
        os.mkdir(p)
        self.modes[p.stat().st_ino] = mode

    def stat(self, name, *, dir_fd=None, follow_symlinks=True):
        p = self.lookup(name, dir_fd)
        st = os.stat(p, follow_symlinks=follow_symlinks)
        result = self.info(st)
        if not follow_symlinks and st.st_file_attributes & stat.FILE_ATTRIBUTE_REPARSE_POINT:
            result.st_mode = stat.S_IFLNK | 0o777
        return result

    def info(self, st):
        fields = {k: getattr(st, k) for k in dir(st) if k.startswith("st_")}
        fields["st_mode"] = stat.S_IFMT(st.st_mode) | self.modes.get(st.st_ino, 0o700 if stat.S_ISDIR(st.st_mode) else 0o600)
        fields["st_uid"] = self.owners.get(st.st_ino, 0)
        return SimpleNamespace(**fields)

    def open(self, name, flags, mode=0o777, *, dir_fd=None):
        p = self.lookup(name, dir_fd)
        if flags & self.O_NOFOLLOW and p.exists() and p.lstat().st_file_attributes & stat.FILE_ATTRIBUTE_REPARSE_POINT:
            raise OSError("link at pinned entry")
        if flags & self.O_DIRECTORY:
            if not p.exists():
                raise FileNotFoundError(str(p))
            if not p.is_dir():
                raise NotADirectoryError(str(p))
            self.next_fd += 1
            self.handles[self.next_fd] = p
            return self.next_fd
        fd = os.open(p, (flags & ~self.O_NOFOLLOW) | os.O_BINARY, mode)
        if flags & os.O_CREAT:
            self.modes[os.fstat(fd).st_ino] = mode
            if flags & os.O_EXCL:
                self.owners[os.fstat(fd).st_ino] = self.fsuid
        return fd

    def fstat(self, fd):
        return self.stat(self.handles[fd]) if fd in self.handles else self.info(os.fstat(fd))

    def fchmod(self, fd, mode):
        self.modes[self.fstat(fd).st_ino] = mode

    def fsync(self, fd):
        if fd not in self.handles:
            os.fsync(fd)

    def close(self, fd):
        if fd in self.handles:
            del self.handles[fd]
        else:
            os.close(fd)

    def listdir(self, fd):
        return os.listdir(self.handles.get(fd, fd))

    def rename_unused(self, src, name, dst, target):
        old, new = self.lookup(name,src), self.lookup(target,dst)
        os.rename(old, new)  # Win32 refuses existing destinations
        for fd, path in self.handles.items():
            if path.is_relative_to(old):
                self.handles[fd] = new/path.relative_to(old)

    def replace(self, name, dest, *, src_dir_fd, dst_dir_fd):
        os.replace(self.lookup(name,src_dir_fd), self.lookup(dest,dst_dir_fd))

    def unlink(self, name, *, dir_fd=None):
        path = self.lookup(name,dir_fd)
        try:
            os.unlink(path)
        except PermissionError:  # Windows read-only flag is independent of directory access
            path.chmod(0o600)
            os.unlink(path)

    def rmdir(self, name, *, dir_fd=None):
        os.rmdir(self.lookup(name,dir_fd))
