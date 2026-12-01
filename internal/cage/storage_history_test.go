package cage

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Lee-xeo/Claude-Cage/internal/durable"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
)

func TestStorageHistoryIncludesPendingAndDetachedOfflineCopies(t *testing.T) {
	profile, dir := newStorageFixture(t)
	first := filepath.Join(dir, "offline", "old")
	next := filepath.Join(dir, "disk", "new")
	writeStorageFixture(t, filepath.Join(next, "state", "keyring"), []byte("old"))
	id := strings.Repeat("c", 32)
	move := storageMove{Next: storageRecord{Directory: next, ID: id, Backups: []string{first}}}
	if err := writeStorageJSON(filepath.Join(profile, pendingFile), move); err != nil {
		t.Fatal(err)
	}
	check := func(want ...string) {
		t.Helper()
		err := WithStorageHistory(profile, func(copies []StorageBackup) error {
			got := make([]string, 0, len(copies))
			for _, b := range copies {
				if b.CleanGeneration != "" {
					t.Fatal("uncertified backup was marked clean", b)
				}
				got = append(got, b.Directory)
			}
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Fatal(got, want)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	check(first, next)
	if _, err := os.Stat(filepath.Join(profile, pendingFile)); err != nil {
		t.Fatal("history attempted recovery", err)
	}
	if err := ResetBrokenStorageForRebuild(profile); err != nil {
		t.Fatal(err)
	}
	check(first, next)
	if err := os.RemoveAll(next); err != nil {
		t.Fatal(err)
	}
	check(first, next) // the detached journal has no original volume identity
	if err := os.Mkdir(filepath.Dir(first), 0700); err != nil {
		t.Fatal(err)
	}
	check(first, next)
}

func TestLegacyMissingStorageBackupRequiresExplicitConfirmation(t *testing.T) {
	for _, previousID := range []bool{false, true} {
		profile, root := newStorageFixture(t)
		writeStorageFixture(t, filepath.Join(storageAnchor(profile), "disk"), []byte("keep"))
		loc, err := MoveStorage(t.Context(), profile, filepath.Join(root, "external"), storageExpectation(t, profile), nil)
		if err != nil {
			t.Fatal(err)
		}
		backup := loc.Backup
		r, err := readStorageRecord(profile)
		if err != nil {
			t.Fatal(err)
		}
		old := storageBackupIdentity{}
		if previousID {
			old.DirectoryID = r.BackupIdentities[backup].DirectoryID
		}
		r.CleanBackups = map[string]string{backup: strings.Repeat("a", 64)}
		r.BackupIdentities[backup] = old
		if err := writeStorageJSON(filepath.Join(profile, locationFile), r); err != nil {
			t.Fatal(err)
		}
		if err := UnregisterMissingStorageBackup(profile, backup); err == nil {
			t.Fatal("unregistered a present copy")
		}
		if err := WithStorageHistory(profile, func(copies []StorageBackup) error {
			if len(copies) != 1 || copies[0].CleanGeneration != "" {
				t.Fatal("legacy inventory certified a present backup", copies)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		assertStorageFile(t, filepath.Join(backup, "disk"), []byte("keep"))
		if err := os.RemoveAll(backup); err != nil {
			t.Fatal(err)
		}
		loc, err = GetStorageLocation(profile)
		if err != nil || loc.Backup != backup || !loc.BackupUnregister {
			t.Fatal(loc, err)
		}
		if err := WithStorageHistory(profile, func(copies []StorageBackup) error {
			if len(copies) != 1 || copies[0].Directory != backup {
				t.Fatal(copies)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := UnregisterMissingStorageBackup(profile, backup); err != nil {
			t.Fatal(err)
		}
		if err := DeleteStorageBackup(profile, backup); err != nil {
			t.Fatal("retry lost confirmation", err)
		}
		loc, err = GetStorageLocation(profile)
		if err != nil || loc.Backup != "" {
			t.Fatal(loc, err)
		}
	}
}

func TestAbsentBackupMustBeOnOriginalParentMount(t *testing.T) {
	_, volume := newStorageFixture(t)
	dir := filepath.Join(volume, "cold")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	identity, err := identifyStorageBackup(dir)
	if err != nil || !identity.complete() {
		t.Fatal(identity, err)
	}
	wrongMount := identity
	wrongMount.MountID += "-other"
	copy := StorageBackup{Directory: dir, identity: wrongMount}
	if err := copy.WithVerifiedRoot(func(*os.Root) error { t.Fatal("accepted mismatched backup mount"); return nil }); err == nil {
		t.Fatal("accepted clean proof from another volume")
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if !storageBackupAbsent(dir, identity) {
		t.Fatal("deletion on original volume unconfirmed")
	}
	for _, adjust := range []func(*storageBackupIdentity){
		func(i *storageBackupIdentity) { i.MountID += "-other" },
		func(i *storageBackupIdentity) { i.MountID += "-other"; i.ParentMountID = i.MountID },
		func(i *storageBackupIdentity) { i.ParentDirectoryID += "-other" },
	} {
		i := identity
		adjust(&i)
		if storageBackupAbsent(dir, i) {
			t.Fatalf("accepted different volume or parent: %+v", i)
		}
	}
}

func TestDeleteColdStorageRejectsReplacementAndRetriesDirectorySync(t *testing.T) {
	profile, root := newStorageFixture(t)
	writeStorageFixture(t, filepath.Join(storageAnchor(profile), "disk"), []byte("private backup"))
	location, err := MoveStorage(t.Context(), profile, filepath.Join(root, "external"), storageExpectation(t, profile), nil)
	if err != nil {
		t.Fatal(err)
	}
	backup := location.Backup
	moved := backup + "-aside"
	if err = os.Rename(backup, moved); err != nil {
		t.Fatal(err)
	}
	writeStorageFixture(t, filepath.Join(backup, "unrelated"), []byte("keep"))
	for _, target := range []string{location.Directory, moved, backup} {
		if err = DeleteStorageBackup(profile, target); err == nil {
			t.Fatal("deleted unintended directory", target)
		}
	}
	assertStorageFile(t, filepath.Join(backup, "unrelated"), []byte("keep"))
	assertStorageFile(t, filepath.Join(moved, "disk"), []byte("private backup"))
	if err = os.RemoveAll(backup); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(moved, backup); err != nil {
		t.Fatal(err)
	}
	syncDir := durable.SyncDir
	t.Cleanup(func() { durable.SyncDir = syncDir })
	durable.SyncDir = func(dir string) error {
		if dir == profile {
			return errors.New("injected directory sync failure")
		}
		return syncDir(dir)
	}
	if err = DeleteStorageBackup(profile, backup); err == nil {
		t.Fatal("failed sync acknowledged deletion")
	}
	location, err = GetStorageLocation(profile)
	if err != nil || location.Backup != backup {
		t.Fatal("unsynced deletion lost its record", location, err)
	}
	durable.SyncDir = syncDir
	if err = DeleteStorageBackup(profile, backup); err != nil {
		t.Fatal(err)
	}
	if err = DeleteStorageBackup(profile, backup); err != nil {
		t.Fatal("lost deletion reply", err)
	}
	location, err = GetStorageLocation(profile)
	if err != nil || location.Backup != "" {
		t.Fatal(location, err)
	}
	assertStorageFile(t, filepath.Join(location.Directory, "state", "disk"), []byte("private backup"))
}

func TestDirectStorageMoveWaitsForDesktopHistory(t *testing.T) {
	profile, root := newStorageFixture(t)
	dest := filepath.Join(root, "moved")
	loc := storageExpectation(t, profile)
	begun := make(chan struct{})
	done := make(chan error, 1)
	err := host.WithPrivateLock(filepath.Join(profile, "account.json.desktop-history.lock"), func() error {
		go func() { close(begun); _, err := MoveStorage(t.Context(), profile, dest, loc, nil); done <- err }()
		<-begun
		select {
		case err := <-done:
			t.Fatalf("cold copy crossed the desktop history lock: %v", err)
		case <-time.After(100 * time.Millisecond):
		}
		if _, err := os.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("copy created its destination while history was locked", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("move did not resume")
	}
}

func TestCancelledCopyOnOfflineDiskRemainsInStorageHistory(t *testing.T) {
	profile, root := newStorageFixture(t)
	target := filepath.Join(root, "offline-volume", "copy")
	id := strings.Repeat("a", 32)
	if err := writeStorageJSON(filepath.Join(profile, pendingFile), storageMove{Next: storageRecord{Directory: target, ID: id}}); err != nil {
		t.Fatal(err)
	}
	if err := RecoverStorage(t.Context(), profile, nil); err != nil {
		t.Fatal(err)
	}
	if err := WithStorageHistory(profile, func(copies []StorageBackup) error {
		if len(copies) != 1 || copies[0].Directory != target || copies[0].CleanGeneration != "" {
			t.Fatal("offline rolled-back copy forgotten", copies)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
