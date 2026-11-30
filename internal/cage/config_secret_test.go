package cage

import (
	"bytes"
	"encoding/json"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"github.com/Lee-xeo/Claude-Cage/internal/managedproxy"
	"os"
	"path/filepath"
	"testing"
)

func TestManagedConfigReferenceMigrationAndInterruptedApply(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	store, _ := managedproxy.Load(dir)
	store.Revision = "fixture-revision"
	sourcePath := filepath.Join(managedproxy.Dir(dir), "sources.json")
	legacy, _ := json.Marshal(store)
	if err := host.ReplacePrivate(sourcePath, legacy, nil); err != nil {
		t.Fatal(err)
	}
	c := DefaultConfig()
	c.ProxyURL, c.ProxyRevision = store.Endpoint(), store.Revision
	raw, _ := json.Marshal(c)
	if err := host.ReplacePrivate(path, raw, nil); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.ProxyURL != store.Endpoint() {
		t.Fatal("runtime did not resolve protected credential", err)
	}
	persisted, _ := os.ReadFile(path)
	if bytes.Contains(persisted, []byte(store.Auth)) || !bytes.Contains(persisted, []byte(proxyReference)) {
		t.Fatal("main file still contains secret")
	}
	if err := SaveConfig(path, got); err != nil {
		t.Fatal(err)
	}
	store, err = managedproxy.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	store.Revision = "fixture-new"
	if err := store.Save(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("split revision was accepted")
	}
	repair, err := LoadForProxyRepair(path)
	if err != nil || repair.ProxyURL == store.Endpoint() {
		t.Fatal("repair resolved stale credentials", err)
	}
	repair.ProxyURL, repair.ProxyRevision = store.Endpoint(), store.Revision
	if err := SaveConfig(path, repair); err != nil {
		t.Fatal(err)
	}
	if c, err := Load(path); err != nil || c.ProxyURL != store.Endpoint() {
		t.Fatal("reapply did not recover", err)
	}
	sealed, _ := os.ReadFile(sourcePath)
	sealed[len(sealed)-1] ^= 1
	if err := os.WriteFile(sourcePath, sealed, 0600); err != nil {
		t.Fatal(err)
	}
	for _, load := range []func(string) (Config, error){Load, LoadForProxyRepair} {
		if _, err := load(path); err == nil {
			t.Fatal("unreadable source treated as an empty config")
		}
	}
	if err := host.ReplacePrivate(path, raw, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("legacy migration read corrupt sources")
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(after, raw) {
		t.Fatal("failed migration changed old main file")
	}
}
