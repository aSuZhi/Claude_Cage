package workbench

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"github.com/Lee-xeo/Claude-Cage/internal/hostbridge"
	"golang.org/x/sys/windows"
)

func TestLegacyDesktopManifestSharingContention(t *testing.T) {
	for _, archived := range []bool{false, true} {
		name := "installed"
		if archived {
			name = "removed"
		}
		t.Run(name, func(t *testing.T) {
			a, _, _ := legacyProfile(t)
			dir := filepath.Dir(a.path)
			installTestDesktopAppPlugin(t, &Server{profile: dir}, "sample", "sample", "Test")
			file := filepath.Join(dir, "plugins", "sample", hostbridge.ManifestFile)
			if archived {
				aside, err := (&Server{profile: dir}).setAsideHostPlugin("sample")
				if err != nil {
					t.Fatal(err)
				}
				file = filepath.Join(aside, hostbridge.ManifestFile)
			}
			name, err := windows.UTF16PtrFromString(file)
			if err != nil {
				t.Fatal(err)
			}
			hold := func() windows.Handle {
				h, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
				if err != nil {
					t.Fatal(err)
				}
				return h
			}
			h := hold()
			before, _ := os.ReadFile(a.path)
			err = a.unlock(legacyTestPassword)
			windows.CloseHandle(h)
			if !host.SharingConflict(err) {
				t.Fatalf("exclusive read must be retryable: %v", err)
			}
			after, _ := os.ReadFile(a.path)
			if !bytes.Equal(before, after) || len(a.key) != 0 || a.record.Version != 1 {
				t.Fatal("incomplete inventory changed account")
			}
			h = hold()
			if _, err = readLegacyDesktopScopes(dir); !host.SharingConflict(err) {
				windows.CloseHandle(h)
				t.Fatal(err)
			}
			released := make(chan struct{})
			go func() { time.Sleep(75 * time.Millisecond); windows.CloseHandle(h); close(released) }()
			scopes, err := legacyDesktopScopes(dir)
			<-released
			if err != nil || !slices.Contains(scopes, "app:"+desktopAppInstance("sample", "sample")) || !slices.Contains(scopes, "default") {
				t.Fatal("transient conflict lost scope", err)
			}
			if err = a.unlock(legacyTestPassword); err != nil || !slices.Equal(a.record.DesktopMigration.Pending, scopes) {
				t.Fatal(err)
			}
		})
	}
}
