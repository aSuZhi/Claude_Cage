#!/bin/bash -p
export PATH=/usr/local/bin:/usr/bin:/bin
set -euo pipefail
cage_lock_desktop "${RUNTIME_DIRECTORY##*/}" service
umask 077
base=$1
code=$2
if [[ $code == default ]]; then
  config="$base/code"
else
  config="$HOME/.local/share/cage/claude-accounts/$code/config"
fi
mkdir -p "$config"
# Desktop's Code tab starts the CLI without Cage's launch flags. Link the
# shared skills and instructions and add shared settings first; a conflict
# keeps the original files, is logged by this unit and does not block Desktop.
if [[ $code != default ]]; then
  /usr/local/bin/cage-claude-account share "$code" >/dev/null || :
fi
# client_runtime creates temporary compatibility aliases. Resolve the path
# inside the service's private /tmp so it also exists for the Code tab.
export CLAUDE_CONFIG_DIR
CLAUDE_CONFIG_DIR=$(python3 -I -c 'import runpy,sys;print(runpy.run_path("/usr/local/bin/client_runtime.py")["path"](sys.argv[1]))' "$config")
work_home=$HOME
export HOME="$base/home" XDG_RUNTIME_DIR="$RUNTIME_DIRECTORY"
unset RUNTIME_DIRECTORY INVOCATION_ID JOURNAL_STREAM SYSTEMD_EXEC_PID
rm -f "$XDG_RUNTIME_DIR/stopping"
app=
# shellcheck disable=SC2329
on_term() {
  if [[ -n "$app" ]]; then
    kill -TERM "$app" 2>/dev/null || :
  fi
  if [[ -f "$XDG_RUNTIME_DIR/stopping" ]]; then
    rm -f "$XDG_RUNTIME_DIR/stopping"
    exit 0
  fi
  trap - TERM
  kill -TERM "$$"
}
trap on_term TERM
export PATH=/usr/bin:/bin XDG_CURRENT_DESKTOP=Openbox
mkdir -p "$HOME" "$base/data" "$HOME/.local/share/applications" "$HOME/.config"
# Give the login browser the same profile, network namespace and callback
# handler as its originating Desktop. gio reads these defaults in this HOME.
/usr/bin/python3 -I - "$base" <<'PY'
from pathlib import Path
import sys
from configparser import ConfigParser
base=Path(sys.argv[1])
apps=Path.home()/'.local/share/applications'
import re
def arg(path):
    # xdg-utils splits Exec on whitespace and keeps quote marks. Quote only
    # when needed, so the common path also survives that fallback parser.
    if re.fullmatch(r'[A-Za-z0-9_@+=:,./-]+', str(path)):
        return str(path)
    return '"'+str(path).replace('\\','\\\\').replace('"','\\"').replace('$','\\$').replace('`','\\`').replace('%','%%')+'"'
# Claude registers this desktop ID again at startup. A per-profile entry
# with the same ID keeps that registration pointed at the original process.
# The portal builds its chooser from the MIME cache, even when the default
# handler in mimeapps.list is already correct. Minimal guests lack the updater.
cache = ConfigParser(interpolation=None)
cache.optionxform = str
cache.read(apps/'mimeinfo.cache')
if 'MIME Cache' not in cache:
    cache.add_section('MIME Cache')
for name,mimes,line in [
 ('com.anthropic.Claude',['claude'],'/usr/bin/claude-desktop '+arg('--user-data-dir='+str(base/'data'))+' %u'),
 ('web',['http','https'],'/usr/bin/python3 -I /usr/local/lib/desktop-auth-browser.py %u')]:
    (apps/(name+'.desktop')).write_text('[Desktop Entry]\nType=Application\nName='+name+'\nExec='+line+'\nMimeType='+''.join('x-scheme-handler/'+m+';' for m in mimes)+'\n')
    for mime in mimes:
        cache['MIME Cache']['x-scheme-handler/'+mime]=name+'.desktop;'
with (apps/'mimeinfo.cache').open('w') as output:
    cache.write(output,space_around_delimiters=False)
(Path.home()/'.config/mimeapps.list').write_text('[Default Applications]\nx-scheme-handler/claude=com.anthropic.Claude.desktop;\nx-scheme-handler/http=web.desktop;\nx-scheme-handler/https=web.desktop;\n')
PY
export XAUTHORITY="$XDG_RUNTIME_DIR/Xauthority"
touch "$XAUTHORITY"
cookie=$(mcookie)
# -displayfd picks a free X display under concurrent launches.
xauth -f "$XAUTHORITY" add :0 . "$cookie"
od -An -N4 -tx1 /dev/urandom | tr -d ' \n' > "$XDG_RUNTIME_DIR/password"
tigervncpasswd -f < "$XDG_RUNTIME_DIR/password" > "$XDG_RUNTIME_DIR/vnc-password"
# The viewer sets the density of the screen showing it through the settings
# manager; until then the configured one applies. Record both for the viewer.
display_scale=2
if [[ -r /etc/claude-cage/display-scale && $(< /etc/claude-cage/display-scale) == 1.5 ]]; then
  display_scale=1.5
fi
printf '%s\n' "$display_scale" > "$XDG_RUNTIME_DIR/display-scale"
printf '%s\n' "$display_scale" > "$XDG_RUNTIME_DIR/base-display-scale"
dpi=$(awk -v scale="$display_scale" 'BEGIN {printf "%.0f", scale * 96 * 1024}')
# Start with the logical size an earlier version had at 96 DPI.
geometry=$(awk -v scale="$display_scale" 'BEGIN {printf "%dx%d", 1280 * scale, 800 * scale}')
Xtigervnc -displayfd 3 3>"$XDG_RUNTIME_DIR/display" -geometry "$geometry" -depth 24 -rfbport -1 -rfbunixpath "$XDG_RUNTIME_DIR/vnc.sock" -rfbunixmode 0600 -auth "$XAUTHORITY" -nolisten tcp -SecurityTypes VncAuth -PasswordFile "$XDG_RUNTIME_DIR/vnc-password" &
for _ in {1..100}; do test -s "$XDG_RUNTIME_DIR/display" && break; sleep .05; done
export DISPLAY=":$(cat "$XDG_RUNTIME_DIR/display")"
xauth -f "$XAUTHORITY" add "$DISPLAY" . "$cookie"
# The environment file's values win over the unit's own Environment=, so the
# account's region arrives under other names and is applied here.
if [[ -n "${account_tz:-}" ]]; then export TZ=$account_tz; fi
if [[ -n "${account_language:-}" ]]; then CAGE_LANGUAGE=$account_language; fi
unset account_tz account_language
desktop_lang=""
if [[ "${CAGE_LANGUAGE:-}" =~ ^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$ ]]; then
  desktop_lang="${CAGE_LANGUAGE}"
  printf '%s\n' "$desktop_lang" > "$XDG_RUNTIME_DIR/browser-language"
fi
unset CAGE_LANGUAGE
dbus-update-activation-environment DISPLAY XAUTHORITY HOME XDG_RUNTIME_DIR TZ LANG LC_ALL
if [ -n "${DBUS_SESSION_BUS_ADDRESS:-}" ]; then
  printf '%s' "$DBUS_SESSION_BUS_ADDRESS" > "$XDG_RUNTIME_DIR/bus-address"
fi
cat > "$XDG_RUNTIME_DIR/windows.xml" <<'XML'
<openbox_config xmlns="http://openbox.org/3.4/rc"><desktops><number>1</number></desktops><applications><application type="normal"><decor>no</decor><maximized>yes</maximized></application></applications></openbox_config>
XML
openbox --config-file "$XDG_RUNTIME_DIR/windows.xml" >/dev/null 2>&1 &
# Pace this instance's display independently of the other Desktop sessions.
if [ -x /usr/local/bin/cage-display-governor ]; then
  /usr/local/bin/cage-display-governor &
fi
# Settings that stay as they are when the density changes. Electron draws its
# own GTK controls; Openbox decorations alone do not hide them.
printf 'Gtk/DecorationLayout ":"\n' > "$XDG_RUNTIME_DIR/xsettings.fixed"
if [ "$display_scale" = 1.5 ]; then
  printf 'Gtk/EnableAnimations 0\n' >> "$XDG_RUNTIME_DIR/xsettings.fixed"
fi
guest_theme=
if [ -r "$work_home/.config/claude-cage/theme-variant" ]; then
  read -r guest_theme < "$work_home/.config/claude-cage/theme-variant" || true
  if [ "$guest_theme" = dark ]; then
    printf 'Net/ThemeName "Adwaita-dark"\nGtk/ApplicationPreferDarkTheme 1\n' >> "$XDG_RUNTIME_DIR/xsettings.fixed"
  elif [ "$guest_theme" = light ]; then
    printf 'Net/ThemeName "Adwaita"\nGtk/ApplicationPreferDarkTheme 0\n' >> "$XDG_RUNTIME_DIR/xsettings.fixed"
  fi
fi
if [ -n "$guest_theme" ]; then
  if [ -x /usr/local/bin/cage-apply-theme ]; then
    HOME="$work_home" /usr/local/bin/cage-apply-theme "$guest_theme" >/dev/null 2>&1 || true
  fi
  if command -v gsettings >/dev/null 2>&1; then
    if [ "$guest_theme" = dark ]; then
      gsettings set org.gnome.desktop.interface color-scheme prefer-dark 2>/dev/null || true
      gsettings set org.gnome.desktop.interface gtk-theme Adwaita-dark 2>/dev/null || true
    elif [ "$guest_theme" = light ]; then
      gsettings set org.gnome.desktop.interface color-scheme prefer-light 2>/dev/null || true
      gsettings set org.gnome.desktop.interface gtk-theme Adwaita 2>/dev/null || true
    fi
  fi
fi
{ printf 'Xft/DPI %s\nGdk/WindowScalingFactor 1\nGdk/UnscaledDPI %s\n' "$dpi" "$dpi"; cat "$XDG_RUNTIME_DIR/xsettings.fixed"; } > "$XDG_RUNTIME_DIR/xsettings.conf"
xsettingsd --config="$XDG_RUNTIME_DIR/xsettings.conf" &
printf '%s\n' "$!" > "$XDG_RUNTIME_DIR/xsettings.pid"
/usr/bin/python3 -I - <<'PYSETTINGS'
from Xlib import display
import time
d = display.Display()
selection = d.intern_atom('_XSETTINGS_S0')
for _ in range(60):
    if d.get_selection_owner(selection):
        break
    time.sleep(.05)
else:
    raise SystemExit('Desktop display settings unavailable')
d.close()
PYSETTINGS
mkfifo "$XDG_RUNTIME_DIR/unlock"
gnome-keyring-daemon --unlock --components=secrets < "$XDG_RUNTIME_DIR/unlock" >/dev/null
rm "$XDG_RUNTIME_DIR/unlock"
for _ in {1..60}; do
  gdbus call --session --dest org.freedesktop.secrets --object-path /org/freedesktop/secrets/aliases/default --method org.freedesktop.DBus.Properties.Get org.freedesktop.Secret.Collection Locked 2>/dev/null | grep -q false && break
  sleep .1
done
gdbus call --session --dest org.freedesktop.secrets --object-path /org/freedesktop/secrets/aliases/default --method org.freedesktop.DBus.Properties.Get org.freedesktop.Secret.Collection Locked | grep -q false
if [[ -x /usr/local/bin/cage-desktop-files ]]; then
  /usr/local/bin/cage-desktop-files &
  files_pid=$!
  for _ in {1..100}; do
    kill -0 "$files_pid"
    if [[ -S "$XDG_RUNTIME_DIR/files.sock" ]]; then break; fi
    sleep .1
  done
  test -S "$XDG_RUNTIME_DIR/files.sock"
  export GTK_USE_PORTAL=1
fi
export PATH="/usr/local/lib/desktop-openers:$PATH" BROWSER=/usr/local/lib/desktop-openers/xdg-open
notify=$NOTIFY_SOCKET
unset NOTIFY_SOCKET
cd "$HOME"
# Desktop emits the active identity from its native account provider after
# the renderer confirms the login. Keep the filtered stream in the unit's
# private, ephemeral runtime directory; no callback or cookie is inspected.
input_session=()
if [[ -x /usr/local/bin/cage-input-session ]]; then input_session=(/usr/local/bin/cage-input-session); fi
lang_args=()
if [[ -n "${desktop_lang:-}" ]]; then lang_args=("--lang=${desktop_lang}"); fi
# The neutral launcher renames the audio and input socket paths the client
# would otherwise see. It is installed with the environment.
client_runtime=()
if [[ -r /usr/local/bin/client_runtime.py ]]; then client_runtime=(/usr/bin/python3 -I /usr/local/bin/client_runtime.py); fi
DESKTOP_LOG_LEVEL=debug CLAUDE_ENABLE_LOGGING=1 DEBUG='*current-account*' ${input_session[@]+"${input_session[@]}"} ${client_runtime[@]+"${client_runtime[@]}"} claude-desktop "--user-data-dir=$base/data" ${lang_args[@]+"${lang_args[@]}"} --password-store=gnome-libsecret --xdg-portal-required-version=3 > >(/usr/bin/python3 -I /usr/local/lib/desktop-identity.py "$XDG_RUNTIME_DIR/account.json") &
app=$!
printf '%s\n' "$app" > "$XDG_RUNTIME_DIR/app-pid"
for _ in {1..250}; do
  if ! kill -0 "$app" 2>/dev/null; then
    status=0
    wait "$app" || status=$?
    if [[ -f "$XDG_RUNTIME_DIR/stopping" ]]; then
      rm -f "$XDG_RUNTIME_DIR/stopping"
      exit 0
    fi
    if [[ "$status" -ne 0 ]]; then
      exit "$status"
    fi
    exit 1
  fi
  if xprop -root _NET_CLIENT_LIST 2>/dev/null | grep -q '0x[1-9a-f]'; then
    NOTIFY_SOCKET="$notify" systemd-notify --ready
    status=0
    wait "$app" || status=$?
    if [[ -f "$XDG_RUNTIME_DIR/stopping" ]]; then
      rm -f "$XDG_RUNTIME_DIR/stopping"
      exit 0
    fi
    exit "$status"
  fi
  sleep .1
done
if [[ -f "$XDG_RUNTIME_DIR/stopping" ]]; then
  rm -f "$XDG_RUNTIME_DIR/stopping"
  exit 0
fi
exit 1
