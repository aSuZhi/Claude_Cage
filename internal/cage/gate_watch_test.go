package cage

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Lee-xeo/Claude-Cage/internal/guestprofile"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"github.com/Lee-xeo/Claude-Cage/internal/managedproxy"
)

// The watcher reuses a decision only for byte-identical proxy stores. Every
// change that alters the decision must still close the gate on the next tick,
// including rewrites that keep the size and modification time.
func TestGateWatcherDecidesEveryProxyStoreChangeWithinOneTick(t *testing.T) {
	profile := t.TempDir()
	if _, err := guestprofile.Create(profile, guestprofile.Options{}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(profile, "config.json")
	instance := filepath.Join(profile, "state", "lima", "qa")
	if err := os.MkdirAll(instance, 0700); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.ProxyRevision = "revision-a"
	p, _ := managedproxy.Load(profile)
	if err := p.Import("qa", "", []byte(`proxies: [{name: qa, type: socks5, server: 203.0.113.10, port: 1}]`), "qa", 0, ""); err != nil {
		t.Fatal(err)
	}
	p.Selected = p.Sources[0].Nodes[0].ID
	p.Revision = cfg.ProxyRevision
	cfg.ProxyURL = p.Endpoint()
	if err := p.Save(profile); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(cfg)
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewEgressGate(cfg)
	if err != nil {
		t.Fatal(err)
	}
	stop, err := StartGateControl(path, instance, g)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	client, err := OpenGateClient(instance)
	if err != nil {
		t.Fatal(err)
	}
	store := filepath.Join(managedproxy.Dir(profile), "sources.json")
	original, err := os.ReadFile(store)
	if err != nil {
		t.Fatal(err)
	}
	restore := func() {
		t.Helper()
		// Recreating a deleted record with os.WriteFile can give an elevated
		// Windows token's default owner rather than the private record's user.
		// Restore the exact sealed bytes with the production owner/ACL contract.
		if err := host.ReplacePrivate(store, original, nil); err != nil {
			t.Fatal(err)
		}
	}
	// Two ticks with an unchanged store keep the gate open (the reused decision).
	openFor := func() {
		t.Helper()
		trusted, err := host.ReadPrivateBytes(store, len(original))
		if err != nil || !bytes.Equal(trusted, original) {
			t.Fatalf("unchanged-store fixture is not a valid private record: %v", err)
		}
		// Use the real control ordering so a watcher that saw the previous
		// invalid store finishes before this newly verified grant is published.
		if _, err := client.BeginCheck(t.Context()); err != nil {
			t.Fatal(err)
		}
		if _, err := client.Grant(t.Context(), fixtureSafetyReport(g)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2200 * time.Millisecond)
		if g.Status().Mode == GateClosed {
			t.Fatalf("unchanged proxy store closed the gate: %s", g.Status().Reason)
		}
	}
	// A watcher tick runs every second; allow one full tick plus scheduling.
	closesWithin := func(change string) {
		t.Helper()
		deadline := time.Now().Add(1500 * time.Millisecond)
		for g.Status().Mode != GateClosed && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if g.Status().Mode != GateClosed {
			t.Fatalf("%s retained network authorization", change)
		}
	}

	openFor()
	before, _ := os.Stat(store)
	changed := bytes.Clone(original)
	changed[len(changed)-1] ^= 1 // Same-size ciphertext corruption must revoke the gate.
	f, err := os.OpenFile(store, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteAt(changed, 0); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err = os.Chtimes(store, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.Stat(store); after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("in-place rewrite changed size or modification time")
	}
	closesWithin("an in-place rewrite with the same size and modification time")

	restore()
	openFor()
	p.Selected = ""
	if err = p.Save(profile); err != nil { // atomic replacement
		t.Fatal(err)
	}
	closesWithin("a replaced proxy store")

	restore()
	openFor()
	if err = os.Remove(store); err != nil {
		t.Fatal(err)
	}
	closesWithin("a removed proxy store")

	restore()
	openFor()
}
