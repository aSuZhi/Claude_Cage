package workbench

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/cage"
	"github.com/Lee-xeo/Claude-Cage/internal/guestprofile"
)

func TestColdStorageArchiveRetainsOriginalKeyUntilDeletion(t *testing.T) {
	for _, mode := range []string{"native", "manual", "unmounted"} {
		t.Run(mode, func(t *testing.T) { testColdStorageArchive(t, mode) })
	}
}

func testColdStorageArchive(t *testing.T, mode string) {
	s := testServer(t)
	a, old, _ := legacyProfileAt(t, s.profile)
	s.account = a
	_, instance, _ := seedFakeLimaEnvironment(t, s.profile, "COLD-ENV")
	oldData := oldCollection(t, old)
	keyring := filepath.Join(instance, "login.keyring")
	if err := os.WriteFile(keyring, oldData, 0600); err != nil {
		t.Fatal(err)
	}
	s.deviceReset.stopEnv = func() error { s.ready = false; return nil }
	s.deviceReset.startEnv = func(bool) error { return os.MkdirAll(instance, 0700) }
	if err := s.executeRebuildDeviceReset(guestprofile.Options{}, false); err != nil {
		t.Fatal(err)
	}
	archive := s.listDeviceResetArchives()[0].ID
	source, err := cage.GetStorageLocation(s.profile)
	if err != nil {
		t.Fatal(err)
	}
	volume := filepath.Join(t.TempDir(), "mounted")
	if err := os.Mkdir(volume, 0700); err != nil {
		t.Fatal(err)
	}
	moved, err := cage.MoveStorage(t.Context(), s.profile, filepath.Join(volume, "moved"), source, nil)
	if err != nil {
		t.Fatal(err)
	}
	backupState := moved.Backup
	if mode == "unmounted" {
		localBackup := moved.Backup
		moved, err = cage.MoveStorage(t.Context(), s.profile, filepath.Join(t.TempDir(), "active"), moved, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err = cage.DeleteStorageBackup(s.profile, localBackup); err != nil {
			t.Fatal(err)
		}
		backupState = filepath.Join(moved.Backup, "state")
	}
	if err = a.unlock(legacyTestPassword); err != nil {
		t.Fatal(err)
	}
	writes := 0
	if _, err = a.desktopKey(t.Context(), "default", fixtureCollection(keyring, &writes), emptyKeyringHistory); err != nil {
		t.Fatal(err)
	}
	if err = s.restoreDeviceArchive(archive); err != nil {
		t.Fatal(err)
	}
	key, err := a.desktopKey(t.Context(), "default", fixtureCollection(keyring, &writes), emptyKeyringHistory)
	if err != nil {
		t.Fatal(err)
	}
	assertRecoveredItem(t, keyring, key, old)
	if m := a.record.DesktopMigration; m == nil || m.ActiveCleanGeneration != a.batchGenerationLocked() {
		t.Fatal("retired envelope forgotten with an unverified cold backup")
	}
	coldKeyring := filepath.Join(backupState, "device-reset-archives", archive, "lima-instance", "login.keyring")
	data, err := os.ReadFile(coldKeyring)
	if err != nil || !bytes.Equal(data, oldData) {
		t.Fatal("historical ciphertext changed", err)
	}
	body, _ := json.Marshal(map[string]string{"backup": moved.Backup})
	const endpoint = "/api/environment/storage/delete-backups"
	if r := request(s, "POST", endpoint, s.origin, string(body), true); r.Code != http.StatusForbidden {
		t.Fatal("ordinary session could delete cold backup", r.Code)
	}
	if mode == "native" {
		r := desktopRequestForTest(s, "POST", endpoint, body)
		if r.Code != http.StatusOK {
			t.Fatal(r.Code, r.Body.String())
		}
		if job := awaitJobIdle(t, &s.jobs); job.Error != "" {
			t.Fatal(job.Error)
		}
	} else {
		if mode == "unmounted" {
			if err := os.Rename(volume, volume+"-offline"); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(volume, 0700); err != nil {
				t.Fatal(err)
			}
			loc, err := cage.GetStorageLocation(s.profile)
			if err != nil || loc.Backup != moved.Backup || loc.BackupUnregister {
				t.Fatal("stable empty mount point hid original backup", loc, err)
			}
			if _, err := a.desktopKey(t.Context(), "default", fixtureCollection(keyring, &writes), emptyKeyringHistory); err != nil {
				t.Fatal(err)
			}
			if a.record.DesktopMigration == nil {
				t.Fatal("retired key discarded while volume offline")
			}
			if err := os.Remove(volume); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(volume+"-offline", volume); err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(coldKeyring); err != nil || !bytes.Equal(data, oldData) {
				t.Fatal("lost cold collection", err)
			}
		}
		if err = os.RemoveAll(moved.Backup); err != nil {
			t.Fatal(err)
		}
		if _, err = a.desktopKey(t.Context(), "default", fixtureCollection(keyring, &writes), emptyKeyringHistory); err != nil {
			t.Fatal(err)
		}
	}
	loc, err := cage.GetStorageLocation(s.profile)
	if err != nil || loc.Backup != "" || a.record.DesktopMigration != nil {
		t.Fatal("durable deletion did not settle the envelope", err, loc)
	}
	assertRecoveredItem(t, keyring, key, old)
}

func TestColdStorageCertificateChecksBothCatalogLayouts(t *testing.T) {
	profile := t.TempDir()
	dest := filepath.Join(t.TempDir(), "external")
	if err := os.MkdirAll(filepath.Join(profile, "state"), 0700); err != nil {
		t.Fatal(err)
	}
	gen := strings.Repeat("e", 64)
	move := func(to string) cage.StorageLocation {
		loc, err := cage.GetStorageLocation(profile)
		if err != nil {
			t.Fatal(err)
		}
		var next cage.StorageLocation
		s := Server{profile: profile}
		err = s.withArchiveHistory(func() error {
			var moveErr error
			next, moveErr = cage.MoveStorageUnderHistoryLock(t.Context(), profile, to, loc, nil, gen, nil)
			return moveErr
		})
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	local := move(dest).Backup
	external := move(filepath.Join(t.TempDir(), "next")).Backup
	check := func(want bool) {
		t.Helper()
		clean, err := hostArchivesClean(profile, gen)
		if err != nil || clean != want {
			t.Fatal(clean, err, want)
		}
	}
	check(true)
	for _, root := range []string{local, filepath.Join(external, "state")} {
		id := strings.Repeat("f", 16)
		dir := filepath.Join(root, "device-reset-archives", id)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := saveArchiveManifest(dir, deviceResetArchive{ID: id, State: "ready", RuntimeKind: "qemu"}); err != nil {
			t.Fatal(err)
		}
		check(false)
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		check(true)
	}
}
