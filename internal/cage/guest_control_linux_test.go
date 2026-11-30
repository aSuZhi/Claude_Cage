package cage

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

// Evaluate the actual sshd rules without starting a listener or changing the
// system configuration. Debian's sshd requires its normal privsep directory.
func TestSSHDGuestForwardingRoles(t *testing.T) {
	const daemon = "/usr/sbin/sshd"
	if _, err := os.Stat(daemon); err != nil {
		t.Skip("openssh-server unavailable")
	}
	if _, err := os.Stat("/run/sshd"); err != nil {
		t.Skip("openssh-server runtime directory unavailable")
	}
	dir := t.TempDir()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(key, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	hostkey := filepath.Join(dir, "hostkey")
	if err := os.WriteFile(hostkey, pem.EncodeToMemory(block), 0600); err != nil {
		t.Fatal(err)
	}
	_, tail, ok := strings.Cut(GuestControlSetup, "<<'CAGE_SSH_POLICY'\n")
	policy, _, end := strings.Cut(tail, "\nCAGE_SSH_POLICY\n")
	if !ok || !end {
		t.Fatal("missing sshd policy")
	}
	config := filepath.Join(dir, "sshd.conf")
	if err := os.WriteFile(config, []byte("HostKey "+hostkey+"\n"+policy+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for role, wanted := range map[string][]string{
		"cage-control": {"disableforwarding yes"},
		"cage-relay":   {"permittty no", "allowtcpforwarding no", "allowstreamlocalforwarding remote", "forcecommand account-relay"},
		"cage-maint":   {"permittty no", "allowtcpforwarding remote", "allowstreamlocalforwarding no", "permitlisten 127.0.0.1:18961", "forcecommand maintenance"},
	} {
		out, err := exec.Command(daemon, "-T", "-f", config, "-C", "user="+role+",host=localhost,addr=127.0.0.1").CombinedOutput()
		if err != nil {
			t.Fatalf("sshd -T for %s: %s %v", role, out, err)
		}
		for _, line := range wanted {
			if !strings.Contains("\n"+string(out), "\n"+line+"\n") {
				t.Fatalf("%s missing %q", role, line)
			}
		}
	}
}
