package workbench

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf16"

	"al.essio.dev/pkg/shellescape"
	"github.com/Lee-xeo/Claude-Cage/internal/cage"
	"golang.org/x/crypto/ssh"
)

func TestCLIControlLoginSkipsWorkUserStartup(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	s := testServer(t)
	home := t.TempDir()
	work := filepath.ToSlash(filepath.Join(home, "work-user"))
	username, err := exec.Command(sh, "-c", "/usr/bin/id -un").Output()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(work, username, 0600); err != nil {
		t.Fatal(err)
	}
	ledger := filepath.Join(home, "login-ledger")
	for _, rc := range []string{".zshenv", ".bash_profile", ".bashrc", ".profile"} {
		if err := os.WriteFile(filepath.Join(home, rc), []byte("echo loaded >> \"$HOME/login-ledger\"\nexport CAGE_FIXTURE_DIRTY=1\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "report"), []byte("#!/bin/sh\ntest -z \"$CAGE_FIXTURE_DIRTY\" && printf 'account-%s' \"$1\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	const entry = "/usr/bin/python3 -I /usr/local/bin/cage-claude-account --controlled-v2"
	// Run the shipped login and worker scripts. Only the uid transition and
	// root-owned paths are mapped to the current OS user and temporary files.
	dispatch := func(name, delimiter string) string {
		t.Helper()
		_, tail, ok := strings.Cut(cage.GuestControlSetup, "<<'"+delimiter+"'\n")
		body, _, end := strings.Cut(tail, "\n"+delimiter+"\n")
		if !ok || !end {
			t.Fatal("missing provisioned dispatcher", name)
		}
		body = strings.ReplaceAll(body, "/usr/local/lib/cage-control/work-user", shellescape.Quote(work))
		body = strings.ReplaceAll(body, `/usr/bin/sudo -n -H -u "$work" -- /usr/local/lib/cage-control/worker`, "/bin/sh "+shellescape.Quote(filepath.ToSlash(filepath.Join(home, "worker"))))
		path := filepath.Join(home, name)
		if err := os.WriteFile(path, []byte(body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
		return filepath.ToSlash(path)
	}
	dispatch("worker", "CAGE_CONTROL_WORKER")
	login := dispatch("login", "CAGE_CONTROL_LOGIN")
	var installed, shared, fallback atomic.Int32
	install := cliChannelEnvironment + "cd / && exec " + cliChannelInstallCommand()
	answer := func(script string, data []byte) (int, string) {
		switch script {
		case install:
			if !bytes.Equal(data, cliChannelBundle()) {
				return 1, ""
			}
			installed.Add(1)
			return 0, ""
		case cliChannelProbe("active"), cliChannelProbe("handoff"):
			return 0, `{"clean":true}`
		default:
			return 1, ""
		}
	}
	guestLoginFixture(t, s, func(user, remote string, ch ssh.Channel) uint32 {
		var cmd *exec.Cmd
		switch user {
		case "cage":
			if zsh, err := exec.LookPath("zsh"); err == nil {
				cmd = exec.Command(zsh, "-c", remote)
			} else {
				// Git Bash on Windows has no zsh. Model its documented
				// noninteractive startup using the same .zshenv fixture.
				cmd = exec.Command(sh, "-c", `. "$HOME/.zshenv"; :`)
			}
		case "cage-control":
			payload := `test -z "$CAGE_FIXTURE_DIRTY" && printf clean`
			if strings.Contains(remote, entry) {
				payload = strings.Replace(remote, entry, `/bin/sh "$HOME/report"`, 1)
			}
			cmd = exec.Command(sh, login, "-c", payload)
		default:
			return 1
		}
		cmd.Dir = home
		cmd.Env = append(os.Environ(), "HOME="+filepath.ToSlash(home), "ZDOTDIR="+filepath.ToSlash(home), "CAGE_FIXTURE_DIRTY=outside")
		result, err := cmd.CombinedOutput()
		if user == "cage-control" && strings.Contains(remote, entry) {
			if err != nil {
				t.Errorf("account dispatch: %s %v", result, err)
				return 1
			}
			ch.Write(result)
			return 0
		}
		if err != nil || user == "cage-control" && string(result) != "clean" {
			t.Errorf("login dispatcher %s: %s %v", user, result, err)
			return 1
		}
		if user == "cage" {
			return 0
		}
		// The protected Python helper is represented by a protocol fixture.
		// Both transports must enter the dispatcher before it sees a request.
		if remote == "exec /usr/bin/python3 -I -u -c "+shellescape.Quote(guestSessionServer) {
			shared.Add(1)
			fmt.Fprintln(ch, guestSessionReady)
			in := bufio.NewReader(ch)
			for {
				line, err := in.ReadString('\n')
				if err != nil {
					return 0
				}
				var id, n, m, limit int
				if _, err := fmt.Sscanf(line, "R %d %d %d %d", &id, &n, &m, &limit); err != nil || n < 0 || n > 1<<20 || m < 0 || m > 1<<20 {
					return 1
				}
				body := make([]byte, n+m)
				if _, err := io.ReadFull(in, body); err != nil {
					return 1
				}
				code, out := answer(string(body[:n]), body[n:])
				fmt.Fprintf(ch, "D %d %d %d 0\n%s", id, code, len(out), out)
			}
		}
		for _, script := range []string{install, cliChannelProbe("active"), cliChannelProbe("handoff")} {
			if remote == "exec /bin/sh -c "+shellescape.Quote(script) {
				data, err := io.ReadAll(ch)
				if err != nil {
					return 1
				}
				fallback.Add(1)
				code, out := answer(script, data)
				io.WriteString(ch, out)
				return uint32(code)
			}
		}
		return 1
	})
	if err := s.sshCommand(t.Context(), "-T", s.sshTarget(), "--", ":").Run(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(ledger); err != nil || len(data) == 0 {
		t.Fatal("work login did not exercise the startup fixture", err)
	}
	if err := os.Remove(ledger); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("a", 24)
	for _, tc := range []struct {
		mode string
		cmd  *exec.Cmd
	}{
		{"login", s.link().terminalCommand(t.Context(), true, managedClaudeTerminalScript(filepath.ToSlash(home), id, "", true))},
		{"run", s.link().terminalCommand(t.Context(), true, managedClaudeTerminalScript(filepath.ToSlash(home), id, strings.Repeat("1", 64), false))},
		{"snapshot", s.link().Command(t.Context(), claudeSnapshotCommand("default"))},
		{"usage", s.link().Command(t.Context(), claudeGuestReportCommand("default", strings.Repeat("1", 64)))},
	} {
		if out, err := tc.cmd.Output(); err != nil || strings.TrimSpace(string(out)) != "account-"+tc.mode {
			t.Fatal("managed operation went through a login profile", tc.mode, string(out), err)
		}
	}
	for _, oneShot := range []bool{false, true} {
		if oneShot {
			s.link().session.close()
			s.link().session.retryAt = time.Now().Add(time.Minute)
		}
		if err := s.installCLIChannel(t.Context()); err != nil {
			t.Fatal(err)
		}
		for _, mode := range []string{"active", "handoff"} {
			var reply struct{ Clean bool }
			if err := s.runCLIChannel(t.Context(), mode, map[string]string{"cli_id": "fixture"}, &reply); err != nil || !reply.Clean {
				t.Fatal(mode, oneShot, err)
			}
		}
	}
	if shared.Load() != 1 || fallback.Load() != 3 || installed.Load() != 2 {
		t.Fatal("missing control path", shared.Load(), fallback.Load(), installed.Load())
	}
	if _, err := os.Stat(ledger); !os.IsNotExist(err) {
		t.Fatal("control login sourced the work user's .zshenv", err)
	}
}

func TestCLIChannelCommandFitsWindows(t *testing.T) {
	// Leave room in CreateProcessW's 32767 UTF-16 limit for SSH paths and the
	// login-shell quoting around this command.
	// The helper itself travels on standard input, so neither command line
	// grows with it.
	for _, command := range []string{cliChannelCommand("launch", `{"id":"`+"00000000-0000-4000-8000-000000000000"+`","prefix":["claude"]}`), cliChannelInstallCommand()} {
		if size := len(utf16.Encode([]rune(command))); size > 2000 {
			t.Fatalf("channel command uses %d UTF-16 units", size)
		}
	}
	if strings.Contains(cliChannelCommand("discover", "-"), "decompress") {
		t.Fatal("helper source must not travel on the command line")
	}
}
