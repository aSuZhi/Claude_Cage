#!/usr/bin/env bash
#
# Checks of agent-vm.setup.sh, the script `agent-vm setup` runs in the base
# VM: its blocks lifted out and run against stubs, nothing installed. Run by
# TestSetupScript (setup_script_test.go), or alone:
#
#   tests/setup-script.sh

set -uo pipefail

SELF_DIR="$(CDPATH= cd -- "$(dirname "${BASH_SOURCE[0]:-$0}")/.." >/dev/null && pwd)"
SETUP_SH="${SETUP_SH:-$SELF_DIR/agent-vm.setup.sh}"

FAIL=0
PASSED=0
pass() { PASSED=$((PASSED + 1)); printf '  ok   %s\n' "$1"; }
fail() { FAIL=$((FAIL + 1)); printf '  FAIL %s\n' "$1"; }
check() {
  if [ "$2" = "$3" ]; then pass "$1"
  else fail "$1"; printf '         expected: %s\n         actual:   %s\n' "$3" "$2"; fi
}
section() { printf '\n%s\n' "$1"; }

SB="$(mktemp -d)"
# Physical path: macOS reaches its temp dir through /private.
SB="$(CDPATH= cd -P -- "$SB" >/dev/null && pwd)"
trap 'rm -rf "$SB"' EXIT

# =============================================================================
section "setup script: apt runs with a working debconf frontend"
# =============================================================================
# `export DEBIAN_FRONTEND=noninteractive` does not survive sudo's env_reset,
# so an apt call that does not carry the variable itself prints debconf's
# "unable to initialize frontend: Dialog" block on every install step.
if grep -qE '^[^#]*sudo apt-get' "$SETUP_SH"; then
  fail "an apt call bypasses apt_get: $(grep -nE '^[^#]*sudo apt-get' "$SETUP_SH" | head -1)"
else
  pass "every apt call goes through apt_get"
fi
# The script reaches bash on its stdin: a command that reads stdin swallows the
# lines after it. Here sudo stands for a dpkg prompt, reading all it can.
apt_fn="$(sed -n '/^apt_get() {/,/^}/p' "$SETUP_SH")"
check "apt_get does not read the script's stdin" \
  "$({ printf 'sudo() { cat >/dev/null; }\n%s\napt_get update\necho after\n' "$apt_fn"; } | bash 2>/dev/null)" "after"
check "npm installs do not read it either" \
  "$(grep -E '^[^#]*npm i ' "$SETUP_SH" | grep -vc '</dev/null$')" "0"
if grep -qE 'sudo env DEBIAN_FRONTEND=noninteractive (APT_CONFIG=[^ ]+ )?apt-get' "$SETUP_SH"; then
  pass "apt_get hands the frontend to sudo"
else
  fail "apt_get no longer passes DEBIAN_FRONTEND through sudo"
fi
# Recommends pull in Samba, avahi-daemon, printer config... via Chromium.
if grep -qv -- '--no-install-recommends' <<< "$(grep -E '^[^#]*apt_get install' "$SETUP_SH")"; then
  fail "an install pulls in Recommends: $(grep -nE '^[^#]*apt_get install' "$SETUP_SH" | grep -v -- '--no-install-recommends' | head -1)"
else
  pass "every apt install skips Recommends"
fi
if grep -qE '^[^#]*\| *sudo( -E)? bash' "$SETUP_SH"; then
  fail "a remote script is piped to a root shell: $(grep -nE '^[^#]*\| *sudo( -E)? bash' "$SETUP_SH" | head -1)"
else
  pass "no remote script runs as root"
fi

# Exercise the real package transaction without installing on the host.
chromium_block="$(awk '/^if \[\[ "\$INSTALL_CHROMIUM" == "1" \]\]; then/,/^fi$/' "$SETUP_SH")"
chromium_install="$(
  INSTALL_CHROMIUM=1 CLAUDE_CAGE=1
  sudo() { :; }
  apt_get() { printf 'install: %s\n' "$*"; }
  cage_cache_chromium() { printf 'cache: %s\n' "$*"; }
  eval "$chromium_block"
)"
case "$chromium_install" in
  *'install: install -y --no-install-recommends chromium chromium-l10n '*) pass "Chromium explicitly installs its language packs";;
  *) fail "Chromium install omits language packs: $chromium_install";;
esac

# Behind a proxy, sudo must keep the proxy settings Lima puts in the guest's
# environment (#25): installed before the first apt call, and checked by
# visudo first, since a broken sudoers file breaks sudo.
proxy_line="$(grep -n '/etc/sudoers.d/10-agent-vm-proxy' "$SETUP_SH" | head -1 | cut -d: -f1)"
visudo_line="$(grep -n 'sudo visudo -cqf /tmp/agent-vm-proxy.sudoers' "$SETUP_SH" | head -1 | cut -d: -f1)"
apt_line="$(grep -nE '^[^#]*apt_get (update|install)' "$SETUP_SH" | head -1 | cut -d: -f1)"
if [ -n "$proxy_line" ] && [ -n "$visudo_line" ] && [ "$visudo_line" -lt "$proxy_line" ] && [ "$proxy_line" -lt "$apt_line" ]; then
  pass "sudo keeps the proxy settings from before the first apt call, checked by visudo"
else
  fail "proxy sudoers drop-in: visudo at ${visudo_line:-none}, install at ${proxy_line:-none}, first apt at ${apt_line:-none}"
fi
kept=" $(grep -o 'env_keep += "[^"]*"' "$SETUP_SH" | cut -d'"' -f2) "
dropped=""
for v in http_proxy https_proxy ftp_proxy no_proxy HTTP_PROXY HTTPS_PROXY FTP_PROXY NO_PROXY; do
  case "$kept" in *" $v "*) ;; *) dropped="$dropped $v" ;; esac
done
check "sudo keeps every proxy variable, both cases" "$dropped" ""

# Shell history in the VM (#20): the block setup appends to ~/.zshrc, run by
# zsh itself.
sed -n "/^cat >> ~\/.zshrc <<'ZSHRC'/,/^ZSHRC\$/p" "$SETUP_SH" | sed '1d;$d' > "$SB/zshrc-history"
if command -v zsh >/dev/null 2>&1; then
  check "zsh history: saved to a file, space-prefixed commands left out" \
    "$(HOME="$SB" zsh -fc '. "$1"; print -r -- "$HISTFILE $SAVEHIST"; [[ -o histignorespace && -o incappendhistory ]] && print opts' _ "$SB/zshrc-history")" \
    "$SB/.zsh_history 10000
opts"
else
  printf '  skip zsh history (zsh not installed)\n'
fi

# The sshfs wrapper, run against a stub that stands for /usr/bin/sshfs:
# no_contain_symlinks is added only when that sshfs knows it (#22).
sed -n '/^sudo tee \/usr\/local\/bin\/sshfs/,/^EOF$/p' "$SETUP_SH" | sed '1d;$d' \
  | sed "s|/usr/bin/sshfs|$SB/sshfs-real|g" > "$SB/sshfs-wrapper"
sshfs_stub() {  # <help text>
  printf '#!/bin/sh\n[ "$1" = -h ] && { echo "%s"; exit 1; }\necho "$*"\n' "$1" > "$SB/sshfs-real"
  chmod +x "$SB/sshfs-real"
}
sshfs_stub '    -o no_contain_symlinks allow all symlink targets'
check "sshfs wrapper: turns contain_symlinks off where it exists" \
  "$(sh "$SB/sshfs-wrapper" ':/p' /p -o slave -o allow_other)" ":/p /p -o slave -o allow_other -o no_contain_symlinks"
sshfs_stub '    -o follow_symlinks'
check "sshfs wrapper: an older sshfs gets the arguments unchanged" \
  "$(sh "$SB/sshfs-wrapper" ':/p' /p -o slave)" ":/p /p -o slave"

# Refused options fail before sudo, APT or any downloader.
section "unapproved setup options"
mkdir -p "$SB/blocked"
for tool in curl wget npm npx apt-get sudo; do
  printf '#!/bin/sh\necho unexpected >> "$CAGE_TEST_CALLS"\nexit 99\n' > "$SB/blocked/$tool"
  chmod +x "$SB/blocked/$tool"
done
for option in RUST DOCKER OPENCODE CODEX VIBE PI CODE_CLAUDE MCP_CHROME MCP_PLAYWRIGHT; do
  if env "AGENT_VM_INSTALL_$option=1" PATH="$SB/blocked:$PATH" CAGE_TEST_CALLS="$SB/calls" bash "$SETUP_SH" > "$SB/out" 2>&1; then
    fail "$option accepted"
  elif grep -q 'Unapproved preinstall' "$SB/out" && [[ ! -e "$SB/calls" ]]; then
    pass "$option rejected before external commands"
  else fail "$option called a blocked tool or gave the wrong reason"; fi
done

section "code-server JSON schemas"
# =============================================================================
# code_server_schemas against a fake code-server and a curl serving files of
# $SCH/web, named after the URL, recording what it was asked for. It runs in
# the VM, under bash 4 or later.
if ! command -v jq >/dev/null 2>&1 || [ "${BASH_VERSINFO[0]}" -lt 4 ]; then
  printf '  skip code-server schema tests (needs jq and bash 4)\n'
else
  SCH="$SB/schemas"; mkdir -p "$SCH/ext/a" "$SCH/ext/b" "$SCH/web"
  web() { printf '%s' "$1" | tr -c 'a-zA-Z0-9' _; }
  echo '{"contributes":{"jsonValidation":[{"fileMatch":"a.json","url":"https://h.test/s/a"},{"fileMatch":"x","url":"vscode://schemas/x"}]}}' > "$SCH/ext/a/package.json"
  echo '{"contributes":{"jsonValidation":[{"fileMatch":"b.json","url":"https://json.schemastore.org/b"},{"fileMatch":"g","url":"https://h.test/gone"}]}}' > "$SCH/ext/b/package.json"
  # a: an absolute ref, a relative one with ./ and a fragment, a local one,
  # and one to the editor's own schemas.
  echo '{"$ref":"#/definitions/x","definitions":{"x":{"$ref":"https://h.test/abs.json"},"y":{"$ref":"./rel.json#/z"},"z":{"$ref":"vscode://schemas/settings"},"w":{"properties":{"$ref":{"type":"string"}}}}}' > "$SCH/web/$(web https://h.test/s/a)"
  # abs refers to a schema that is no object: true is a valid schema.
  echo '{"type":"object","properties":{"t":{"$ref":"https://h.test/true.json"}}}' > "$SCH/web/$(web https://h.test/abs.json)"
  echo 'true' > "$SCH/web/$(web https://h.test/true.json)"
  echo '{"$ref":"../top.json"}' > "$SCH/web/$(web https://h.test/s/rel.json)"
  echo '{"type":"string"}' > "$SCH/web/$(web https://h.test/top.json)"
  echo '{"type":"number"}' > "$SCH/web/$(web https://www.schemastore.org/b)"
  # c: listed at one URL, its $id another, which its relative references
  # follow, as the editor's do. d: references up two folders.
  mkdir -p "$SCH/ext/c"
  echo '{"contributes":{"jsonValidation":[{"fileMatch":"c.json","url":"https://www.schemastore.org/package"},{"fileMatch":"d.json","url":"https://h.test/s/a/b/d.json"}]}}' > "$SCH/ext/c/package.json"
  echo '{"$id":"https://json.schemastore.org/package.json","properties":{"e":{"$ref":"eslintrc.json#"}}}' > "$SCH/web/$(web https://www.schemastore.org/package)"
  echo '{"type":"boolean"}' > "$SCH/web/$(web https://www.schemastore.org/eslintrc.json)"
  echo '{"$ref":"../../c.json"}' > "$SCH/web/$(web https://h.test/s/a/b/d.json)"
  echo '{"type":"null"}' > "$SCH/web/$(web https://h.test/s/c.json)"
  out="$( ( curl() {
              local o="" st=0
              echo call >> "$SCH/calls"
              while [ $# -gt 0 ]; do
                case "$1" in
                  -o) o="$2"; shift 2 ;;
                  --parallel-max|--max-time) shift 2 ;;
                  -*) shift ;;
                  *)
                    echo "$1" >> "$SCH/fetched"
                    if [ -f "$SCH/web/$(web "$1")" ]; then cp "$SCH/web/$(web "$1")" "$o"; else st=22; fi
                    shift ;;
                esac
              done
              return "$st"
            }
            set -euo pipefail
            eval "$(awk '/^(code_server_schemas|schema_url_resolve)\(\) \{/,/^\}/' "$SETUP_SH")"
            code_server_schemas "$SCH/ext" "$SCH/machine/settings.json"; echo "rc=$?" ) 2>&1)"
  check "every schema named, and every one they refer to, by the URL the editor asks" \
    "$(jq -r '."json.schemas"[].url' "$SCH/machine/settings.json" 2>/dev/null | sort | tr '\n' ' ')" \
    "https://h.test/abs.json https://h.test/s/a https://h.test/s/a/b/d.json https://h.test/s/c.json https://h.test/s/rel.json https://h.test/top.json https://h.test/true.json https://json.schemastore.org/b https://json.schemastore.org/eslintrc.json https://www.schemastore.org/package "
  check "a level of references fetched in one call" "$(wc -l < "$SCH/calls" | tr -d ' ')" "3"
  check "each with its content" \
    "$(jq -r '."json.schemas"[] | select(.url == "https://h.test/top.json") | .schema.type' "$SCH/machine/settings.json" 2>/dev/null)" "string"
  check "json.schemastore.org fetched from www.schemastore.org, where it redirects" \
    "$(grep -c 'json.schemastore.org' "$SCH/fetched"; grep -c '^https://www.schemastore.org/b$' "$SCH/fetched")" "$(printf '0\n1')"
  check "the editor's own schemas are left alone" "$(grep -c vscode "$SCH/fetched")" "0"
  case "$out" in
    *"could not download the JSON schema https://h.test/gone"*"rc=0") pass "a failed download is a warning, not a failure" ;;
    *) fail "failed download: $out" ;;
  esac
fi

# =============================================================================
section "code-server install block"
# =============================================================================
if command -v jq >/dev/null; then
  cs_block="$(awk '/^if \\[\\[ "\\$INSTALL_CODE_SERVER" == "1" \\]\\]; then/,/^fi$/' "$SETUP_SH")"
  (
    set -e
    HOME="$SB/editor"; INSTALL_CODE_SERVER=1; INSTALL_CLAUDE=1
    cage_install_tool() { [[ $1 == code-server ]]; }
    code-server() { return 1; }
    code_server_schemas() { mkdir -p "$(dirname "$2")"; echo '{}' >"$2"; }
    eval "$cs_block"
    jq -e '."claudeCode.initialPermissionMode" == "default" and ."claudeCode.allowDangerouslySkipPermissions" == true' "$HOME/.local/share/code-server/Machine/settings.json" >/dev/null
  ) && pass "pinned editor and explicit permissions" || fail "editor settings"
fi

printf '\n%s passed, %s failed\n' "$PASSED" "$FAIL"
[ "$FAIL" -eq 0 ] || exit 1
