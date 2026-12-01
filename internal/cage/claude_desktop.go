package cage

import (
	_ "embed"
	"strings"

	"al.essio.dev/pkg/shellescape"
)

//go:embed desktop-opener.py
var desktopOpener string

//go:embed claude-desktop-install.sh
var claudeDesktopInstall string

//go:embed claude-desktop-session.sh
var claudeDesktopSessionSource string

var claudeDesktopSession = WithDesktopLifecycle(claudeDesktopSessionSource)

//go:embed claude-desktop-open.sh
var claudeDesktopOpen string

//go:embed claude-desktop-start.sh
var claudeDesktopStartSource string

//go:embed desktop-lifecycle.sh
var desktopLifecycleShell string

// WithDesktopLifecycle supplies the same lock function to streamed and installed launchers.
func WithDesktopLifecycle(script string) string {
	header, body, ok := strings.Cut(script, "\n")
	if ok && strings.HasPrefix(header, "#!") {
		return header + "\n" + desktopLifecycleShell + "\n" + body
	}
	return desktopLifecycleShell + "\n" + script
}

// StopDesktop locks before consulting systemd. An absent transient unit is already stopped.
func StopDesktop(unit string) string {
	body := "set -eu\nunit=" + shellescape.Quote(unit) + "\ncage_lock_desktop \"$unit\"\n" + `state=$(systemctl show --property=ActiveState --value "$unit.service") || [ "$state" = inactive ]
case "$state" in inactive|failed) ;; *) sudo -n systemctl stop "$unit.service";; esac`
	return "/bin/bash --noprofile --norc -p -c " + shellescape.Quote(WithDesktopLifecycle(body))
}

var claudeDesktopStart = WithDesktopLifecycle(claudeDesktopStartSource)

//go:embed guest-open.sh
var guestOpen string

//go:embed browser-login.mjs
var browserLogin string

//go:embed desktop-finish.sh
var desktopFinishSource string

var desktopFinish = WithDesktopLifecycle(desktopFinishSource)

//go:embed desktop-identity.py
var desktopIdentity string

//go:embed desktop-history.py
var desktopHistory string

//go:embed desktop-auth-browser.py
var desktopAuthBrowser string

func guestOpenScript() string {
	return "sudo tee /usr/local/lib/desktop-finish.sh >/dev/null <<'DESKTOP_FINISH'\n" + desktopFinish + "\nDESKTOP_FINISH\n" +
		"sudo tee /usr/local/lib/desktop-identity.py >/dev/null <<'DESKTOP_IDENTITY'\n" + desktopIdentity + "\nDESKTOP_IDENTITY\n" +
		"sudo tee /usr/local/lib/desktop-auth-browser.py >/dev/null <<'DESKTOP_AUTH_BROWSER'\n" + desktopAuthBrowser + "\nDESKTOP_AUTH_BROWSER\n" +
		"sudo tee /usr/local/lib/browser-login.mjs >/dev/null <<'CAGE_BROWSER_LOGIN'\n" + browserLogin + "\nCAGE_BROWSER_LOGIN\n" +
		"sudo tee /usr/local/bin/cage-open >/dev/null <<'CAGE_OPEN_URL'\n" + guestOpen + "\nCAGE_OPEN_URL\nsudo chmod 0755 /usr/local/bin/cage-open\nsudo ln -sf /usr/local/bin/cage-open /usr/local/bin/xdg-open\n" + `
sudo install -d -m 0755 /usr/local/share/applications
printf '%s\n' '[Desktop Entry]' 'Type=Application' 'Name=Browser' 'NoDisplay=true' 'Exec=/usr/local/bin/cage-open %u' 'MimeType=x-scheme-handler/http;x-scheme-handler/https;' | sudo tee /usr/local/share/applications/workbench-web.desktop >/dev/null
sudo -H -u cage xdg-mime default workbench-web.desktop x-scheme-handler/http x-scheme-handler/https
`
}

// DesktopProgram publishes a complete program from the embedded source into its root-owned
// executable directory. A concurrent Desktop launch cannot see a partial script.
func DesktopProgram(path, script string) string {
	const publish = `tmp=$(mktemp "$1.XXXXXXXX")
trap 'rm -f -- "$tmp"' EXIT
cat > "$tmp"
chmod 0555 "$tmp"
mv -fT -- "$tmp" "$1"`
	return shellescape.QuoteCommand([]string{"/usr/bin/sudo", "-n", "/bin/sh", "-ceu", publish, "sh", path}) +
		" <<'CAGE_DESKTOP_PROGRAM'\n" + script + "\nCAGE_DESKTOP_PROGRAM\n"
}

func ClaudeDesktopInstallScript() string {
	return ToolInstallPrelude() + claudeDesktopInstall + "\n" + ClaudeDesktopProvisionScript()
}

// DesktopFileSupportScript installs the session FileChooser portal helper and
// syncs the shared host transfer workspace for both default and account Desktops.
func DesktopFileSupportScript() string {
	return fileInputScript() + "\nsudo install -d -o root -g root -m 0755 /usr/local/lib/desktop-openers\n" +
		DesktopProgram("/usr/local/lib/desktop-openers/xdg-open", desktopOpener) + `
sudo install -d -m 0755 /etc/claude-cage
sudo /usr/bin/env -C / /usr/bin/python3 -I - <<'CAGE_DESKTOP_DOWNLOAD_CONFIG'
import json, os
from pathlib import Path
source = Path('/etc/claude-cage/browser-control.json')
if source.exists():
    with source.open() as config:
        workspace = json.load(config)['workspace']
    destination = Path('/etc/claude-cage/desktop-downloads.json')
    destination.write_text(json.dumps({'workspace': workspace}))
    os.chmod(destination, 0o644)
CAGE_DESKTOP_DOWNLOAD_CONFIG
`
}

// Provisioning is independent of the browser and never restarts it. Desktop
// services are deliberately not enabled at boot: the user opens the app.
func ClaudeDesktopProvisionScript() string {
	return "set -euo pipefail\n" + clientRuntimeScript() + sharedClipboardScript() + nativeInputScript() + DesktopFileSupportScript() + displayGovernorScript() +
		"sudo install -d -m 0755 /etc/claude-cage\n" +
		"sudo tee /usr/local/lib/desktop-history.py >/dev/null <<'DESKTOP_HISTORY'\n" + desktopHistory + "\nDESKTOP_HISTORY\n" +
		DesktopProgram("/usr/local/bin/cage-claude-session", claudeDesktopSession) +
		DesktopProgram("/usr/local/bin/cage-claude-open", claudeDesktopOpen) +
		DesktopProgram("/usr/local/bin/cage-claude-start", claudeDesktopStart) + guestOpenScript() + `
printf 'cage-browser ALL=(cage) NOPASSWD: /usr/local/bin/cage-claude-open *\n' | sudo tee /etc/sudoers.d/cage-claude-desktop >/dev/null
sudo chmod 0440 /etc/sudoers.d/cage-claude-desktop
sudo tee /etc/claude-cage/desktop-openbox.xml >/dev/null <<'CAGE_CLAUDE_WINDOWS'
<?xml version="1.0" encoding="UTF-8"?>
<openbox_config xmlns="http://openbox.org/3.4/rc">
<focus><focusNew>yes</focusNew><followMouse>no</followMouse></focus>
<desktops><number>1</number></desktops>
<applications><application type="normal"><decor>no</decor><maximized>yes</maximized></application></applications>
</openbox_config>
CAGE_CLAUDE_WINDOWS
sudo tee /etc/systemd/system/cage-claude-desktop.service >/dev/null <<'CAGE_CLAUDE_UNIT'
[Unit]
Description=Claude Desktop in Cage
[Service]
Type=notify
NotifyAccess=all
User=cage
WorkingDirectory=/home/cage
Environment=HOME=/home/cage
EnvironmentFile=/etc/claude-cage/environment
RuntimeDirectory=cage-desktop
RuntimeDirectoryMode=0700
ExecStart=/usr/local/bin/cage-log-run /usr/local/bin/cage-claude-session
ExecStop=/bin/bash /usr/local/lib/desktop-finish.sh /run/cage-desktop cage-claude-desktop.service
LogNamespace=cage
KillMode=control-group
TimeoutStartSec=45
TimeoutStopSec=20
CAGE_CLAUDE_UNIT
sudo systemctl daemon-reload
`
}
