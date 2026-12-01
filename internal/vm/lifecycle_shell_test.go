package vm

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLimaControlCommandBypassesConfiguredLoginShell(t *testing.T) {
	dir := t.TempDir()
	const shell = "./login-shell"
	login := shell
	home := filepath.ToSlash(dir)
	for name, body := range map[string]string{
		"login-shell": "#!/bin/sh\ntest \"$1\" = -l || exit 9\n. \"$HOME/.zshenv\"\n",
		".zshenv":     "printf visited > \"$HOME/hook-result\"\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	run := func(o ShellOpts, input string) string {
		command, err := o.remoteCommand(&login)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bash", "--noprofile", "--norc", "-p", "-c", command)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "HOME="+home)
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v", out, err)
		}
		return string(out)
	}
	if run(ShellOpts{Control: true, Args: []string{"/bin/cat"}}, "offline-handoff") != "offline-handoff" {
		t.Fatal("stdin changed")
	}
	if _, err := os.Stat(filepath.Join(dir, "hook-result")); !os.IsNotExist(err) {
		t.Fatal("unexpected login hook")
	}
	run(ShellOpts{}, "")
	if _, err := os.Stat(filepath.Join(dir, "hook-result")); err != nil {
		t.Fatal("interactive login hook missing", err)
	}
}
