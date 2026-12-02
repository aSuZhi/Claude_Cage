package workbench

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"al.essio.dev/pkg/shellescape"
	"github.com/Lee-xeo/Claude-Cage/internal/cage"
)

// Run the generated probe command through the shipped clean-environment
// worker. Correct host/inherited values must never conceal missing or stale
// settings in the guest file, and file contents must not execute shell code.
func TestSafetyProbeLoadsAppliedSettingsThroughControlWorker(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("runs the Linux control worker and its Python probe")
	}
	dir := t.TempDir()
	environment := filepath.Join(dir, "environment")
	timezone := filepath.Join(dir, "timezone")
	localtime := filepath.Join(dir, "localtime")
	work := filepath.Join(dir, "work-user")
	marker := filepath.Join(dir, "shell-executed")
	username, err := exec.Command("/usr/bin/id", "-un").Output()
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		work: username, timezone: []byte("Etc/UTC\n"), localtime: fixedOffsetTZif(0),
		filepath.Join(dir, ".bashrc"):       []byte("touch " + shellescape.Quote(marker) + "\n"),
		filepath.Join(dir, ".bash_profile"): []byte("touch " + shellescape.Quote(marker) + "\n"),
	} {
		if err := os.WriteFile(name, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	_, worker, ok := strings.Cut(cage.GuestControlSetup, "<<'CAGE_CONTROL_WORKER'\n")
	if !ok {
		t.Fatal("missing control worker")
	}
	worker, _, ok = strings.Cut(worker, "\nCAGE_CONTROL_WORKER\n")
	if !ok {
		t.Fatal("unterminated control worker")
	}
	worker = strings.ReplaceAll(worker, "/usr/local/lib/cage-control/work-user", shellescape.Quote(work))
	workerPath := filepath.Join(dir, "worker")
	if err := os.WriteFile(workerPath, []byte(worker), 0700); err != nil {
		t.Fatal(err)
	}
	s := testServer(t)
	s.safetyProbeControl = func(ctx context.Context, command string) ([]byte, error) {
		command = strings.ReplaceAll(command, "/etc/claude-cage/environment", shellescape.Quote(environment))
		command = strings.ReplaceAll(command, "/etc/timezone", timezone)
		command = strings.ReplaceAll(command, "/etc/localtime", localtime)
		cmd := exec.CommandContext(ctx, "/bin/sh", workerPath, command)
		cmd.Env = append(os.Environ(), "HOME="+dir, "TZ=Etc/UTC", "LANG=C", "LC_ALL=C", "BASH_ENV="+filepath.Join(dir, ".bashrc"))
		return cmd.Output()
	}
	cfg := cage.DefaultConfig()
	cfg.Timezone, cfg.Locale = "Etc/UTC", "C"
	for _, tc := range []struct {
		name, content, mismatch string
		missing                 bool
	}{
		{name: "applied settings", content: "TZ=Etc/UTC\nLANG=C\nIGNORED=$(touch " + marker + ")\nPATH=/nonexistent\nBASH_ENV=" + filepath.Join(dir, ".bashrc") + "\nLC_ALL=C"},
		{name: "missing variable", content: "TZ=Etc/UTC\nLANG=C\n", mismatch: "LC_ALL 不一致"},
		{name: "stale timezone", content: "TZ=Asia/Tokyo\nLANG=C\nLC_ALL=C\n", mismatch: "TZ 变量不一致"},
		{name: "invalid locale", content: "TZ=Etc/UTC\nLANG=not_a_locale\nLC_ALL=not_a_locale\n", mismatch: "系统语言环境无法加载"},
		{name: "literal shell syntax", content: "TZ=$(touch " + marker + ")\nLANG=C\nLC_ALL=C\n", mismatch: "TZ 变量不一致"},
		{name: "missing file", missing: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.missing {
				if err := os.Remove(environment); err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(environment, []byte(tc.content), 0600); err != nil {
				t.Fatal(err)
			}
			observation, err := s.guestObservation(t.Context(), map[string]any{"stage": "environment", "timezone": cfg.Timezone})
			if tc.missing {
				if err == nil {
					t.Fatal("missing applied environment must fail the probe")
				}
			} else {
				if err != nil {
					t.Fatal(err)
				}
				mismatch := linuxGuestSettingsMismatch(observation, cfg)
				if tc.mismatch == "" && mismatch != "" || !strings.Contains(mismatch, tc.mismatch) {
					t.Fatalf("mismatch %q, want %q; observation=%+v", mismatch, tc.mismatch, observation)
				}
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatalf("probe executed shell startup or file contents: %v", err)
			}
		})
	}
}
