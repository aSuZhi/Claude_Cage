package workbench

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/cage"
)

// sshd invokes the provisioned login shell with the forced command. Exercise
// both validators with stdin occupied by a synthetic bridge credential.
func TestFixedRelayLoginOnlyDispatchesAnAccountNamespace(t *testing.T) {
	dir := t.TempDir()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal(err)
	}
	block := func(marker string) string {
		t.Helper()
		_, s, ok := strings.Cut(cage.GuestControlSetup, "<<'"+marker+"'\n")
		body, _, end := strings.Cut(s, "\n"+marker+"\n")
		if !ok || !end {
			t.Fatal("missing provisioned script", marker)
		}
		return body
	}
	login := block("CAGE_RELAY_LOGIN")
	guard := block("CAGE_RELAY_START")
	guard, _, ok := strings.Cut(guard, "socket=/run/cage-relay-forward/")
	if !ok {
		t.Fatal("missing private forward root")
	}
	// Replace only sudo and the namespace/socket operations; the command
	// grammar, argument validation and token delivery are the production ones.
	guard += `IFS= read -r token
test "$token" = fixture-token || exit 65
printf '%s %s %s' "$1" "$2" "$3"
`
	if err := os.WriteFile(filepath.Join(dir, "guard"), []byte(guard), 0700); err != nil {
		t.Fatal(err)
	}
	login = strings.Replace(login, "/usr/bin/sudo -n -- /usr/local/lib/cage-control/start-relay", "/bin/bash -p ./guard", 1)
	if err := os.WriteFile(filepath.Join(dir, "login"), []byte(login), 0700); err != nil {
		t.Fatal(err)
	}
	id, nonce := strings.Repeat("a", 24), strings.Repeat("b", 24)
	for _, tc := range []struct {
		command string
		valid   bool
	}{
		{"account-relay " + id + " " + nonce + " bearer", true},
		{"account-relay " + id + " " + nonce + " plain", true},
		{"sh", false}, {"account-relay ../x " + nonce + " plain", false},
		{"account-relay " + id + " " + nonce + " echo", false},
		{"account-relay " + id + " " + nonce + " bearer extra", false},
	} {
		cmd := exec.Command(bash, "--noprofile", "--norc", "-p", "login", "-c", "account-relay")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "SSH_ORIGINAL_COMMAND="+tc.command)
		cmd.Stdin = strings.NewReader("fixture-token\n")
		result, err := cmd.CombinedOutput()
		if tc.valid {
			if err != nil || string(result) != strings.TrimPrefix(tc.command, "account-relay ") {
				t.Fatal("valid invocation", err, string(result))
			}
		} else if err == nil || len(result) != 0 {
			t.Fatal("invalid invocation accepted", tc.command, string(result))
		}
	}
}

func TestManagedTerminalsSelectProtectedSSHAccount(t *testing.T) {
	s := testServer(t)
	id := strings.Repeat("a", 24)
	for _, kind := range []string{"claude-login", "claude", "shell"} {
		managed := kind != "shell"
		script := shellTerminalScript("/project")
		if managed {
			script = managedClaudeTerminalScript("/project", id, strings.Repeat("1", 64), kind == "claude-login")
		}
		cmd := s.link().terminalCommand(t.Context(), managed, script)
		if slices.Contains(cmd.Args, "cage-control") != managed || !slices.Contains(cmd.Args, "ClearAllForwardings=yes") {
			t.Fatal("wrong SSH role", kind, cmd.Args)
		}
		if managed && strings.ContainsAny(script, "\r\n") {
			t.Fatal("unexpected shell bootstrap", kind)
		}
	}
	nonce := strings.Repeat("b", 24)
	cmd := s.link().accountRelayCommand(t.Context(), id, nonce, "127.0.0.1:12345", "bearer")
	if !slices.Contains(cmd.Args, "cage-relay") || !slices.Contains(cmd.Args, "-T") || !slices.Contains(cmd.Args, "/run/cage-relay-forward/"+nonce+":127.0.0.1:12345") || cmd.Args[len(cmd.Args)-1] != "account-relay "+id+" "+nonce+" bearer" {
		t.Fatal("relay SSH scope", cmd.Args)
	}
	for _, clause := range []string{"cage-control) options=restrict,pty", "Match User cage-control\n    DisableForwarding yes", "Match User cage-relay\n    ForceCommand account-relay\n    PermitTTY no\n    AllowTcpForwarding no\n    AllowStreamLocalForwarding remote", "PermitListen 127.0.0.1:18961", "--no-new-privs", "/usr/bin/python3 -I /usr/local/lib/cage-control/account-relay.py"} {
		if !strings.Contains(cage.GuestControlSetup, clause) {
			t.Fatal("missing relay policy", clause)
		}
	}
}
