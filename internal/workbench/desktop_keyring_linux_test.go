package workbench

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Use GNOME itself as both the producer and the independent reader, on a
// private D-Bus and a temporary home. No existing login collection is touched.
func TestMigrateRealGNOMELoginCollection(t *testing.T) {
	for _, exe := range []string{"dbus-run-session", "gnome-keyring-daemon", "secret-tool"} {
		if _, err := exec.LookPath(exe); err != nil {
			t.Skip(exe + " not installed")
		}
	}
	home := t.TempDir()
	data := filepath.Join(home, ".local", "share")
	if err := os.MkdirAll(data, 0700); err != nil {
		t.Fatal(err)
	}
	const old = "retired-test-keyring"
	const next = "scoped-test-keyring"
	session := func(pass, action string) []byte {
		runtime := t.TempDir()
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "dbus-run-session", "--", "/bin/sh", "-eu", "-c", `
    printf %s "$FIXTURE_PASS" | gnome-keyring-daemon --unlock --components=secrets >/dev/null 2>&1
    if [ "$1" = store ]; then printf fixture-value | secret-tool store --label=fixture purpose cage-test; else secret-tool lookup purpose cage-test; fi`, "sh", action)
		cmd.Env = []string{"HOME=" + home, "XDG_RUNTIME_DIR=" + runtime, "XDG_DATA_HOME=" + data, "PATH=/usr/bin:/bin", "FIXTURE_PASS=" + pass}
		cmd.WaitDelay = 2 * time.Second
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("private GNOME %s: %v", action, err)
		}
		return out
	}
	session(old, "store")
	// Exercise the real directory fds, leases, renameat2 and fsync. Only
	// system services and the root-owned lock location are mapped locally.
	transfer := func(_ context.Context, scope, op string, body []byte) ([]byte, error) {
		helper := strings.Replace(desktopKeyringIO, "if __name__ == \"__main__\":", `stopped = lambda unit: None
no_users = lambda path, fds: None
def lifecycle(unit):
    path = os.path.join(os.environ["HOME"], "test-lifecycle-lock")
    os.makedirs(path, exist_ok=True)
    fd = os.open(path, DIR_FLAGS)
    fcntl.flock(fd, fcntl.LOCK_EX)
if __name__ == "__main__":`, 1)
		cmd := exec.Command("/usr/bin/python3", "-I", "-c", helper, scope, op)
		cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
		cmd.Stdin = bytes.NewReader(body)
		return cmd.Output()
	}
	if err := migrateDesktopKeyring(t.Context(), "default", []byte(old), []byte(next), transfer); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(session(next, "lookup"))) != "fixture-value" {
		t.Fatal("new password did not recover the original item")
	}
}
