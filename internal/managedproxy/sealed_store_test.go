package managedproxy

import (
	"bytes"
	"encoding/json"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLegacySourcesMigrationOrdinaryAndCached(t *testing.T) {
	for _, cached := range []bool{false, true} {
		profile := t.TempDir()
		p, _ := Load(profile)
		p.Revision = "tls1-fixture"
		p.Selected = "fixture"
		p.Sources = []Source{{ID: "one", URL: "https://proxy.invalid/list?token=private-subscription", Nodes: []Node{{ID: "fixture", Type: "ssh", Name: "fixture", Config: map[string]any{"server": "fixture.invalid", "password": "private-node-password", "uuid": "private-node-uuid", "private-key": "-----BEGIN PRIVATE KEY----- fixture secret"}}}}}
		legacy, _ := json.Marshal(p)
		path := filepath.Join(Dir(profile), "sources.json")
		if err := host.ReplacePrivate(path, legacy, nil); err != nil {
			t.Fatal(err)
		}
		var reader StoreReader
		load := Load
		if cached {
			load = reader.Load
		}
		got, err := load(profile)
		if err != nil || got.Auth != p.Auth || got.Sources[0].URL != p.Sources[0].URL {
			t.Fatal("migration", err)
		}
		wire, err := os.ReadFile(path)
		if err != nil || bytes.Equal(wire, legacy) {
			t.Fatal("legacy file not sealed", err)
		}
		if runtime.GOOS == "windows" {
			for _, secret := range []string{p.Auth, "private-subscription", "private-node-password", "private-node-uuid", "BEGIN PRIVATE KEY"} {
				if bytes.Contains(wire, []byte(secret)) {
					t.Fatal("plaintext in sealed sources")
				}
			}
		}
		plain, err := host.Open(sourcesPurpose, wire)
		if err != nil || !bytes.Equal(plain, legacy) {
			t.Fatal("different migration payload", err)
		}
		clear(plain)
		if _, err := reader.Load(profile); err != nil {
			t.Fatal(err)
		}
		st, _ := os.Stat(path)
		wire[len(wire)-1] ^= 1
		if err := os.WriteFile(path, wire, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, st.ModTime(), st.ModTime()); err != nil {
			t.Fatal(err)
		}
		if _, err := reader.Load(profile); err == nil {
			t.Fatal("stale cache entry returned after tampering")
		}
		if _, err := Applied(profile, p.Endpoint(), p.Revision); err == nil {
			t.Fatal("gate accepted corrupt ciphertext")
		}
		if err := p.Save(profile); err == nil {
			t.Fatal("saved over corrupt ciphertext")
		}
		after, _ := os.ReadFile(path)
		if !bytes.Equal(after, wire) {
			t.Fatal("corrupt original lost")
		}
	}
}
func TestStoppedRuntimeSweepOwnsOnlyGeneratedPlaintext(t *testing.T) {
	profile := t.TempDir()
	dir := Dir(profile)
	for _, name := range []string{"config.yaml", "validate-123.yaml", "validate-personal.yaml", "keep.yaml", ".proxy-123", ".proxy-manual"} {
		if err := host.ReplacePrivate(filepath.Join(dir, name), []byte("fixture"), nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := SweepRuntime(profile); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"config.yaml", "validate-123.yaml", "validate-personal.yaml", "keep.yaml", ".proxy-123", ".proxy-manual"} {
		_, err := os.Stat(filepath.Join(dir, name))
		wantGone := name == "config.yaml" || strings.Contains(name, "123")
		if os.IsNotExist(err) != wantGone {
			t.Fatal(name, err)
		}
	}
}
