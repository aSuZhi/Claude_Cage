package workbench

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/Lee-xeo/Claude-Cage/internal/guestprofile"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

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

func fixtureGuestResetRPC(t *testing.T, root string) func(context.Context, map[string]any) ([]byte, error) {
	t.Helper()
	py := testutil.Python3(t)
	return func(ctx context.Context, req map[string]any) ([]byte, error) {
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
}

func TestRecoverableBatchOutlivesActiveKeyringMigration(t *testing.T) {
	for _, tc := range []struct {
		name            string
		legacy, account bool
	}{{"protected", false, false}, {"legacy", true, false}, {"account-in-legacy-batch", true, true}, {"old-clean-scopes", false, true}} {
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
			s.deviceReset.runGuestReset = fixtureGuestResetRPC(t, root)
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
			if tc.name == "old-clean-scopes" {
				// e77f48af could label a newly re-registered account clean before
				// verifying its legacy collection. Preserve those exact journal fields.
				manifest := filepath.Join(root, "var/lib/cage-device-reset", first, "manifest.json")
				raw, err := os.ReadFile(manifest)
				var data map[string]any
				if err != nil || json.Unmarshal(raw, &data) != nil {
					t.Fatal("read batch manifest", err)
				}
				oldTag := deriveAccountKey(a.key, "Cage device reset keyring generation v2")
				data["key_generation"], data["clean_scopes"] = hex.EncodeToString(oldTag), []string{scope}
				raw, err = json.Marshal(data)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(manifest, raw, 0600); err != nil {
					t.Fatal(err)
				}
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

func TestWholeArchiveRestoresRetiredCollectionAndCertifiesSwap(t *testing.T) {
	s := testServer(t)
	a, old, _ := legacyProfileAt(t, s.profile)
	s.account = a
	_, instance, _ := seedFakeLimaEnvironment(t, s.profile, "OLD-VAULT")
	path := filepath.Join(instance, "login.keyring")
	if err := os.WriteFile(path, oldCollection(t, old), 0600); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("4", 24)
	if err := s.saveClaudeAccounts(claudeAccountList{Accounts: []claudeAccount{{ID: id, DesktopInstanceID: id}}}); err != nil {
		t.Fatal(err)
	}
	stops := 0
	s.deviceReset.stopEnv = func() error { stops++; s.ready = false; return nil }
	s.deviceReset.startEnv = func(bool) error { return os.MkdirAll(instance, 0700) }
	if err := s.executeRebuildDeviceReset(guestprofile.Options{}, false); err != nil {
		t.Fatal(err)
	}
	list := s.listDeviceResetArchives()
	if len(list) != 1 || list[0].CleanKeyrings || !slices.Contains(list[0].LegacyScopes, "account:"+id) {
		t.Fatal("pre-upgrade archive lost its scope inventory", list)
	}
	archive := list[0].ID
	// Neither the removed default nor the archived account is in the current roster.
	if err := s.saveClaudeAccounts(claudeAccountList{DefaultDesktopRemoved: true, Accounts: []claudeAccount{}}); err != nil {
		t.Fatal(err)
	}
	installTestDesktopAppPlugin(t, s, "app-live", "editor", "Editor")
	installTestDesktopAppPlugin(t, s, "app-away", "viewer", "Viewer")
	if err := s.removeHostPlugin("app-away"); err != nil {
		t.Fatal(err)
	}
	if err := a.unlock(legacyTestPassword); err != nil {
		t.Fatal(err)
	}
	var writes int
	scopes := slices.Clone(a.record.DesktopMigration.Pending)
	for index, scope := range scopes {
		active := filepath.Join(instance, "absent")
		if index == 0 {
			active = filepath.Join(instance, "foreground.keyring")
			if err := os.WriteFile(active, oldCollection(t, old), 0600); err != nil {
				t.Fatal(err)
			}
		}
		key, err := a.desktopKey(t.Context(), scope, fixtureCollection(active, &writes), emptyKeyringHistory)
		if err != nil {
			t.Fatal(err)
		}
		if index == 0 {
			assertRecoveredItem(t, active, key, old)
		}
	}
	if writes != 1 {
		t.Fatal("active v1 collection was not migrated")
	}
	generation := a.batchGenerationLocked()
	if m := a.record.DesktopMigration; m == nil || len(m.Pending) != 0 || m.ActiveCleanGeneration != generation {
		t.Fatal("whole archive did not hold retired envelope")
	}
	a, err := loadLocalAccount(s.profile)
	if err != nil {
		t.Fatal(err)
	}
	s.account = a
	if err = s.restoreDeviceArchive(archive); err == nil {
		t.Fatal("locked restore was allowed")
	}
	if err = s.executeRebuildDeviceReset(guestprofile.Options{}, false); err == nil || stops != 1 {
		t.Fatal("locked rebuild stopped the environment")
	}
	if err = a.unlock(legacyTestPassword); err != nil {
		t.Fatal(err)
	}
	// Both operations must work with the active guest stopped, using the durable proof.
	s.deviceReset.runGuestReset = func(context.Context, map[string]any) ([]byte, error) {
		t.Fatal("offline history probe")
		return nil, nil
	}
	originalMove := renameForDeviceReset
	observed := false
	renameForDeviceReset = func(src, dst string) error {
		if !observed {
			observed = true
			raw, err := os.ReadFile(a.path)
			if err != nil {
				return err
			}
			var disk accountRecord
			if json.Unmarshal(raw, &disk) != nil || disk.DesktopMigration == nil || disk.DesktopMigration.ActiveCleanGeneration != "" ||
				!slices.Contains(disk.DesktopMigration.Pending, "default") || !slices.Contains(disk.DesktopMigration.Pending, "account:"+id) {
				return errors.New("disk swap preceded durable scope rearming")
			}
		}
		return originalMove(src, dst)
	}
	t.Cleanup(func() { renameForDeviceReset = originalMove })
	if err = s.restoreDeviceArchive(archive); err != nil {
		t.Fatal(err)
	}
	if !observed {
		t.Fatal("restore never moved its archived filesystem")
	}
	swaps := s.listDeviceResetArchives()
	if len(swaps) != 1 || swaps[0].ID == archive || !swaps[0].cleanFor(generation) {
		t.Fatal("uncertified swap", swaps)
	}
	want := append(slices.Clone(scopes), "default", "account:"+id)
	slices.Sort(want)
	m := a.record.DesktopMigration
	if m == nil || m.ActiveCleanGeneration != "" || !slices.Equal(m.Pending, want) || !slices.Equal(m.Known, want) {
		t.Fatal("restored scopes were not durably rearmed", m)
	}
	for _, scope := range want {
		file := filepath.Join(instance, "absent")
		if scope == "default" {
			file = path
		}
		key, err := a.desktopKey(t.Context(), scope, fixtureCollection(file, &writes), emptyKeyringHistory)
		if err != nil {
			t.Fatal(err)
		}
		if scope == "default" {
			assertRecoveredItem(t, path, key, old)
		}
	}
	if writes != 2 || a.record.DesktopMigration != nil {
		t.Fatal("clean swap prevented retirement")
	}
}

func TestDeletingLastWholeArchiveSettlesOfflineAndLive(t *testing.T) {
	for _, offline := range []bool{true, false} {
		t.Run(map[bool]string{true: "offline", false: "ready"}[offline], func(t *testing.T) {
			s := testServer(t)
			a, _, _ := legacyProfileAt(t, s.profile)
			s.account = a
			if err := a.unlock(legacyTestPassword); err != nil {
				t.Fatal(err)
			}
			id := strings.Repeat("c", 16)
			dir := filepath.Join(s.deviceResetArchivesRoot(), id)
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := saveArchiveManifest(dir, deviceResetArchive{ID: id, State: "ready", RuntimeKind: "qemu"}); err != nil {
				t.Fatal(err)
			}
			var writes int
			if _, err := a.desktopKey(t.Context(), "default", fixtureCollection(filepath.Join(t.TempDir(), "absent"), &writes), emptyKeyringHistory); err != nil {
				t.Fatal(err)
			}
			r := *a.record
			m := *r.DesktopMigration
			if !offline {
				m.ActiveCleanGeneration = ""
				r.DesktopMigration = &m
				if err := a.saveRecord(&r); err != nil {
					t.Fatal(err)
				}
			}
			s.ready = !offline
			calls := 0
			s.deviceReset.runGuestReset = func(_ context.Context, req map[string]any) ([]byte, error) {
				calls++
				return json.Marshal(map[string]any{"version": 1, "generation": req["generation"], "batch": "", "scopes": []string{}, "active_scopes": []string{}})
			}
			if err := s.deleteDeviceArchive(t.Context(), id); err != nil {
				t.Fatal(err)
			}
			if a.record.DesktopMigration != nil || calls != map[bool]int{true: 0, false: 1}[offline] {
				t.Fatal("archive deletion left an outstanding grant", calls)
			}
		})
	}
}

func TestHostArchiveInventoryFailsClosed(t *testing.T) {
	profile := t.TempDir()
	id := strings.Repeat("d", 16)
	generation := strings.Repeat("c", 64)
	dir := filepath.Join(profile, "state", "device-reset-archives", id)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	m := deviceResetArchive{ID: id, RuntimeKind: "container", ContainerArchiveID: id, ContainerEngineID: strings.Repeat("e", 64), State: "ready", InventoryVersion: 2, CleanKeyrings: true, KeyGeneration: generation}
	check := func(want bool) {
		t.Helper()
		clean, err := hostArchivesClean(profile, generation)
		if clean != want || want && err != nil {
			t.Fatal("inventory", clean, err)
		}
	}
	legacy := m
	legacy.ContainerEngineID = ""
	if err := saveArchiveManifest(dir, legacy); err != nil {
		t.Fatal(err)
	}
	check(false)
	for _, change := range []func(*deviceResetArchive){func(m *deviceResetArchive) { m.State = "staging" }, func(m *deviceResetArchive) { m.InventoryVersion = 0 }, func(m *deviceResetArchive) { m.InventoryVersion = 1 }, func(m *deviceResetArchive) { m.InventoryVersion = 3 }, func(m *deviceResetArchive) { m.CleanKeyrings = false }, func(m *deviceResetArchive) { m.KeyGeneration = strings.Repeat("b", 64) }, func(m *deviceResetArchive) { m.ID = "bad" }, func(m *deviceResetArchive) { m.LegacyScopes = []string{"app:bad"} }} {
		c := m
		change(&c)
		if err := saveArchiveManifest(dir, c); err != nil {
			t.Fatal(err)
		}
		check(false)
	}
	if err := saveArchiveManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	check(true)
	for _, field := range []string{`"clean_keyrings":false,"clean_keyrings":true`, `"Clean_Keyrings":true`, `"clean_keyringſ":true`} {
		raw, _ := json.Marshal(m)
		if err := os.WriteFile(filepath.Join(dir, "manifest.json"), bytes.Replace(raw, []byte(`"clean_keyrings":true`), []byte(field), 1), 0600); err != nil {
			t.Fatal(err)
		}
		check(false)
	}
	if err := saveArchiveManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "unexpected"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	check(false)
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	check(false)
}

func TestWholeArchiveLocksRotationUntilStagingIsCommitted(t *testing.T) {
	s := testServer(t)
	a, _, _ := legacyProfileAt(t, s.profile)
	s.account = a
	_, instance, _ := seedFakeLimaEnvironment(t, s.profile, "OLD-LOCK")
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	resume := func() { once.Do(func() { close(release) }) }
	t.Cleanup(resume)
	s.deviceReset.stopEnv = func() error {
		if !a.mu.TryLock() {
			return errors.New("stop called under account mutex")
		}
		a.mu.Unlock()
		return nil
	}
	s.deviceReset.startEnv = func(bool) error {
		close(entered)
		select {
		case <-release:
		case <-time.After(5 * time.Second):
			return errors.New("did not release archive test")
		}
		return os.MkdirAll(instance, 0700)
	}
	built := make(chan error, 1)
	go func() { built <- s.executeRebuildDeviceReset(guestprofile.Options{}, false) }()
	select {
	case <-entered:
	case err := <-built:
		t.Fatal(err)
	case <-time.After(5 * time.Second):
		t.Fatal("archive did not stage")
	}
	waiting, unlocked := make(chan struct{}), make(chan error, 1)
	go func() { close(waiting); unlocked <- a.unlock(legacyTestPassword) }()
	<-waiting
	select {
	case err := <-unlocked:
		t.Fatal("rotation crossed an unpublished archive", err)
	case <-time.After(100 * time.Millisecond):
	}
	resume()
	if err := <-built; err != nil {
		t.Fatal(err)
	}
	if err := <-unlocked; err != nil {
		t.Fatal(err)
	}
	var writes int
	if _, err := a.desktopKey(t.Context(), "default", fixtureCollection(filepath.Join(instance, "absent"), &writes), emptyKeyringHistory); err != nil {
		t.Fatal(err)
	}
	if a.record.DesktopMigration == nil {
		t.Fatal("lost staged history")
	}
}

func TestLinkedArchiveCatalogCannotRetireKeys(t *testing.T) {
	a, _, _ := legacyProfile(t)
	if err := a.unlock(legacyTestPassword); err != nil {
		t.Fatal(err)
	}
	profile := filepath.Dir(a.path)
	state := filepath.Join(profile, "state")
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	alias := filepath.Join(state, "device-reset-archives")
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", alias, other).CombinedOutput(); err != nil {
			t.Fatalf("test junction: %v %s", err, out)
		}
	} else if err := os.Symlink(other, alias); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(alias)
	before := a.record.DesktopMigration.Retired
	var writes int
	if key, err := a.desktopKey(t.Context(), "default", fixtureCollection(filepath.Join(other, "absent"), &writes), emptyKeyringHistory); err != nil || len(key) == 0 {
		t.Fatal("catalog diagnostic blocked a verified active collection", err)
	}
	reopened, err := loadLocalAccount(profile)
	if err != nil {
		t.Fatal(err)
	}
	m := reopened.record.DesktopMigration
	if m == nil || !bytes.Equal(before.Data, m.Retired.Data) || !bytes.Equal(before.Nonce, m.Retired.Nonce) || m.ActiveCleanGeneration != a.batchGenerationLocked() {
		t.Fatal("unconfirmed catalog lost retired envelope or active receipt")
	}
}
