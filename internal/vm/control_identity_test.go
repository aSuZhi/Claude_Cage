package vm

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"golang.org/x/crypto/ssh"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/cage"
	"github.com/lima-vm/lima/v2/pkg/sshutil"
	"github.com/lima-vm/lima/v2/pkg/yqutil"
	"go.yaml.in/yaml/v3"
)

func TestLimaConcurrentInitialIdentity(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LIMA_HOME", home)
	type result struct {
		keys []sshutil.PubKey
		err  error
	}
	start := make(chan struct{})
	results := make(chan result, 8)
	for range cap(results) {
		go func() {
			<-start
			keys, err := sshutil.DefaultPubKeys(t.Context(), false)
			results <- result{keys, err}
		}()
	}
	close(start)
	var first sshutil.PubKey
	for range cap(results) {
		r := <-results
		if r.err != nil || len(r.keys) != 1 {
			t.Fatal("first use failed", r.err)
		}
		if first.Content != "" && r.keys[0] != first {
			t.Fatal("concurrent readers got different identities")
		}
		first = r.keys[0]
	}
	private := strings.TrimSuffix(first.Filename, ".pub")
	secret, err := os.ReadFile(private)
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	wrong, err := ssh.NewPublicKey(other)
	if err != nil {
		t.Fatal(err)
	}
	for _, public := range []string{"", "not a key", "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAICs1tSO/jx8oc4O=", string(ssh.MarshalAuthorizedKey(wrong))} {
		if public == "" {
			err = os.Remove(first.Filename)
		} else {
			err = os.WriteFile(first.Filename, []byte(public), 0600)
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := sshutil.DefaultPubKeys(t.Context(), false); err == nil {
			t.Fatal("invalid or missing public key accepted")
		}
		got, err := os.ReadFile(private)
		if err != nil || !bytes.Equal(secret, got) {
			t.Fatal("existing private identity changed", err)
		}
	}
}

func TestControlBootProvisionUpgradesExistingLimaConfig(t *testing.T) {
	t.Setenv("LIMA_HOME", t.TempDir())
	script, err := limaControlProvision(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(os.Getenv("LIMA_HOME"), "_config", "user.pub")
	public, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	key := strings.Fields(string(public))
	if !strings.HasPrefix(script, cage.GuestControlSetup) || !strings.Contains(script, "restrict,pty "+key[0]+" "+key[1]) {
		t.Fatal("boot script does not bind the profile identity")
	}
	before := []byte("provision:\n- mode: system\n  script: preserve-other-service\n")
	for _, provision := range []string{cage.GuestControlSetup + "# earlier", script, script} {
		steps, err := exprs(Settings{controlProvision: provision})
		if err != nil {
			t.Fatal(err)
		}
		before, err = yqutil.EvaluateExpression(t.Context(), yqutil.Join(steps), before)
		if err != nil {
			t.Fatal(err)
		}
	}
	var cfg struct {
		Provision []struct{ Mode, Script string }
	}
	if err := yaml.Unmarshal(before, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Provision) != 2 || cfg.Provision[0].Script != "preserve-other-service" || cfg.Provision[1].Mode != "system" || cfg.Provision[1].Script != script {
		t.Fatal("boot must materialize exactly the current root provision")
	}
}
