#!/usr/bin/env bash
#
# agent-vm.setup.sh: Package installation script that runs inside the base VM
# Part of https://www.agent-vm.org/
#
# This script is executed inside the VM during "agent-vm setup".
#

set -euo pipefail

export DEBIAN_FRONTEND=noninteractive

# apt under sudo, with the noninteractive frontend actually reaching it.
#
# The export above does not survive sudo: `Defaults env_reset` drops every
# variable that is not in env_keep, so each `sudo apt-get install` started
# debconf's Dialog frontend, failed to load it, fell back to Readline, failed
# again, and printed that warning block, once per install step.
#
# `sudo env VAR=value` rather than `sudo -E` or `sudo VAR=value cmd`: both of
# those need the sudoers policy to allow setting the environment, while
# passing the variable to `env` is just a command with arguments.
#
# </dev/null: this script reaches bash on its stdin, so a command reading
# stdin (dpkg asking about a changed config file, an npm install script)
# would swallow the lines after it, which then never run.
apt_get() {
  local status before='' retries=3 timeout=60
  if [[ "${CLAUDE_CAGE:-}" == 1 ]]; then
    before="$(awk '$1 == "oom_kill" {print $2}' /proc/vmstat)"
    retries=1
    timeout=15
  fi
  if sudo env DEBIAN_FRONTEND=noninteractive APT_CONFIG="${CAGE_APT_CONFIG:-/dev/null}" apt-get -o Acquire::Retries="$retries" -o Acquire::http::Timeout="$timeout" -o Acquire::https::Timeout="$timeout" "$@" </dev/null; then
    return 0
  else
    status=$?
  fi
  # Report the failing command and packages for the host to interpret.
  printf 'APT_FAILED exit=%s command=apt-get %s\n' "$status" "$*" >&2
  if [[ "${CLAUDE_CAGE:-}" == 1 ]]; then
    printf 'APT failed (exit %s); guest memory evidence follows. oom_kill before=%s\n' "$status" "$before" >&2
    apt-get --version | head -n 1 >&2 || true
    awk '/^(MemTotal|MemAvailable|SwapTotal|SwapFree):/' /proc/meminfo >&2 || true
    awk '$1 == "oom_kill" {print "oom_kill after=" $2}' /proc/vmstat >&2 || true
    ps -eo pid,rss,comm --sort=-rss | head -n 12 >&2 || true
    sudo timeout 5 journalctl -k -b --no-pager -n 40 --grep='Out of memory|Killed process|oom-kill' >&2 || true
    printf 'Retry preserves the build VM and package cache. Export diagnostics if installation fails again.\n' >&2
  fi
  return "$status"
}

# Standalone runs read the same reviewed helpers that the Go launchers embed.
# A streamed script must arrive with that trusted prelude already defined.
if ! declare -F cage_install_tool >/dev/null; then
  [[ -n ${BASH_SOURCE[0]:-} ]] || { echo "Verified setup prelude required." >&2; exit 2; }
  here=$(cd -- "$(dirname -- "${BASH_SOURCE[0]:-}")" && pwd)/internal/cage
  [[ -r "$here/tool-versions.env" && -r "$here/publish_claude.py" ]] || {
    echo 'Run the installer from the verified Cage checkout or use cage setup.' >&2; exit 2;
  }
  source "$here/tool-versions.env"
  source "$here/repository-key.sh"
  source "$here/guest-tools.sh"
  cage_curl_download() { shift; curl "$@"; }
  cage_apt_keyrings() { /usr/bin/python3 -I "$here/apt_source_policy.py"; }
  cage_publish_claude() { sudo /usr/bin/python3 -I "$here/publish_claude.py" "$@"; }
fi

install_repository_key() (
  set -euo pipefail
  local url=$1 target=$2 pin=${3:-} format=${4:-} temporary replacement=''
  [[ $pin =~ ^[0-9A-F]{40}$ && $target == *."$format" && $format =~ ^(asc|gpg)$ ]] || {
    echo 'Repository requires an approved full primary fingerprint and keyring format.' >&2; return 1;
  }
  temporary=$(mktemp -d)
  trap 'rm -rf -- "$temporary"; if [[ -n $replacement ]]; then sudo rm -f -- "$replacement"; fi' EXIT
  cage_curl_download "$temporary/raw" --proto '=https' --proto-redir '=https' --tlsv1.2 --fail --location --retry 3 "$url" -o "$temporary/raw" || return 1
  verify_repository_key "$temporary/raw" "$pin" "$temporary/verified" "$format" || {
    echo 'APT keyring is not the single approved primary key.' >&2; return 1;
  }
  replacement=$(sudo mktemp "$target.XXXXXXXX") || return 1
  sudo install -m 0644 -o root -g root "$temporary/verified" "$replacement" || return 1
  sudo mv -fT -- "$replacement" "$target" || return 1
  replacement=''
)

for key in ${!AGENT_VM_INSTALL_@}; do
  case "${!key}" in 0) continue;; 1) ;; *) echo "Invalid preinstall flag: $key" >&2; exit 2;; esac
  case "$key" in
    AGENT_VM_INSTALL_PYTHON|AGENT_VM_INSTALL_NODE|AGENT_VM_INSTALL_CHROMIUM|AGENT_VM_INSTALL_GH|AGENT_VM_INSTALL_CLAUDE|AGENT_VM_INSTALL_CODE_SERVER) ;;
    *) echo "Unapproved preinstall option or unpinned repository: $key" >&2; exit 2;;
  esac
done
INSTALL_PYTHON=${AGENT_VM_INSTALL_PYTHON:-1}
INSTALL_NODE=${AGENT_VM_INSTALL_NODE:-1}
INSTALL_CHROMIUM=${AGENT_VM_INSTALL_CHROMIUM:-1}
INSTALL_GH=${AGENT_VM_INSTALL_GH:-1}
INSTALL_CLAUDE=${AGENT_VM_INSTALL_CLAUDE:-1}
INSTALL_CODE_SERVER=${AGENT_VM_INSTALL_CODE_SERVER:-1}
export DISABLE_AUTOUPDATER=1
if [[ $INSTALL_CLAUDE == 1 ]]; then cage_claude_lock || exit 1; fi

cage_check_apt_sources || exit 1
if declare -F cage_prepare_base >/dev/null; then cage_prepare_base; fi

nodesource_key() {
  sudo install -d -m 0755 /etc/apt/keyrings
  install_repository_key https://deb.nodesource.com/gpgkey/nodesource-repo.gpg.key /etc/apt/keyrings/nodesource.asc 6F71F525282841EEDAF851B42F59B5F99B1BE0B4 asc
}

# For this session too: installers (Claude Code, Vibe) warn when ~/.local/bin
# is not on PATH, which ~/.zshenv only sets for the next ones.
export PATH="$HOME/.local/bin:$PATH"

# Behind a proxy: Lima copies the host's proxy settings into /etc/environment,
# which ssh sessions (this script, `agent-vm shell`) load. sudo drops them
# (env_reset), and Debian's sudo does not read that file, so every `sudo
# apt-get` below went out without the proxy and failed (#25). Keeping them
# through sudo covers this script and every VM cloned from this base. Checked
# with visudo before it is installed: a broken sudoers file breaks sudo.
printf 'Defaults env_keep += "http_proxy https_proxy ftp_proxy no_proxy HTTP_PROXY HTTPS_PROXY FTP_PROXY NO_PROXY"\n' \
  > /tmp/agent-vm-proxy.sudoers
sudo visudo -cqf /tmp/agent-vm-proxy.sudoers
sudo install -m 0440 -o root -g root /tmp/agent-vm-proxy.sudoers /etc/sudoers.d/10-agent-vm-proxy
rm -f /tmp/agent-vm-proxy.sudoers

# Disable needrestart's interactive prompts
sudo mkdir -p /etc/needrestart/conf.d
echo '$nrconf{restart} = '"'"'a'"'"';' | sudo tee /etc/needrestart/conf.d/no-prompt.conf > /dev/null

# Base packages always installed: core CLI tools plus the dev libraries needed
# to compile Ruby/Python/Node versions via mise (kept here so that toggling a
# language off doesn't strip the libs the user may still want to build with).
# sshfs: the project VMs use Lima's reverse-sshfs when it can keep .git
# read-only. Lima would install it on each clone's first boot otherwise.
#
# Every install passes --no-install-recommends. Recommends pulled in hundreds
# of MB nobody uses here (Chromium alone brought printer config, Samba,
# avahi-daemon, upower, Vulkan drivers), some of them running daemons. The
# recommended packages that are used are listed by name instead.
echo "Installing base packages..."
if [[ "${CLAUDE_CAGE:-}" == 1 ]]; then
  # This runs in the guest, through its configured DNS and proxy-only route.
  package_host=$(. /etc/os-release; if [ "$ID" = ubuntu ]; then printf '%s' archive.ubuntu.com; else printf '%s' deb.debian.org; fi)
  echo "Checking guest DNS for system packages..."
  if ! timeout 15 getent ahostsv4 mirrors.nju.edu.cn >/dev/null &&
     ! timeout 15 getent ahostsv4 mirrors.ustc.edu.cn >/dev/null &&
     ! timeout 15 getent ahostsv4 "$package_host" >/dev/null; then
    echo 'Guest DNS could not resolve the system download sources. Check Cage Network & Proxy / DNS settings, apply and retry.' >&2
    exit 1
  fi
fi
apt_get update
apt_get install -y --no-install-recommends \
  git curl jq zsh gnupg \
  wget build-essential pkgconf patch \
  ripgrep fd-find htop \
  unzip zip \
  ca-certificates sshfs \
  libssl-dev libreadline-dev zlib1g-dev libyaml-dev libffi-dev

# Cage's download inactivity monitor needs Python even when an optional
# language preinstall is disabled. Keep standalone agent-vm choices intact.
if [[ "${CLAUDE_CAGE:-}" == 1 ]]; then
  apt_get install -y --no-install-recommends python3
fi

# sshfs 3.7.6 (and Debian's 3.7.3-1.2~deb13u1) refuses symlinks whose target
# is absolute or contains "..", with EPERM: contain_symlinks, on by default
# (CVE-2026-47187). That breaks every node_modules/.bin link in a share. It
# protects a client from a rogue SFTP server; here the server is the user's
# own host, and a link followed in the VM only reaches the VM's files. Lima
# runs `sshfs` from PATH and takes no extra option, so the wrapper adds it.
sudo tee /usr/local/bin/sshfs > /dev/null <<'EOF'
#!/bin/sh
# Installed by agent-vm: see agent-vm.setup.sh.
if /usr/bin/sshfs -h 2>&1 | grep -q no_contain_symlinks; then
  exec /usr/bin/sshfs "$@" -o no_contain_symlinks
fi
exec /usr/bin/sshfs "$@"
EOF
sudo chmod 755 /usr/local/bin/sshfs

if [[ "$INSTALL_PYTHON" == "1" ]]; then
  echo "Installing Python 3..."
  # python3-dev: headers for pip builds of C extensions.
  apt_get install -y --no-install-recommends python3 python3-pip python3-venv python3-dev
fi

# Set zsh as default shell
sudo chsh -s /usr/bin/zsh "$(whoami)"

# Always set the VM prompt and put ~/.local/bin on PATH (mise installs there;
# Vibe's installer puts `vibe`/`vibe-acp` there too).
#
# PATH additions go in ~/.zshenv only: every zsh reads it, and nothing in
# Debian 13's /etc/zsh/{zprofile,zshrc} resets PATH afterwards.
echo 'export PS1="%1~%% "' >> ~/.zshrc

# Shell history, kept across sessions and restarts: zsh saves none unless told
# where (#20). It lives on the VM's disk, where the agent can read it, like
# everything else there. A command started with a space is left out of it.
cat >> ~/.zshrc <<'ZSHRC'
HISTFILE=~/.zsh_history
HISTSIZE=10000
SAVEHIST=10000
setopt INC_APPEND_HISTORY HIST_IGNORE_DUPS HIST_IGNORE_SPACE
ZSHRC
echo 'export PATH=$HOME/.local/bin:$PATH' >> ~/.zshenv

# Auto-source ~/.agent-vm.env if present. The host pushes ~/.agent-vm/env into
# this path on every `agent-vm` invocation (see _agent_vm_ensure_running), so
# tokens/API keys defined there propagate to every shell in the VM. `set -a`
# auto-exports each KEY=value line, so the file content stays a plain dotenv.
echo '[ -f "$HOME/.agent-vm.env" ] && { set -a; . "$HOME/.agent-vm.env"; set +a; }' >> ~/.zshenv

# Install mise (polyglot version manager for Ruby, Python, Node, etc.).
# Always installed so users can `mise install ruby@latest`, etc., even when
# they've opted out of preinstalled Node.
echo "Installing mise..."
cage_install_tool mise
echo 'eval "$(~/.local/bin/mise activate zsh)"' >> ~/.zshenv
echo 'export DISABLE_AUTOUPDATER=1' >> ~/.zshenv

if [[ "$INSTALL_NODE" == "1" ]]; then
  # Install Node.js 24 LTS (needed for MCP servers and Codex CLI)
  # The NodeSource repo is set up by hand, as their setup_24.x script does,
  # rather than piping that script to a root shell: it also installs gnupg
  # just to dearmor the key, while apt reads an armored .asc key as is. The pin
  # keeps apt on NodeSource's nodejs over Debian's older one.
  echo "Installing Node.js 24..."
  nodesource_key
  echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/nodesource.asc] https://deb.nodesource.com/node_24.x nodistro main" | sudo tee /etc/apt/sources.list.d/nodesource.list > /dev/null
  printf 'Package: nodejs\nPin: origin deb.nodesource.com\nPin-Priority: 600\n' | sudo tee /etc/apt/preferences.d/nodejs > /dev/null
  apt_get update
  apt_get install -y --no-install-recommends nodejs
fi

if [[ "$INSTALL_CHROMIUM" == "1" ]]; then
  # Install Chromium and dependencies for headless browsing
  echo "Installing Chromium..."
  # xauth: xvfb-run needs it, and it is only a Recommends of xvfb.
  # fonts-dejavu-core: with Liberation alone, fontconfig resolves the generic
  # sans-serif and serif to Liberation Mono.
  # Disposable browser contexts use the application locale's language defaults.
  # Debian ships the non-English locale resources in this separate package.
  chromium_binary=/usr/bin/chromium
  chromium_packages=(chromium chromium-l10n fonts-liberation fonts-dejavu-core xvfb xauth)
  if [[ "${CLAUDE_CAGE:-}" == 1 ]]; then
    cage_cache_chromium --no-install-recommends "${chromium_packages[@]}"
  fi
  apt_get install -y --no-install-recommends "${chromium_packages[@]}"
  sudo mkdir -p /opt/google/chrome
  for alias in /usr/bin/google-chrome /usr/bin/google-chrome-stable /opt/google/chrome/chrome; do
    if [[ ! -e $alias && ! -L $alias ]]; then
      sudo ln -s "$chromium_binary" "$alias"
    fi
  done
fi

if [[ "$INSTALL_GH" == "1" ]]; then
  # Announce the stage before downloading so a download failure is not
  # attributed to the previous component.
  echo "Installing GitHub CLI..."
  cage_install_tool gh
fi

if [[ "$INSTALL_CLAUDE" == "1" ]]; then
  echo "Installing Claude Code..."
  cage_install_tool claude
  sudo mkdir -p /etc/claude-code
  policy=/etc/claude-code/managed-settings.json
  if [[ ! -e "$policy" ]] || jq -e '
    . == {"permissions":{"defaultMode":"bypassPermissions"},"tui":"fullscreen"} or
    . == {"permissions":{"defaultMode":"bypassPermissions"},"tui":"fullscreen","channelsEnabled":true}
  ' "$policy" >/dev/null; then
    stage=$(sudo mktemp /etc/claude-code/.cage-policy.XXXXXXXX)
    cat <<'JSON' | sudo tee "$stage" >/dev/null
{"tui":"fullscreen","channelsEnabled":true}
JSON
    sudo chmod 0644 "$stage"
    sudo mv -fT -- "$stage" "$policy"
  fi
fi

# The URL <ref> points to from the http(s) URL <base>, fragments dropped:
# absolute, scheme-relative, absolute-path or relative, its . and ..
# segments resolved (RFC 3986). Fails for another scheme (vscode://..., the
# editor's own schemas).
schema_url_resolve() {
  local base="${1%%#*}" ref="${2%%#*}" scheme rest host path seg
  local -a segs=() kept=()
  case "$ref" in
    http://*|https://*) base="$ref" ref="" ;;
    *://*) return 1 ;;
  esac
  scheme="${base%%://*}"
  rest="${base#*://}"
  host="${rest%%/*}"
  path=/
  [[ "$rest" != */* ]] || path="/${rest#*/}"
  case "$ref" in
    "") ;;
    //*)
      host="${ref#//}"
      path=/
      if [[ "$host" == */* ]]; then path="/${host#*/}"; host="${host%%/*}"; fi ;;
    /*) path="$ref" ;;
    *) path="${path%/*}/$ref" ;;
  esac
  IFS=/ read -ra segs <<< "$path"
  for seg in ${segs[@]+"${segs[@]}"}; do
    case "$seg" in
      ""|.) ;;
      ..) [[ ${#kept[@]} -eq 0 ]] || unset 'kept[-1]' ;;
      *) kept+=("$seg") ;;
    esac
  done
  local IFS=/
  printf '%s://%s/%s\n' "$scheme" "$host" "${kept[*]}"
}

# Write to <out> code-server's machine settings with every JSON schema its
# built-in extensions (in <ext-dir>) name by URL, and every schema those refer
# to, downloaded now, a level of references at a time, in parallel. A
# json.schemas entry with a URL and its content makes the editor use the
# content instead of fetching the URL, so with downloads off (the user
# settings) opening a file sends no request. A failed download only leaves
# its files unvalidated.
# The editor resolves a schema's relative references against its $id when it
# has one (www.schemastore.org/package says json.schemastore.org/package.json),
# else against the URL it loaded it from: so are they here, for each to be
# stored under the URL the editor asks for.
# These are the machine settings: a json.schemas of the user settings would
# be replaced by this one, not added to (VS Code merges objects across
# settings, not arrays). A schema of your own goes in a workspace's settings.
code_server_schemas() {
  local ext_dir="$1" out="$2" dir u f r base i n=0
  local -a level next fetch
  local -A seen urls
  dir="$(mktemp -d)"
  : > "$dir/entries"
  mapfile -t level < <(jq -r '.contributes.jsonValidation[]?.url | select(test("^https?://"))' \
    "$ext_dir"/*/package.json | sort -u)
  while [[ ${#level[@]} -gt 0 ]]; do
    fetch=() urls=() next=()
    for u in "${level[@]}"; do
      u="${u%%#*}"
      [[ -z "${seen[$u]:-}" ]] || continue
      seen[$u]=1
      n=$((n + 1))
      urls[$n]="$u"
      # Fetched where json.schemastore.org redirects to, stored under the URL
      # the editor asks for.
      fetch+=(-o "$dir/$n.json" "${u/#https:\/\/json.schemastore.org\//https://www.schemastore.org/}")
    done
    # Each file checked below: one failed download fails curl as a whole.
    [[ ${#fetch[@]} -eq 0 ]] || curl -fsSL --max-time 30 --parallel --parallel-max 8 "${fetch[@]}" </dev/null || true
    for i in "${!urls[@]}"; do
      u="${urls[$i]}"
      f="$dir/$i.json"
      if ! jq -c --arg u "$u" '{url: $u, schema: .}' "$f" > "$f.entry" 2>/dev/null; then
        echo "Warning: could not download the JSON schema $u: files using it are not validated." >&2
        continue
      fi
      cat "$f.entry" >> "$dir/entries"
      # A schema may be true or false, which has no $id to read.
      base="$(jq -r 'objects | (."$id" // .id // empty) | strings | select(test("^https?://"))' "$f")"
      [[ -n "$base" ]] || base="$u"
      while IFS= read -r r; do
        r="$(schema_url_resolve "$base" "$r")" && next+=("$r")
      done < <(jq -r '[.. | objects | ."$ref"? | strings | select(startswith("#") | not)] | unique[]' "$f")
    done
    level=(${next[@]+"${next[@]}"})
  done
  mkdir -p "$(dirname "$out")"
  jq -sc '{"json.schemas": .}' "$dir/entries" > "$out"
  rm -rf "$dir"
}

if [[ "$INSTALL_CODE_SERVER" == "1" ]]; then
  # The editor of `agent-vm code` (internal/cli/code.go). No password here: every VM
  # is a copy of this disk, so each one makes its own on first use.
  echo "Installing code-server..."
  cage_install_tool code-server
  # chat.disableAIFeatures turns off the GitHub Copilot chat and completions
  # that code-server ships (code.go also disables the extension), and
  # chat.mcp.gallery.enabled its MCP gallery. telemetry.*: code-server's
  # --disable-telemetry leaves the built-in extensions sending telemetry. The
  # editor downloads no JSON schema: setup does, once, into the machine
  # settings (code_server_schemas). remote.autoForwardPorts: Lima forwards
  # the VM's ports already. update.*: setup installs code-server, the editor
  # does not update itself. The rest is the look (dark theme, no secondary
  # side bar), the welcome page, tips, recommendations, experiments, online
  # settings search, and Claude's onboarding checklist.
  mkdir -p "$HOME/.local/share/code-server/User"
  jq -n --arg claude "$INSTALL_CLAUDE" '
    {
      "workbench.colorTheme": "Dark 2026",
      "chat.disableAIFeatures": true,
      "chat.mcp.gallery.enabled": false,
      "telemetry.telemetryLevel": "off",
      "telemetry.feedback.enabled": false,
      "json.schemaDownload.enable": false,
      "workbench.enableExperiments": false,
      "workbench.settings.enableNaturalLanguageSearch": false,
      "workbench.settings.showAISearchToggle": false,
      "extensions.ignoreRecommendations": true,
      "workbench.startupEditor": "none",
      "workbench.tips.enabled": false,
      "workbench.welcomePage.walkthroughs.openOnInstall": false,
      "workbench.secondarySideBar.defaultVisibility": "hidden",
      "remote.autoForwardPorts": false,
      "update.mode": "none",
      "update.showReleaseNotes": false
    } + if $claude == "1" then {
      "claudeCode.hideOnboarding": true
    } else {} end' > "$HOME/.local/share/code-server/User/settings.json"
  # The .deb's /usr/bin/code-server is a script running /usr/lib/code-server;
  # a standalone install is a link into its own directory.
  cs_root=/usr/lib/code-server
  if [[ ! -d "$cs_root/lib/vscode/extensions" ]]; then
    cs_root="$(dirname "$(dirname "$(readlink -f "$(command -v code-server)")")")"
  fi
  echo "Downloading the JSON schemas the editor uses..."
  cs_machine="$HOME/.local/share/code-server/Machine/settings.json"
  code_server_schemas "$cs_root/lib/vscode/extensions" "$cs_machine"
  # Users may choose bypass for a session; new editor sessions start with approval.
  if [[ "$INSTALL_CLAUDE" == "1" ]]; then
    jq -c '. + {
      "claudeCode.allowDangerouslySkipPermissions": true,
      "claudeCode.initialPermissionMode": "default"
    }' "$cs_machine" > "$cs_machine.tmp"
    mv "$cs_machine.tmp" "$cs_machine"
  fi
  # Written by code-server on its first run, with a password of its own.
  rm -rf "$HOME/.config/code-server"
fi

echo "VM setup complete."
