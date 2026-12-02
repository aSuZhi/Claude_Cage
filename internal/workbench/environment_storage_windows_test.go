package workbench

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/cage"
	"github.com/Lee-xeo/Claude-Cage/internal/mounts"
	"golang.org/x/sys/windows"
)

func holdColdBackupDirectory(t *testing.T, path string, share uint32) func() {
	t.Helper()
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ, share, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	release := sync.OnceFunc(func() {
		if err := windows.CloseHandle(handle); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(release)
	return release
}

func TestColdStorageInterruptedDirectoryDeleteRetainsKey(t *testing.T) {
	testColdStorageArchive(t, "windows-directory-handle", func(t *testing.T, path string) func() {
		return holdColdBackupDirectory(t, path, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE)
	})
}

func TestStorageRecoveryRebuildKeepsInterruptedBackupDelete(t *testing.T) {
	s := storageRecoveryServer(t)
	loc, err := cage.GetStorageLocation(s.profile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(loc.Directory, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(loc.Directory, "sample"), []byte("retained data"), 0600); err != nil {
		t.Fatal(err)
	}
	loc, err = cage.MoveStorage(t.Context(), s.profile, filepath.Join(storageTempDir(t), "active"), loc, nil)
	if err != nil || len(loc.BackupCopies) != 1 {
		t.Fatal(loc, err)
	}
	b := loc.BackupCopies[0]
	body, _ := json.Marshal(map[string]string{"backup": b.Directory, "key": b.Key})
	const endpoint = "/api/environment/storage/delete-backups"
	release := holdColdBackupDirectory(t, b.Directory, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE)
	remove := func() Job {
		t.Helper()
		w := desktopRequestForTest(s, "POST", endpoint, body)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		return awaitJobIdle(t, &s.jobs)
	}
	if remove().Error == "" {
		t.Fatal("directory should be held open")
	}
	release()
	storageRecoveryJournal(t, s)
	err = cage.RecoverStorage(t.Context(), s.profile, nil)
	if !errors.Is(err, cage.ErrStorageRuntimeRecovery) {
		t.Fatal(err)
	}
	s.failStorageRecovery(err)
	s.deviceReset.stopEnv = func() error { return nil }
	s.deviceReset.startEnv = func(bool) error { return nil }
	w := desktopRequestForTest(s, "POST", "/api/environment/device-reset/execute", []byte(`{"mode":"rebuild","items":[]}`))
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if job := waitDeviceResetJob(t, s); job.Error != "" {
		t.Fatal(job.Error)
	}
	if s.storageRecoveryStatus().Required {
		t.Fatal("rebuild did not detach the broken journal")
	}
	loc, err = cage.GetStorageLocation(s.profile)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, copy := range loc.BackupCopies {
		if copy.Key == b.Key && copy.Directory == b.Directory && copy.Detached && copy.CanDelete {
			found = true
		}
	}
	if !found {
		t.Fatalf("detached delete not resumable by original key: %+v", loc.BackupCopies)
	}
	if job := remove(); job.Error != "" {
		t.Fatal(job.Error)
	}
	if _, err := os.Lstat(b.Directory); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("original cold root survived", err)
	}
	loc, err = cage.GetStorageLocation(s.profile)
	if err != nil {
		t.Fatal(err)
	}
	for _, copy := range loc.BackupCopies {
		if copy.Directory == b.Directory {
			t.Fatalf("completed cold copy reappeared: %+v", copy)
		}
	}
	if job := remove(); job.Error != "" {
		t.Fatal("lost reply retry", job.Error)
	}
}

func TestColdStorageSiblingSharingConflictRetainsRegistration(t *testing.T) {
	s := testServer(t)
	loc, err := cage.GetStorageLocation(s.profile)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(loc.Directory, 0700); err != nil {
		t.Fatal(err)
	}
	loc, err = cage.MoveStorage(t.Context(), s.profile, filepath.Join(storageTempDir(t), "active"), loc, nil)
	if err != nil || len(loc.BackupCopies) != 1 {
		t.Fatal(loc, err)
	}
	b := loc.BackupCopies[0]
	sibling := b.Directory + "-renamed"
	if err := os.Rename(b.Directory, sibling); err != nil {
		t.Fatal(err)
	}
	release := holdColdBackupDirectory(t, sibling, 0)
	if _, err := cage.StoragePrivatePaths(s.profile); !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		t.Fatal("project exclusion accepted an unreadable sibling", err)
	}
	if err := cage.UnregisterMissingStorageBackup(s.profile, b.Directory, b.Key); !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		t.Fatal("unregistration accepted an unreadable sibling", err)
	}
	release()
	loc, err = cage.GetStorageLocation(s.profile)
	if err != nil || len(loc.BackupCopies) != 1 || loc.BackupCopies[0].Key != b.Key ||
		loc.BackupCopies[0].CanUnregister || !strings.Contains(loc.BackupCopies[0].Diagnostic, filepath.Base(sibling)) {
		t.Fatal("lost the registration after an incomplete sibling scan", loc, err)
	}
}

// NTFS junctions are available to ordinary users. Exercise the same private
// directory through an unrelated DOS path in both sharing entry points.
func TestWindowsJunctionCannotExposePrivateDirectory(t *testing.T) {
	s := testServer(t)
	parent := t.TempDir()
	alias := filepath.Join(parent, "环境别名")
	cmd := exec.Command("cmd.exe", "/d", "/v:off", "/c", "mklink", "/J", alias, s.profile)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("create directory junction: %v, %s", err, out)
	}
	if err := os.Mkdir(filepath.Join(s.profile, "stored-data"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{alias, filepath.Join(alias, "stored-data")} {
		if _, err := validateWorkspace(dir, s.profile); err == nil {
			t.Fatal("private alias accepted as a workbench project", dir)
		}
		if _, denied := mounts.UnsafeProject(dir, mounts.Refs("", "", s.profile)); !denied {
			t.Fatal("private alias accepted as a CLI share", dir)
		}
		if w := request(s, "GET", "/api/projects/directories?path="+url.QueryEscape(dir), "", "", true); w.Code != 403 {
			t.Fatal("private alias browsable", w.Code)
		}
	}
	visible := filepath.Join(parent, "public")
	if err := os.Mkdir(visible, 0700); err != nil {
		t.Fatal(err)
	}
	w := request(s, "GET", "/api/projects/directories?path="+url.QueryEscape(parent), "", "", true)
	var listing struct{ Directories []struct{ Name string } }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &listing) != nil || len(listing.Directories) != 1 || listing.Directories[0].Name != "public" {
		t.Fatal("directory picker exposed the private alias or hid the safe sibling", w.Code, w.Body.String())
	}
}
