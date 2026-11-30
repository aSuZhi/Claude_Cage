package workbench

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/Lee-xeo/Claude-Cage/internal/durable"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lee-xeo/Claude-Cage/internal/cage"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"github.com/Lee-xeo/Claude-Cage/internal/managedproxy"
)

func TestExitPolicyCannotRollBackAnotherProcess(t *testing.T) {
	const fixture = "CAGE_TEST_POLICY_PROFILE"
	if profile := os.Getenv(fixture); profile != "" {
		s := &Server{profile: profile, configPath: filepath.Join(profile, "config.json")}
		old, err := loadConfig(s.configPath)
		if err != nil {
			t.Fatal(err)
		}
		next := old
		next.ExitPolicy = cage.ExitPolicy{Mode: "static", Scope: "country", IP: "192.0.2.10"}
		fmt.Println("ready")
		if _, err := bufio.NewReader(os.Stdin).ReadByte(); err != nil {
			t.Fatal(err)
		}
		fmt.Println("saving")
		if err := s.saveExitPolicyConfig(old, next, nil); !errors.Is(err, host.ErrStoreChanged) {
			t.Fatalf("stale policy save: %v", err)
		}
		return
	}
	s := testServer(t)
	old, err := loadConfig(s.configPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestExitPolicyCannotRollBackAnotherProcess$")
	child.Env = append(os.Environ(), fixture+"="+s.profile)
	child.Stderr = os.Stderr
	stdout, err := child.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	in, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewReader(stdout)
	expect := func(want string) error {
		line, err := lines.ReadString('\n')
		if err != nil || line != want+"\n" {
			return fmt.Errorf("child: %q, %v", line, err)
		}
		return nil
	}
	if err := expect("ready"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	winner := old
	err = managedproxy.WithRuntimeTransaction(s.profile, func(tx managedproxy.RuntimeTransaction) error {
		p, err := managedproxy.Applied(s.profile, old.ProxyURL, old.ProxyRevision)
		if err != nil {
			return err
		}
		p.Revision = managedproxy.NewRuntimeRevision()
		if err := tx.Save(&p); err != nil {
			return err
		}
		winner.ProxyRevision = p.Revision
		if _, err := in.Write([]byte{1}); err != nil {
			return err
		}
		if err := expect("saving"); err != nil {
			return err
		}
		go func() { done <- child.Wait() }()
		select {
		case err := <-done:
			return fmt.Errorf("policy contender escaped the lifecycle lock: %v", err)
		case <-time.After(100 * time.Millisecond):
		}
		return cage.SaveConfig(s.configPath, winner)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	got, err := loadConfig(s.configPath)
	if err != nil || got.ProxyRevision != winner.ProxyRevision || got.ExitPolicy != winner.ExitPolicy {
		t.Fatal("stale policy overwrote the winning config", err)
	}
	if _, err := managedproxy.Applied(s.profile, got.ProxyURL, got.ProxyRevision); err != nil {
		t.Fatal(err)
	}
}

func TestExitPolicyFailureRestoresPublishedPair(t *testing.T) {
	s := testServer(t)
	old, err := loadConfig(s.configPath)
	if err != nil {
		t.Fatal(err)
	}
	storePath := filepath.Join(managedproxy.Dir(s.profile), "sources.json")
	read := func(path string) []byte {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	wire, config := read(storePath), read(s.configPath)
	next := old
	next.ExitPolicy = cage.ExitPolicy{Mode: "static", Scope: "country", IP: "192.0.2.5"}.Normalized()
	failure := errors.New("fixture final write refused")
	err = s.saveExitPolicyConfig(old, next, func() error {
		applied, err := managedproxy.Applied(s.profile, next.ProxyURL, next.ProxyRevision)
		if err != nil || applied.ExitPolicies[applied.Selected] != next.ExitPolicy || bytes.Equal(config, read(s.configPath)) {
			t.Fatal("candidate pair was not published", err)
		}
		return failure
	})
	if !errors.Is(err, failure) || !bytes.Equal(wire, read(storePath)) || !bytes.Equal(config, read(s.configPath)) {
		t.Fatal("rollback lost original pair", err)
	}
	if err := s.saveExitPolicyConfig(old, next, nil); err != nil {
		t.Fatal(err)
	}
	winner := read(storePath)
	if err := s.saveExitPolicyConfig(old, old, nil); !errors.Is(err, host.ErrStoreChanged) || !bytes.Equal(winner, read(storePath)) {
		t.Fatal("same-revision stale update overwrote winner", err)
	}
}

func TestConfigRollsBackAfterUnconfirmedSourceRestore(t *testing.T) {
	s := testServer(t)
	old, err := loadConfig(s.configPath)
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
	path := filepath.Join(managedproxy.Dir(s.profile), "sources.json")
	before, config := read(path), read(s.configPath)
	next := old
	next.ExitPolicy = cage.ExitPolicy{Mode: "static", Scope: "country", IP: "192.0.2.2"}.Normalized()
	syncDir := durable.SyncDir
	t.Cleanup(func() { durable.SyncDir = syncDir })
	fault := errors.New("rollback sync failed")
	err = s.saveExitPolicyConfig(old, next, func() error {
		durable.SyncDir = func(dir string) error {
			if dir == filepath.Dir(path) {
				return fault
			}
			return syncDir(dir)
		}
		return errors.New("final settings write refused")
	})
	if !errors.Is(err, fault) || !strings.Contains(err.Error(), "未确认") || !bytes.Equal(before, read(path)) || !bytes.Equal(config, read(s.configPath)) {
		t.Fatal("partial restore was not classified or config was left behind", err)
	}
}

func TestWorkbenchSourcePublishedBeforeSyncFailure(t *testing.T) {
	for _, path := range []string{"settings", "activation"} {
		t.Run(path, func(t *testing.T) {
			s := testServer(t)
			storePath := filepath.Join(managedproxy.Dir(s.profile), "sources.json")
			read := func(path string) []byte {
				t.Helper()
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			wire, main := read(storePath), read(s.configPath)
			cfg, err := loadConfig(s.configPath)
			if err != nil {
				t.Fatal(err)
			}
			p, err := managedproxy.Load(s.profile)
			if err != nil {
				t.Fatal(err)
			}
			syncDir := durable.SyncDir
			t.Cleanup(func() { durable.SyncDir = syncDir })
			fault := errors.New("published store flush failed")
			flushes := 0
			durable.SyncDir = func(dir string) error {
				if dir == filepath.Dir(storePath) {
					flushes++
					if flushes == 1 {
						if bytes.Equal(read(storePath), wire) {
							t.Fatal("candidate not published before injected failure")
						}
						return fault
					}
				}
				return syncDir(dir)
			}
			if path == "settings" {
				next := cfg
				next.ExitPolicy.IP = "192.0.2.1"
				err = s.saveExitPolicyConfig(cfg, next, func() error { t.Fatal("settings committed past failed sync"); return nil })
			} else {
				validate, start := validateProxyCore, startProxyCore
				t.Cleanup(func() { validateProxyCore, startProxyCore = validate, start })
				validateProxyCore = func(context.Context, string, managedproxy.Store) error { return nil }
				startProxyCore = func(managedproxy.RuntimeTransaction, context.Context, managedproxy.Store) error {
					t.Fatal("started past failed sync")
					return nil
				}
				err = s.applyProxy(p, cfg, nil, false)
			}
			if !errors.Is(err, fault) || !strings.Contains(err.Error(), "已确认回滚") || flushes != 2 ||
				!bytes.Equal(read(storePath), wire) || !bytes.Equal(read(s.configPath), main) {
				t.Fatal("inconsistent rollback", flushes, err)
			}
			if _, err := cage.Load(s.configPath); err != nil {
				t.Fatal(err)
			}
		})
	}
}
