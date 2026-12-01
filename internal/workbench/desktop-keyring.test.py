"""Inject failures at POSIX fd/rename/fsync boundaries of the shipped exchange."""
import errno
import hashlib
import io
import os
from pathlib import Path
import posixpath
import stat
import subprocess
import tempfile
import sys
from types import SimpleNamespace
import unittest
from unittest.mock import patch


class Inode:
    def __init__(self, ino, mode, uid):
        self.ino, self.mode, self.uid, self.gid = ino, mode, uid, 1000
        self.data = b""
        self.change = 1

    def info(self):
        return SimpleNamespace(st_dev=1, st_ino=self.ino, st_uid=self.uid, st_gid=self.gid, st_mode=self.mode,
                               st_size=len(self.data), st_ctime_ns=self.change, st_mtime_ns=self.change)


class File(io.BytesIO):
    def __init__(self, fs, fd, mode):
        self.fs, self.fd, self.writable_file = fs, fd, mode == "wb"
        super().__init__(fs.opened[fd][1].data)

    def flush(self):
        if self.writable_file:
            self.fs.opened[self.fd][1].data = self.getvalue()
        super().flush()

    def fileno(self):
        return self.fd

    def close(self):
        if not self.closed:
            self.flush()
            self.fs.close(self.fd)
        super().close()


class Kernel:
    # Directory entries, opened inodes and persisted entries are independent.
    path = posixpath
    O_WRONLY, O_CREAT, O_EXCL = 1, 2, 4
    F_SETLEASE, F_GETLEASE, F_RDLCK = 17, 18, 0
    LOCK_SH, LOCK_EX, LOCK_NB = 1, 2, 4
    getgid = staticmethod(lambda: 1000)
    getuid = staticmethod(lambda: 1000)
    getpid = staticmethod(lambda: 51)

    def __init__(self):
        self.names, self.opened, self.locks = {}, {}, {}
        self.next_fd, self.next_ino = 20, 100
        self.syncs, self.before_rename, self.sync_failure = [], None, None
        self.home = "/home/fixture"
        self.environ = {"HOME": self.home}
        for path in (self.home, self.home+"/.local", self.home+"/.local/share", self.home+"/.local/share/keyrings"):
            self.make(path, stat.S_IFDIR | 0o700)
        self.make("/run/cage-desktop-locks", stat.S_IFDIR | 0o750, 0)
        for fd, leaf in ((7, "all"), (8, "cage-claude-desktop")):
            path = "/run/cage-desktop-locks/" + leaf
            self.opened[fd] = (path, self.make(path, stat.S_IFDIR | 0o750, 0))
        self.parent = self.home+"/.local/share/keyrings"
        self.name = self.parent+"/login.keyring"
        self.durable = None

    def make(self, path, mode=stat.S_IFREG | 0o600, uid=1000, data=b""):
        self.next_ino += 1
        node = self.names[path] = Inode(self.next_ino, mode, uid)
        node.data = data
        return node

    def resolve(self, path, fd):
        return posixpath.join(self.opened[fd][0], path) if fd is not None else path

    def node(self, path):
        if path not in self.names:
            raise FileNotFoundError(errno.ENOENT, path)
        return self.names[path]

    def open(self, path, flags, mode=0o600, *, dir_fd=None):
        path = self.resolve(path, dir_fd)
        if flags & self.O_CREAT:
            if path in self.names:
                raise FileExistsError(path)
            self.make(path, stat.S_IFREG | mode)
        self.next_fd += 1
        self.opened[self.next_fd] = (path, self.node(path))
        return self.next_fd

    def close(self, fd):
        del self.opened[fd]

    def fdopen(self, fd, mode):
        return File(self, fd, mode)

    def fstat(self, fd):
        return self.opened[fd][1].info()

    def stat(self, path, *, dir_fd=None, follow_symlinks=False):
        return self.node(self.resolve(path,dir_fd)).info()

    def listdir(self, fd):
        return [posixpath.basename(p) for p in self.names if posixpath.dirname(p)==self.opened[fd][0]]

    def flock(self, fd, mode):
        self.locks[fd] = mode

    def fcntl(self, fd, op, kind=None):
        return self.F_RDLCK

    def rename(self, fd, src, dst):
        src, dst = self.resolve(src,fd), self.resolve(dst,fd)
        if self.before_rename:
            self.before_rename(src,dst)
        if dst in self.names:
            raise FileExistsError(dst)
        node = self.names[dst] = self.names.pop(src)
        node.change += 1

    def unlink(self, name, *, dir_fd):
        path = self.resolve(name,dir_fd)
        self.node(path)
        del self.names[path]

    def fsync(self, fd):
        path,node = self.opened[fd]
        if self.sync_failure and self.sync_failure(path):
            raise OSError(errno.EIO, "injected sync failure")
        self.syncs.append((path,node.ino))
        if path==self.parent:
            self.durable = self.names.get(self.name)


class ExchangeTest(unittest.TestCase):
    def setUp(self):
        self.fs = Kernel()
        self.mod = {"__name__":"fixture"}
        # Only platform primitives are replaced. The control protocol, pinning,
        # recovery, digest calculation and ordering all use the shipped code.
        with patch.dict(sys.modules, {"fcntl":self.fs}), patch.object(os,"O_NOFOLLOW",0,create=True), patch.object(os,"O_DIRECTORY",0,create=True), patch.object(os,"O_NONBLOCK",0,create=True):
            exec(compile(Path(__file__).with_name("desktop-keyring.py").read_bytes(),"desktop-keyring.py","exec"),self.mod)
        self.mod.update(os=self.fs, DIR_FLAGS=0, FILE_FLAGS=0, rename_new=self.fs.rename, stopped=self.stopped,
                        no_users=self.no_users)
        self.busy = False
        self.fs.make(self.fs.name,data=b"old")

    def stopped(self, unit):
        self.assertIn(7,self.fs.locks)
        self.assertIn(8,self.fs.locks)
        self.assertEqual(unit,"cage-claude-desktop")

    def no_users(self, path, identities):
        self.assertEqual(path,self.fs.parent)
        if self.busy:
            raise RuntimeError("writer is active")

    def call(self, expected="read", data=b""):
        self.reply = io.BytesIO()
        self.mod["exchange"]("default",expected,io.BytesIO(data),self.reply)
        header, raw = self.reply.getvalue().split(b"\n",1)
        magic, scope, token = header.decode().split()
        self.assertEqual((magic,scope),("CAGE-KEYRING/2","default"))
        return token, raw

    def test_published_but_not_durable_retry(self):
        fs = self.fs
        old, _ = self.call()
        original = fs.node(fs.name)
        self.assertIs(fs.durable,original)
        fs.sync_failure = lambda path: path==fs.parent and fs.name in fs.names and fs.node(fs.name).data==b"new"
        with self.assertRaises(OSError):
            self.call(old,b"new")
        self.assertEqual(self.reply.getvalue(),b"")
        self.assertEqual(fs.node(fs.name).data,b"new")
        self.assertIsNot(fs.durable,fs.node(fs.name))
        with self.assertRaises(OSError):
            self.call()
        self.assertEqual(self.reply.getvalue(),b"")
        fs.sync_failure = None
        fs.syncs.clear()
        self.assertEqual(self.call()[1],b"new")
        self.assertIn((fs.name,fs.node(fs.name).ino),fs.syncs)
        self.assertIn((fs.parent,fs.node(fs.parent).ino),fs.syncs)
        self.assertIs(fs.durable,fs.node(fs.name))
        self.assertFalse(any(".cage-rekey-" in k for k in fs.names))

    def test_writer_wins_and_displaced_file_survives(self):
        fs = self.fs
        for before_claim in (True,False):
            with self.subTest(before_claim=before_claim):
                self.setUp()
                fs = self.fs
                old, _ = self.call()
                def race(src, dst):
                    if (before_claim and src==fs.name) or (not before_claim and dst==fs.name):
                        fs.before_rename = None
                        fs.make(fs.name,data=b"concurrent-save")
                fs.before_rename = race
                with self.assertRaises((ValueError,OSError)):
                    self.call(old,b"new")
                self.assertEqual(self.reply.getvalue(),b"")
                self.assertEqual(fs.node(fs.name).data,b"concurrent-save")
                if not before_claim:
                    self.assertTrue(any(v.data==b"old" and ".cage-rekey-" in k for k,v in fs.names.items()))
                    with self.assertRaises(ValueError):
                        self.call()

    def test_power_loss_with_only_displaced_name_durable(self):
        fs = self.fs
        token, raw = self.call()
        backup = fs.parent + "/.cage-rekey-" + token.split(".")[1] + "." + hashlib.sha256(b"new").hexdigest()
        previous = fs.names[backup] = fs.names.pop(fs.name)
        # The durable namespace no longer has the primary name. Its original
        # inode must be restored before the helper can attest absence.
        self.assertEqual(self.call()[1], raw)
        self.assertIs(fs.durable, previous)
        self.assertNotIn(backup, fs.names)

    def test_missing_parent_and_same_content_wrong_identity(self):
        fs = self.fs
        old, _ = self.call()
        fs.make(fs.name,data=b"old")
        with self.assertRaises(ValueError):
            self.call(old,b"new")
        del fs.names[fs.name],fs.names[fs.parent]
        nearest = posixpath.dirname(fs.parent)
        fs.sync_failure = lambda p:p==nearest
        with self.assertRaises(OSError):
            self.call()
        self.assertEqual(self.reply.getvalue(),b"")
        fs.sync_failure = None
        self.assertEqual(self.call(),("absent",b""))
        self.assertIn((nearest,fs.node(nearest).ino),fs.syncs)

    def test_active_writer_or_untrusted_lock_blocks_even_read(self):
        self.busy = True
        with self.assertRaises(RuntimeError):
            self.call()
        self.assertEqual(self.reply.getvalue(),b"")
        self.busy = False
        self.fs.opened[8][1].uid = 1000
        with self.assertRaises(ValueError):
            self.call()


    def test_lifecycle_scope_requires_exact_work_group_and_no_other_access(self):
        for path in ("/run/cage-desktop-locks", "/run/cage-desktop-locks/all", "/run/cage-desktop-locks/cage-claude-desktop"):
            node = self.fs.names[path]
            for field, value in (("mode",stat.S_IFDIR|0o755), ("gid",1001), ("uid",1001)):
                with self.subTest(path=path, field=field):
                    orig = getattr(node,field)
                    setattr(node,field,value)
                    with self.assertRaises(ValueError):
                        self.call()
                    self.assertEqual(self.reply.getvalue(), b"")
                    setattr(node,field,orig)


class ProcessOwnershipTest(unittest.TestCase):
    def setUp(self):
        self.mod = {"__name__": "fixture"}
        with patch.dict(sys.modules, {"pwd": SimpleNamespace(getpwuid=lambda uid: SimpleNamespace(pw_dir="/home/fixture"))}):
            exec(compile(Path(__file__).with_name("desktop-keyring-users.py").read_bytes(), "inspect.py", "exec"), self.mod)

    def test_idle_daemon_with_no_open_files_is_still_an_owner(self):
        with tempfile.TemporaryDirectory() as tmp:
            base = Path(tmp)
            (base / "comm").write_text("gnome-keyring-d")
            (base / "status").write_text("Uid: 1000 1000 1000 1000\n")
            (base / "environ").write_bytes(b"HOME=/home/fixture\0XDG_DATA_HOME=/app/instance1\0")
            with patch.object(os.path,"normpath",posixpath.normpath), patch.object(os.path,"isabs",posixpath.isabs), self.assertRaisesRegex(RuntimeError, "daemon"):
                self.mod["inspect_process"](str(base), "/app/instance1/keyrings", set())

    @unittest.skipUnless(sys.platform == "linux", "requires real Linux procfs")
    def test_open_file_blocks_even_under_another_name(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            original = root / "keyrings" / "login.keyring"
            original.parent.mkdir()
            original.write_bytes(b"fixture")
            alias = root / "alias"
            os.link(original, alias)
            with subprocess.Popen([sys.executable, "-I", "-c",
                    "import sys; f=open(sys.argv[1], 'rb'); print('ready',flush=True); sys.stdin.read()",
                    str(alias)], stdin=subprocess.PIPE, stdout=subprocess.PIPE) as other:
                try:
                    self.assertEqual(other.stdout.readline(), b"ready\n")
                    ids = {(original.stat().st_dev, original.stat().st_ino)}
                    with self.assertRaisesRegex(RuntimeError, "in use"):
                        self.mod["inspect_process"](f"/proc/{other.pid}", str(original.parent), ids)
                finally:
                    other.stdin.close()

    @unittest.skipUnless(sys.platform == "linux" and os.geteuid() == 0, "requires Linux root to switch service UIDs")
    def test_other_uid_cannot_open_group_lifecycle_descriptors(self):
        import pwd
        import fcntl
        uid = pwd.getpwnam("nobody").pw_uid
        with tempfile.TemporaryDirectory() as tmp:
            os.chmod(tmp, 0o755)
            root = Path(tmp)/"locks"
            root.mkdir(mode=0o750)
            work_gid = 18432
            os.chown(root, 0, work_gid)
            for name in ("all", "cage-claude-desktop", "cage-claude-desktop.transition"):
                lock = root/name
                lock.mkdir(mode=0o750)
                os.chown(lock, 0, work_gid)
                for gid, allowed in ((work_gid, True), (work_gid+1, False)):
                    child = os.fork()
                    if child == 0:
                        try:
                            os.setgroups([])
                            os.setgid(gid)
                            os.setuid(uid)
                            fd = os.open(lock, os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
                            fcntl.flock(fd, fcntl.LOCK_EX|fcntl.LOCK_NB)
                        except PermissionError:
                            os._exit(1 if allowed else 0)
                        except BaseException:
                            os._exit(2)
                        os._exit(0 if allowed else 1)
                    self.assertEqual(os.waitpid(child,0)[1],0)

    @unittest.skipUnless(sys.platform == "linux", "requires Linux flock")
    def test_running_service_and_migration_are_mutually_exclusive(self):
        with tempfile.TemporaryDirectory() as tmp:
            # Real inode locks. Map only the protected root and owner to a
            # temporary directory, without sudo or a real Desktop.
            base = Path(tmp)
            namefile = base/"work-user"
            import pwd
            namefile.write_text(pwd.getpwuid(os.getuid()).pw_name+"\n")
            locks = base/"locks"
            locks.mkdir(mode=0o750)
            helper = (Path(__file__).parent.parent / "cage/desktop-lifecycle.sh").read_text()
            helper = helper.replace("/run/cage-desktop-locks", str(locks)).replace("/usr/local/lib/cage-control/work-user",str(namefile)).replace('"0:$work_gid:750"', f'"{os.getuid()}:$work_gid:750"')
            for unit in ("cage-claude-desktop", "desktop-"+"1"*24, "desktop-"+"2"*24):
                for name in ("all", unit, unit+".transition"):
                    (locks/name).mkdir(mode=0o750, exist_ok=True)
                cmd = ["/bin/bash", "--noprofile", "--norc", "-p", "-c"]
                for first, second in (("service","migrate"),("migrate","service")):
                    with subprocess.Popen(cmd+[helper+'\ncage_lock_desktop "$1" "$2" || exit 1; echo ready; read -r done',
                                               "sh",unit,first], stdin=subprocess.PIPE,stdout=subprocess.PIPE) as held:
                        try:
                            self.assertEqual(held.stdout.readline(),b"ready\n")
                            result=subprocess.run(cmd+[helper+'\ncage_lock_desktop "$1" "$2"', "sh",unit,second],timeout=3)
                            self.assertNotEqual(result.returncode,0)
                        finally:
                            held.stdin.close()


if __name__ == "__main__":
    unittest.main()
