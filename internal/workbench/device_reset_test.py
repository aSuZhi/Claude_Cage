import os
from pathlib import Path
import tempfile
import stat
import unittest
from unittest import mock

from types import ModuleType
from contextlib import nullcontext

MOD = ModuleType("device_reset")
here = Path(__file__).parent
exec(compile((here/"device_reset_files.py").read_bytes(), "device_reset_files.py", "exec"), MOD.__dict__)
exec(compile((here/"device_reset.py").read_bytes(), "device_reset.py", "exec"), MOD.__dict__)
if os.name == "nt":
    from device_reset_testfs import WindowsFDs
    MOD.os = WindowsFDs()
    MOD.rename_unused = MOD.os.rename_unused
    MOD.mount_id = lambda fd: 1


def fixture_anchor(tmp):
    # Only the disposable mount point is supplied by the test. All ownership,
    # no-follow traversal, pinning and checks below it run as shipped.
    from contextlib import ExitStack, contextmanager
    @contextmanager
    def anchor(path, uid, ancestor_uid, *, create=False, private=False, gid=None):
        parts = path.relative_to(tmp).parts
        fd = MOD.os.open(str(tmp), MOD.os.O_RDONLY | MOD.os.O_DIRECTORY | MOD.os.O_NOFOLLOW)
        with ExitStack() as stack:
            stack.callback(MOD.os.close, fd)
            parent = MOD.Directory(fd)
            for name in parts[:-1]:
                parent = stack.enter_context(parent.child(name, ancestor_uid))
            authorized = stack.enter_context(parent.child(parts[-1], uid, create=create, private=private, gid=gid))
            yield authorized.authorize_mount()
    return anchor


class DeviceResetTest(unittest.TestCase):
    def setUp(self):
        if os.name == "nt":
            fake = WindowsFDs()
            self.enterContext(mock.patch.object(MOD, "os", fake))
            self.enterContext(mock.patch.object(MOD, "rename_unused", fake.rename_unused))
        self.tmp = tempfile.TemporaryDirectory()
        root = Path(self.tmp.name)
        self.enterContext(mock.patch.object(MOD, "anchored", fixture_anchor(root)))
        self.work_home = root / "home" / "alex42"
        self.browser_home = root / "home" / "robin19"
        self.etc_dir = root / "etc"
        self.dbus_dir = root / "var" / "lib" / "dbus"
        self.ext_root = root / "usr" / "local" / "lib"
        for d in (
            self.work_home,
            self.browser_home,
            self.etc_dir / "netplan",
            self.etc_dir / "ssh",
            self.dbus_dir,
            self.ext_root,
        ):
            d.mkdir(parents=True, exist_ok=True)
        # Seed sample files
        (self.browser_home / "profile" / "Default").mkdir(parents=True)
        (self.browser_home / "profile" / "Default" / "Cookies").write_bytes(b"cookie-data")
        (self.browser_home / "phone-profiles" / ("a" * 64) / "Default").mkdir(parents=True)
        (self.browser_home / "phone-profiles" / ("a" * 64) / "Default" / "Cookies").write_bytes(b"phone-cookie")
        (self.work_home / ".claude").mkdir()
        (self.work_home / ".claude" / "settings.json").write_text("{}", encoding="utf-8")
        (self.work_home / ".claude.json").write_text('{"userID":"old"}', encoding="utf-8")
        (self.work_home / ".local" / "share" / "cage" / "claude-accounts" / ("a" * 24) / "config").mkdir(parents=True)
        (self.work_home / ".local" / "share" / "cage" / "claude-accounts" / ("a" * 24) / "config" / ".claude.json").write_text('{"userID":"acct-old"}', encoding="utf-8")
        (self.work_home / ".local" / "share" / "cage" / "claude-shared" / "skills").mkdir(parents=True)
        (self.work_home / ".local" / "share" / "cage" / "claude-shared" / "skills" / "keep.md").write_text("keep", encoding="utf-8")
        (self.work_home / ".config" / "Claude").mkdir(parents=True)
        (self.work_home / ".config" / "Claude" / "state.json").write_text("{}", encoding="utf-8")
        (self.work_home / ".config" / "Claude" / "ant-did").write_text("old-ant-did", encoding="utf-8")
        (self.work_home / ".local" / "share" / "desktop-profiles" / ("b" * 24) / "data").mkdir(parents=True)
        (self.work_home / ".local" / "share" / "desktop-profiles" / ("b" * 24) / "data" / "ant-did").write_text("acct-ant-did", encoding="utf-8")
        (self.work_home / ".local" / "share" / "keyrings").mkdir(parents=True)
        (self.work_home / ".local" / "share" / "keyrings" / "login.keyring").write_bytes(b"keyring-secret")
        (self.work_home / ".local" / "share" / "code-server").mkdir(parents=True)
        (self.work_home / ".local" / "share" / "code-server" / "layout.json").write_text("{}", encoding="utf-8")
        (self.work_home / ".bash_history").write_text("ls\n", encoding="utf-8")
        # Protected user project file outside target list
        (self.work_home / "my-project").mkdir()
        (self.work_home / "my-project" / "main.go").write_text("package main\n", encoding="utf-8")
        # OS identity files
        (self.etc_dir / "hostname").write_text("OLD-HOST\n", encoding="utf-8")
        (self.etc_dir / "hosts").write_text("127.0.0.1\tlocalhost\n127.0.1.1\tOLD-HOST\n", encoding="utf-8")
        (self.etc_dir / "machine-id").write_text("0123456789abcdef0123456789abcdef\n", encoding="utf-8")
        (self.etc_dir / "netplan" / "50-cloud-init.yaml").write_text(
            "ethernets:\n  eth0:\n    match:\n      macaddress: '02:aa:bb:cc:dd:ee'\n",
            encoding="utf-8",
        )
        (self.etc_dir / "ssh" / "ssh_host_ed25519_key").write_text("old-key", encoding="utf-8")
        (self.ext_root / "browser-panes-0123456789abcdef").mkdir()
        (self.ext_root / "browser-panes-0123456789abcdef" / "manifest.json").write_text("{}", encoding="utf-8")

        self.resetter = MOD.DeviceResetter(
            self.work_home,
            self.browser_home,
            etc_dir=self.etc_dir,
            dbus_dir=self.dbus_dir,
            ext_root=self.ext_root,
            live_system=False,
        )

    def tearDown(self):
        self.tmp.cleanup()

    def legacy_category(self, batch_id, mode, data=b"old keyring"):
        # The v1 writer used mkdir(parents=True) with umask 0022 for the
        # category, inside two private directories. It stored original UIDs.
        legacy = self.resetter.legacy_root
        batch = legacy / batch_id
        bucket = batch / "claude_desktop"
        legacy.mkdir(mode=0o700, exist_ok=True)
        batch.mkdir(mode=0o700)
        bucket.mkdir(mode=mode)
        if os.name == "nt":
            MOD.os.modes[bucket.stat().st_ino] = mode
        else:
            bucket.chmod(mode)
        collection = bucket / "4"
        collection.mkdir(mode=0o700)
        (collection / "login.keyring").write_bytes(data)
        st = collection.stat()
        original = self.work_home / ".local/share/keyrings"
        manifest = {"version":1, "created_at":1, "previous_hostname":"old", "item_ids":["claude_desktop"],
                    "entries":[{"item_id":"claude_desktop","stored":"claude_desktop/4","original":str(original),
                                "root":"work","uid":st.st_uid,"gid":st.st_gid}]}
        path = batch / "manifest.json"
        path.write_text(MOD.json.dumps(manifest), encoding="utf-8")
        path.chmod(0o600)
        return bucket

    def test_inventory_includes_active_account_and_app_collections(self):
        share = self.work_home / ".local/share"
        account, app = "a"*24, "b"*24
        keyrings = share / "desktop-profiles" / account / "home/.local/share/keyrings"
        app_ring = share / "desktop-apps" / app / "keyring/keyrings"
        for ring in (keyrings, app_ring):
            ring.mkdir(parents=True)
        (keyrings / ".cage-rekey-interrupted").write_bytes(b"recovery")
        (app_ring / "login.keyring").write_bytes(b"ciphertext")
        result = self.resetter.history({"generation":"0"*64})
        self.assertEqual(result["scopes"], [])
        self.assertEqual(result["active_scopes"], ["account:" + account, "app:" + app, "default"])

    def test_v1_category_adoption_and_normalization(self):
        r = self.resetter
        one, two = "1"*32, "2"*32
        self.legacy_category(one,0o755)
        self.legacy_category(two,0o750)
        self.assertEqual(len(r.inspect()["batches"]),2)
        self.assertEqual(r.history({"generation":"0"*64})["scopes"],["default"])
        self.assertEqual(r.restore(one)["status"],"partial")  # active sample is preserved
        imported, = r.recovery_root.glob(".legacy-*")
        for batch in (one,two):
            self.assertEqual(stat.S_IMODE(MOD.os.stat(imported/batch/"claude_desktop").st_mode),0o700)
        r.reset({"items":["claude_desktop"],"irreversible":True})
        self.assertEqual(r.restore(one)["status"],"ok")
        self.assertEqual((self.work_home/".local/share/keyrings/login.keyring").read_bytes(),b"old keyring")
        self.assertEqual(r.delete_batch(two)["status"],"ok")
        self.assertEqual(r.history({"generation":"0"*64})["scopes"],[])

    def test_rejects_writable_legacy_and_nonprivate_new_categories(self):
        bucket = self.legacy_category("1"*32,0o777)
        with self.assertRaises(MOD.Refused):
            self.resetter.list_batches()
        bucket.chmod(0o700)
        if os.name=="nt": MOD.os.modes[bucket.stat().st_ino]=0o700
        self.resetter.legacy_root.rename(self.resetter.recovery_root)
        bucket=self.resetter.recovery_root/("1"*32)/"claude_desktop"
        bucket.chmod(0o755)
        if os.name=="nt": MOD.os.modes[bucket.stat().st_ino]=0o755
        with self.assertRaises(MOD.Refused):
            self.resetter.list_batches()

    def test_adopted_v1_journal_survives_interrupted_updates(self):
        import subprocess
        import sys
        r = self.resetter
        batch_id = "1" * 32
        bucket = self.legacy_category(batch_id, 0o755)
        manifest_bytes = (bucket.parent / "manifest.json").read_bytes()
        driver = """import os, sys
from pathlib import Path
from device_reset_test import MOD, fixture_anchor
base = Path(sys.argv[1])
MOD.anchored = fixture_anchor(base)
r = MOD.DeviceResetter(base/'home/alex42', base/'home/robin19',
                       dbus_dir=base/'var/lib/dbus', etc_dir=base/'etc', live_system=False)
MOD.os.replace = lambda *args, **kwargs: os._exit(73)
r.restore(sys.argv[2])"""

        def interrupt_update():
            result = subprocess.run([sys.executable, "-B", "-c", driver, self.tmp.name, batch_id], cwd=here)
            self.assertEqual(result.returncode, 73)
            imported, = r.recovery_root.glob(".legacy-*")
            batch = imported / batch_id
            self.assertEqual((batch / "manifest.json").read_bytes(), manifest_bytes)
            journal, = batch.glob(".manifest-*")
            return batch, journal

        batch, journal = interrupt_update()
        self.assertEqual([b["id"] for b in r.inspect()["batches"]], [batch_id])
        self.assertEqual(r.history({"generation": "0" * 64})["scopes"], ["default"])
        self.assertTrue(journal.is_file())
        r.reset({"items": ["editor_state"]})
        self.assertFalse(journal.exists())
        batch, journal = interrupt_update()
        self.assertEqual(r.restore(batch_id)["status"], "partial")
        self.assertFalse(journal.exists())
        # Recreate the pre-rename crash with the newly committed manifest.
        manifest_bytes = (batch / "manifest.json").read_bytes()
        batch, journal = interrupt_update()
        self.assertEqual(r.delete_batch(batch_id)["status"], "ok")
        self.assertFalse(batch.exists())
        self.assertEqual((self.work_home / ".local/share/keyrings/login.keyring").read_bytes(), b"keyring-secret")

    def test_native_v1_journal_after_first_and_second_move(self):
        import subprocess
        import sys
        # The v1 writer moved each payload before publishing its updated journal.
        driver = """import json, os, shutil, sys, time, uuid
from pathlib import Path
base, fault = Path(sys.argv[1]), sys.argv[2]
work = base / 'home/work'
root = work / '.device-reset-recovery'
batch = root / uuid.uuid4().hex
os.umask(0o022)
for directory in (root, batch):
    directory.mkdir()
    os.chmod(directory, 0o700)
tmp = batch / 'manifest.json.tmp'
journal = dict(version=1, created_at=int(time.time()), previous_hostname='', item_ids=[], entries=[])
for kind, idx, source in [('claude_desktop', 4, work/'.local/share/keyrings'),
                          ('system_traces', 0, work/'.bash_history')]:
    st = source.lstat()
    stored = f'{kind}/{idx}'
    (batch/kind).mkdir(parents=True, exist_ok=True)
    shutil.move(str(source), str(batch/stored))
    journal['item_ids'].append(kind)
    journal['entries'].append(dict(item_id=kind, stored=stored, original=str(source),
                                   root='work', uid=st.st_uid, gid=st.st_gid))
    tmp.write_text(json.dumps(journal, ensure_ascii=False, indent=2), encoding='utf-8')
    if fault == 'first' and len(journal['entries']) == 1:
        os._exit(73)
    os.chmod(tmp, 0o600)
    if fault == 'second' and len(journal['entries']) == 2:
        os._exit(73)
    os.replace(tmp, batch/'manifest.json')"""
        for fault in ("first", "second"):
            for action in ("reset", "restore", "delete"):
                with self.subTest(fault=fault, action=action):
                    base = Path(self.tmp.name) / (fault + action)
                    work, browser = base/"home/work", base/"home/browser"
                    ring = work/".local/share/keyrings/login.keyring"
                    ring.parent.mkdir(parents=True)
                    ring.write_bytes(b"original keyring")
                    (work/".bash_history").write_bytes(b"original history")
                    for d in (browser, base/"etc", base/"var/lib/dbus"):
                        d.mkdir(parents=True)
                    result = subprocess.run([sys.executable, "-I", "-B", "-c", driver, base, fault])
                    self.assertEqual(result.returncode, 73)
                    r = MOD.DeviceResetter(work, browser, etc_dir=base/"etc", dbus_dir=base/"var/lib/dbus", live_system=False)
                    batch, = r.legacy_root.iterdir()
                    tmp = batch/"manifest.json.tmp"
                    if os.name == "nt":
                        MOD.os.modes[tmp.stat().st_ino] = 0o644 if fault == "first" else 0o600
                        for category in (p for p in batch.iterdir() if p.is_dir()):
                            MOD.os.modes[category.stat().st_ino] = 0o755
                    else:
                        self.assertEqual(stat.S_IMODE(batch.parent.stat().st_mode), 0o700)
                        self.assertEqual(stat.S_IMODE(batch.stat().st_mode), 0o700)
                        self.assertEqual(stat.S_IMODE((batch/"claude_desktop").stat().st_mode), 0o755)
                        self.assertEqual(stat.S_IMODE(tmp.stat().st_mode), 0o644 if fault == "first" else 0o600)
                    raw = tmp.read_bytes()
                    self.assertEqual((batch/"manifest.json").exists(), fault == "second")
                    self.assertEqual([b["id"] for b in r.inspect()["batches"]], [batch.name])
                    self.assertEqual(r.history({"generation": "0"*64})["scopes"], ["default"])
                    self.assertEqual(tmp.read_bytes(), raw)
                    if action == "reset":
                        self.assertEqual(r.reset({"items":["editor_state"]})["status"], "ok")
                        self.assertEqual(MOD.json.loads((batch/"manifest.json").read_bytes()), MOD.json.loads(raw))
                        self.assertFalse(tmp.exists())
                    elif action == "restore":
                        self.assertEqual(r.restore(batch.name)["status"], "ok")
                        self.assertEqual(ring.read_bytes(), b"original keyring")
                        self.assertEqual((work/".bash_history").read_bytes(), b"original history")
                    else:
                        self.assertEqual(r.delete_batch(batch.name)["status"], "ok")
                        self.assertEqual(r.list_batches(), [])

    def test_ambiguous_v1_tmp_preserves_entire_batch(self):
        r = self.resetter
        batch = self.legacy_category("a" * 32, 0o755).parent
        manifest, tmp = batch/"manifest.json", batch/"manifest.json.tmp"
        manifest.rename(tmp)
        payload = batch/"claude_desktop/4/login.keyring"
        raw = tmp.read_bytes()
        original = self.work_home/".local/share/keyrings"
        for problem in ("original-exists", "hardlink", "group-writable", "unlisted-payload", "invalid-json", "conflicting-committed"):
            if problem == "hardlink":
                original.rename(self.work_home/"active-ring")
                os.link(tmp, self.work_home/"linked-journal")
            elif problem == "group-writable":
                (self.work_home/"linked-journal").unlink()
                tmp.chmod(0o660)
                if os.name == "nt":
                    MOD.os.modes[tmp.stat().st_ino] = 0o660
            elif problem == "unlisted-payload":
                tmp.chmod(0o600)
                if os.name == "nt":
                    MOD.os.modes[tmp.stat().st_ino] = 0o600
                (batch/"claude_desktop/5").write_bytes(b"unlisted")
            elif problem == "invalid-json":
                (batch/"claude_desktop/5").unlink()
                tmp.write_bytes(b"{")
            elif problem == "conflicting-committed":
                tmp.write_bytes(raw)
                old = MOD.json.loads(raw)
                old["entries"][0]["stored"] = "claude_desktop/0"
                manifest.write_text(MOD.json.dumps(old), encoding="utf-8")
                manifest.chmod(0o600)
            with self.subTest(problem=problem):
                for operation in (r.list_batches, lambda: r.history({"generation": "0"*64}),
                                  lambda: r.reset({"items":[]}), lambda: r.restore(batch.name),
                                  lambda: r.delete_batch(batch.name)):
                    with self.assertRaisesRegex(MOD.Refused, "ambiguous_legacy_manifest_tmp"):
                        operation()
                    self.assertEqual(payload.read_bytes(), b"old keyring")
                    self.assertTrue(tmp.is_file())

    def test_staged_payload_blocks_history_and_cleanup(self):
        r = self.resetter
        batch_id = r.reset({"items": ["claude_desktop"]})["batch_id"]
        stage = r.recovery_root / (".stage-" + batch_id)
        (r.recovery_root / batch_id).rename(stage)
        payload = stage / "claude_desktop/4/login.keyring"
        operations = [r.inspect, lambda: r.history({"generation": "0" * 64}),
                      lambda: r.reset({"items": ["editor_state"]}),
                      lambda: r.restore(batch_id), lambda: r.delete_batch(batch_id)]
        for op in operations:
            with self.assertRaisesRegex(MOD.Refused, "unverified_staged_payload"):
                op()
            self.assertEqual(payload.read_bytes(), b"keyring-secret")

    def test_manifest_stage_rejects_oversize_and_linked_files(self):
        r = self.resetter
        batch_id = "3" * 32
        bucket = self.legacy_category(batch_id, 0o755)
        journal = bucket.parent / (".manifest-" + "4" * 32)
        journal.write_bytes(b"x" * (MOD.MANIFEST_LIMIT + 1))
        journal.chmod(0o600)
        with self.assertRaisesRegex(MOD.Refused, "unsafe_manifest_stage"):
            r.list_batches()
        journal.write_bytes(b"{}")
        os.link(journal, self.work_home / "alias")
        with self.assertRaisesRegex(MOD.Refused, "unsafe_manifest_stage"):
            r.delete_batch(batch_id)
        self.assertTrue(journal.exists())
        self.assertEqual((bucket / "4/login.keyring").read_bytes(), b"old keyring")

    def test_pinned_intermediate_and_file_mount_block_entire_preflight(self):
        r = self.resetter
        for mount in [self.work_home/".local", self.work_home/".claude.json"]:
            ino = mount.stat().st_ino
            owner_ino = self.work_home.stat().st_ino
            def mount_id(fd):
                st = MOD.os.fstat(fd)
                return 72 if st.st_ino==ino else 15
            with self.subTest(path=mount.name), mock.patch.object(MOD,"mount_id",side_effect=mount_id):
                with self.assertRaisesRegex(MOD.Refused,"mounted_profile_entry"):
                    r.reset({"items":["browser_profile","claude_code","claude_desktop"],"irreversible":True})
                self.assertTrue((self.browser_home/"profile/Default/Cookies").is_file())
                self.assertTrue((self.work_home/".claude.json").is_file())
            # The boundary starts at the authorized HOME, even if its
            # parent belongs to a different mount.
            with mock.patch.object(MOD,"mount_id",side_effect=lambda fd: 15 if MOD.os.fstat(fd).st_ino==owner_ino else 72):
                with r.home(self.work_home) as home:
                    self.assertEqual(home.mount[1],15)

    def test_hardlinked_payload_blocks_inventory_preflight_and_publication(self):
        r = self.resetter
        file = self.work_home/".claude.json"
        alias = Path(self.tmp.name)/"outside-link"
        os.link(file,alias)
        with self.assertRaises(MOD.Refused):
            r.reset({"items":["browser_profile","claude_code"],"irreversible":True})
        self.assertTrue((self.browser_home/"profile").is_dir())
        alias.unlink()
        bucket = self.legacy_category("1"*32,0o755)
        stored = bucket/"4/login.keyring"
        os.link(stored,alias)
        with self.assertRaises(MOD.Refused):
            r.inspect()
        with r.home(self.work_home) as work, work.child(r.legacy_root.name,r.root_uid,private=True) as legacy:
            with self.assertRaises(MOD.Refused):
                r.adopt_legacy(legacy,work)
        self.assertTrue(stored.is_file())
        alias.unlink()
        # Inject a second name immediately after rename. The destination
        # validation must roll the move back without overwriting either name.
        original = MOD.rename_unused
        def linked_after(src, name, dest, target):
            original(src,name,dest,target)
            if target=="moved":
                os.link(self.work_home/"moved",alias)
        with r.home(self.work_home) as home, mock.patch.object(MOD,"rename_unused",side_effect=linked_after):
            with self.assertRaises(MOD.Refused):
                MOD.move_entry(home,".claude.json",home,"moved",r.owners[self.work_home])
        self.assertTrue(file.is_file())
        self.assertFalse((self.work_home/"moved").exists())
        self.assertTrue(alias.samefile(file))

    def test_crash_before_first_publish_does_not_block_other_batches(self):
        import subprocess,sys
        r = self.resetter
        prior = r.reset({"items":["editor_state"]})["batch_id"]
        root = Path(self.tmp.name)
        driver = """import os,sys
from pathlib import Path
from device_reset_test import MOD, fixture_anchor
root=Path(sys.argv[1])
MOD.anchored=fixture_anchor(root)
r=MOD.DeviceResetter(root/'home/alex42',root/'home/robin19',dbus_dir=root/'var/lib/dbus',etc_dir=root/'etc',live_system=False)
MOD.os.replace=lambda *args,**kwargs: os._exit(73)
r.reset({'items':['claude_code']})"""
        child = subprocess.run([sys.executable,"-B","-c",driver,str(root)],cwd=here)
        self.assertEqual(child.returncode,73)
        stage, = r.recovery_root.glob(".stage-*")
        self.assertEqual(len(list(stage.glob(".manifest-*"))),1)
        self.assertTrue((self.work_home/".claude.json").exists())
        # An older release could expose identical pre-publication bytes under
        # the final ID. Both forms must leave other batches available.
        abandoned = r.recovery_root/("c"*32)
        abandoned.mkdir(mode=0o700)
        leftover = abandoned/(".manifest-"+"d"*32)
        leftover.write_bytes(b"{}")
        leftover.chmod(0o600)
        self.assertEqual([b["id"] for b in r.inspect()["batches"]],[prior])
        self.assertEqual(r.history({"generation":"0"*64})["scopes"],[])
        self.assertEqual(r.restore(prior)["status"],"ok")
        next_id=r.reset({"items":["claude_code"]})["batch_id"]
        self.assertFalse(stage.exists())
        self.assertFalse(abandoned.exists())
        abandoned.mkdir(mode=0o700)
        leftover.write_bytes(b"{}")
        leftover.chmod(0o600)
        self.assertEqual(r.delete_batch(next_id)["status"],"ok")
        self.assertFalse(abandoned.exists())


    def test_inspect_and_recoverable_reset_and_restore(self):
        inv = self.resetter.inspect()
        self.assertEqual(inv["hostname"], "OLD-HOST")
        self.assertEqual(inv["machine_id_prefix"], "01234567")
        by_id = {item["id"]: item for item in inv["items"]}
        self.assertTrue(by_id["browser_profile"]["present"])
        self.assertTrue(by_id["claude_code"]["present"])
        self.assertTrue(by_id["editor_state"]["present"])

        # Uncheck editor_state (user can uncheck individual items)
        res = self.resetter.reset({
            "items": ["browser_profile", "claude_code", "claude_desktop", "system_traces"],
            "irreversible": False,
            "rotate_os": True,
            "hostname": "NEW-PC123",
            "machine_id": "fedcba9876543210fedcba9876543210",
            "old_mac": "02:aa:bb:cc:dd:ee",
            "new_mac": "02:11:22:33:44:55",
            "old_extension_suffix": "0123456789abcdef",
        })
        self.assertEqual(res["status"], "ok")
        self.assertTrue(res["batch_id"])
        self.assertEqual(res["hostname"], "NEW-PC123")
        self.assertEqual(res["machine_id_prefix"], "fedcba98")
        # Cleaned items moved away
        self.assertFalse((self.browser_home / "profile").exists())
        self.assertFalse((self.browser_home / "phone-profiles").exists())
        self.assertFalse((self.work_home / ".claude.json").exists())
        self.assertFalse((self.work_home / ".local" / "share" / "cage" / "claude-accounts").exists())
        self.assertFalse((self.work_home / ".config" / "Claude").exists())
        self.assertFalse((self.work_home / ".local" / "share" / "desktop-profiles").exists())
        self.assertFalse((self.work_home / ".local" / "share" / "keyrings").exists())
        self.assertFalse((self.work_home / ".bash_history").exists())
        # Shared skills, unchecked editor_state & project files preserved
        self.assertTrue((self.work_home / ".local" / "share" / "cage" / "claude-shared" / "skills" / "keep.md").exists())
        self.assertTrue((self.work_home / ".local" / "share" / "code-server" / "layout.json").exists())
        self.assertEqual((self.work_home / "my-project" / "main.go").read_text(encoding="utf-8"), "package main\n")
        # OS files updated
        self.assertIn("127.0.1.1\tNEW-PC123", (self.etc_dir / "hosts").read_text(encoding="utf-8"))
        self.assertIn("02:11:22:33:44:55", (self.etc_dir / "netplan" / "50-cloud-init.yaml").read_text(encoding="utf-8"))
        self.assertFalse((self.etc_dir / "ssh" / "ssh_host_ed25519_key").exists())
        self.assertFalse((self.ext_root / "browser-panes-0123456789abcdef").exists())
        self.assertEqual((self.dbus_dir / "machine-id").read_text(encoding="utf-8").strip(), "fedcba9876543210fedcba9876543210")

        # Create a conflicting file to verify no-overwrite restore
        (self.work_home / ".bash_history").write_text("new-history\n", encoding="utf-8")
        restored = self.resetter.restore(res["batch_id"])
        self.assertEqual(restored["status"], "partial")
        self.assertTrue((self.browser_home / "profile" / "Default" / "Cookies").exists())
        self.assertTrue((self.browser_home / "phone-profiles" / ("a" * 64) / "Default" / "Cookies").exists())
        self.assertTrue((self.work_home / ".local" / "share" / "cage" / "claude-accounts" / ("a" * 24) / "config" / ".claude.json").exists())
        self.assertTrue((self.work_home / ".local" / "share" / "desktop-profiles" / ("b" * 24) / "data" / "ant-did").exists())
        self.assertTrue((self.work_home / ".local" / "share" / "keyrings" / "login.keyring").exists())
        self.assertEqual((self.work_home / ".bash_history").read_text(encoding="utf-8"), "new-history\n")

        # Explicit delete removes remaining batch
        deleted = self.resetter.delete_batch(res["batch_id"])
        self.assertEqual(deleted["status"], "ok")
        self.assertEqual(self.resetter.list_batches(), [])

    def test_irreversible_reset_leaves_no_batch(self):
        res = self.resetter.reset({
            "items": ["browser_profile", "claude_code"],
            "irreversible": True,
            "rotate_os": False,
        })
        self.assertEqual(res["status"], "ok")
        self.assertEqual(res["batch_id"], "")
        self.assertFalse((self.browser_home / "profile").exists())
        self.assertFalse((self.work_home / ".claude").exists())
        self.assertEqual(self.resetter.list_batches(), [])
        # Project file still intact
        self.assertTrue((self.work_home / "my-project" / "main.go").exists())

    def test_rejects_invalid_inputs(self):
        with self.assertRaises(MOD.Refused):
            self.resetter.reset({"items": ["../evil"]})
        with self.assertRaises(MOD.Refused):
            self.resetter.reset({"items": [], "rotate_os": True, "hostname": "bad;host"})
        with self.assertRaises(MOD.Refused):
            self.resetter.reset({"items": [], "rotate_os": True, "machine_id": "not-hex"})
        with self.assertRaises(MOD.Refused):
            self.resetter.restore("../escape")

    def test_skips_symlink_targets(self):
        # Symlink target must be skipped safely without touching outside files
        outside = Path(self.tmp.name) / "outside-secret.txt"
        outside.write_text("keep-me", encoding="utf-8")
        (self.work_home / ".bash_history").unlink()
        try:
            os.symlink(outside, self.work_home / ".bash_history")
        except OSError as exc:
            if os.name == "nt" and getattr(exc, "winerror", None) == 1314:
                self.skipTest("creating file symlinks on Windows requires Developer Mode or SeCreateSymbolicLinkPrivilege (WinError 1314)")
            raise
        res = self.resetter.reset({"items": ["system_traces"], "irreversible": True})
        self.assertEqual(res["status"], "partial")
        self.assertTrue(outside.exists())

    def test_irreversible_removes_readonly_desktop_profile_files(self):
        locked = self.work_home / ".local" / "share" / "desktop-profiles" / ("b" * 24) / "data" / "locked"
        locked.write_text("ro", encoding="utf-8")
        os.chmod(locked, 0o400)
        res = self.resetter.reset({"items": ["claude_desktop"], "irreversible": True, "rotate_os": False})
        self.assertEqual(res["status"], "ok")
        self.assertFalse((self.work_home / ".local" / "share" / "desktop-profiles").exists())
        self.assertFalse((self.work_home / ".local" / "share" / "keyrings").exists())

    def directory_link(self, target, link):
        if os.name == "nt":
            import subprocess
            subprocess.run(["cmd.exe","/d","/c","mklink","/J",str(link),str(target)], check=True, capture_output=True)
        else:
            link.symlink_to(target, target_is_directory=True)

    def test_backup_root_substitution_is_refused(self):
        outside = Path(self.tmp.name)/"unrelated"
        outside.mkdir()
        (outside/"sentinel").write_text("unchanged")
        for root in (self.resetter.recovery_root,self.resetter.legacy_root):
            self.directory_link(outside, root)
            try:
                with self.assertRaises((MOD.Refused,OSError)):
                    self.resetter.reset({"items":["claude_desktop"]})
                self.assertTrue((self.work_home/".local/share/keyrings/login.keyring").exists())
                self.assertEqual([f.name for f in outside.iterdir()],["sentinel"])
            finally:
                if os.name == "nt":
                    os.rmdir(root)
                else:
                    root.unlink()

    @unittest.skipUnless(os.name == "nt" or os.geteuid() == 0, "requires distinct fixture owners")
    def test_legacy_metadata_and_every_payload_owner_checked_before_import(self):
        from contextlib import ExitStack
        user, browser, other = 18430, 18431, 18432
        if os.name != "nt":
            import pwd
            unprivileged = [a.pw_uid for a in pwd.getpwall() if a.pw_uid != 0]
            user, browser, other = list(dict.fromkeys(unprivileged))[:3]
            Path(self.tmp.name).chmod(0o755)
        def owner(path, uid):
            if os.name == "nt":
                MOD.os.owners[path.stat().st_ino] = uid
            else:
                os.chown(path,uid,uid)
        with ExitStack() as fixtures:
            if os.name == "nt":
                fixtures.enter_context(mock.patch.object(MOD, "file_identity",
                                                         lambda uid: mock.patch.object(MOD.os, "fsuid", uid)))
            self.resetter.owners = {self.work_home:user,self.browser_home:browser}
            for home, uid in self.resetter.owners.items():
                for obj in [home,*home.rglob("*")]:
                    owner(obj, uid)
            batch = self.resetter.reset({"items":["browser_profile","claude_desktop"]})["batch_id"]
            legacy = self.resetter.legacy_root
            self.resetter.recovery_root.rename(legacy)
            bucket = legacy/batch/"browser_profile"
            nested = bucket/"0/Default/Cookies"
            manifest = legacy/batch/"manifest.json"
            for obj, wrong, previous in ((legacy,other,0), (legacy/batch,other,0), (manifest,other,0),
                                         (bucket/"0",user,browser),(nested,0,browser),(nested,other,browser)):
                owner(obj,wrong)
                with self.subTest(path=obj.name,uid=wrong), self.assertRaises((MOD.Refused,OSError)):
                    self.resetter.restore(batch)
                self.assertTrue(nested.exists())
                self.assertFalse((self.browser_home/"profile").exists())
                owner(obj,previous)
            self.directory_link(self.etc_dir,bucket/"0/Default/link")
            try:
                with self.assertRaises((MOD.Refused,OSError)):
                    self.resetter.restore(batch)
            finally:
                link=bucket/"0/Default/link"
                if os.name=="nt": os.rmdir(link)
                else: link.unlink()
            # Both trusted metadata owners occurred in older deployments.
            owner(legacy/batch,user)
            owner(manifest,user)
            result = self.resetter.restore(batch)
            self.assertEqual(result["status"],"ok")
            self.assertFalse(legacy.exists())
            self.assertEqual((self.browser_home/"profile/Default/Cookies").read_bytes(),b"cookie-data")


    def test_stop_guest_services_includes_claude_desktop_and_account_units(self):
        live = self.resetter
        live.live_system = True
        valid = "desktop-" + "a"*24 + ".service"
        calls = []
        def systemctl(*cmd, **opts):
            calls.append(cmd)
            if cmd[0] == "list-units":
                return mock.Mock(stdout=valid+" loaded active running Test\n")
            return mock.Mock(returncode=0, stdout="LoadState=loaded\nActiveState=inactive\nMainPID=0\nControlPID=0\nControlGroup=\n")
        with mock.patch.object(live, "systemctl", side_effect=systemctl), mock.patch.object(live,"lifecycle_lock",return_value=nullcontext()):
            with live.stopped(mock.Mock(names=lambda: [])):
                pass
        stopped = next(cmd for cmd in calls if cmd[0]=="stop")
        self.assertIn(valid,stopped)
        self.assertIn("cage-claude-desktop.service",stopped)
        self.assertIn("cage-browser.service",stopped)

    def test_restore_reserves_instance_found_only_in_batch(self):
        live = self.resetter
        batch = live.reset({"items":["claude_desktop"]})["batch_id"]
        instance = "b"*24
        profile = self.work_home/".local/share/desktop-profiles"/instance
        held = []
        def writers(*args):
            self.assertIn("desktop-" + instance, held)
            self.assertFalse(profile.exists())
        def unit_lock(name, parent):
            from contextlib import contextmanager
            @contextmanager
            def hold():
                held.append(name)
                try:
                    yield
                finally:
                    held.remove(name)
            return hold()
        with mock.patch.object(live,"live_system",True), mock.patch.object(live,"units",return_value=[]), \
             mock.patch.object(live,"unit_state",return_value=(True,True)), mock.patch.object(live,"lock_store"), \
             mock.patch.object(live,"bulk_lock",return_value=nullcontext(mock.Mock(names=lambda:[]))), \
             mock.patch.object(live,"lifecycle_lock",side_effect=unit_lock), mock.patch.object(live,"check_writers",side_effect=writers):
            self.assertEqual(live.restore(batch)["status"], "ok")
        self.assertTrue(profile.is_dir())
        self.assertEqual(held, [])

    def test_manager_failure_precedes_every_move(self):
        batch = self.resetter.reset({"items":["editor_state"]})["batch_id"]
        for action in ("reset","restore"):
            for failure in ("list-units","stop","timeout","active","child","writer"):
                calls = []
                def runner(cmd, **kwargs):
                    calls.append(cmd[1])
                    stdout = ""
                    if cmd[1] == "stop" and failure == "timeout":
                        raise MOD.subprocess.TimeoutExpired(cmd,55)
                    if cmd[1] == "show":
                        active = "active" if failure == "active" else "inactive"
                        pid = 45 if failure == "child" else 0
                        stdout = f"LoadState=loaded\nActiveState={active}\nMainPID={pid}\nControlPID=0\nControlGroup=\n"
                    return mock.Mock(returncode=int(cmd[1] == failure),stdout=stdout)
                with self.subTest(action=action, failure=failure), mock.patch.object(self.resetter,"live_system",True), \
                        mock.patch.object(self.resetter,"bulk_lock", return_value=nullcontext(mock.Mock(names=lambda:[]))), \
                        mock.patch.object(self.resetter,"lifecycle_lock",return_value=nullcontext()), \
                        mock.patch.object(self.resetter,"lock_store"), \
                        mock.patch.object(MOD.subprocess,"run",side_effect=runner), \
                        mock.patch.object(self.resetter,"check_writers",side_effect=MOD.Refused("busy") if failure=="writer" else None):
                    with self.assertRaises((MOD.Refused,MOD.subprocess.TimeoutExpired)):
                        if action == "reset":
                            self.resetter.reset({"items":["claude_desktop"]})
                        else:
                            self.resetter.restore(batch)
                    self.assertTrue((self.work_home/".local/share/keyrings/login.keyring").is_file())
                    self.assertFalse((self.work_home/".local/share/code-server").exists())
                self.assertEqual(len(self.resetter.list_batches()),1)


@unittest.skipUnless(os.name == "nt", "Windows metadata adaptation")
class WindowsManifestMetadataTest(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.path = Path(self.temporary.name)
        self.fs = WindowsFDs()
        self.enterContext(mock.patch.object(MOD, "os", self.fs))
        fd = self.fs.open(self.path, self.fs.O_RDONLY | self.fs.O_DIRECTORY)
        self.addCleanup(self.fs.close, fd)
        self.directory = MOD.Directory(fd)

    def test_published_manifest_has_matching_named_and_pinned_change_time(self):
        # write_manifest renames its staged file; NTFS ChangeTime can then
        # differ from CreationTime, exposing inconsistent Python stat APIs.
        self.directory.write_manifest({"label": "old"}, 0)
        data, pinned = self.directory.read_manifest(0)
        named = self.directory.stat("manifest.json")
        self.assertEqual(data, {"label": "old"})
        self.assertTrue(os.path.samestat(pinned, named))
        self.assertEqual(pinned.st_size, named.st_size)
        self.assertEqual(pinned.st_mtime_ns, named.st_mtime_ns)
        self.assertEqual(pinned.st_ctime_ns, named.st_ctime_ns)

    def test_manifest_read_rejects_same_size_write_and_metadata_change(self):
        import time
        for mutation in ("same-size-write", "attributes"):
            with self.subTest(mutation=mutation):
                self.directory.write_manifest({"label": "old"}, 0)
                path = self.path / "manifest.json"
                before = self.directory.stat("manifest.json")
                original_stat = self.fs.stat

                def changed(name, **kwargs):
                    # Ensure the mutation is later even on coarse Windows clocks.
                    time.sleep(0.02)
                    if mutation == "same-size-write":
                        path.write_bytes(b'{"label":"new"}')
                    else:
                        os.chmod(path, 0o400)
                    current = original_stat(name, **kwargs)
                    self.assertTrue(os.path.samestat(before, current))
                    self.assertEqual(before.st_size, current.st_size)
                    self.assertNotEqual(before.st_ctime_ns, current.st_ctime_ns)
                    return current

                with mock.patch.object(self.fs, "stat", side_effect=changed):
                    with self.assertRaisesRegex(MOD.Refused, "^manifest_changed$"):
                        self.directory.read_manifest(0)

    def test_manifest_name_replacement_keeps_the_identity_check(self):
        self.directory.write_manifest({"label": "old"}, 0)
        before = self.directory.stat("manifest.json")
        replacement = self.path / "replacement"
        replacement.write_bytes(b'{"label":"old"}')
        os.replace(replacement, self.path / "manifest.json")
        after = self.directory.stat("manifest.json")
        self.assertEqual(before.st_size, after.st_size)
        self.assertFalse(os.path.samestat(before, after))
        with self.assertRaisesRegex(MOD.Refused, "^manifest_stage_changed$"):
            self.directory.check_journal_name("manifest.json", before)


if __name__ == "__main__":
    unittest.main()
