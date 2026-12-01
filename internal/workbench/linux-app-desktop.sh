#!/bin/bash
# Runs as the workspace user. Starts or stops one plugin desktop application in
# a display of its own. The caller supplies a validated instance ID; what the
# instance runs comes only from the record its installation wrote as root.
set -euo pipefail
umask 077
id=$1
action=$2
[[ $id =~ ^[0-9a-f]{24}$ ]]
unit="desktop-$id"
cage_lock_desktop "$unit"
runtime="/run/$unit"
record="/usr/local/lib/desktop-apps/$id/app.json"
base="$HOME/.local/share/desktop-apps/$id"
mkdir -p "$base"
exec 9>"$base/launch.lock"
flock -w 55 9
if [[ $action == stop ]]; then
  if systemctl is-active --quiet "$unit.service"; then
    sudo systemctl stop "$unit.service" 2>/dev/null || ! systemctl is-active --quiet "$unit.service"
  fi
  exit 0
fi
[[ $action == start ]] || exit 2
if systemctl is-active --quiet "$unit.service"; then exit 0; fi
test -s "$record" || { echo '应用尚未安装' >&2; exit 1; }
# The record is root's. A program outside the installed release, or one that
# is missing, stops here instead of running something else.
python3 -I - "$record" <<'CHECK'
import json, os, sys
record = json.load(open(sys.argv[1]))
program = record["command"][0]
if not (os.path.isabs(program) and (program.startswith("/usr/") or program.startswith("/opt/")) and "/../" not in program):
    sys.exit("应用记录无效")
if not os.access(program, os.X_OK):
    sys.exit("应用程序缺失，请修复安装")
CHECK
sudo systemctl reset-failed "$unit.service" 2>/dev/null || :
user=$(id -un)
sudo systemd-run --quiet --no-block --collect --unit="$unit" --service-type=notify \
  --property="User=$user" --property="RuntimeDirectory=$unit" --property=RuntimeDirectoryMode=0700 \
  --property=NotifyAccess=all --property=TimeoutStartSec=60 --property=TimeoutStopSec=8 \
  --property="ExecStop=/bin/bash /usr/local/lib/desktop-finish.sh $runtime $unit.service" \
  --property=KillMode=control-group --property=EnvironmentFile=-/etc/claude-cage/environment \
  /usr/bin/dbus-run-session -- /bin/bash --noprofile --norc -p /usr/local/lib/desktop-app-session.sh "$base" "$record"
ok=
trap 'if [[ -z "$ok" ]]; then sudo systemctl stop "$unit.service" >/dev/null 2>&1 || :; fi' EXIT
for _ in {1..160}; do test -p "$runtime/unlock" && break; sleep .1; done
test -p "$runtime/unlock"
# The child shell opens the FIFO so the timeout covers open as well as write.
# shellcheck disable=SC2016
timeout 5 sh -c 'cat >"$1/unlock"' sh "$runtime"
for _ in {1..460}; do
  if systemctl is-active --quiet "$unit.service"; then ok=1; exit 0; fi
  if systemctl is-failed --quiet "$unit.service"; then exit 1; fi
  sleep .1
done
exit 1
