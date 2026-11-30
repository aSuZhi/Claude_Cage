package workbench

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDesktopFileActionsOnlyLocate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "普通文件.cmd")
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	var calls int
	reveal := func(_ context.Context, target string) error {
		if target != path {
			t.Fatal(target)
		}
		calls++
		return nil
	}
	for _, action := range []string{"open", "reveal"} {
		if err := locateHostFile(path, action, reveal); err != nil {
			t.Fatal(err)
		}
	}
	if err := locateHostFile(path, "other", reveal); err == nil || calls != 2 {
		t.Fatal("unexpected dispatch", calls, err)
	}
}
