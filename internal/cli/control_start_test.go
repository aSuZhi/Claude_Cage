package cli

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/cage"
	"github.com/Lee-xeo/Claude-Cage/internal/vm"
)

// Exercise the argv used by the workbench's vm-start subprocess, including
// the final action after afterBoot. Only an explicit shell may use login hooks.
func TestVMStartKeepsEnvironmentHandoffOffLoginShell(t *testing.T) {
	se := newStartEnv(t)
	se.base()
	path := filepath.Join(se.home, "config.json")
	data, _ := json.Marshal(cage.DefaultConfig())
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(cage.ConfigEnv, path)
	const fixture = "PROBE_FIXTURE=offline"
	if err := os.WriteFile(se.state.Path("env"), []byte(fixture+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	guestHome := t.TempDir()
	for _, name := range []string{".zshenv", ".zprofile", ".bash_profile", ".bashrc"} {
		if err := os.WriteFile(filepath.Join(guestHome, name), []byte("printf seen >> \"$HOME/visited\"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	shell, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	var logins, probes, envScripts int
	se.fake.ShellFunc = func(name string, o vm.ShellOpts) int {
		if !o.Control {
			logins++
			if !slices.Equal(o.Args, []string{"zsh", "-l"}) {
				t.Fatalf("automatic work-account login: %q", o.Args)
			}
			cmd := exec.Command(shell, "--noprofile", "--norc", "-c", `. "$HOME/.zshenv"`)
			cmd.Env = append(os.Environ(), "HOME="+guestHome)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("login fixture: %s %v", out, err)
			}
			return 0
		}
		if o.Interactive || slices.Contains(o.Args, "-l") || slices.Contains(o.Args, "-lc") {
			t.Fatalf("login during handoff: %q", o.Args)
		}
		if len(o.Args) > 2 && o.Args[2] == probeScript {
			// Run the production probe with its real stdin and a local guest home.
			cmd := exec.Command(shell, append([]string{"--noprofile", "--norc"}, o.Args[1:]...)...)
			cmd.Env = append(os.Environ(), "HOME="+guestHome)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = o.Stdin, o.Stdout, os.Stderr
			if err := cmd.Run(); err != nil {
				t.Fatal(err)
			}
			probes++
		} else {
			input, _ := io.ReadAll(o.Stdin)
			if len(input) > 0 && slices.Contains(o.Args, "bash") {
				envScripts++
			}
		}
		return 0
	}
	args, _ := StartArgs(nil)
	if se.run(args...) != 0 || probes == 0 || logins != 0 || envScripts == 0 {
		t.Fatal("start did not finish entirely on control channel", probes, logins, envScripts, se.out())
	}
	raw, err := os.ReadFile(filepath.Join(guestHome, ".agent-vm.env"))
	if err != nil || !strings.Contains(string(raw), fixture) {
		t.Fatal("environment not published", err)
	}
	if _, err = os.Stat(filepath.Join(guestHome, "visited")); !os.IsNotExist(err) {
		t.Fatal("login hook visited during start")
	}
	if se.run("shell") != 0 || logins != 1 {
		t.Fatal("manual shell lost its login", se.out())
	}
	if _, err = os.Stat(filepath.Join(guestHome, "visited")); err != nil {
		t.Fatal(err)
	}
}
