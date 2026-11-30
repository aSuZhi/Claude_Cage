#!/usr/bin/env bash
set -euo pipefail
sudo env DEBIAN_FRONTEND=noninteractive APT_CONFIG="${CAGE_APT_CONFIG:?}" apt-get -o APT::Update::Error-Mode=any update </dev/null
sudo env DEBIAN_FRONTEND=noninteractive APT_CONFIG="${CAGE_APT_CONFIG:?}" apt-get install -y --no-install-recommends locales tzdata iproute2 iptables tigervnc-standalone-server openbox xdg-utils x11-xserver-utils tigervnc-tools novnc websockify fonts-noto-cjk fonts-noto-color-emoji python3-xlib xsettingsd </dev/null
if [ "$(getent passwd cage-control | cut -d: -f6-7)" != "/var/lib/cage-control:/usr/local/lib/cage-control/login" ]; then
  echo 'The protected SSH control account is missing. Stop and start this environment to provision it.' >&2
  exit 1
fi
if ! id cage-browser >/dev/null 2>&1; then
  sudo useradd --create-home --shell /bin/bash cage-browser
fi
python3 - <<'CAGE_BROWSER_ACCOUNT'
import os, pwd
account = pwd.getpwnam('cage-browser')
if account.pw_uid < 1000 or account.pw_uid == os.getuid() or account.pw_dir != '/home/cage-browser':
    raise SystemExit('The browser requires its own ordinary account and home directory.')
CAGE_BROWSER_ACCOUNT
