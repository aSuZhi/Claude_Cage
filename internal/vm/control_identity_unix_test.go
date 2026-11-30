//go:build !windows

package vm

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lima-vm/lima/v2/pkg/sshutil"
	"golang.org/x/sys/unix"
)

func TestLimaKeyFIFOReleasesDirectoryLock(t *testing.T) {
	t.Setenv("LIMA_HOME", t.TempDir())
	for _, name := range []string{"user", "user.pub"} {
		keys, err := sshutil.DefaultPubKeys(t.Context(), false)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(filepath.Dir(keys[0].Filename), name)
		if err := os.Rename(path, path+".saved"); err != nil {
			t.Fatal(err)
		}
		if err := unix.Mkfifo(path, 0600); err != nil {
			t.Fatal(err)
		}
		result := make(chan error, 1)
		go func() { _, err := sshutil.DefaultPubKeys(t.Context(), false); result <- err }()
		select {
		case err := <-result:
			if err == nil {
				t.Fatal("accepted FIFO", name)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("FIFO blocked identity lock", name)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".saved", path); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := sshutil.DefaultPubKeys(t.Context(), false); err != nil {
		t.Fatal(err)
	}
}
