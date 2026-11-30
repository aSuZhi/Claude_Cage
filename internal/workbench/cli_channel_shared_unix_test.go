//go:build !windows

package workbench

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCLIProbeRefusesWritableOrMissingBundle(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "lib", "cage-cli-channel")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	core := filepath.Join(dir, cliChannelDigest()+".py")
	if err := writeFixtureChannelCore(core, "print('protected helper')"); err != nil {
		t.Fatal(err)
	}
	// This account owns the fixture system directory in place of guest root.
	cmd := strings.NewReplacer(terminalChannelDirectory, dir, "st.st_uid==0", fmt.Sprintf("st.st_uid==%d", os.Getuid())).Replace(cliChannelProbe("active"))
	run := func() (string, int) {
		command := exec.Command("/bin/sh", "-c", cmd)
		output, err := command.CombinedOutput()
		if err != nil && command.ProcessState == nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(output)), command.ProcessState.ExitCode()
	}
	if out, status := run(); status != 0 || out != "protected helper" {
		t.Fatal(status, out)
	}
	provider := strings.TrimSuffix(core, ".py") + ".provider.py"
	if err := os.Chmod(provider, 0666); err != nil {
		t.Fatal(err)
	}
	if out, status := run(); status == 0 || out != "" {
		t.Fatal("executed bundle with writable policy", status, out)
	}
	if err := os.Remove(provider); err != nil {
		t.Fatal(err)
	}
	if _, status := run(); status != cliChannelMissing {
		t.Fatal("missing policy did not request trusted install", status)
	}
}

// Periodic session views and discovery must reuse the control connection
// rather than open an SSH session (and run the user's shell startup) per call.
func TestCLIChannelUsesSharedControlSession(t *testing.T) {
	for _, name := range []string{"python3", "bash"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(name + " is unavailable")
		}
	}
	s := testServer(t)
	if _, ok := s.account.access(); !ok {
		t.Skip("test server account is locked")
	}
	home, _ := filepath.EvalSymlinks(t.TempDir())
	tmpRoot, _ := filepath.EvalSymlinks(os.TempDir())
	if !strings.HasPrefix(home, tmpRoot) && !strings.HasPrefix(home, filepath.Clean(os.TempDir())) {
		t.Fatalf("guest home %s is outside the temporary directory", home)
	}
	fixtureServer := fixtureChannelServer(t, home)
	var starts atomic.Int32
	command := func(ctx context.Context) *exec.Cmd {
		starts.Add(1)
		cmd := exec.CommandContext(ctx, "python3", "-I", "-u", "-c", fixtureServer)
		cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
		return cmd
	}
	ctx := t.Context()
	t.Cleanup(s.link().session.close)
	// Open the connection the way guestSessionCommand would; later requests reuse it.
	if _, sent, err := s.link().session.run(ctx, ctx, command, "true"); err != nil || !sent {
		t.Fatalf("opening control connection: sent=%v err=%v", sent, err)
	}
	for round := 0; round < 3; round++ {
		var found []terminalConversation
		if err := s.runCLIChannel(ctx, "discover", map[string]any{"accounts": []string{"default"}, "workspaces": map[string]string{"/work": "/work"}}, &found); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		if len(found) != 0 {
			t.Fatalf("empty guest home reported sessions: %#v", found)
		}
	}
	if starts.Load() != 1 {
		t.Fatalf("%d control connections were opened", starts.Load())
	}
	if _, err := os.Stat(filepath.Join(home, "lib", "cage-cli-channel", cliChannelDigest()+".py")); err != nil {
		t.Fatalf("versioned helper missing from fixture system directory: %v", err)
	}
}

func TestDesktopCodexRPCUsesSharedControlSession(t *testing.T) {
	for _, name := range []string{"python3", "bash"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(name + " is unavailable")
		}
	}
	s := testServer(t)
	home, _ := filepath.EvalSymlinks(t.TempDir())
	fixtureServer := fixtureChannelServer(t, home)
	var starts atomic.Int32
	command := func(ctx context.Context) *exec.Cmd {
		starts.Add(1)
		cmd := exec.CommandContext(ctx, "python3", "-I", "-u", "-c", fixtureServer)
		cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
		return cmd
	}
	ctx := t.Context()
	t.Cleanup(s.link().session.close)
	if _, sent, err := s.link().session.run(ctx, ctx, command, "true"); err != nil || !sent {
		t.Fatalf("opening control connection: sent=%v err=%v", sent, err)
	}
	if err := s.desktopCodexRPC(ctx, "sync", map[string]any{"bindings": map[string]any{}}, nil); err == nil {
		t.Fatal("an uninstalled connector ran")
	}
	if err := s.desktopCodexRPC(ctx, "install", nil, nil); err != nil {
		t.Fatalf("install: %v", err)
	}
	installed, err := os.ReadFile(filepath.Join(home, "lib", "cage-cli-channel", "desktop-codex.py"))
	if err != nil || string(installed) != desktopCodexHelper {
		t.Fatalf("connector not installed intact in the guest home: %v", err)
	}
	var endpoints []desktopCodexEndpoint
	for round := 0; round < 3; round++ {
		if err := s.desktopCodexRPC(ctx, "sync", map[string]any{"bindings": map[string]any{}}, &endpoints); err != nil || len(endpoints) != 0 {
			t.Fatalf("sync round %d: %v %#v", round, err, endpoints)
		}
	}
	if starts.Load() != 1 {
		t.Fatalf("%d control connections were opened", starts.Load())
	}
}
