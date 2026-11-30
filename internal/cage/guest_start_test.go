package cage

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGuestStartMissingToolRecovery(t *testing.T) {
	for _, tool := range []string{"chromium", "Xtigervnc", "openbox"} {
		t.Run(tool, func(t *testing.T) {
			chromium := filepath.Join(t.TempDir(), "chromium")
			if tool != "chromium" {
				if err := os.WriteFile(chromium, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
					t.Fatal(err)
				}
			}
			// Simulate installed commands without running guest services on the host.
			script := `getent() {
  [[ "$1" == passwd && "$2" == cage-control ]] || return 2
  printf '%s\n' 'cage-control:x:998:998::/var/lib/cage-control:/usr/local/lib/cage-control/login'
}
command() {
  if [[ "$1" == -v ]]; then [[ "$2" != "$MISSING_TOOL" ]]; else builtin command "$@"; fi
}
sudo() { echo 'unexpected privileged action' >&2; exit 91; }
` + strings.ReplaceAll(guestStart, "/usr/bin/chromium", filepath.ToSlash(chromium))
			cmd := exec.Command("bash", "-c", script)
			cmd.Env = append(os.Environ(), "MISSING_TOOL="+tool)
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), "Missing "+tool) {
				t.Fatalf("missing tool did not stop startup: %v %s", err, out)
			}
			for _, want := range []string{"older base", "cage start --reset", "disk", "lost"} {
				if !strings.Contains(string(out), want) {
					t.Errorf("recovery lacks %q: %s", want, out)
				}
			}
			if tool == "chromium" && !strings.Contains(string(out), "cage update-tools") {
				t.Errorf("missing tool has no in-place recovery: %s", out)
			}
		})
	}
}

func TestGuestStartRequiresProvisionedControlLogin(t *testing.T) {
	for _, entry := range []string{"", "cage-control:x:998:998::/home/cage:/usr/bin/zsh"} {
		script := `getent() { printf '%s\n' "$FIXTURE_PASSWD"; }
sudo() { echo unexpected-privileged-action; exit 91; }
` + guestStart
		cmd := exec.Command("bash", "-c", script)
		cmd.Env = append(os.Environ(), "FIXTURE_PASSWD="+entry)
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "protected SSH control account") || strings.Contains(string(out), "unexpected-privileged-action") {
			t.Fatalf("unprovisioned control login: %s %v", out, err)
		}
	}
}
