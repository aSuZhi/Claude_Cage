import contextlib
import hashlib
import os
from pathlib import Path
import runpy
import tempfile
import unittest
from unittest.mock import patch

pub = runpy.run_path(str(Path(__file__).resolve().parents[1] / "internal/cage/publish_claude.py"))


class ArchiveInputTests(unittest.TestCase):
    def test_bounded_same_handle_and_open_flags(self):
        with tempfile.TemporaryDirectory() as temp:
            archive = Path(temp) / "archive"
            archive.write_bytes(b"oversized")
            real_open = os.open
            flags_seen = []

            def open_input(path, flags, *args, **kwargs):
                if path == archive:
                    flags_seen.append(flags)
                    if os.name == "nt":
                        flags &= ~(os.O_NOFOLLOW | os.O_NONBLOCK)
                return real_open(path, flags, *args, **kwargs)

            with contextlib.ExitStack() as stack:
                # Windows lacks these Linux flags. Check the requested mask and
                # exercise the real file handle/size limit using the local OS.
                for name, flag in [("O_NOFOLLOW", 0x20000), ("O_NONBLOCK", 0x800)]:
                    if not hasattr(os, name):
                        stack.enter_context(patch.object(os, name, flag, create=True))
                stack.enter_context(patch.object(os, "open", side_effect=open_input))
                with self.assertRaisesRegex(ValueError, "size"):
                    with pub["verified_archive"](archive, hashlib.sha512(b"oversized").hexdigest(), 3):
                        self.fail("oversized archive accepted")
                self.assertEqual(flags_seen, [os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK])

    @unittest.skipUnless(os.name == "posix", "requires POSIX descriptor-relative publication")
    def test_fifo_symlink_and_destination_permissions(self):
        with tempfile.TemporaryDirectory() as temp:
            anchor = Path(temp)
            fifo = anchor / "fifo"
            os.mkfifo(fifo)
            with self.assertRaises(ValueError):
                with pub["verified_archive"](fifo, "0"*128, 8):
                    self.fail("FIFO accepted")
            linked = anchor / "linked"
            linked.symlink_to(fifo)
            with self.assertRaises(OSError):
                with pub["verified_archive"](linked, "0"*128, 8):
                    self.fail("symlink accepted")
            target = anchor / "bin"
            directory = pub["install_directory"]
            with patch.dict(pub["publish_file"].__globals__, install_directory=lambda p: directory(p,anchor=anchor,owner=os.geteuid())):
                with pub["publish_file"](target, "claude") as f:
                    f.write(b"first")
                with (target/"claude").open("rb") as prior:
                    with pub["publish_file"](target, "claude") as f:
                        f.write(b"second")
                    self.assertEqual(prior.read(), b"first")
                self.assertEqual((target/"claude").stat().st_mode & 0o777, 0o755)
                target.chmod(0o777)
                with self.assertRaises(ValueError):
                    with pub["publish_file"](target, "claude"):
                        self.fail("writable installation directory accepted")


if __name__ == "__main__":
    unittest.main()
