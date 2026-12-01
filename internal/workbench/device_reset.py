"""Fixed-capability guest device reset and recoverable profile cleanup.

Only main() chooses production roots on the guest. Requests select opaque target
IDs and validated public identifiers, never arbitrary paths or shell commands.
"""
from contextlib import ExitStack, contextmanager
import json
import os
from pathlib import Path
import re
import shutil
import stat
import subprocess
import sys
import time
import uuid

# The shipped isolated interpreter receives device_reset_files inline. Local
# test and maintenance imports can also load the adjacent source module.
if "Directory" not in globals():
    from device_reset_files import (Directory, Refused, anchored, check_payload, discard,
                                    file_identity, move_entry, relative_parent, rename_unused, walk_entry)

BATCH_RE = re.compile(r"^[0-9a-f]{32}\Z")
HOST_RE = re.compile(r"^[A-Za-z](?:[A-Za-z0-9-]{0,13}[A-Za-z0-9])?\Z")
MACHINE_ID_RE = re.compile(r"^[0-9a-f]{32}\Z")
MAC_RE = re.compile(r"^[0-9a-fA-F]{2}(?::[0-9a-fA-F]{2}){5}\Z")
EXT_SUFFIX_RE = re.compile(r"^[a-f0-9]{16}\Z")
ACCOUNT_DESKTOP_UNIT_RE = re.compile(r"^desktop-[0-9a-f]{24}\.service\Z")

TARGETS = [
    {
        "id": "browser_profile",
        "title": "浏览器完整资料与登录态",
        "description": "Cookie、LocalStorage、IndexedDB、浏览器设备 ID（Local State）、历史与登录配置",
        "affects_identity": True,
        "default_selected": True,
    },
    {
        "id": "claude_code",
        "title": "Claude Code 登录与设备状态",
        "description": "CLI 认证凭据、用户/设备标识与本地缓存",
        "affects_identity": True,
        "default_selected": True,
    },
    {
        "id": "claude_desktop",
        "title": "Claude Desktop 登录与应用数据",
        "description": "桌面端 Cookie、存储、GPU 缓存与本地设备状态",
        "affects_identity": True,
        "default_selected": True,
    },
    {
        "id": "editor_state",
        "title": "内置编辑器状态与缓存",
        "description": "工作区界面布局、最近打开记录与编辑器缓存（不影响项目文件）",
        "affects_identity": False,
        "default_selected": True,
    },
    {
        "id": "system_traces",
        "title": "终端历史与系统临时痕迹",
        "description": "Shell 命令历史、临时状态与旧控制扩展目录",
        "affects_identity": False,
        "default_selected": True,
    },
]
TARGET_IDS = {t["id"] for t in TARGETS}


def target_paths(work_home: Path, browser_home: Path):
    return {
        "browser_profile": [
            (browser_home, browser_home / "profile"),
            (browser_home, browser_home / "LoginProfiles"),
            (browser_home, browser_home / "phone-profiles"),
            (browser_home, browser_home / "workbench-state.json"),
            (browser_home, browser_home / ".cache" / "chromium"),
        ],
        "claude_code": [
            (work_home, work_home / ".claude"),
            (work_home, work_home / ".claude.json"),
            (work_home, work_home / ".claude-accounts"),
            (work_home, work_home / ".local" / "share" / "cage" / "claude-accounts"),
            (work_home, work_home / ".cache" / "claude-cli-nodejs"),
            (work_home, work_home / ".cache" / "claude"),
        ],
        "claude_desktop": [
            (work_home, work_home / ".config" / "Claude"),
            (work_home, work_home / ".cache" / "Claude"),
            (work_home, work_home / ".local" / "share" / "Claude"),
            (work_home, work_home / ".local" / "share" / "desktop-profiles"),
            (work_home, work_home / ".local" / "share" / "keyrings"),
        ],
        "editor_state": [
            (work_home, work_home / ".local" / "share" / "code-server"),
            (work_home, work_home / ".config" / "code-server"),
        ],
        "system_traces": [
            (work_home, work_home / ".bash_history"),
            (work_home, work_home / ".zsh_history"),
            (work_home, work_home / ".local" / "state"),
            (browser_home, browser_home / ".local" / "state"),
        ],
    }


def read_text_safe(path: Path) -> str:
    try:
        return path.read_text(encoding="utf-8", errors="replace").strip()
    except OSError:
        return ""


class DeviceResetter:
    def __init__(
        self,
        work_home: Path,
        browser_home: Path,
        etc_dir: Path = Path("/etc"),
        dbus_dir: Path = Path("/var/lib/dbus"),
        ext_root: Path = Path("/usr/local/lib"),
        live_system: bool = True,
    ):
        self.work_home = work_home
        self.browser_home = browser_home
        self.etc_dir = etc_dir
        self.dbus_dir = dbus_dir
        self.ext_root = ext_root
        self.live_system = live_system
        self.recovery_root = dbus_dir.parent / "cage-device-reset"
        self.legacy_root = work_home / ".device-reset-recovery"
        self.root_uid = os.geteuid()
        self.root_gid = 0 if live_system else os.getgid()
        if live_system:
            import pwd
            accounts = {Path(a.pw_dir): a for a in pwd.getpwall() if a.pw_uid > 0}
            self.owners = {p: accounts[p].pw_uid for p in (work_home, browser_home)}
            self.work_gid = accounts[work_home].pw_gid
            if self.root_uid != 0 or len(set(self.owners.values())) != 2:
                raise Refused("invalid_home_identity")
        else:
            self.owners = {p: self.root_uid for p in (work_home, browser_home)}
            self.work_gid = os.getgid()

    def lock_store(self, root):
        import fcntl
        fcntl.flock(root.fd, fcntl.LOCK_EX)

    def home(self, path):
        return anchored(path, self.owners[path], self.root_uid)

    @contextmanager
    def stores(self, create=False):
        with ExitStack() as stack:
            work = stack.enter_context(self.home(self.work_home))
            try:
                old = work.stat(self.legacy_root.name)
            except FileNotFoundError:
                old = None
            try:
                root = stack.enter_context(anchored(self.recovery_root, self.root_uid, self.root_uid,
                                          private=True, gid=self.root_gid, create=create))
            except FileNotFoundError:
                if create:
                    raise
                root = None
            roots = []
            if root:
                if self.live_system:
                    self.lock_store(root)
                roots.append((root, self.root_uid, False))
                for name in root.names():
                    if re.fullmatch(r"\.legacy-[a-f0-9]{32}", name):
                        uid = self.control_owner(root, name, True)
                        pinned = stack.enter_context(root.child(name, uid, private=True))
                        roots.append((pinned, uid, True))
            if old is not None:
                if old.st_uid not in (self.root_uid, self.owners[self.work_home]):
                    raise Refused("foreign_legacy_root")
                legacy = stack.enter_context(work.child(self.legacy_root.name, old.st_uid, private=True))
                if not os.path.samestat(old, os.fstat(legacy.fd)) or old.st_uid == self.root_uid and self.live_system and old.st_gid != 0:
                    raise Refused("foreign_legacy_root")
                roots.append((legacy, old.st_uid, True))
            yield roots
            # Bind successful inventories (including durable absence) to the
            # names that are still visible at the end of the operation.
            if old is None or legacy.name != self.legacy_root.name:
                try:
                    work.stat(self.legacy_root.name)
                except FileNotFoundError:
                    pass
                else:
                    raise Refused("legacy_root_changed")
            else:
                legacy.verify()
            if root:
                root.verify()
            else:
                with anchored(self.recovery_root.parent,self.root_uid,self.root_uid) as parent:
                    try:
                        parent.stat(self.recovery_root.name)
                    except FileNotFoundError:
                        pass
                    else:
                        raise Refused("recovery_root_changed")

    def adopt_legacy(self, legacy, protected):
        # Old sudo releases left root-private controls under a renameable
        # HOME. Take custody only after full manifest validation and quiescence.
        if legacy.name.startswith(".legacy-"):
            self.normalize_buckets(legacy)
            return
        if legacy.name != self.legacy_root.name:
            return
        ids = set()
        for st in walk_entry(legacy.parent, legacy.name):
            if not (stat.S_ISDIR(st.st_mode) or stat.S_ISREG(st.st_mode) and st.st_nlink == 1):
                raise Refused("linked_legacy_tree")
            ids.add((st.st_dev, st.st_ino))
        self.check_writers([str(self.legacy_root)], ids)
        work, name = legacy.parent, legacy.name
        imported = ".legacy-" + uuid.uuid4().hex
        legacy.verify()
        rename_unused(work.fd, name, protected.fd, imported)
        legacy.parent, legacy.name = protected, imported
        protected.check_mount(legacy.fd, os.fstat(legacy.fd))
        legacy.mount = protected.mount
        legacy.verify()
        protected.sync()
        work.sync()
        self.normalize_buckets(legacy)

    def control_owner(self, parent, name, legacy):
        uid = parent.stat(name).st_uid
        if uid != self.root_uid and not (legacy and uid == self.owners[self.work_home]):
            raise Refused("foreign_recovery_metadata")
        return uid

    @contextmanager
    def bucket(self, batch, kind, legacy, *, normalize=False):
        uid = self.control_owner(batch, kind, legacy)
        with batch.child(kind, uid, private=not legacy) as directory:
            mode = stat.S_IMODE(os.fstat(directory.fd).st_mode)
            if legacy and (mode & 0o700 != 0o700 or mode & ~0o755):
                raise Refused("unsafe_directory_owner_or_mode")
            if normalize and mode != 0o700:
                with file_identity(uid):
                    os.fchmod(directory.fd, 0o700)
                directory.sync()
                if stat.S_IMODE(os.fstat(directory.fd).st_mode) != 0o700:
                    raise Refused("unsafe_directory_owner_or_mode")
            yield directory

    def normalize_buckets(self, root):
        with ExitStack() as stack:
            batches = self.batches(stack, [(root, os.fstat(root.fd).st_uid, True)])
            for _, batch, _, _ in batches.values():
                for kind in set(batch.names()) & TARGET_IDS:
                    with self.bucket(batch, kind, True, normalize=True):
                        pass

    def manifest(self, batch, owner, legacy, *, cleanup=False):
        tmp = "manifest.json.tmp"
        staged = None
        previous = []
        if legacy and tmp in batch.names():
            try:
                data, staged = batch.read_manifest(owner, tmp)
                if (type(data["version"]) != int or data["version"] != 1 or not data["entries"]
                        or type(data["created_at"]) != int or not isinstance(data["previous_hostname"], str)
                        or set(data["item_ids"]) != {e["item_id"] for e in data["entries"]}):
                    raise Refused("invalid_v1_journal")
                committed = None
                if "manifest.json" in batch.names():
                    old, committed = batch.read_manifest(self.control_owner(batch, "manifest.json", True))
                    previous = old["entries"]
                    if (old["version"] != 1 or not isinstance(previous, list)
                            or old["previous_hostname"] != data["previous_hostname"]
                            or len(previous) != len({e["stored"] for e in previous})
                            or set(old["item_ids"]) != {e["item_id"] for e in previous}
                            or not all(entry in data["entries"] for entry in previous)):
                        raise Refused("conflicting_v1_journals")
                stages = self.check_manifest(batch, owner, legacy, data, previous)
                batch.check_journal_name("manifest.json", committed)
                batch.check_journal_name(tmp, staged)
            except (KeyError, TypeError, ValueError, RecursionError, OSError, Refused) as exc:
                raise Refused("ambiguous_legacy_manifest_tmp") from exc
        else:
            data, _ = batch.read_manifest(self.control_owner(batch, "manifest.json", legacy))
            stages = self.check_manifest(batch, owner, legacy, data, None)
        if cleanup:
            if staged is not None:
                batch.write_manifest(data, owner)
                stages[tmp] = staged
            batch.unlink_stages(stages, owner)
        return data

    def check_manifest(self, batch, owner, legacy, data, previous):
        entries, ids = data.get("entries"), data.get("item_ids")
        if (data.get("version") not in (1, 2) or not isinstance(entries, list) or len(entries) > 128
                or not isinstance(ids, list) or any(i not in TARGET_IDS for i in ids)):
            raise Refused("invalid_manifest")
        stored, originals = set(), set()
        for entry in entries:
            kind, key = entry["item_id"], entry["stored"]
            if kind not in ids or not re.fullmatch(re.escape(kind) + r"/[0-9]{1,3}", key):
                raise Refused("invalid_manifest_entry")
            root = {"work": self.work_home, "browser": self.browser_home}.get(entry["root"])
            original = Path(entry["original"])
            paths = target_paths(self.work_home, self.browser_home)[kind]
            if (root, original) not in paths:
                raise Refused("unknown_restore_target")
            if previous is not None:
                if key != f"{kind}/{paths.index((root, original))}":
                    raise Refused("invalid_v1_payload_index")
                if entry not in previous:
                    self.confirm_original_absent(root, original)
            if key in stored or entry["original"] in originals:
                raise Refused("duplicate_restore_target")
            # Validate the entire payload, including hard-to-see nested
            # entries. Privileged restore never takes ownership from a manifest.
            with self.bucket(batch, kind, legacy) as bucket:
                index = key.split("/")[1]
                try:
                    bucket.stat(index)
                except FileNotFoundError:
                    if previous is not None:
                        raise Refused("missing_v1_payload")
                else:
                    self.validate_payload(bucket, index, self.owners[root])
            stored.add(key)
            originals.add(entry["original"])
        stages, observed = {}, set()
        for name in batch.names():
            if name == "manifest.json" or previous is not None and name == "manifest.json.tmp":
                continue
            if re.fullmatch(r"\.manifest-[0-9a-f]{32}", name):
                stages[name] = batch.manifest_stage(name, owner)
                continue
            if name not in TARGET_IDS:
                raise Refused("unlisted_batch_data")
            with self.bucket(batch, name, legacy) as bucket:
                items = {name + "/" + item for item in bucket.names()}
                if not items <= stored:
                    raise Refused("unlisted_batch_payload")
                observed.update(items)
        if previous is not None and observed != stored:
            raise Refused("missing_v1_payload")
        if legacy or data["version"] == 1:
            data.pop("key_generation", None)
            data.pop("clean_scopes", None)
        elif not isinstance(data.get("clean_scopes"), list) or any(not isinstance(s,str) or not re.fullmatch("default|account:[0-9a-f]{24}",s) for s in data["clean_scopes"]):
            raise Refused("invalid_manifest_generation")
        return stages

    def confirm_original_absent(self, root, original):
        with self.home(root) as parent, ExitStack() as stack:
            parts = original.relative_to(root).parts
            for index, name in enumerate(parts):
                try:
                    parent.stat(name)
                except FileNotFoundError:
                    parent.sync()
                    try:
                        parent.stat(name)
                    except FileNotFoundError:
                        return
                    break
                if index == len(parts) - 1:
                    break
                parent = stack.enter_context(parent.child(name, self.owners[root]))
            raise Refused("original_v1_payload_exists")

    def validate_payload(self, parent, name, owner):
        for _ in walk_entry(parent, name, owner=owner):
            pass

    def initialization_files(self, batch, allow_manifest):
        # Only the empty first journal (and its private temporary files) may
        # be discarded. Never descend into an uncommitted directory to clean it.
        files = {}
        for name in batch.names():
            if not (allow_manifest and name == "manifest.json" or re.fullmatch(r"\.manifest-[0-9a-f]{32}", name)):
                return None
            try:
                files[name] = batch.manifest_stage(name, self.root_uid)
            except Refused:
                if allow_manifest:
                    return None
                raise
            if name == "manifest.json":
                try:
                    journal, _ = batch.read_manifest(self.root_uid)
                except ValueError:
                    return None
                if not isinstance(journal, dict) or journal.get("entries") != [] or journal.get("item_ids") != []:
                    return None
        return files

    def clear_initialization(self, batch, files):
        batch.unlink_stages(files, self.root_uid)
        batch.verify()
        os.rmdir(batch.name, dir_fd=batch.parent.fd)
        batch.parent.sync()

    def batches(self, stack, roots, *, cleanup=False):
        found = {}
        for root, owner, legacy in roots:
            for name in root.names():
                if not legacy and re.fullmatch(r"\.legacy-[0-9a-f]{32}", name):
                    continue
                if not legacy and re.fullmatch(r"\.stage-[0-9a-f]{32}", name):
                    with root.child(name, self.root_uid, private=True) as stage:
                        files = self.initialization_files(stage, allow_manifest=True)
                        if files is None:
                            raise Refused("unverified_staged_payload")
                        if cleanup:
                            self.clear_initialization(stage, files)
                        else:
                            stage.sync()
                    continue
                if not BATCH_RE.fullmatch(name) or name in found:
                    raise Refused("ambiguous_recovery_batch")
                batch_owner = self.control_owner(root, name, legacy)
                batch = stack.enter_context(root.child(name, batch_owner, private=True))
                names = batch.names()
                if "manifest.json" not in names:
                    files = self.initialization_files(batch, allow_manifest=False) if not legacy else None
                    if files is not None or not names:
                        if cleanup and not legacy:
                            self.clear_initialization(batch, files)
                        else:
                            batch.sync()
                        continue
                data = self.manifest(batch, batch_owner, legacy, cleanup=cleanup)
                found[name] = (root, batch, batch_owner, data)
        return found

    def list_batches(self):
        result = []
        with self.stores() as roots, ExitStack() as stack:
            for name, (root, _, _, data) in self.batches(stack, roots).items():
                if data["entries"]:
                    size = sum(st.st_size for st in walk_entry(root, name) if stat.S_ISREG(st.st_mode))
                    result.append(dict(id=name, created_at=int(data["created_at"]), count=len(data["item_ids"]),
                                       item_ids=data["item_ids"], bytes=size, previous_hostname=data["previous_hostname"]))
        return sorted(result, key=lambda b: b["created_at"], reverse=True)

    def inspect(self):
        mapping = target_paths(self.work_home, self.browser_home)
        items = []
        for spec in TARGETS:
            size, files, present = 0, 0, False
            for path_root, path in mapping[spec["id"]]:
                try:
                    with self.home(path_root) as base, relative_parent(base, path.relative_to(path_root).parts, self.owners[path_root]) as (parent, name):
                        for st in walk_entry(parent, name):
                            if not stat.S_ISLNK(st.st_mode):
                                present = True
                            if stat.S_ISREG(st.st_mode):
                                files += 1
                                size += st.st_size
                except FileNotFoundError:
                    continue
            items.append(dict(spec, bytes=size, files=files, present=present))
        return dict(version=1, hostname=read_text_safe(self.etc_dir/"hostname"),
                    machine_id_prefix=read_text_safe(self.etc_dir/"machine-id")[:8], items=items,
                    batches=self.list_batches())

    def instance_ids(self, directory):
        ids = set()
        for name in directory.names():
            if re.fullmatch("[0-9a-f]{24}", name):
                with directory.child(name, self.owners[self.work_home]):
                    ids.add(name)
        return ids

    def active_instances(self):
        ids = set()
        with self.home(self.work_home) as home:
            uid = self.owners[self.work_home]
            for name in ("desktop-profiles", "desktop-apps"):
                try:
                    with relative_parent(home, (".local","share",name), uid) as (parent, leaf):
                        with parent.child(leaf, uid) as profiles:
                            ids.update(self.instance_ids(profiles))
                except FileNotFoundError:
                    continue
        return ids

    @contextmanager
    def inventory_directory(self, base, parts):
        """Pin every component and sync the closest existing directory on absence."""
        with ExitStack() as stack:
            parent = base
            for name in parts:
                try:
                    parent = stack.enter_context(parent.child(name, self.owners[self.work_home]))
                except FileNotFoundError:
                    parent.sync()
                    try:
                        parent.stat(name)
                    except FileNotFoundError:
                        yield None
                        return
                    raise Refused("keyring_inventory_changed")
            before = os.fstat(parent.fd)
            yield parent
            parent.sync()
            if before.st_ctime_ns != os.fstat(parent.fd).st_ctime_ns:
                raise Refused("keyring_inventory_changed")

    def archived_collection(self, base, parts):
        with self.inventory_directory(base, parts) as directory:
            # A recovery name can be the only surviving copy after an interruption.
            return directory is not None and any(
                n == "login.keyring" or n.startswith(".cage-rekey-") for n in directory.names())

    def active_scopes(self, home):
        scopes = set()
        with self.inventory_directory(home, (".local", "share")) as share:
            if share is None:
                return scopes
            if self.archived_collection(share, ("keyrings",)):
                scopes.add("default")
            for category, kind, parts in (
                    ("desktop-profiles", "account", ("home", ".local", "share", "keyrings")),
                    ("desktop-apps", "app", ("keyring", "keyrings"))):
                with self.inventory_directory(share, (category,)) as profiles:
                    if profiles is not None:
                        for name in self.instance_ids(profiles):
                            if self.archived_collection(profiles, (name, *parts)):
                                scopes.add(kind + ":" + name)
        return scopes

    def saved_scopes(self, batch, owner, data, *, collections_only=False):
        scopes = set()
        for entry in data["entries"]:
            if entry["item_id"] != "claude_desktop":
                continue
            path = Path(entry["original"])
            if path.name not in ("keyrings", "desktop-profiles"):
                continue
            kind, index = entry["stored"].split("/")
            with self.bucket(batch, kind, batch.parent.name != self.recovery_root.name) as bucket:
                try:
                    with bucket.child(index, self.owners[self.work_home]) as contents:
                        if path.name == "keyrings":
                            if not collections_only or self.archived_collection(contents, ()):
                                scopes.add("default")
                        else:
                            for name in self.instance_ids(contents):
                                parts = (name,"home",".local","share","keyrings")
                                if not collections_only or self.archived_collection(contents, parts):
                                    scopes.add("account:" + name)
                        contents.sync()
                except FileNotFoundError:
                    # An intent is synced before moving a source, or it may
                    # already have been restored. Verify the absence itself.
                    try:
                        bucket.stat(index)
                    except FileNotFoundError:
                        bucket.sync()
                    else:
                        raise
        return scopes

    def history(self, request):
        generation, only = request.get("generation"), request.get("batch", "")
        if not isinstance(generation, str) or not re.fullmatch("[0-9a-f]{64}", generation):
            raise Refused("invalid_generation")
        scopes = set()
        with self.bulk_lock(), self.stores() as roots, ExitStack() as stack:
            batches = self.batches(stack, roots)
            if only and only not in batches:
                raise Refused("batch_not_found")
            for name, (_, batch, owner, data) in batches.items():
                if not only or name == only:
                    stored = self.saved_scopes(batch, owner, data, collections_only=True)
                    if data.get("key_generation") == generation:
                        stored.difference_update(data["clean_scopes"])
                    scopes.update(stored)
                    batch.sync()
            for root, _, _ in roots:
                root.sync()
            # Persist both parent names, including a confirmed missing root.
            with self.home(self.work_home) as home:
                active = self.active_scopes(home)
                home.sync()
            with anchored(self.recovery_root.parent, self.root_uid, self.root_uid) as parent:
                parent.sync()
        return dict(version=1, generation=generation, batch=only, scopes=sorted(scopes),
                    active_scopes=sorted(active))

    def systemctl(self, *args, allowed=(0,)):
        proc = subprocess.run(["/usr/bin/systemctl", *args], capture_output=True, text=True,
                              timeout=55, stdin=subprocess.DEVNULL)
        if proc.returncode not in allowed:
            raise Refused("systemctl_failed:" + args[0])
        return proc

    def units(self):
        listing = self.systemctl("list-units", "--all", "--type=service", "--no-legend", "--plain", "desktop-*.service")
        return sorted({fields[0] for line in listing.stdout.splitlines()
                       if (fields := line.split()) and ACCOUNT_DESKTOP_UNIT_RE.fullmatch(fields[0])})

    def unit_state(self, name):
        proc = self.systemctl("show", "--all", "--property=LoadState,ActiveState,MainPID,ControlPID,ControlGroup", name, allowed=(0, 4))
        fields = dict(line.split("=", 1) for line in proc.stdout.splitlines())
        missing = fields.get("LoadState") == "not-found"
        if (proc.returncode and not missing or fields.get("LoadState") not in ("loaded", "masked", "not-found")
                or not fields.get("ActiveState")):
            raise Refused("unknown_unit_state:" + name)
        quiet = fields["ActiveState"] in ("inactive", "failed")
        if name.endswith(".service") and not missing:
            quiet = quiet and "ControlGroup" in fields and fields.get("MainPID") == "0" and fields.get("ControlPID") == "0"
        elif any(fields.get(k, "0") != "0" for k in ("MainPID", "ControlPID")):
            quiet = False
        group = fields.get("ControlGroup", "")
        if group and quiet:
            if not group.startswith("/") or ".." in Path(group).parts:
                raise Refused("invalid_unit_cgroup")
            try:
                events = (Path("/sys/fs/cgroup") / group[1:] / "cgroup.events").read_text().splitlines()
                quiet = "populated 0" in events
            except FileNotFoundError:
                if (Path("/sys/fs/cgroup") / group[1:]).exists():
                    raise Refused("cannot_check_unit_cgroup")
        if missing and not quiet:
            raise Refused("inconsistent_missing_unit")
        return missing, quiet

    @contextmanager
    def lifecycle_lock(self, name, parent):
        import fcntl
        if name != "all" and name != "cage-claude-desktop" and not ACCOUNT_DESKTOP_UNIT_RE.fullmatch(name + ".service"):
            raise Refused("invalid_lock_name")
        try:
            os.mkdir(name, 0o750, dir_fd=parent.fd)
        except FileExistsError:
            created = False
        else:
            created = True
        # Parent is root-owned and inaccessible to other Guest users.
        with parent.child(name, 0) as lock:
            if created:
                os.fchown(lock.fd, 0, self.work_gid)
                os.fchmod(lock.fd, 0o750)
            st = os.fstat(lock.fd)
            if st.st_uid != 0 or st.st_gid != self.work_gid or stat.S_IMODE(st.st_mode) != 0o750:
                raise Refused("unsafe_desktop_lock")
            fcntl.flock(lock.fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
            yield

    @contextmanager
    def bulk_lock(self):
        if not self.live_system:
            yield None
            return
        with anchored(Path("/run/cage-desktop-locks"), 0, 0, gid=self.work_gid) as locks:
            if stat.S_IMODE(os.fstat(locks.fd).st_mode) != 0o750:
                raise Refused("unsafe_lock_directory")
            with self.lifecycle_lock("all", locks):
                yield locks

    @contextmanager
    def stopped(self, locks, restoring=()):
        if not self.live_system:
            yield
            return
        instances = set(self.units())
        # Transient units disappear after exit. An older profile, including
        # one present only in a batch, may never have acquired a new-style lock.
        for instance in self.active_instances().union(restoring):
            instances.add("desktop-" + instance + ".service")
        instances.update(name + ".service" for name in locks.names() if ACCOUNT_DESKTOP_UNIT_RE.fullmatch(name + ".service"))
        services = ["cage-claude-desktop.service", *sorted(instances), "cage-webvnc.socket", "cage-editor.socket",
                    "cage-audio.socket", *[n + ".service" for n in ("cage-browser", "cage-window-manager",
                    "cage-display-governor", "cage-webvnc", "cage-editor-forward", "cage-editor", "cage-audio", "cage-display")]]
        loaded = [name for name in services if not self.unit_state(name)[0]]
        if loaded:
            self.systemctl("stop", *loaded)
        with ExitStack() as stack:
            for name in ["cage-claude-desktop.service", *sorted(instances)]:
                stack.enter_context(self.lifecycle_lock(name.removesuffix(".service"), locks))
            observed = set(self.units())
            observed.update("desktop-" + name + ".service" for name in self.active_instances())
            if observed - instances or any(not self.unit_state(name)[1] for name in services):
                raise Refused("desktop_still_active")
            yield

    def check_writers(self, paths, identities):
        if self.live_system and paths:
            checker = {"__name__": "device_reset_writer_check"}
            exec(WRITER_CHECK, checker)
            checker["verify_procfs"]()
            checker["check_users"]("/proc", tuple(paths), os.getpid(), identities)

    def rotate_os_identity(self, hostname: str, machine_id: str, old_mac: str, new_mac: str, old_ext_suffix: str):
        if hostname:
            if not HOST_RE.match(hostname):
                raise Refused("invalid_hostname")
            (self.etc_dir / "hostname").write_text(hostname + "\n", encoding="utf-8")
            hosts_path = self.etc_dir / "hosts"
            lines = []
            replaced = False
            if hosts_path.is_file():
                for line in hosts_path.read_text(encoding="utf-8", errors="replace").splitlines():
                    if re.match(r"^\s*127\.0\.1\.1\s+", line):
                        if not replaced:
                            lines.append(f"127.0.1.1\t{hostname}")
                            replaced = True
                    else:
                        lines.append(line)
            if not replaced:
                lines.append(f"127.0.1.1\t{hostname}")
            hosts_path.write_text("\n".join(lines) + "\n", encoding="utf-8")

        if machine_id:
            if not MACHINE_ID_RE.match(machine_id):
                raise Refused("invalid_machine_id")
            mid_path = self.etc_dir / "machine-id"
            mid_path.write_text(machine_id + "\n", encoding="utf-8")
            try:
                os.chmod(mid_path, 0o444)
            except OSError:
                pass
            if self.dbus_dir.is_dir():
                dbus_mid = self.dbus_dir / "machine-id"
                try:
                    if dbus_mid.is_symlink() or dbus_mid.exists():
                        dbus_mid.unlink()
                    dbus_mid.symlink_to(mid_path)
                except OSError:
                    try:
                        dbus_mid.write_text(machine_id + "\n", encoding="utf-8")
                    except OSError:
                        pass

        if old_mac and new_mac:
            if not MAC_RE.match(old_mac) or not MAC_RE.match(new_mac):
                raise Refused("invalid_mac")
            netplan = self.etc_dir / "netplan" / "50-cloud-init.yaml"
            if netplan.is_file() and not netplan.is_symlink():
                content = netplan.read_text(encoding="utf-8", errors="replace")
                updated = re.sub(re.escape(old_mac), new_mac, content, flags=re.IGNORECASE)
                if updated != content:
                    netplan.write_text(updated, encoding="utf-8")

        if old_ext_suffix:
            if not EXT_SUFFIX_RE.match(old_ext_suffix):
                raise Refused("invalid_extension_suffix")
            old_ext = self.ext_root / f"browser-panes-{old_ext_suffix}"
            if old_ext.exists() and not old_ext.is_symlink():
                shutil.rmtree(old_ext, ignore_errors=True)

        ssh_dir = self.etc_dir / "ssh"
        if ssh_dir.is_dir():
            for key_file in ssh_dir.glob("ssh_host_*"):
                if key_file.is_file() and not key_file.is_symlink():
                    try:
                        key_file.unlink()
                    except OSError:
                        pass
            if self.live_system and shutil.which("ssh-keygen"):
                subprocess.run(["ssh-keygen", "-A"], check=False, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)

    def preflight(self, selected, stack, *, stored=None):
        mapping = target_paths(self.work_home, self.browser_home)
        plans, paths, identities, skipped = [], [], set(), {}
        for kind in selected:
            for index, (home, path) in enumerate(mapping[kind]):
                if stored is not None and str(path) not in stored:
                    continue
                uid = self.owners[home]
                base = stack.enter_context(self.home(home))
                parts = path.relative_to(home).parts
                paths.append(str(path))
                try:
                    parent, leaf = stack.enter_context(relative_parent(base, parts, uid))
                    original = parent.stat(leaf)
                except FileNotFoundError:
                    parent, original = None, None
                if original is not None:
                    if original.st_uid != uid or not (stat.S_ISDIR(original.st_mode) or stat.S_ISREG(original.st_mode)):
                        if stored is not None:
                            raise Refused("unsafe_restore_target")
                        skipped[kind] = "目标目录或文件的身份不安全"
                        continue
                    check_payload(original, uid)
                    for st in walk_entry(parent, leaf, owner=uid):
                        identities.add((st.st_dev, st.st_ino))
                if stored is not None:
                    bucket, source, display = stored[str(path)]
                    paths.append(display)
                    try:
                        source_stat = bucket.stat(source)
                    except FileNotFoundError:
                        if original is None:
                            raise Refused("missing_recovery_data")
                        bucket.sync()
                        parent.sync()
                        continue
                    check_payload(source_stat, uid)
                    for st in walk_entry(bucket, source, owner=uid):
                        identities.add((st.st_dev, st.st_ino))
                elif original is None:
                    continue
                plans.append((kind, index, base, home, path, parts, parent, original))
        self.check_writers(paths, identities)
        return plans, skipped

    def reset(self, request):
        selected = request.get("items", [])
        if not isinstance(selected, list) or any(i not in TARGET_IDS for i in selected) or len(set(selected)) != len(selected):
            raise Refused("invalid_items")
        irreversible = bool(request.get("irreversible"))
        rotate = bool(request.get("rotate_os"))
        identity = [str(request.get(k) or "") for k in ("hostname", "machine_id", "old_mac", "new_mac", "old_extension_suffix")]
        for value, pattern in zip(identity, (HOST_RE, MACHINE_ID_RE, MAC_RE, MAC_RE, EXT_SUFFIX_RE)):
            if value and not pattern.fullmatch(value):
                raise Refused("invalid_device_identity")
        generation = request.get("generation", "")
        clean = request.get("clean_scopes", [])
        if (generation and not re.fullmatch("[0-9a-f]{64}", generation) or not isinstance(clean, list)
                or any(not re.fullmatch("default|account:[0-9a-f]{24}", s) for s in clean)):
            raise Refused("invalid_scope_generation")
        with self.bulk_lock() as locks, self.stopped(locks), ExitStack() as stack:
            plans, skipped = self.preflight(selected, stack)
            batch_id, batch = "", None
            data = dict(version=2, created_at=int(time.time()), previous_hostname=read_text_safe(self.etc_dir/"hostname"),
                        item_ids=[], entries=[], key_generation=generation, clean_scopes=clean)
            publish = bool(plans) and not irreversible
            roots = stack.enter_context(self.stores(create=publish))
            self.batches(stack, roots, cleanup=True)
            if publish:
                root = next(r for r, _, legacy in roots if not legacy)
                batch_id = uuid.uuid4().hex
                stage = ".stage-" + batch_id
                os.mkdir(stage, 0o700, dir_fd=root.fd)
                batch = stack.enter_context(root.child(stage, self.root_uid, private=True))
                batch.write_manifest(data, self.root_uid)
                batch.verify()
                rename_unused(root.fd, stage, root.fd, batch_id)
                batch.name = batch_id
                batch.verify()
                root.sync()
            moved = set()
            for kind, index, _, home, path, parts, parent, original in plans:
                if not os.path.samestat(original, parent.stat(parts[-1])):
                    raise Refused("reset_source_changed")
                if irreversible:
                    discard(parent, parts[-1], self.owners[home])
                else:
                    with batch.child(kind, self.root_uid, private=True, create=True) as bucket:
                        data["entries"].append(dict(item_id=kind, stored=f"{kind}/{index}", original=str(path),
                                                    root="browser" if home == self.browser_home else "work",
                                                    uid=original.st_uid, gid=original.st_gid))
                        if kind not in data["item_ids"]:
                            data["item_ids"].append(kind)
                        # Journal the intended movement first. A crash on either
                        # side of renameat2 leaves one unambiguous recoverable name.
                        batch.write_manifest(data, self.root_uid)
                        move_entry(parent, parts[-1], bucket, str(index), self.owners[home])
                moved.add(kind)
            if rotate:
                self.rotate_os_identity(*identity)
            outcomes = [dict(id=i, status="error" if i in skipped else "cleaned" if i in moved else "absent",
                             reason=skipped.get(i, "已清理" if i in moved else "未发现数据")) for i in selected]
            return dict(status="partial" if skipped else "ok", batch_id=batch_id, irreversible=irreversible,
                        os_rotated=rotate, hostname=read_text_safe(self.etc_dir/"hostname"),
                        machine_id_prefix=read_text_safe(self.etc_dir/"machine-id")[:8], outcomes=outcomes)

    def restore(self, batch_id, generation=None, approved=None):
        if not isinstance(batch_id, str) or not BATCH_RE.fullmatch(batch_id):
            raise Refused("invalid_batch")
        with self.bulk_lock() as locks, self.stores(create=True) as roots, ExitStack() as stack:
            batches = self.batches(stack, roots, cleanup=True)
            if batch_id not in batches:
                raise Refused("batch_not_found")
            root, batch, owner, data = batches[batch_id]
            saved = self.saved_scopes(batch, owner, data)
            restoring = {s.removeprefix("account:") for s in saved if s.startswith("account:")}
            stack.enter_context(self.stopped(locks, restoring))
            if saved != self.saved_scopes(batch, owner, data):
                raise Refused("restore_instances_changed")
            if generation is not None:
                returning = self.saved_scopes(batch, owner, data, collections_only=True)
                if generation == data.get("key_generation"):
                    returning.difference_update(data["clean_scopes"])
                if not isinstance(approved, list) or set(approved) != returning:
                    raise Refused("restore_generation_changed")
            by_path, stored = {}, {}
            for entry in data["entries"]:
                kind, index = entry["stored"].split("/")
                bucket = stack.enter_context(self.bucket(batch, kind, root.name != self.recovery_root.name))
                by_path[entry["original"]] = entry
                display = (self.legacy_root if root.name == self.legacy_root.name else
                           self.recovery_root/root.name if root.name.startswith(".legacy-") else self.recovery_root)
                stored[entry["original"]] = (bucket, index, str(display/batch_id/kind/index))
            plans, _ = self.preflight(data["item_ids"], stack, stored=stored)
            if root.name != self.recovery_root.name:
                self.adopt_legacy(root, roots[0][0])
                if data != self.manifest(batch, owner, True):
                    raise Refused("legacy_manifest_changed")
            remaining, outcomes = [], []
            for kind, _, base, home, path, parts, _, orig in plans:
                if orig is not None:
                    remaining.append(by_path[str(path)])
                    outcomes.append(dict(id=kind, status="skipped", reason="原位置已存在新数据，恢复副本已保留"))
                    continue
                bucket, index, _ = stored[str(path)]
                with relative_parent(base, parts, self.owners[home], create=True) as (dest, name):
                    move_entry(bucket, index, dest, name, self.owners[home])
                outcomes.append(dict(id=kind, status="restored", reason="已恢复"))
            data["entries"] = remaining
            batch.write_manifest(data, owner)
            if not remaining:
                self.finish_batch(root, batch, batch_id, owner)
            return dict(status="partial" if remaining else "ok", batch_id=batch_id, outcomes=outcomes)

    def finish_batch(self, root, batch, batch_id, owner):
        # Never recursively discard an unlisted recovery copy. Only
        # the user's explicit delete operation may discard payloads.
        for name in batch.names():
            if name in TARGET_IDS:
                os.rmdir(name, dir_fd=batch.fd)
            elif re.fullmatch(r"\.manifest-[0-9a-f]{32}", name):
                batch.unlink_stages({name: batch.manifest_stage(name, owner)}, owner)
            elif name != "manifest.json":
                raise Refused("unlisted_batch_data")
        os.unlink("manifest.json", dir_fd=batch.fd)
        batch.verify()
        os.rmdir(batch_id, dir_fd=root.fd)
        root.sync()
        if root.name.startswith(".legacy-") and not root.names():
            root.verify()
            os.rmdir(root.name, dir_fd=root.parent.fd)
            root.parent.sync()

    def delete_batch(self, batch_id):
        if not isinstance(batch_id, str) or not BATCH_RE.fullmatch(batch_id):
            raise Refused("invalid_batch")
        with self.bulk_lock(), self.stores(create=True) as roots, ExitStack() as stack:
            batches = self.batches(stack, roots, cleanup=True)
            if batch_id in batches:
                root, batch, owner, data = batches[batch_id]
                if root.name != self.recovery_root.name:
                    self.adopt_legacy(root, roots[0][0])
                    if data != self.manifest(batch, owner, True):
                        raise Refused("legacy_manifest_changed")
                for entry in list(data["entries"]):
                    kind, index = entry["stored"].split("/")
                    home = self.browser_home if entry["root"] == "browser" else self.work_home
                    with self.bucket(batch, kind, root.name != self.recovery_root.name) as bucket:
                        try:
                            bucket.stat(index)
                        except FileNotFoundError:
                            bucket.sync()
                        else:
                            discard(bucket, index, self.owners[home])
                    data["entries"].remove(entry)
                    batch.write_manifest(data, owner)
                self.finish_batch(root, batch, batch_id, owner)
            return dict(status="ok", batch_id=batch_id)

def dispatch(resetter: DeviceResetter, request: dict):
    action = request.get("action")
    if action == "inspect":
        return resetter.inspect()
    if action == "keyring_history":
        return resetter.history(request)
    if action == "reset":
        return resetter.reset(request)
    if action == "restore":
        return resetter.restore(request.get("batch", ""), request.get("generation"), request.get("restore_scopes"))
    if action == "delete_batch":
        return resetter.delete_batch(request.get("batch", ""))
    raise Refused("invalid_action")


def main():
    if len(sys.argv) != 3:
        sys.stderr.write("usage: device_reset.py <work_home> <browser_home>\n")
        return 2
    work_home = Path(sys.argv[1])
    browser_home = Path(sys.argv[2])
    if not work_home.is_absolute() or not browser_home.is_absolute():
        sys.stderr.write("homes must be absolute paths\n")
        return 2
    try:
        request = json.loads(sys.stdin.read() or "{}")
        resetter = DeviceResetter(work_home, browser_home, live_system=True)
        result = dispatch(resetter, request)
        sys.stdout.write(json.dumps(result, ensure_ascii=False))
        return 0
    except Refused as exc:
        sys.stderr.write(str(exc) + "\n")
        return 1
    except Exception as exc:
        sys.stderr.write(f"error: {exc}\n")
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
