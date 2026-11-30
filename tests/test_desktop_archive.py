import hashlib
import io
from pathlib import Path
import runpy
import tarfile
import tempfile
import unittest
from unittest.mock import patch


installer = runpy.run_path(str(Path(__file__).resolve().parents[1] / "internal/workbench/desktop_archive.py"))


def package(entries):
    buf = io.BytesIO()
    with tarfile.open(fileobj=buf, mode="w:gz") as archive:
        for name, kind, *target in entries:
            item = tarfile.TarInfo(name)
            item.type, item.mode = kind, 0o6777
            item.linkname = target[0] if target else "../other" if item.issym() or item.islnk() else ""
            data = b"fixture" if item.isfile() else b""
            item.size = len(data)
            archive.addfile(item, io.BytesIO(data))
    return buf.getvalue()


class DesktopArchiveTests(unittest.TestCase):
    def test_changed_input_rejected_and_replacement_cannot_change_verified_bytes(self):
        data = package([("vendor/app", tarfile.REGTYPE), ("vendor/doc", tarfile.REGTYPE),
                        ("vendor/chrome-sandbox", tarfile.REGTYPE), ("vendor/nested/chrome-sandbox", tarfile.REGTYPE)])
        pin = hashlib.sha256(data).hexdigest()
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            private = root / "private"
            private.mkdir(mode=0o700)
            guest = root / "guest.tar.gz"
            guest.write_bytes(data)
            with guest.open("rb") as incoming, installer["verified_snapshot"](incoming, private, pin) as verified:
                guest.write_bytes(b"changed")
                modes = {}
                chmod = Path.chmod
                def record(path, mode):
                    modes[path.relative_to(private).as_posix()] = mode
                    chmod(path, mode)
                with patch.object(Path, "chmod", record):
                    out = installer["unpack"](verified, private / "tree", "app", [], "chrome-sandbox")
                self.assertEqual((out / "app").read_bytes(), b"fixture")
                self.assertEqual(modes["tree/vendor/app"], 0o755)
                self.assertEqual(modes["tree/vendor/chrome-sandbox"], 0o4755)
                self.assertEqual(modes["tree/vendor/nested/chrome-sandbox"], 0o644)
                self.assertEqual(modes["tree/vendor/doc"], 0o644)
            for expected in ("", pin):
                with guest.open("rb") as incoming, self.assertRaisesRegex(ValueError, "SHA-256"):
                    with installer["verified_snapshot"](incoming, private, expected):
                        self.fail("changed input reached extraction")

    def test_member_validation_precedes_extraction_and_permissions(self):
        for name, kind in [("../entry", tarfile.REGTYPE), ("/entry", tarfile.REGTYPE),
                           ("link", tarfile.SYMTYPE), ("alias", tarfile.LNKTYPE), ("fifo", tarfile.FIFOTYPE)]:
            with self.subTest(name=name), tempfile.TemporaryDirectory() as temp:
                tree = Path(temp) / "release"
                data = package([("app", tarfile.REGTYPE), (name, kind)])
                with self.assertRaises(ValueError):
                    installer["unpack"](io.BytesIO(data), tree, "app", [], "")
                self.assertFalse(tree.exists())

    def test_links_are_scoped_to_the_published_tree(self):
        data = package([("vendor/app", tarfile.REGTYPE), ("vendor/chrome-sandbox", tarfile.REGTYPE),
                        ("vendor/alias", tarfile.LNKTYPE, "vendor/chrome-sandbox"),
                        ("vendor/lib/link", tarfile.SYMTYPE, "../app")])
        with tempfile.TemporaryDirectory() as temp:
            tree = Path(temp) / "tree"
            # Windows can require a separate privilege to create symlinks.
            # Check the exact target sent to the filesystem on every host.
            with patch.object(Path, "symlink_to", autospec=True) as symlink:
                release = installer["unpack"](io.BytesIO(data), tree, "app", [], "chrome-sandbox")
            self.assertEqual(symlink.call_args.args[0], release / "lib/link")
            self.assertEqual(Path(symlink.call_args.args[1]), Path("../app"))
            self.assertFalse((release/"alias").samefile(release/"chrome-sandbox"))
            self.assertEqual((release/"alias").read_bytes(), b"fixture")
        for target in ("../../outside", "/root", "../lib/link"):
            data = package([("vendor/app", tarfile.REGTYPE), ("vendor/lib/link", tarfile.SYMTYPE, target)])
            with tempfile.TemporaryDirectory() as temp, self.assertRaises(ValueError):
                installer["unpack"](io.BytesIO(data), Path(temp)/"tree", "app", [], "")


if __name__ == "__main__":
    unittest.main()
