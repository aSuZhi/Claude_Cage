package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/cage"
	"github.com/Lee-xeo/Claude-Cage/internal/managedproxy"
)

func TestProxyStartCommitsOnlyAfterCoreStarts(t *testing.T) {
	detect, start := proxyPhysicalInterface, startManagedCore
	t.Cleanup(func() { proxyPhysicalInterface, startManagedCore = detect, start })
	proxyPhysicalInterface = func(context.Context) (string, error) { return "fixture-uplink", nil }
	for _, stage := range []string{"enumerate", "sync", "start", "success"} {
		t.Run(stage, func(t *testing.T) {
			profile := t.TempDir()
			path := filepath.Join(profile, "config.json")
			t.Setenv(cage.ConfigEnv, path)
			p, err := managedproxy.Load(profile)
			if err != nil {
				t.Fatal(err)
			}
			if err := p.Import("fixture", "", []byte("proxies: [{name: test, type: socks5, server: 192.0.2.10, port: 1080}]"), "source", 0, ""); err != nil {
				t.Fatal(err)
			}
			p.Selected = p.Sources[0].Nodes[0].ID
			p.Revision = managedproxy.NewRuntimeRevision()
			if err := p.Save(profile); err != nil {
				t.Fatal(err)
			}
			cfg := cage.DefaultConfig()
			cfg.ProxyURL, cfg.ProxyRevision = p.Endpoint(), p.Revision
			if err := cage.SaveConfig(path, cfg); err != nil {
				t.Fatal(err)
			}
			cfg, err = cage.Load(path)
			if err != nil {
				t.Fatal(err)
			}
			read := func(path string) []byte {
				t.Helper()
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			storePath := filepath.Join(managedproxy.Dir(profile), "sources.json")
			wire, main := read(storePath), read(path)
			instance := filepath.Join(profile, "state", "lima", "fixture")
			if err := os.MkdirAll(instance, 0700); err != nil {
				t.Fatal(err)
			}
			active := cfg
			if stage == "sync" {
				active.Timezone = "Asia/Tokyo"
			}
			gate, err := cage.NewEgressGate(active)
			if err != nil {
				t.Fatal(err)
			}
			stop, err := cage.StartGateControl(path, instance, gate)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(stop)
			if err = gate.BeginCheck(); err != nil {
				t.Fatal(err)
			}
			if stage == "enumerate" {
				if err := os.WriteFile(filepath.Join(profile, "state", "container"), []byte("not a directory"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			started := false
			startManagedCore = func(_ managedproxy.RuntimeTransaction, _ context.Context, candidate managedproxy.Store) error {
				started = true
				current, err := cage.Load(path)
				if err != nil || current.ProxyRevision != candidate.Revision || candidate.Revision == p.Revision || gate.Status().Mode != cage.GateClosed {
					t.Fatal("core observed an uncommitted pair or open gate", err)
				}
				if stage == "start" {
					return errors.New("fixture core failed")
				}
				return nil
			}
			err = proxyCommand("proxy-start", profile, cfg)
			if stage == "success" {
				if err != nil || !started || bytes.Equal(wire, read(storePath)) {
					t.Fatal("start did not commit", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "代理启动失败") || started != (stage == "start") {
				t.Fatal("unexpected start outcome", started, err)
			}
			if !bytes.Equal(wire, read(storePath)) || !bytes.Equal(main, read(path)) || gate.Status().Mode != cage.GateClosed {
				t.Fatal("failed start did not restore the original pair and close the active gate")
			}
			if _, err := managedproxy.Applied(profile, cfg.ProxyURL, cfg.ProxyRevision); err != nil {
				t.Fatal(err)
			}
		})
	}
}
