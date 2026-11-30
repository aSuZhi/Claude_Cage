package hostbridge

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestBundledHostCommandUsesOnlyVerifiedCodeAndBridgeCredentials(t *testing.T) {
	root := t.TempDir()
	if _, err := InstallDefaultPlugin("use-cage", root); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "use-cage")
	m, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	src, err := defaultPluginFiles.ReadFile("defaults/use-cage/server.py")
	if err != nil {
		t.Fatal(err)
	}
	bridge := func(context.Context) ([]string, error) {
		// Simulate a local edit after digest validation and before the process starts.
		if err := os.WriteFile(filepath.Join(dir, "server.py"), []byte("# changed after verification"), 0600); err != nil {
			return nil, err
		}
		return []string{"HTTPS_PROXY=private-marker", "AWS_SECRET_ACCESS_KEY=private-marker", "WORKSPACE_CONTROL_TOKEN=bridge-fixture"}, nil
	}
	cmd, err := bundledHostCommand(t.Context(), m, dir, bridge)
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("approved Python 3 unavailable")
	}
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(cmd.Path) || cmd.Dir == dir || !bytes.Equal([]byte(cmd.Args[len(cmd.Args)-1]), src) || !slices.Contains(cmd.Args, "-I") || !slices.Contains(cmd.Args, "-S") || strings.Contains(strings.Join(cmd.Env, "\n"), "private-marker") || !slices.Contains(cmd.Env, "WORKSPACE_CONTROL_TOKEN=bridge-fixture") {
		t.Fatal("mutable code or inherited environment at execution boundary")
	}
	calls := 0
	_, err = bundledHostCommand(t.Context(), m, dir, func(context.Context) ([]string, error) { calls++; return nil, nil })
	if !errors.Is(err, ErrHostPluginDisabled) || calls != 0 {
		t.Fatal("changed content admitted", calls, err)
	}
}
