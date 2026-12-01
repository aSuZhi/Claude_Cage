#!/usr/bin/python3 -I
"""Route one URI from the calling Desktop to its broker or registered handler."""
import json
import os
from pathlib import Path
import re
import sys

if len(sys.argv) != 2:
    raise SystemExit(2)
uri = sys.argv[1]
runtime = Path(os.environ["XDG_RUNTIME_DIR"]).resolve()
if runtime.parent != Path("/run") or not re.fullmatch(r"desktop-[0-9a-f]{24}", runtime.name):
    raise SystemExit("invalid Desktop runtime directory")
instance = runtime.name.removeprefix("desktop-")
home = Path.home()
account = home.name == "home" and home.parent.name == instance and home.parent.parent.name == "desktop-profiles"
if account and uri.startswith(("http://", "https://", "claude://", "about:blank")):
    os.execl("/usr/bin/gio", "gio", "open", uri)
if not account:
    if uri.startswith(("http://", "https://", "about:blank")):
        os.execl("/usr/local/bin/cage-open", "cage-open", uri)
    record = json.loads((Path("/usr/local/lib/desktop-apps") / instance / "app.json").read_bytes())
    scheme, sep, _ = uri.partition(":")
    if sep and scheme in record.get("schemes", []):
        command = record["command"][0]
        os.execl(command, command, uri)
os.execl("/usr/local/bin/cage-desktop-files", "cage-desktop-files", "--open", uri)
