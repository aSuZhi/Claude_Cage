package hostbridge

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPluginHandleBoundsAndDirectoryReplacement(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "plugin")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "resolver"), []byte("good"), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := OpenPluginRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := os.WriteFile(filepath.Join(base, "outside"), []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(base, "outside"), filepath.Join(dir, "linked")); err == nil {
		if data, _, err := ReadPluginFile(root, "linked", 64); err == nil || len(data) != 0 {
			t.Fatal("read through an external link")
		}
	}
	for _, test := range []struct {
		name  string
		limit int64
	}{{"resolver", 3}, {"../other", 100}, {".", 100}} {
		if _, _, err := ReadPluginFile(root, test.name, test.limit); err == nil {
			t.Fatalf("accepted %q with limit %d", test.name, test.limit)
		}
	}
	// Windows can prohibit renaming an open directory. On systems that
	// permit it, reading through the handle must still return the first file.
	if err := os.Rename(dir, dir+"-old"); err == nil {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "resolver"), []byte("swap"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	data, mode, err := ReadPluginFile(root, "resolver", 4)
	if err != nil || !mode.IsRegular() || string(data) != "good" {
		t.Fatalf("directory handle returned %q (%v)", data, err)
	}
}
