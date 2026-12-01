"""Linux descriptor-relative storage used by the root device reset helper."""
import ctypes
import json
import os
import secrets
import stat
from contextlib import contextmanager, ExitStack

MANIFEST_LIMIT = 256 << 10


class Refused(Exception):
    pass


def component(name):
    if not isinstance(name, str) or name in ("", ".", "..") or "/" in name or "\\" in name or "\0" in name:
        raise Refused("unsafe_component")
    return name


def rename_unused(src, name, dst, target):
    # renameat2 never displaces a newer save, even if it appears after stat.
    component(name)
    component(target)
    rename = ctypes.CDLL(None, use_errno=True).renameat2
    if rename(src, os.fsencode(name), dst, os.fsencode(target), 1):
        error = ctypes.get_errno()
        raise OSError(error, os.strerror(error))


class Directory:
    def __init__(self, fd, parent=None, name=None):
        self.fd, self.parent, self.name = fd, parent, name
        self.mount = parent.mount if parent is not None else None

    def authorize_mount(self):
        self.mount = (os.fstat(self.fd).st_dev, mount_id(self.fd))
        return self

    def check_mount(self, fd, st):
        if self.mount is not None and (st.st_dev, mount_id(fd)) != self.mount:
            raise Refused("mounted_profile_entry")

    @contextmanager
    def regular(self, name, expected):
        flags = getattr(os, "O_PATH", os.O_RDONLY) | os.O_NOFOLLOW | getattr(os, "O_NONBLOCK", 0)
        fd = os.open(component(name), flags, dir_fd=self.fd)
        try:
            pinned = os.fstat(fd)
            self.check_mount(fd, pinned)
            if not stat.S_ISREG(pinned.st_mode) or not os.path.samestat(expected, pinned):
                raise Refused("changed_profile_entry")
            yield fd
        finally:
            os.close(fd)

    def verify(self):
        if self.parent is not None:
            self.parent.verify()
            st = os.stat(self.name, dir_fd=self.parent.fd, follow_symlinks=False)
            if not os.path.samestat(st, os.fstat(self.fd)):
                raise Refused("directory_changed")

    def sync(self):
        current = self
        while current is not None:
            os.fsync(current.fd)
            current.verify()
            current = current.parent

    def stat(self, name):
        self.verify()
        return os.stat(component(name), dir_fd=self.fd, follow_symlinks=False)

    def names(self):
        self.verify()
        return os.listdir(self.fd)

    @contextmanager
    def child(self, name, uid, *, private=False, create=False, gid=None):
        component(name)
        created = False
        self.verify()
        if create:
            try:
                os.mkdir(name, 0o700, dir_fd=self.fd)
                created = True
            except FileExistsError:
                pass
        fd = os.open(name, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=self.fd)
        try:
            child = Directory(fd, self, name)
            child.verify()
            st = os.fstat(fd)
            self.check_mount(fd, st)
            if created and uid != st.st_uid:
                # Never chown an object substituted in a writable parent.
                raise Refused("unsafe_created_owner")
            if (st.st_uid != uid or gid is not None and st.st_gid != gid or
                    private and stat.S_IMODE(st.st_mode) != 0o700):
                raise Refused("unsafe_directory_owner_or_mode")
            if created:
                child.sync()
            yield child
        finally:
            os.close(fd)

    def read_manifest(self, owner, name="manifest.json"):
        fd = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=self.fd)
        with os.fdopen(fd, "rb") as f:
            before = os.fstat(fd)
            self.check_mount(fd, before)
            mode = before.st_mode
            unsafe_mode = (mode & 0o022 or mode & 0o600 != 0o600) if name == "manifest.json.tmp" else mode & 0o077
            if not stat.S_ISREG(mode) or before.st_uid != owner or before.st_nlink != 1 or unsafe_mode or before.st_size > MANIFEST_LIMIT:
                raise Refused("unsafe_manifest")
            raw = f.read(MANIFEST_LIMIT + 1)
            after = self.stat(name)
            if len(raw) != before.st_size or not os.path.samestat(before, after) or before.st_ctime_ns != after.st_ctime_ns:
                raise Refused("manifest_changed")
            def unique_members(pairs):
                values = dict(pairs)
                if len(values) != len(pairs):
                    raise Refused("duplicate_manifest_member")
                return values
            return json.loads(raw, object_pairs_hook=unique_members), before

    def manifest_stage(self, name, owner):
        st = self.stat(name)
        if not stat.S_ISREG(st.st_mode):
            raise Refused("unsafe_manifest_stage")
        with self.regular(name, st) as fd:
            pinned = os.fstat(fd)
            if (pinned.st_uid != owner or pinned.st_nlink != 1 or pinned.st_mode & 0o077
                    or pinned.st_size > MANIFEST_LIMIT or pinned.st_ctime_ns != st.st_ctime_ns):
                raise Refused("unsafe_manifest_stage")
            return pinned

    def check_journal_name(self, name, expected):
        try:
            current = os.stat(name, dir_fd=self.fd, follow_symlinks=False)
        except FileNotFoundError:
            if expected is None:
                return
            raise Refused("manifest_stage_changed")
        if expected is None or not os.path.samestat(expected, current) or expected.st_ctime_ns != current.st_ctime_ns:
            raise Refused("manifest_stage_changed")

    def unlink_stages(self, files, owner):
        self.verify()
        with file_identity(owner):
            for name, st in files.items():
                self.check_journal_name(name, st)
                os.unlink(name, dir_fd=self.fd)
        if files:
            self.sync()

    def write_manifest(self, data, uid):
        raw = json.dumps(data, ensure_ascii=False, separators=(",", ":")).encode("utf-8")
        if len(raw) > MANIFEST_LIMIT:
            raise Refused("manifest_too_large")
        stage = ".manifest-" + secrets.token_hex(16)
        self.verify()
        # For a work-owned legacy batch use its own fsuid throughout the
        # update. No privileged write/chown occurs in the user's directory.
        with file_identity(uid):
            fd = os.open(stage, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600, dir_fd=self.fd)
            with os.fdopen(fd, "wb") as f:
                f.write(raw)
                f.flush()
                os.fsync(f.fileno())
                pinned = os.fstat(fd)
                self.check_mount(fd, pinned)
                named = os.stat(stage, dir_fd=self.fd, follow_symlinks=False)
                if (not os.path.samestat(pinned, named) or pinned.st_ctime_ns != named.st_ctime_ns
                        or pinned.st_nlink != 1 or pinned.st_uid != uid or pinned.st_mode & 0o077):
                    raise Refused("manifest_changed")
            # A failed replace leaves its provisional journal for the same
            # validated cleanup as a process interruption.
            os.replace(stage, "manifest.json", src_dir_fd=self.fd, dst_dir_fd=self.fd)
        self.sync()


@contextmanager
def file_identity(uid):
    if uid == os.geteuid():
        yield
        return
    change = ctypes.CDLL(None).setfsuid
    import pwd
    group = ctypes.CDLL(None).setfsgid
    gid = pwd.getpwuid(uid).pw_gid
    old_group = group(gid)
    previous = change(uid)
    try:
        if change(-1) != uid or group(-1) != gid:
            raise Refused("cannot_assume_file_owner")
        yield
    finally:
        change(previous)
        group(old_group)
        if change(-1) != previous or group(-1) != old_group:
            raise Refused("cannot_restore_file_owner")


@contextmanager
def anchored(path, uid, ancestor_uid, *, create=False, private=False, gid=None):
    if not path.is_absolute() or ".." in path.parts or len(path.parts) < 2:
        raise Refused("unsafe_root_path")
    fd = os.open(path.anchor, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    with ExitStack() as stack:
        stack.callback(os.close, fd)
        parent = Directory(fd)
        for name in path.parts[1:-1]:
            parent = stack.enter_context(parent.child(name, ancestor_uid))
            if os.fstat(parent.fd).st_mode & 0o022:
                raise Refused("writable_root_ancestor")
        root = stack.enter_context(parent.child(path.name, uid, private=private, create=create, gid=gid))
        yield root.authorize_mount()


@contextmanager
def relative_parent(base, parts, uid, *, create=False):
    with ExitStack() as stack:
        parent = base
        for name in parts[:-1]:
            # New directories in a restored profile belong to the actual
            # account immediately, even if its cooperating processes restart.
            with file_identity(uid):
                parent = stack.enter_context(parent.child(name, uid, create=create))
        yield parent, component(parts[-1])


def check_payload(st, owner):
    if st.st_uid != owner or not (stat.S_ISDIR(st.st_mode) or stat.S_ISREG(st.st_mode) and st.st_nlink == 1):
        raise Refused("foreign_or_linked_recovery_payload")


def move_entry(src, name, dst, target, owner):
    before = src.stat(name)
    check_payload(before, owner)
    for _ in walk_entry(src, name, owner=owner):
        pass
    dst.verify()
    rename_unused(src.fd, name, dst.fd, target)
    moved = dst.stat(target)
    try:
        check_payload(moved, owner)
        if not os.path.samestat(before, moved):
            raise Refused("moved_entry_changed")
        for _ in walk_entry(dst, target, owner=owner):
            pass
        current = dst.stat(target)
        check_payload(current, owner)
        if not os.path.samestat(moved, current):
            raise Refused("moved_entry_changed")
    except BaseException:
        # A replaced/nested entry cannot be published as a successful
        # restoration. Preserve competing names if the source has reappeared.
        if not os.path.samestat(moved, dst.stat(target)):
            raise Refused("concurrent_restore_kept")
        rename_unused(dst.fd, target, src.fd, name)
        src.sync()
        dst.sync()
        raise
    dst.sync()
    src.sync()


def mount_id(fd):
    with open(f"/proc/self/fdinfo/{fd}", encoding="ascii") as info:
        return next(int(line.split()[1]) for line in info if line.startswith("mnt_id:"))


def walk_entry(parent, name, *, remove=False, owner=None, budget=None):
    # Directory traversal and unlink/rmdir never follow symlinks. Reject
    # mounted subtrees before descending or deleting their contents.
    if budget is None:
        budget = [500000]
    budget[0] -= 1
    if budget[0] < 0:
        raise Refused("tree_too_large")
    st = parent.stat(name)
    if owner is not None:
        check_payload(st, owner)
    if parent.mount is None or st.st_dev != parent.mount[0]:
        raise Refused("mounted_profile_entry")
    if stat.S_ISDIR(st.st_mode):
        with parent.child(name, st.st_uid) as child:
            if not os.path.samestat(st, os.fstat(child.fd)):
                raise Refused("changed_profile_entry")
            yield st
            for item in child.names():
                yield from walk_entry(child, item, remove=remove, owner=owner, budget=budget)
            child.verify()
        if remove:
            os.rmdir(name, dir_fd=parent.fd)
    elif stat.S_ISREG(st.st_mode):
        with parent.regular(name, st) as fd:
            pinned = os.fstat(fd)
            if owner is not None:
                check_payload(pinned, owner)
            yield pinned
        if remove:
            current = parent.stat(name)
            if not os.path.samestat(pinned, current) or current.st_nlink != 1:
                raise Refused("discard_entry_changed")
            os.unlink(name, dir_fd=parent.fd)
    else:
        yield st


def discard(parent, name, owner):
    for _ in walk_entry(parent, name, remove=True, owner=owner):
        pass
    parent.sync()
