package workbench

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/testutil"
)

// Only the SSH exchange is substituted. The host parses and re-encrypts a
// binary GNOME fixture, and the device-reset helper moves its actual files.
func fixtureCollection(path string, writes *int) keyringTransfer {
	return func(_ context.Context, scope, expected string, next []byte) ([]byte, error) {
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) && expected == "read" {
			return fixtureKeyringReceipt(scope, nil), nil
		}
		if err != nil {
			return nil, err
		}
		receipt := fixtureKeyringReceipt(scope, data)
		if expected != "read" {
			token, _, err := keyringReceipt(scope, receipt)
			if err != nil || token != expected {
				return nil, errors.New("fixture CAS failed")
			}
			if err = os.WriteFile(path, next, 0600); err != nil {
				return nil, err
			}
			(*writes)++
			receipt = fixtureKeyringReceipt(scope, next)
		}
		return receipt, nil
	}
}

func oldCollection(t *testing.T, key []byte) []byte {
	t.Helper()
	fixture, err := hex.DecodeString(keyringVector)
	if err != nil {
		t.Fatal(err)
	}
	result, err := rewrapLoginKeyring(fixture, []byte("fixture-retired"), base64.RawStdEncoding.AppendEncode(nil, key))
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func assertRecoveredItem(t *testing.T, path string, next, old []byte) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	k, err := parseLoginKeyring(b)
	if err != nil {
		t.Fatal(err)
	}
	plain, ok := k.decrypt(next)
	if !ok || !bytes.Contains(plain, []byte("offline-item")) {
		t.Fatal("original login item unavailable")
	}
	if _, ok = k.decrypt(base64.RawStdEncoding.AppendEncode(nil, old)); ok {
		t.Fatal("old password still opens restored collection")
	}
}

func TestRemovedPluginReinstallsWithOriginalCollection(t *testing.T) {
	a, old, _ := legacyProfile(t)
	s := &Server{profile: filepath.Dir(a.path), account: a}
	const plugin, app = "retained", "viewer"
	installTestDesktopAppPlugin(t, s, plugin, app, "Old app")
	if err := s.removeHostPlugin(plugin); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "login.keyring")
	if err := os.WriteFile(path, oldCollection(t, old), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.unlock(legacyTestPassword); err != nil {
		t.Fatal(err)
	}
	writes := 0
	if _, err := a.desktopKey(t.Context(), "default", fixtureCollection(filepath.Join(t.TempDir(), "absent"), &writes), emptyKeyringHistory); err != nil {
		t.Fatal(err)
	}
	scope := "app:" + desktopAppInstance(plugin, app)
	if a.record.DesktopMigration == nil || !slices.Equal(a.record.DesktopMigration.Pending, []string{scope}) {
		t.Fatal("archived app did not retain its migration grant")
	}
	installTestDesktopAppPlugin(t, s, plugin, app, "Reinstalled app")
	if _, ok := s.desktopAppTarget(plugin, app); !ok {
		t.Fatal("reinstalled app unavailable")
	}
	key, err := a.desktopKey(t.Context(), scope, fixtureCollection(path, &writes), emptyKeyringHistory)
	if err != nil || writes != 1 || a.record.DesktopMigration != nil {
		t.Fatal("reinstalled collection migration", err, writes)
	}
	assertRecoveredItem(t, path, key, old)
}

func TestRecoverableBatchOutlivesActiveKeyringMigration(t *testing.T) {
	for _, tc := range []struct {
		name            string
		legacy, account bool
	}{{"protected", false, false}, {"legacy", true, false}, {"account-in-legacy-batch", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			a, old, _ := legacyProfile(t)
			s := &Server{profile: filepath.Dir(a.path), account: a}
			root := t.TempDir()
			scope, directory := "default", "home/work/.local/share/keyrings"
			if tc.account {
				const id = "1234567890abcdef12345678"
				scope = "account:" + id
				directory = filepath.Join("home/work/.local/share/desktop-profiles", id, "home/.local/share/keyrings")
				if err := s.saveClaudeAccounts(claudeAccountList{DefaultDesktopRemoved: true, Accounts: []claudeAccount{{ID: id, DesktopInstanceID: id}}}); err != nil {
					t.Fatal(err)
				}
			}
			for _, p := range []string{directory, "home/browser", "var/lib/dbus", "etc"} {
				if err := os.MkdirAll(filepath.Join(root, p), 0700); err != nil {
					t.Fatal(err)
				}
			}
			path := filepath.Join(root, directory, "login.keyring")
			py := testutil.Python3(t)
			s.deviceReset.runGuestReset = func(ctx context.Context, req map[string]any) ([]byte, error) {
				const driver = `import json, sys
from pathlib import Path
from device_reset_test import MOD, fixture_anchor
root=Path(sys.argv[1])
MOD.anchored=fixture_anchor(root)
r=MOD.DeviceResetter(root/"home/work",root/"home/browser",etc_dir=root/"etc",dbus_dir=root/"var/lib/dbus",live_system=False)
print(json.dumps(MOD.dispatch(r,json.load(sys.stdin))))`
				data, _ := json.Marshal(req)
				cmd := exec.CommandContext(ctx, py, "-B", "-c", driver, root)
				cmd.Stdin = bytes.NewReader(data)
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("guest %s: %v %s", req["action"], err, out)
				}
				return out, nil
			}
			reset := func() string {
				raw, err := s.runGuestDeviceReset(t.Context(), map[string]any{"action": "reset", "items": []string{"claude_desktop"}})
				var reply guestResetActionResponse
				if err != nil || json.Unmarshal(raw, &reply) != nil || reply.Status != "ok" || reply.BatchID == "" {
					t.Fatal("reset", err, string(raw))
				}
				return reply.BatchID
			}
			sample := oldCollection(t, old)
			if err := os.WriteFile(path, sample, 0600); err != nil {
				t.Fatal(err)
			}
			first := reset()
			if tc.legacy {
				if err := os.Rename(filepath.Join(root, "var/lib/cage-device-reset"), filepath.Join(root, "home/work/.device-reset-recovery")); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, oldCollection(t, old), 0600); err != nil {
				t.Fatal(err)
			}
			if err := a.unlock(legacyTestPassword); err != nil {
				t.Fatal(err)
			}
			writes := 0
			key, err := a.desktopKey(t.Context(), scope, fixtureCollection(path, &writes), s.keyringHistory)
			if err != nil || a.record.DesktopMigration == nil || len(a.record.DesktopMigration.Pending) != 0 || writes != 1 {
				t.Fatal("lost archived generation", err)
			}
			assertRecoveredItem(t, path, key, old)
			a, err = loadLocalAccount(s.profile)
			if err != nil {
				t.Fatal(err)
			}
			s.account = a
			if err = a.unlock(legacyTestPassword); err != nil {
				t.Fatal(err)
			}
			if second := reset(); second == first {
				t.Fatal("duplicate batch")
			}
			raw, err := s.runGuestDeviceReset(t.Context(), map[string]any{"action": "restore", "batch": first})
			var reply guestResetActionResponse
			if err != nil || json.Unmarshal(raw, &reply) != nil || reply.Status != "ok" {
				t.Fatal("restore", err, string(raw))
			}
			actual, _ := os.ReadFile(path)
			if !bytes.Equal(actual, sample) || a.record.DesktopMigration == nil || !slices.Contains(a.record.DesktopMigration.Pending, scope) {
				t.Fatal("restore did not re-arm original sample")
			}
			key, err = a.desktopKey(t.Context(), scope, fixtureCollection(path, &writes), s.keyringHistory)
			if err != nil || writes != 2 || a.record.DesktopMigration != nil {
				t.Fatal("history retirement", err, writes)
			}
			assertRecoveredItem(t, path, key, old)
		})
	}
}
