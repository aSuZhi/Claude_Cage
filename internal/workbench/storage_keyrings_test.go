package workbench

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/cage"
	"github.com/Lee-xeo/Claude-Cage/internal/guestprofile"
)

func TestColdStorageArchiveRetainsOriginalKeyUntilDeletion(t *testing.T) {
	for _, mode := range []string{"native", "manual", "unmounted", "renamed", "legacy-offline", "remount-delete", "remount-unregister"} {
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
	if mode == "unmounted" || mode == "legacy-offline" || strings.HasPrefix(mode, "remount-") {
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
	if mode == "legacy-offline" || strings.HasPrefix(mode, "remount-") {
		// Use the persistent record an older writer or previous mount session
		// left. The actual files, durable IDs and mount topology stay intact.
		index := filepath.Join(s.profile, "environment-storage.json")
		raw, err := os.ReadFile(index)
		var record map[string]json.RawMessage
		var identities map[string]map[string]string
		if err != nil || json.Unmarshal(raw, &record) != nil || json.Unmarshal(record["backup_identities"], &identities) != nil {
			t.Fatal("read backup identities", err)
		}
		id := identities[moved.Backup]
		if mode == "legacy-offline" {
			identities[moved.Backup] = map[string]string{"directory_id": id["directory_id"]}
		} else {
			id["mount_id"], id["parent_mount_id"] = "previous-mount", "previous-mount"
		}
		record["backup_identities"], _ = json.Marshal(identities)
		raw, _ = json.Marshal(record)
		if err := os.WriteFile(index, raw, 0600); err != nil {
			t.Fatal(err)
		}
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
	clearBackup := func(missingOnly, success bool) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"backup": moved.Backup, "missing_only": missingOnly})
		r := desktopRequestForTest(s, "POST", endpoint, b)
		if r.Code != http.StatusOK {
			t.Fatal(r.Code, r.Body.String())
		}
		if job := awaitJobIdle(t, &s.jobs); (job.Error == "") != success {
			t.Fatalf("backup cleanup missingOnly=%v: %s", missingOnly, job.Error)
		}
	}
	if mode == "renamed" {
		if err := os.Rename(moved.Backup, moved.Backup+"-renamed"); err != nil {
			t.Fatal(err)
		}
		if loc, err := cage.GetStorageLocation(s.profile); err != nil || loc.Backup != moved.Backup {
			t.Fatal("renamed sibling vanished from storage", loc, err)
		}
		clearBackup(true, false)
		clearBackup(false, false)
		if _, err = a.desktopKey(t.Context(), "default", fixtureCollection(keyring, &writes), emptyKeyringHistory); err != nil || a.record.DesktopMigration == nil {
			t.Fatal("cold sibling blocked active collection or lost retired envelope", err)
		}
		if err := os.Rename(moved.Backup+"-renamed", moved.Backup); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(coldKeyring)
		if err != nil {
			t.Fatal(err)
		}
		collection, err := parseLoginKeyring(data)
		if err != nil {
			t.Fatal(err)
		}
		password, err := openAccountData(a.key, retiredDomain, a.record.DesktopMigration.Retired)
		if err != nil {
			t.Fatal(err)
		}
		plain, opened := collection.decrypt(password)
		if !opened || !bytes.Contains(plain, []byte("offline-item")) {
			t.Fatal("original GNOME item no longer readable")
		}
	}
	if mode == "native" || mode == "renamed" || mode == "remount-delete" {
		clearBackup(false, true)
	} else {
		if mode == "unmounted" || mode == "legacy-offline" {
			if err := os.Rename(volume, volume+"-offline"); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(volume, 0700); err != nil {
				t.Fatal(err)
			}
			loc, err := cage.GetStorageLocation(s.profile)
			if err != nil || loc.Backup != moved.Backup || mode == "unmounted" && loc.BackupUnregister {
				t.Fatal("stable empty mount point hid original backup", loc, err)
			}
			clearBackup(false, false)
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
		if a.record.DesktopMigration == nil {
			t.Fatal("unconfirmed absence retired the envelope")
		}
		clearBackup(true, true)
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
	if err := os.Rename(external, external+"-renamed"); err != nil {
		t.Fatal(err)
	}
	if clean, _ := hostArchivesClean(profile, gen); clean {
		t.Fatal("inaccessible certified backup disappeared from inventory")
	}
	if err := os.Rename(external+"-renamed", external); err != nil {
		t.Fatal(err)
	}
	check(true)
	marker := filepath.Join(external, ".cage-storage-id")
	raw, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, []byte(strings.Repeat("0", 32)), 0600); err != nil {
		t.Fatal(err)
	}
	if clean, _ := hostArchivesClean(profile, gen); clean {
		t.Fatal("altered external identity marker certified the backup")
	}
	if err := os.WriteFile(marker, raw, 0600); err != nil {
		t.Fatal(err)
	}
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

func TestInterruptedMigrationSettlesDetachedCopiesThroughNativeWindow(t *testing.T) {
	const testName = "TestInterruptedMigrationSettlesDetachedCopiesThroughNativeWindow"
	// Terminate the real copy process after all file bytes are present but
	// before the anchor or the new storage record is published.
	if profile := os.Getenv("CAGE_TEST_DETACH_PROFILE"); profile != "" {
		loc, err := cage.GetStorageLocation(profile)
		if err != nil {
			t.Fatal(err)
		}
		_, err = cage.MoveStorage(t.Context(), profile, os.Getenv("CAGE_TEST_DETACH_TARGET"), loc, func(copied, total int64) {
			if total > 0 && copied == total {
				os.Exit(74)
			}
		})
		t.Fatal("expected simulated interruption", err)
	}
	s := testServer(t)
	a, old, _ := legacyProfileAt(t, s.profile)
	s.account = a
	loc, err := cage.GetStorageLocation(s.profile)
	if err != nil {
		t.Fatal(err)
	}
	sample := oldCollection(t, old)
	if err = os.MkdirAll(loc.Directory, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(loc.Directory, "login.keyring"), sample, 0600); err != nil {
		t.Fatal(err)
	}
	first, second := filepath.Join(t.TempDir(), "original"), filepath.Join(t.TempDir(), "partial")
	loc, err = cage.MoveStorage(t.Context(), s.profile, first, loc, nil)
	if err != nil {
		t.Fatal(err)
	}
	current, err := cage.GetStorageLocation(s.profile)
	if err != nil || !reflect.DeepEqual(loc, current) {
		t.Fatal("move returned pending journal state", loc, current, err)
	}
	if err = cage.DeleteStorageBackup(s.profile, loc.Backup); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run", "^"+testName+"$")
	cmd.Env = append(os.Environ(), "CAGE_TEST_DETACH_PROFILE="+s.profile, "CAGE_TEST_DETACH_TARGET="+second)
	output, err := cmd.CombinedOutput()
	if e, ok := err.(*exec.ExitError); !ok || e.ExitCode() != 74 {
		t.Fatalf("copy interruption: %v %s", err, output)
	}
	if err = cage.ResetBrokenStorageForRebuild(s.profile); err != nil {
		t.Fatal(err)
	}
	if err = a.unlock(legacyTestPassword); err != nil {
		t.Fatal(err)
	}
	writes := 0
	if _, err = a.desktopKey(t.Context(), "default", fixtureCollection(filepath.Join(s.profile, "state", "login.keyring"), &writes), emptyKeyringHistory); err != nil || a.record.DesktopMigration == nil {
		t.Fatal("lost key for detached copy", err)
	}
	const api = "/api/environment/storage"
	query := func() []cage.StorageBackupView {
		t.Helper()
		reply := request(s, "GET", api, s.origin, "", true)
		var loc cage.StorageLocation
		if reply.Code != 200 || json.Unmarshal(reply.Body.Bytes(), &loc) != nil {
			t.Fatal(reply.Code, reply.Body.String())
		}
		return loc.BackupCopies
	}
	copies := query()
	if len(copies) != 2 {
		t.Fatal("expected two detached paths", copies)
	}
	for _, b := range copies {
		if !b.Detached || !b.CanDelete || b.State != "present" {
			t.Fatal("detached destination not actionable", b)
		}
		raw, e := os.ReadFile(filepath.Join(b.Directory, "state", "login.keyring"))
		if e != nil || !bytes.Equal(raw, sample) {
			t.Fatal("detached ciphertext changed", e)
		}
	}
	settle := func(path string, missing bool) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"backup": path, "missing_only": missing})
		if ordinary := request(s, "POST", api+"/delete-backups", s.origin, string(body), true); ordinary.Code != http.StatusForbidden {
			t.Fatal(ordinary.Code)
		}
		reply := desktopRequestForTest(s, "POST", api+"/delete-backups", body)
		if reply.Code != 200 {
			t.Fatal(reply.Code, reply.Body.String())
		}
		if j := awaitJobIdle(t, &s.jobs); j.Error != "" {
			t.Fatal(j.Error)
		}
	}
	settle(first, false)
	left := query()
	if len(left) != 1 || left[0].Directory != second || a.record.DesktopMigration == nil {
		t.Fatal("unrelated detached copy forgotten", left)
	}
	if err = os.RemoveAll(second); err != nil {
		t.Fatal(err)
	}
	left = query()
	if len(left) != 1 || !left[0].CanUnregister {
		t.Fatal("missing detached copy hidden", left)
	}
	settle(second, true)
	settle(second, true) // lost native response
	if len(query()) != 0 || a.record.DesktopMigration != nil {
		t.Fatal("detached settlements did not retire the key")
	}
	if err = cage.DeleteStorageBackup(s.profile, second); err == nil {
		t.Fatal("manual receipt authorized physical deletion")
	}
}
