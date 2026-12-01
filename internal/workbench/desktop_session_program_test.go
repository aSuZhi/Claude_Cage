package workbench

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/cage"
)

func TestDesktopSessionProgramsUseProtectedStagingBeforeCredentialInput(t *testing.T) {
	for _, tc := range []struct{ kind, launcherPath, launcher, session string }{
		{"account", accountDesktopLauncher, linuxAccountDesktop, linuxAccountSession}, {"app", appDesktopLauncher, linuxAppDesktop, linuxAppSession},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			session := "/usr/local/lib/desktop-" + tc.kind + "-session.sh"
			if !strings.Contains(tc.launcher, "/bin/bash --noprofile --norc -p "+session) || strings.Contains(tc.launcher, "session.XXXX") || !strings.Contains(tc.session, "gnome-keyring-daemon --unlock") {
				t.Fatal("credentialed session must enter the installed program")
			}
			lock := strings.Index(tc.launcher, `cage_lock_desktop "$unit"`)
			service := strings.Index(tc.launcher, "sudo systemd-run")
			if lock < 0 || service < lock || !strings.Contains(tc.session, `cage_lock_desktop "${RUNTIME_DIRECTORY##*/}" service`) {
				t.Fatal("launcher and service must reserve the same instance before accessing its collection")
			}
			dir := t.TempDir()
			// Only sudo and the root-owned destination are mapped to this fixture.
			// Read scripts from a file to exercise stdin separately on Windows too.
			for path, body := range map[string]string{tc.launcherPath: tc.launcher, session: tc.session} {
				name := filepath.Base(path)
				if path != "/usr/local/lib/"+name {
					t.Fatal("unexpected installation directory", path)
				}
				install := cage.DesktopProgram(name, body)
				install = strings.Replace(install, "/usr/bin/sudo -n ", "", 1)
				script := "set -eu\n" + install + "bash -n " + name + "\ncat\n"
				if err := os.WriteFile(filepath.Join(dir, "install.sh"), []byte(script), 0600); err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command("bash", "--noprofile", "--norc", "install.sh")
				cmd.Dir = dir
				cmd.Stdin = strings.NewReader("scoped-fixture")
				if out, err := cmd.CombinedOutput(); err != nil || string(out) != "scoped-fixture" {
					t.Fatalf("publication: %v %s", err, out)
				}
				got, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil || !bytes.Equal(bytes.TrimSuffix(got, []byte("\n")), []byte(body)) {
					t.Fatal("published program differs", err)
				}
				if runtime.GOOS != "windows" {
					st, err := os.Stat(filepath.Join(dir, name))
					if err != nil || st.Mode().Perm() != 0555 {
						t.Fatal("installed permissions", err)
					}
				}
			}
		})
	}
}
