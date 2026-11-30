package containerenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/guestprofile"
)

// Run the key and AllowUsers publication against an empty image filesystem.
// Only the daemon reload and host-key generator are stand-ins.
func TestContainerControlKeyIsInstalledAtRuntime(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, initial := range []string{"cage", "cage cage-control"} {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "home", "alice"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, "ssh", "sshd_config.d"), 0700); err != nil {
			t.Fatal(err)
		}
		cfg := filepath.Join(dir, "ssh", "sshd_config.d", "10-cage.conf")
		if err := os.WriteFile(cfg, []byte("AuthorizedKeysFile /etc/ssh/cage_authorized_keys\nAllowUsers "+initial+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		profile := &guestprofile.Profile{Options: guestprofile.Options{Username: "alice"}}
		script := strings.NewReplacer("/home/alice", "./home/alice", "/etc/ssh/", "./ssh/").Replace(profile.Linux(authorizeContainerSSH))
		script = strings.Replace(script, "ssh-keygen -A", "echo hostkey > ./ssh/ssh_host_ed25519_key.pub", 1)
		for _, key := range []string{"first fixture key\n", "replacement fixture key\n"} {
			cmd := exec.Command(sh, "-ec", "work=alice\nsshd() { test -s ./ssh/cage_authorized_keys; }\nsystemctl() { test \"$*\" = 'reload ssh'; }\n"+script)
			cmd.Dir, cmd.Stdin = dir, strings.NewReader(key)
			if out, err := cmd.CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "hostkey" {
				t.Fatalf("provision %q: %s %v", initial, out, err)
			}
			got, err := os.ReadFile(filepath.Join(dir, "ssh", "cage_authorized_keys"))
			if err != nil || string(got) != key {
				t.Fatal("runtime key mismatch", err)
			}
			rules, err := os.ReadFile(cfg)
			if err != nil || string(rules) != "AuthorizedKeysFile /etc/ssh/cage_authorized_keys\nAllowUsers alice cage-control\n" {
				t.Fatal("invalid SSH rule", string(rules), err)
			}
		}
	}
}
