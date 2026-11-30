package testutil

import (
	"os"
	"os/exec"
	"runtime"
	"testing"
)

// LinkDirectory creates an actual filesystem alias even on Windows accounts
// that can create NTFS junctions but cannot create symbolic links.
func LinkDirectory(t testing.TB, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err == nil {
		return
	} else if runtime.GOOS != "windows" {
		t.Fatal(err)
	}
	cmd := exec.Command("cmd.exe", "/d", "/v:off", "/c", "mklink", "/J", link, target)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("creating junction: %v: %s", err, out)
	}
}
