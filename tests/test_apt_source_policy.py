import runpy
import tempfile
import unittest
from pathlib import Path

policy = runpy.run_path(str(Path(__file__).resolve().parents[1] / "internal/cage/apt_source_policy.py"))


class AptSourcePolicy(unittest.TestCase):
    def test_apt_sources_must_bind_each_stanza_to_approved_keys(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            parts = root / "sources.list.d"
            parts.mkdir()
            (parts / "debian.sources").write_text("Types: deb\nURIs: https://deb.debian.org/debian\nSigned-By: " + policy["DEBIAN"] + "\n")
            self.assertEqual(policy["keyrings"](root), [])
            node = parts / "nodesource.list"
            safe = "deb [arch=amd64 signed-by=" + policy["NODE"] + "] https://deb.nodesource.com/node_24.x nodistro main"
            node.write_text(safe)
            self.assertEqual(policy["keyrings"](root), [(policy["NODE"], "6F71F525282841EEDAF851B42F59B5F99B1BE0B4")])
            for bad in [safe.replace("signed-by=", "trusted=yes signed-by="), safe.replace("nodesource.com", "vendor.invalid"),
                        "deb https://download.docker.com/linux/debian trixie stable",safe.replace(policy["NODE"], "/tmp/unpinned.gpg")]:
                node.write_text(bad)
                with self.assertRaises(ValueError): policy["keyrings"](root)

if __name__ == "__main__":
    unittest.main()
