package workbench

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	// The D-Bus session has ended. Model only the service-manager response.
	transfer := func(expected string, body []byte) []byte {
		helper := strings.Replace(desktopKeyringIO, `["/usr/bin/systemctl", "show", "--property=ActiveState", "--value", unit + ".service"]`, `["/usr/bin/printf", "inactive"]`, 1)
		cmd := exec.Command("/usr/bin/python3", "-I", "-c", helper, "default", expected)
		cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
		cmd.Stdin = bytes.NewReader(body)
		raw, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	raw := transfer("read", nil)
	if len(raw) < 2 || raw[0] != '1' {
		t.Fatal("missing GNOME login.keyring")
	}
	candidate, err := rewrapLoginKeyring(raw[1:], []byte(old), []byte(next))
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(raw[1:])
	result := transfer(hex.EncodeToString(digest[:]), candidate)
	if !bytes.Equal(result[1:], candidate) {
		t.Fatal("guest failed to persist collection")
	}
	if strings.TrimSpace(string(session(next, "lookup"))) != "fixture-value" {
		t.Fatal("new password did not recover the original item")
	}
}
