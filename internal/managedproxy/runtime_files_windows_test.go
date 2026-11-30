package managedproxy

import (
	"context"
	"encoding/json"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"testing"
)

func TestSweepRetainsRunningWindowsGeneration(t *testing.T) {
	profile := t.TempDir()
	path := filepath.Join(Dir(profile), "config.yaml")
	image, started, err := identifyCore(windows.CurrentProcess())
	if err != nil {
		t.Fatal(err)
	}
	record, _ := json.Marshal(windowsCoreRecord{PID: uint32(os.Getpid()), Executable: image, Created: started})
	if err := Write(windowsCoreRecordPath(profile), record); err != nil {
		t.Fatal(err)
	}
	if err := Write(path, []byte("active fixture")); err != nil {
		t.Fatal(err)
	}
	old, err := ObserveRuntime(profile)
	if err != nil {
		t.Fatal(err)
	}
	if err := SweepRuntime(profile); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("active YAML removed")
	}
	if err := Write(path, []byte("new generation")); err != nil {
		t.Fatal(err)
	}
	if err := StopObservedRuntime(profile, old); err != nil {
		t.Fatal("new generation was targeted", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "new generation" {
		t.Fatal("unrelated generation altered")
	}
	if err := os.Remove(windowsCoreRecordPath(profile)); err != nil {
		t.Fatal(err)
	}
	if err := cleanInactiveRuntime(context.Background(), profile); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("retired YAML remained")
	}
}
