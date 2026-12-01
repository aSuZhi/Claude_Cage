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

	"al.essio.dev/pkg/shellescape"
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
	_, tail, ok = strings.Cut(GuestControlSetup, "<<'CAGE_CHECK_SSH'\n")
	check, _, end := strings.Cut(tail, "\nCAGE_CHECK_SSH\n")
	if !ok || !end {
		t.Fatal("missing effective policy checker")
	}
	check = strings.ReplaceAll(check, daemon, daemon+" -f "+shellescape.Quote(config))
	check = strings.Replace(check, "/run/cage-ssh-check.XXXXXX", "./check.XXXXXX", 1)
	for _, override := range []string{"", "DisableForwarding yes", "GatewayPorts yes", "AuthorizedKeysCommand /usr/bin/true\nAuthorizedKeysCommandUser root", "PubkeyAcceptedAlgorithms rsa-sha2-512", "PubkeyAcceptedAlgorithms ssh-ed25519,ssh-ed25519-cert-v01@openssh.com"} {
		prefix := ""
		if override != "" {
			prefix = "Match User cage-maint Address 10.0.2.2\n" + override + "\n"
		}
		if err := os.WriteFile(config, []byte("HostKey "+hostkey+"\n"+prefix+policy+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("/bin/sh", "-c", check)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if (err == nil) != (override == "") {
			t.Fatalf("sshd override %q: %v %s", override, err, out)
		}
		if override != "" && !strings.Contains(string(out), "cage-maint from 10.0.2.2") {
			t.Fatalf("wrong rejection: %s", out)
		}
	}
}
