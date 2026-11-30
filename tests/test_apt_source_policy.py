import runpy
import tempfile
from unittest.mock import patch
import os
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

    def test_deb822_continuations_and_disabled_stanzas(self):
        src = Path("vendor.sources")
        text = "Types: deb\nURIs: https://deb.nodesource.com/node_24.x\n https://other.invalid\nSigned-By: "+policy["NODE"]+"\n"
        fields, = policy["stanzas"](src, text)
        with self.assertRaises(ValueError):
            policy["approved_ring"](fields)
        self.assertEqual(list(policy["stanzas"](src, "Enabled: no\n"+text)), [])
        good = text.replace(" https://other.invalid", " https://deb.nodesource.com/node_24.x")
        self.assertEqual(policy["approved_ring"](next(policy["stanzas"](src, good)))[0], policy["NODE"])

    def test_effective_parts_and_ring_bytes_stay_frozen(self):
        with tempfile.TemporaryDirectory() as d:
            root=Path(d)
            parts=root/"filtered"
            parts.mkdir()
            origin="https://vendor.invalid/apt"
            ring="/etc/apt/keyrings/plugin-vendor.gpg"
            pin="A"*40
            source=parts/"renamed.sources"
            source.write_text(f"Types: deb\nURIs: {origin}\nSuites: stable\nComponents: main\nSigned-By: {ring}\n")
            config=root/"maintenance.conf"
            config.write_text(f'Dir::Etc::sourceparts "{parts.as_posix()}";\n')
            captured=[]
            def command(argv, **kw):
                if argv[0].endswith("apt-config"):
                    captured.append(Path(kw["env"]["APT_CONFIG"]).read_text())
                    return f"MAIN='{root}/absent'\nPARTS='{parts}'\n"
                if "--export" in argv:
                    return b"public fixture"
                if argv[0].endswith("/gpg"):
                    self.assertEqual(Path(argv[-1]).read_bytes(), b"public fixture")
                    return "pub:::::::::\nfpr:::::::::"+pin+"\n"
                self.fail(argv)
            stage=root/"private"
            stage.mkdir()
            original=policy["regular_bytes"]
            def read_file(path, limit, **kw):
                return b"public fixture" if str(path)==ring else original(path,limit,**kw)
            ns=policy["snapshot"].__globals__
            with patch.dict(ns,regular_bytes=read_file), patch.object(os,"O_NONBLOCK",getattr(os,"O_NONBLOCK",0),create=True), patch("tempfile.mkdtemp",return_value=str(stage)), patch("subprocess.check_output",side_effect=command), patch("subprocess.run") as imported:
                result=policy["snapshot"](str(config),"services",origin,pin)
            self.assertIn("--import", imported.call_args.args[0])
            self.assertIn(parts.as_posix(),captured[0])
            source.write_text("changed")
            config.write_text("changed")
            frozen=(stage/"verified.sources").read_text()
            self.assertIn(origin,frozen)
            self.assertNotIn(ring,frozen)
            self.assertEqual((stage/("ring-"+pin+".gpg")).read_bytes(),b"public fixture")
            self.assertIn(str(stage)+"/verified.sources",result.read_text())
            self.assertIn(f'Dir::State::lists "{stage}/lists"', result.read_text())
            self.assertTrue((stage/"lists").is_dir())
            self.assertTrue((stage/"plugin-sources").exists())

    def test_config_hooks_never_reach_apt(self):
        with tempfile.TemporaryDirectory() as d:
            p=Path(d)/"input"
            p.write_text('APT::Update::Pre-Invoke "unapproved";')
            with patch.object(os,"O_NONBLOCK",getattr(os,"O_NONBLOCK",0),create=True),patch("subprocess.check_output") as process:
                with self.assertRaises(ValueError):
                    policy["effective_config"](str(p),Path(d))
                process.assert_not_called()

    def test_services_rechecks_sources_after_tools_snapshot_is_removed(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            parts = root / "parts"
            parts.mkdir()
            source = parts / "debian.list"
            source.write_text(f'deb [signed-by={policy["DEBIAN"]}] https://deb.debian.org/debian trixie main\n')
            make_temp = tempfile.mkdtemp
            def stage(**kwargs):
                return make_temp(prefix=kwargs["prefix"], dir=root)
            def apt_config(argv, **kwargs):
                self.assertEqual(argv[0], "/usr/bin/apt-config")
                return f"MAIN='{root}/unused'\nPARTS='{parts}'\n"
            regular = policy["regular_bytes"]
            def read(path, limit, **kwargs):
                return b"fixture system ring" if str(path) == policy["DEBIAN"] else regular(path, limit, **kwargs)
            with patch("tempfile.mkdtemp",side_effect=stage), patch("subprocess.check_output",side_effect=apt_config), \
                    patch.object(os,"O_NONBLOCK",getattr(os,"O_NONBLOCK",0),create=True), \
                    patch.dict(policy["snapshot"].__globals__,regular_bytes=read):
                first = policy["snapshot"]("/dev/null","all","","")
                policy["shutil"].rmtree(first.parent)
                source.write_text("deb https://unapproved.invalid/debian trixie main\n")
                with self.assertRaises(ValueError):
                    policy["snapshot"]("/dev/null","services","","")
                self.assertFalse(list(root.glob("cage-apt.*")))


if __name__ == "__main__":
    unittest.main()
