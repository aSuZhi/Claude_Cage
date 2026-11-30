#!/usr/bin/env bash
# Only fixture files can be downloaded. The production publisher writes into a temporary prefix.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
export HOME="$tmp/home" PYTHONDONTWRITEBYTECODE=1
mkdir -p "$HOME" "$tmp/registry"
source "$root/internal/cage/guest-tools.sh"
# Git Bash lacks util-linux flock. The test exercises serial transactions.
command -v flock >/dev/null || flock() { :; }
py=python3; "$py" -c 'import sys' >/dev/null 2>&1 || py=python
cage_curl_download() {
  local part=$1 arg source=''
  shift
  for arg in "$@"; do case $arg in https://registry.npmjs.org/@anthropic-ai/*) source="$tmp/registry/${arg##*/}";; esac; done
  [[ -f $source ]] || return 22
  printf '%s\n' "$source" >>"$tmp/downloads"
  cp "$source" "$part" && printf 200
}
# Substitute the privileged prefix and user symlink, leaving archive validation and publishing intact.
cage_publish_claude() {
  "$py" - "$root/internal/cage/publish_claude.py" "$tmp/prefix" "$@" <<'PY'
import contextlib, functools, os, runpy, sys, tempfile
from pathlib import Path
ns = runpy.run_path(sys.argv[1])
prefix = Path(sys.argv[2])
prefix.mkdir(mode=0o700, exist_ok=True)
publish = ns["publish"]
if os.name == "nt":
    # Windows exercises package parsing, hash locks, repair and atomic replacement.
    # Linux-only file flags and dir_fd confinement have separate POSIX tests.
    os.O_NOFOLLOW = os.O_NONBLOCK = 0
    @contextlib.contextmanager
    def fixture_stage(directory, name):
        directory.mkdir(parents=True, exist_ok=True)
        with tempfile.NamedTemporaryFile(dir=directory,delete=False) as f:
            yield f
        os.replace(f.name, directory / name)
    publish.__globals__["publish_file"] = fixture_stage
else:
    publish.__globals__["install_directory"] = functools.partial(ns["install_directory"], anchor=prefix, owner=os.geteuid())
publish(*sys.argv[3:],prefix=prefix)
PY
}
ln() { [[ $1 == -sfnT && $2 == /usr/local/bin/claude ]]; }
make_version() {
  CAGE_CLAUDE_VERSION=$1
  "$py" - "$tmp/registry" "$1" "${2:-}" <<'PY'
import io,json,sys,tarfile
from pathlib import Path
dst,version,issue=Path(sys.argv[1]),sys.argv[2],sys.argv[3]
for pkg,arch,machine in [("claude-code",None,0),("claude-code-linux-x64","x64",62),("claude-code-linux-arm64","arm64",183)]:
    meta={"name":"@anthropic-ai/"+pkg,"version":version}
    if arch:
        meta.update(cpu=[arch],os=["linux"])
    else:
        meta["optionalDependencies"]={"@anthropic-ai/claude-code-linux-"+a:version for a in ("x64","arm64")}
        if issue=="dependency": meta["dependencies"]={"unreviewed":"*"}
    with tarfile.open(dst/(pkg+"-"+version+".tgz"),"w:gz") as t:
        def add(name,data):
            info=tarfile.TarInfo("package/"+name);info.size=len(data)
            t.addfile(info,io.BytesIO(data))
        add("package.json",json.dumps(meta).encode())
        if arch:
            add("bin/claude",b"\x7fELF\x02\x01"+bytes(12)+(0 if issue=="machine" else machine).to_bytes(2,"little")+version.encode())
PY
  CAGE_CLAUDE_MAIN_SHA512=$(sha512sum "$tmp/registry/claude-code-$1.tgz" | cut -d' ' -f1)
  CAGE_CLAUDE_AMD64_SHA512=$(sha512sum "$tmp/registry/claude-code-linux-x64-$1.tgz" | cut -d' ' -f1)
  CAGE_CLAUDE_ARM64_SHA512=$(sha512sum "$tmp/registry/claude-code-linux-arm64-$1.tgz" | cut -d' ' -f1)
}
deny() { if "$@"; then echo 'unexpected success' >&2; exit 1; fi; }
source "$root/internal/cage/tool-versions.env"
CAGE_CLAUDE_MAIN_SHA512=''
deny cage_install_pinned_claude amd64
test ! -e "$tmp/downloads"
make_version 0.0.1
cage_install_pinned_claude amd64
test "$(wc -l <"$tmp/downloads")" -eq 2
target="$tmp/prefix/lib/cage-claude/$CAGE_CLAUDE_VERSION-$CAGE_CLAUDE_AMD64_SHA512/claude"
first=$(sha512sum "$target")
cage_install_pinned_claude amd64
test "$(wc -l <"$tmp/downloads")" -eq 2
printf corrupt >"$target"
cage_install_pinned_claude amd64
test "$(sha512sum "$target")" = "$first"
cp "$tmp/prefix/bin/claude" "$tmp/v1"
make_version 0.0.2
cage_install_pinned_claude arm64
grep -Fq "0.0.2-$CAGE_CLAUDE_ARM64_SHA512" "$tmp/prefix/bin/claude"
# Restore the original exact lock and verified cache for a downgrade.
CAGE_CLAUDE_VERSION=0.0.1
for tuple in 'MAIN claude-code' 'AMD64 claude-code-linux-x64' 'ARM64 claude-code-linux-arm64'; do
  read -r key name <<<"$tuple"
  printf -v "CAGE_CLAUDE_${key}_SHA512" '%s' "$(sha512sum "$tmp/registry/$name-0.0.1.tgz" | cut -d' ' -f1)"
done
cage_install_pinned_claude amd64
cmp "$tmp/v1" "$tmp/prefix/bin/claude"
for key in MAIN AMD64; do
  (printf -v "CAGE_CLAUDE_${key}_SHA512" '%0128d' 1; deny cage_install_pinned_claude amd64)
  cmp "$tmp/v1" "$tmp/prefix/bin/claude"
done
for fault in dependency machine; do
  make_version 0.0.3 "$fault"
  deny cage_install_pinned_claude amd64
  cmp "$tmp/v1" "$tmp/prefix/bin/claude"
done
echo 'PASS pinned install: empty lock, both architectures, cold/hot cache, tampered executable, upgrade, downgrade, bad hashes, dependencies, wrong ELF, prior launcher preserved'
