//go:build !windows

package workbench

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestLegacyRosterFIFOAbortsBeforeAccountRotation(t *testing.T) {
	a, _, _ := legacyProfile(t)
	path := filepath.Join(filepath.Dir(a.path), "claude-accounts.json")
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- a.unlock(legacyTestPassword) }()
	select {
	case err := <-done:
		if err == nil || a.record.Version != 1 {
			t.Fatal("non-regular roster authorized rotation")
		}
	case <-time.After(5 * time.Second):
		// Release a regressed blocking reader without leaving a test goroutine.
		if f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			f.Close()
		}
		t.Fatal("opening the roster blocked the account lock")
	}
}
