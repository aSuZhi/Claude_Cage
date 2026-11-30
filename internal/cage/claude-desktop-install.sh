#!/usr/bin/env bash
set -euo pipefail
mkdir -p "$HOME/.config/claude-cage"
exec 9>"$HOME/.config/claude-cage/desktop-install.lock"
flock -n 9 || { echo 'Claude Desktop installation is already running.' >&2; exit 1; }
if systemctl is-active --quiet cage-claude-desktop.service; then
  echo '请先保存工作并关闭 Claude Desktop，再更新或修复安装。' >&2
  exit 1
fi
case "$(dpkg --print-architecture)" in arm64|amd64) ;; *) echo 'Unsupported desktop architecture.' >&2; exit 1;; esac
temporary=$(mktemp -d)
trap 'rm -rf "$temporary"' EXIT

one_primary() {
  local input=$1 pin=$2
  gpg --no-options --batch --homedir "$temporary/gnupg" --with-colons --fingerprint --show-keys "$input" |
    awk -F: -v pin="$pin" '
      $1 == "pub" { count++; primary=1; next }
      $1 == "sub" { primary=0; next }
      primary && $1 == "fpr" { fingerprint=$10; primary=0 }
      END { exit !(count == 1 && fingerprint == pin) }'
}

verify_desktop_key() {
  local raw=$1 pin=$2 output=$3
  (umask 077; mkdir -p "$temporary/gnupg") || return 1
  one_primary "$raw" "$pin" || return 1
  gpg --no-options --batch --homedir "$temporary/gnupg" --import "$raw" || return 1
  gpg --no-options --batch --homedir "$temporary/gnupg" --armor --export "$pin" >"$output" || return 1
  test -s "$output" && one_primary "$output" "$pin"
}

refresh_desktop_key() (
  set -euo pipefail
  local target=/usr/share/keyrings/claude-desktop-archive-keyring.asc
  cage_curl_download "$temporary/key.asc" --proto '=https' --proto-redir '=https' -fSL --connect-timeout 15 https://downloads.claude.ai/claude-desktop/key.asc -o "$temporary/key.asc"
  verify_desktop_key "$temporary/key.asc" 31DDDE24DDFAB679F42D7BD2BAA929FF1A7ECACE "$temporary/verified.asc" || {
    echo 'Anthropic repository must contain exactly the approved primary key.' >&2
    exit 1
  }
  local stage
  stage=$(sudo mktemp "$target.XXXXXXXX")
  trap 'sudo rm -f -- "$stage"' EXIT
  sudo install -m 0644 "$temporary/verified.asc" "$stage"
  sudo mv -fT -- "$stage" "$target"
)

# Repairs must replace the old keyring before APT can consult its vendor source.
if [[ -e /etc/apt/sources.list.d/claude-desktop.list ]]; then refresh_desktop_key; fi
printf '正在准备安装依赖…\n'
cage_desktop_apt update
# Satisfy the vendor's kde-cli-tools | ... | libglib2.0-bin dependency before
# resolving Claude, so apt does not pull in a KDE/Qt desktop toolchain.
cage_desktop_apt install -y --no-install-recommends ca-certificates curl gnupg dbus-x11 xauth x11-utils x11-xserver-utils tigervnc-standalone-server tigervnc-tools openbox gnome-keyring gcr bubblewrap socat openssh-client libglib2.0-bin ibus ibus-gtk3 gir1.2-ibus-1.0 gir1.2-gtk-3.0 python3-gi python3-pil python3-xlib xsettingsd
if [[ ! -e /etc/apt/sources.list.d/claude-desktop.list ]]; then refresh_desktop_key; fi
printf '%s\n' 'deb [arch=amd64,arm64 signed-by=/usr/share/keyrings/claude-desktop-archive-keyring.asc] https://downloads.claude.ai/claude-desktop/apt/stable stable main' | sudo tee /etc/apt/sources.list.d/claude-desktop.list >/dev/null
declare -F cage_refresh_apt_sources >/dev/null && cage_refresh_apt_sources || :
cage_desktop_apt update
printf '正在下载并安装 Claude Desktop…\n'
# Cowork's nested VM packages are intentionally optional; Chat and Code share
# the official, unmodified desktop binary. Apt verifies repository signatures.
cage_desktop_apt install -y --no-install-recommends claude-desktop
test "$(dpkg-query -W -f='${Status}' claude-desktop)" = 'install ok installed'
printf 'Claude Desktop 已安装。\n'
