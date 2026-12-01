package workbench

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/guestprofile"
)

func TestRestoreOldWholeArchiveWaitsForInventoryAndReregisteredAccount(t *testing.T) {
	s := testServer(t)
	a, old, _ := legacyProfileAt(t, s.profile)
	s.account = a
	_, instance, _ := seedFakeLimaEnvironment(t, s.profile, "OLD-VAULT")
	id := strings.Repeat("2", 24)
	scope := "account:" + id
	roster := claudeAccountList{Accounts: []claudeAccount{{ID: id, DesktopInstanceID: id}}}
	if err := s.saveClaudeAccounts(roster); err != nil {
		t.Fatal(err)
	}
	share := filepath.Join(instance, "home/work/.local/share")
	keyring := filepath.Join(share, "desktop-profiles", id, "home/.local/share/keyrings/login.keyring")
	for _, dir := range []string{filepath.Dir(keyring), filepath.Join(share, "keyrings"), filepath.Join(instance, "home/browser"), filepath.Join(instance, "etc"), filepath.Join(instance, "var/lib/dbus")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(keyring, oldCollection(t, old), 0600); err != nil {
		t.Fatal(err)
	}
	s.deviceReset.stopEnv = func() error { s.ready = false; return nil }
	s.deviceReset.startEnv = func(bool) error { return os.MkdirAll(instance, 0700) }
	if err := s.executeRebuildDeviceReset(guestprofile.Options{}, false); err != nil {
		t.Fatal(err)
	}
	archives := s.listDeviceResetArchives()
	if len(archives) != 1 {
		t.Fatal(archives)
	}
	m := archives[0]
	// The 505ab202 format has none of these four fields. Keep its real
	// archive payload on disk and reconstruct precisely that manifest.
	m.CleanKeyrings, m.KeyGeneration, m.InventoryVersion, m.LegacyScopes = false, "", 0, nil
	if err := saveArchiveManifest(filepath.Join(s.deviceResetArchivesRoot(), m.ID), m); err != nil {
		t.Fatal(err)
	}
	if _, err := s.deleteClaudeAccount(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if err := a.unlock(legacyTestPassword); err != nil {
		t.Fatal(err)
	}
	var writes int
	absent := fixtureCollection(filepath.Join(instance, "absent"), &writes)
	if _, err := a.desktopKey(t.Context(), "default", absent, emptyKeyringHistory); err != nil {
		t.Fatal(err)
	}
	if a.record.DesktopMigration == nil {
		t.Fatal("unverified whole archive lost its envelope")
	}
	originalMove := renameForDeviceReset
	checkedFirstMove := false
	renameForDeviceReset = func(src, dst string) error {
		if !checkedFirstMove {
			checkedFirstMove = true
			raw, err := os.ReadFile(a.path)
			if err != nil {
				return err
			}
			var disk accountRecord
			if json.Unmarshal(raw, &disk) != nil || disk.DesktopMigration == nil || !disk.DesktopMigration.InventoryPending || disk.DesktopMigration.ActiveCleanGeneration != "" || len(disk.DesktopMigration.Settled) != 0 {
				t.Fatal("old archive moved before inventory hold reached disk")
			}
		}
		return originalMove(src, dst)
	}
	t.Cleanup(func() { renameForDeviceReset = originalMove })
	if err := s.restoreDeviceArchive(m.ID); err != nil {
		t.Fatal(err)
	}
	if !checkedFirstMove {
		t.Fatal("archive payload was not moved")
	}
	generation := a.batchGenerationLocked()
	checkHeld := func() {
		t.Helper()
		reopened, err := loadLocalAccount(s.profile)
		if err != nil {
			t.Fatal(err)
		}
		m := reopened.record.DesktopMigration
		if m == nil || !m.InventoryPending || m.ActiveCleanGeneration != "" || len(m.Retired.Data) == 0 || slices.Contains(m.Known, scope) || slices.Contains(m.Pending, scope) {
			t.Fatal("missing durable inventory hold or guest authorized absent host identity", m)
		}
	}
	checkHeld()
	s.deviceReset.runGuestReset = func(context.Context, map[string]any) ([]byte, error) {
		return json.Marshal(map[string]any{"version": 1, "generation": generation, "batch": "", "scopes": []string{}})
	}
	if key, err := a.desktopKey(t.Context(), "default", absent, s.keyringHistory); err != nil || len(key) == 0 {
		t.Fatal(err)
	}
	checkHeld() // Older guest did not supply an active-scope inventory.
	s.deviceReset.runGuestReset = fixtureGuestResetRPC(t, instance)
	inventory, err := s.keyringHistory(t.Context(), generation, "")
	if err != nil || !slices.Equal(inventory.ActiveScopes, []string{scope}) {
		t.Fatal("guest inventory", inventory, err)
	}
	if _, err = a.desktopKey(t.Context(), "default", nil, s.keyringHistory); err != nil {
		t.Fatal(err)
	}
	checkHeld()
	// The recovered image can also contain an app the host installs only
	// after its initial inventory. A receipt discovers and arms this scope.
	installTestDesktopAppPlugin(t, s, "late-app", "viewer", "Viewer")
	app := desktopAppInstance("late-app", "viewer")
	appScope := "app:" + app
	appFile := filepath.Join(share, "desktop-apps", app, "keyring/keyrings/login.keyring")
	if err := os.MkdirAll(filepath.Dir(appFile), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(appFile, oldCollection(t, old), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = a.desktopKey(t.Context(), "default", nil, s.keyringHistory); err != nil {
		t.Fatal(err)
	}
	if m := a.record.DesktopMigration; !slices.Contains(m.Pending, appScope) || !slices.Contains(m.Known, appScope) {
		t.Fatal("registered app not armed", m)
	}
	appKey, err := a.desktopKey(t.Context(), appScope, fixtureCollection(appFile, &writes), s.keyringHistory)
	if err != nil {
		t.Fatal(err)
	}
	assertRecoveredItem(t, appFile, appKey, old)
	checkHeld()
	if _, err = a.desktopKey(t.Context(), scope, nil, s.keyringHistory); err == nil {
		t.Fatal("guest-only identity authorized")
	}
	stamp, err := s.archiveKeyringState(t.Context(), true)
	if err != nil || stamp.CleanKeyrings || stamp.InventoryVersion != 0 {
		t.Fatal("certified unresolved inventory", stamp, err)
	}

	if err = s.saveClaudeAccounts(roster); err != nil {
		t.Fatal(err)
	}
	a, err = loadLocalAccount(s.profile)
	if err != nil {
		t.Fatal(err)
	}
	s.account = a
	if err = a.unlock(legacyTestPassword); err != nil {
		t.Fatal(err)
	}
	key, err := a.desktopKey(t.Context(), scope, fixtureCollection(keyring, &writes), s.keyringHistory)
	if err != nil || writes != 2 || a.record.DesktopMigration != nil {
		t.Fatal("did not migrate and retire after host re-registration", err, writes)
	}
	assertRecoveredItem(t, keyring, key, old)
}

func TestKeyringInventoryRequiresCanonicalActiveScopeReceipt(t *testing.T) {
	s := testServer(t)
	gen := strings.Repeat("f", 64)
	for _, tc := range []struct {
		fields      string
		wantErr     bool
		wantPresent bool
	}{
		{"", false, false}, {`,"active_scopes":null`, false, false}, {`,"active_scopes":[]`, false, true},
		{`,"active_scopes":["app:invalid"]`, true, false}, {`,"active_scopes":["default"],"active_scopes":[]`, true, false},
		{`,"ACTIVE_SCOPES":[]`, true, false},
	} {
		s.deviceReset.runGuestReset = func(context.Context, map[string]any) ([]byte, error) {
			return []byte(`{"version":1,"generation":"` + gen + `","batch":"","scopes":[]` + tc.fields + `}`), nil
		}
		got, err := s.keyringHistory(t.Context(), gen, "")
		if (err != nil) != tc.wantErr || (got.ActiveScopes != nil) != tc.wantPresent {
			t.Errorf("receipt %q: %+v %v", tc.fields, got, err)
		}
	}
}

func TestUpgradeInventoriesUnregisteredActiveCollection(t *testing.T) {
	for _, mode := range []string{"first-unlock", "new-archive", "old-in-flight", "previously-scanned"} {
		t.Run(mode, func(t *testing.T) {
			s := testServer(t)
			a, old, _ := legacyProfileAt(t, s.profile)
			s.account = a
			_, instance, _ := seedFakeLimaEnvironment(t, s.profile, "LEGACY")
			id := strings.Repeat("5", 24)
			scope := "account:" + id
			keyring := filepath.Join(instance, "home/work/.local/share/desktop-profiles", id, "home/.local/share/keyrings/login.keyring")
			for _, dir := range []string{filepath.Dir(keyring), filepath.Join(instance, "var/lib/dbus"), filepath.Join(instance, "home/browser")} {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(keyring, oldCollection(t, old), 0600); err != nil {
				t.Fatal(err)
			}
			roster := claudeAccountList{Accounts: []claudeAccount{{ID: id, DesktopInstanceID: id}}}
			if err := s.saveClaudeAccounts(roster); err != nil {
				t.Fatal(err)
			}
			if _, err := s.deleteClaudeAccount(t.Context(), id); err != nil {
				t.Fatal(err)
			}
			if err := a.unlock(legacyTestPassword); err != nil {
				t.Fatal(err)
			}
			gen := a.batchGenerationLocked()
			if mode == "old-in-flight" || mode == "previously-scanned" {
				r := *a.record
				m := *r.DesktopMigration
				if mode == "old-in-flight" {
					m.InventoryVersion = 1
				}
				m.InventoryPending, m.ActiveCleanGeneration = false, gen
				m.Pending, m.Settled = nil, []string{"default"}
				r.DesktopMigration = &m
				if err := a.saveRecord(&r); err != nil {
					t.Fatal(err)
				}
				var err error
				a, err = loadLocalAccount(s.profile)
				if err != nil {
					t.Fatal(err)
				}
				s.account = a
				if err := a.unlock(legacyTestPassword); err != nil {
					t.Fatal(err)
				}
				if mode == "old-in-flight" {
					stamp, err := s.archiveKeyringState(t.Context(), false)
					if err != nil || stamp.InventoryVersion != 0 || stamp.CleanKeyrings || !a.record.DesktopMigration.InventoryPending {
						t.Fatal("old cached proof survived restart", stamp, err)
					}
				}
			}
			s.deviceReset.runGuestReset = fixtureGuestResetRPC(t, instance)
			var writes int
			absent := fixtureCollection(filepath.Join(instance, "absent"), &writes)
			check := func() {
				t.Helper()
				if _, err := a.desktopKey(t.Context(), "default", absent, s.keyringHistory); err != nil {
					t.Fatal(err)
				}
				m := a.record.DesktopMigration
				if m == nil || !m.InventoryPending || m.ActiveCleanGeneration != "" || slices.Contains(m.Known, scope) {
					t.Fatal("lost inventory hold or authorized unknown account", m)
				}
				s.ready = true
				stamp, err := s.archiveKeyringState(t.Context(), true)
				if err != nil || stamp.InventoryVersion != 0 || stamp.CleanKeyrings {
					t.Fatal(stamp, err)
				}
			}
			check()
			if mode == "new-archive" {
				s.deviceReset.stopEnv = func() error { s.ready = false; return nil }
				s.deviceReset.startEnv = func(bool) error { return os.MkdirAll(instance, 0700) }
				if err := s.executeRebuildDeviceReset(guestprofile.Options{}, false); err != nil {
					t.Fatal(err)
				}
				archives := s.listDeviceResetArchives()
				if len(archives) != 1 || archives[0].InventoryVersion != 0 || archives[0].CleanKeyrings {
					t.Fatal(archives)
				}
				if _, err := a.desktopKey(t.Context(), "default", absent, emptyKeyringHistory); err != nil {
					t.Fatal(err)
				}
				if err := s.restoreDeviceArchive(archives[0].ID); err != nil {
					t.Fatal(err)
				}
				check()
			}
			if err := s.saveClaudeAccounts(roster); err != nil {
				t.Fatal(err)
			}
			key, err := a.desktopKey(t.Context(), scope, fixtureCollection(keyring, &writes), s.keyringHistory)
			if err != nil || writes != 1 || a.record.DesktopMigration != nil {
				t.Fatal("re-registration did not settle collection", err, writes)
			}
			assertRecoveredItem(t, keyring, key, old)
		})
	}
}

func TestPriorCleanArchiveCanBeRestoredOrDeleted(t *testing.T) {
	for _, action := range []string{"restore", "delete"} {
		t.Run(action, func(t *testing.T) {
			s := testServer(t)
			a, _, _ := legacyProfileAt(t, s.profile)
			s.account = a
			_, instance, _ := seedFakeLimaEnvironment(t, s.profile, "OLD")
			s.deviceReset.stopEnv = func() error { return nil }
			s.deviceReset.startEnv = func(bool) error { return os.MkdirAll(instance, 0700) }
			if err := s.executeRebuildDeviceReset(guestprofile.Options{}, false); err != nil {
				t.Fatal(err)
			}
			if err := a.unlock(legacyTestPassword); err != nil {
				t.Fatal(err)
			}
			m := s.listDeviceResetArchives()[0]
			// 6f43964c wrote a clean generation without inventory_version.
			oldTag := deriveAccountKey(a.key, "Cage device reset keyring generation v2")
			m.InventoryVersion, m.CleanKeyrings, m.KeyGeneration, m.LegacyScopes = 0, true, hex.EncodeToString(oldTag), nil
			if err := saveArchiveManifest(filepath.Join(s.deviceResetArchivesRoot(), m.ID), m); err != nil {
				t.Fatal(err)
			}
			archives := s.listDeviceResetArchives()
			if len(archives) != 1 || archives[0].State != "ready" || archives[0].cleanFor(m.KeyGeneration) {
				t.Fatal(archives)
			}
			if action == "delete" {
				if err := s.deleteDeviceArchive(t.Context(), m.ID); err != nil || len(s.listDeviceResetArchives()) != 0 {
					t.Fatal(err)
				}
				return
			}
			var writes int
			if _, err := a.desktopKey(t.Context(), "default", fixtureCollection(filepath.Join(instance, "absent"), &writes), emptyKeyringHistory); err != nil {
				t.Fatal(err)
			}
			if a.record.DesktopMigration == nil || a.record.DesktopMigration.InventoryPending {
				t.Fatal("old archive mishandled during retirement")
			}
			if err := s.restoreDeviceArchive(m.ID); err != nil {
				t.Fatal(err)
			}
			if m := a.record.DesktopMigration; m == nil || !m.InventoryPending || !slices.Contains(m.Pending, "default") {
				t.Fatal("old archive was not rearmed", m)
			}
		})
	}
}

func TestInvalidHostArchiveRetainsGrantAndDeliversActiveKey(t *testing.T) {
	for _, tc := range []string{"empty", "damaged"} {
		t.Run(tc, func(t *testing.T) {
			a, old, _ := legacyProfile(t)
			if err := a.unlock(legacyTestPassword); err != nil {
				t.Fatal(err)
			}
			archive := filepath.Join(filepath.Dir(a.path), "state/device-reset-archives", strings.Repeat("a", 16))
			if err := os.MkdirAll(archive, 0700); err != nil {
				t.Fatal(err)
			}
			if tc == "damaged" {
				if err := os.WriteFile(filepath.Join(archive, "manifest.json"), []byte("{"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			path := filepath.Join(t.TempDir(), "login.keyring")
			if err := os.WriteFile(path, oldCollection(t, old), 0600); err != nil {
				t.Fatal(err)
			}
			before := a.record.DesktopMigration.Retired
			writes := 0
			key, err := a.desktopKey(t.Context(), "default", fixtureCollection(path, &writes), emptyKeyringHistory)
			if err != nil || writes != 1 {
				t.Fatal(err, writes)
			}
			assertRecoveredItem(t, path, key, old)
			key2, err := a.desktopKey(t.Context(), "default", nil, emptyKeyringHistory)
			if err != nil || !bytes.Equal(key, key2) {
				t.Fatal("retry blocked", err)
			}
			loaded, err := loadLocalAccount(filepath.Dir(a.path))
			if err != nil {
				t.Fatal(err)
			}
			m := loaded.record.DesktopMigration
			if m == nil || len(m.Pending) != 0 || !bytes.Equal(before.Data, m.Retired.Data) || !slices.Contains(m.Settled, "default") {
				t.Fatal("invalid archive lost durable retired envelope or scope receipt")
			}
		})
	}
}
