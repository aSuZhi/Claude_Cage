"""Identify the keyrings of active APT sources before a strict guest setup."""
from pathlib import Path
import re
import sys

DEBIAN = "/usr/share/keyrings/debian-archive-keyring.gpg"
NODE = "/etc/apt/keyrings/nodesource.asc"
DESKTOP = "/usr/share/keyrings/claude-desktop-archive-keyring.asc"
VENDORS = {
    NODE: ("https://deb.nodesource.com/node_24.x", "6F71F525282841EEDAF851B42F59B5F99B1BE0B4"),
    DESKTOP: ("https://downloads.claude.ai/claude-desktop/apt/stable", "31DDDE24DDFAB679F42D7BD2BAA929FF1A7ECACE"),
}


def keyrings(root):
    approved = set()
    parts = root / "sources.list.d"
    for path in [root / "sources.list", *sorted(parts.glob("*.list")), *sorted(parts.glob("*.sources"))]:
        if not path.exists():
            continue
        lines = [line.split("#", 1)[0].strip() for line in path.read_text().splitlines()]
        stanzas = []
        if path.suffix == ".sources":
            for paragraph in re.split(r"\n\s*\n", "\n".join(lines).strip()):
                fields = {}
                for line in paragraph.splitlines():
                    key, sep, val = line.partition(":")
                    key = key.lower()
                    if not sep or key in fields:
                        raise ValueError(path)
                    fields[key] = val.strip()
                if fields and fields.get("enabled", "yes").lower() != "no":
                    stanzas.append(fields)
        else:
            for line in filter(None, lines):
                match = re.fullmatch(r"deb(?:-src)?\s+\[([^]]+)\]\s+(\S+)\s+.+", line)
                if not match:
                    raise ValueError(path)
                fields = {"uris": match[2]}
                for option in match[1].split():
                    key, sep, val = option.partition("=")
                    if not sep or key.lower() in fields:
                        raise ValueError(path)
                    fields[key.lower()] = val
                stanzas.append(fields)
        for fields in stanzas:
            ring, uris = fields.get("signed-by"), fields.get("uris", "").split()
            if any(k in fields for k in ("trusted", "allow-insecure", "allow-weak", "allow-downgrade-to-insecure")) or not uris:
                raise ValueError(path)
            # A mirror of the distribution must still present Debian signatures.
            if ring == DEBIAN:
                continue
            if ring not in VENDORS or any(uri.rstrip("/") != VENDORS[ring][0] for uri in uris):
                raise ValueError(path)
            approved.add((ring, VENDORS[ring][1]))
    return sorted(approved)


if __name__ == "__main__":
    try:
        for ring, pin in keyrings(Path("/etc/apt")):
            print(ring, pin)
    except (OSError, ValueError) as error:
        sys.exit("未核准的 APT 软件源或签名配置：" + str(error))
