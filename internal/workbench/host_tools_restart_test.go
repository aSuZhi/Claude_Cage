package workbench

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/hostbridge"
)

func TestMain(m *testing.M) {
	// No Mihomo is installed beside the test binary; proxy tests replace the
	// core itself and only assert the missing-core path explicitly.
	proxyCorePath = func() (string, error) { return "mihomo", nil }
	os.Exit(m.Run())
}

func TestProjectPluginsStayBlockedAfterProjectSelection(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "scoped")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(hostbridge.Manifest{Name: "scoped", Version: "1.0.0", Description: "Project fixture", Permissions: []string{}, Command: []string{"fixture-not-installed", hostbridge.ProjectDirPlaceholder}})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, hostbridge.ManifestFile), data, 0600); err != nil {
		t.Fatal(err)
	}
	plugins, failures := hostbridge.LoadPlugins(t.Context(), root, hostbridge.LoadOptions{ProjectDir: root})
	if _, err := hostbridge.LoadInstalledManifest(dir); !errors.Is(err, hostbridge.ErrHostPluginDisabled) {
		t.Fatal(err)
	}
	if len(plugins) != 0 || len(failures) != 0 {
		t.Fatalf("project plugin dispatch: %v %v", plugins, failures)
	}
}
