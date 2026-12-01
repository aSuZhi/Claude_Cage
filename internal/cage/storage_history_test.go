package cage

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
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
	move := storageMove{PreviousCustom: true, Next: storageRecord{Directory: next, ID: id, Backups: []string{first}},
		Transition: StorageTransition{ID: id, Destination: filepath.Join(next, "state"), Source: filepath.Join(first, "state"), Backup: filepath.Join(first, "state")}}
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
	for _, path := range []string{next, first} {
		if err := UnregisterMissingStorageBackup(profile, path); err != nil {
			t.Fatal(err)
		}
	}
	check()
	// A new journal registering the same path cannot inherit an earlier receipt.
	newArchive := filepath.Join(profile, "storage-recovery-archive-new")
	writeStorageFixture(t, filepath.Join(newArchive, locationFile), []byte(`{}`))
	if err := writeStorageJSON(filepath.Join(newArchive, locationFile), storageRecord{Directory: next, ID: strings.Repeat("d", 32)}); err != nil {
		t.Fatal(err)
	}
	check(next)
}

func TestLegacyDetachedReceiptsStillApplyOnlyToOriginalJournal(t *testing.T) {
	profile, root := newStorageFixture(t)
	path := filepath.Join(root, "absent")
	id := strings.Repeat("c", 32)
	for _, name := range []string{"storage-recovery-archive-old", "storage-recovery-archive-new"} {
		dir := filepath.Join(profile, name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := writeStorageJSON(filepath.Join(dir, locationFile), storageRecord{ID: id, Directory: path}); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeStorageJSON(filepath.Join(profile, settledStorageFile), map[string]map[string]string{
		"storage-recovery-archive-old/" + id: {path: "unregister"},
	}); err != nil {
		t.Fatal(err)
	}
	copies := storageExpectation(t, profile).BackupCopies
	if len(copies) != 1 || !copies[0].CanUnregister {
		t.Fatal("old receipt affected another registration", copies)
	}
	if err := UnregisterMissingStorageBackup(profile, path, copies[0].Key); err != nil {
		t.Fatal(err)
	}
	if rows := storageExpectation(t, profile).BackupCopies; len(rows) != 0 {
		t.Fatal("upgrading the ledger lost a prior decision", rows)
	}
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
		if err := DeleteStorageBackup(profile, backup); err == nil {
			t.Fatal("ordinary deletion acknowledged a missing legacy backup")
		}
		if err := UnregisterMissingStorageBackup(profile, backup); err != nil {
			t.Fatal(err)
		}
		if err := UnregisterMissingStorageBackup(profile, backup); err != nil {
			t.Fatal("retry lost confirmation", err)
		}
		if err := DeleteStorageBackup(profile, backup); err == nil {
			t.Fatal("manual unregister was used as a physical deletion receipt")
		}
		loc, err = GetStorageLocation(profile)
		if err != nil || loc.Backup != "" {
			t.Fatal(loc, err)
		}
	}
}

func TestCorruptDetachedJournalKeepsActiveLocationAvailable(t *testing.T) {
	profile, root := newStorageFixture(t)
	writeStorageFixture(t, filepath.Join(profile, pendingFile), []byte("{"))
	if err := ResetBrokenStorageForRebuild(profile); err != nil {
		t.Fatal(err)
	}
	view, err := GetStorageLocation(profile)
	if err != nil || view.Directory != storageAnchor(profile) || view.BackupError == "" {
		t.Fatal(view, err)
	}
	if err := WithStorageHistory(profile, func([]StorageBackup) error { t.Fatal("corrupt backup inventory certified"); return nil }); err == nil {
		t.Fatal("forgot corrupt detached journal")
	}
	path := filepath.Join(root, "unrelated")
	if err := DeleteStorageBackup(profile, path); err == nil {
		t.Fatal("deleted through unknown inventory")
	}
	if err := ValidateStorageTarget(profile, path); err == nil {
		t.Fatal("permitted move into unknown inventory")
	}
	if _, err := StoragePrivatePaths(profile); err == nil {
		t.Fatal("unknown inventory exposed to project sharing")
	}
}

func TestSameColdCopyAcrossActiveAndDetachedJournals(t *testing.T) {
	profile, root := newStorageFixture(t)
	writeStorageFixture(t, filepath.Join(storageAnchor(profile), "disk"), []byte("backup"))
	loc, err := MoveStorage(t.Context(), profile, filepath.Join(root, "active"), storageExpectation(t, profile), nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := readStorageRecord(profile)
	if err != nil {
		t.Fatal(err)
	}
	identity := r.BackupIdentities[loc.Backup]
	other := filepath.Join(root, "independent")
	archive := filepath.Join(profile, "storage-recovery-archive-abcdef")
	if err := os.Mkdir(archive, 0700); err != nil {
		t.Fatal(err)
	}
	r.Directory, r.ID = other, strings.Repeat("b", 32)
	bad := identity
	bad.ParentDirectoryID = "wrong-parent"
	r.BackupIdentities[loc.Backup] = bad
	save := func() {
		t.Helper()
		if err := writeStorageJSON(filepath.Join(archive, locationFile), r); err != nil {
			t.Fatal(err)
		}
	}
	save()
	if err := DeleteStorageBackup(profile, loc.Backup); err == nil {
		t.Fatal("ignored conflicting detached parent")
	}
	assertStorageFile(t, filepath.Join(loc.Backup, "disk"), []byte("backup"))
	r.BackupIdentities[loc.Backup] = identity
	save()
	if err := DeleteStorageBackup(profile, loc.Backup); err != nil {
		t.Fatal(err)
	}
	if err := DeleteStorageBackup(profile, loc.Backup); err != nil {
		t.Fatal("lost deletion response", err)
	}
	current, err := GetStorageLocation(profile)
	if err != nil || len(current.BackupCopies) != 1 || current.BackupCopies[0].Directory != other {
		t.Fatal(current, err)
	}
	r, err = readStorageRecord(profile)
	if err != nil || len(r.Backups) != 0 {
		t.Fatal("live index not updated", r, err)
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
	remounted := identity
	remounted.MountID, remounted.ParentMountID = "previous", "previous"
	b := StorageBackup{Directory: dir, identity: remounted}
	if err := b.WithVerifiedRoot(func(*os.Root) error { return nil }); err != nil {
		t.Fatal("persistent backup identity failed after same-topology remount", err)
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
	if !missingOnStorageParent(dir, &remounted) {
		t.Fatal("same parent and topology rejected after remount")
	}
	legacy := storageBackupIdentity{DirectoryID: identity.DirectoryID}
	if !missingOnStorageParent(dir, &legacy) {
		t.Fatal("legacy backup removal on its original volume was not confirmed")
	}
	volumeID, fileID, _ := strings.Cut(identity.DirectoryID, ":")
	otherVolume := "0"
	if otherVolume == volumeID {
		otherVolume = "1"
	}
	for _, id := range []string{otherVolume + ":" + fileID, volumeID, volumeID + ":invalid"} {
		legacy.DirectoryID = id
		if missingOnStorageParent(dir, &legacy) {
			t.Fatal("empty parent confirmed absence with a foreign or malformed directory ID", id)
		}
	}
	for _, adjust := range []func(*storageBackupIdentity){
		func(i *storageBackupIdentity) { i.MountID += "-other" },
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
	if err = UnregisterMissingStorageBackup(profile, backup); err == nil || !strings.Contains(err.Error(), "改名") {
		t.Fatal("sibling rename mistaken for manual removal", err)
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
	if err = UnregisterMissingStorageBackup(profile, backup); err == nil {
		t.Fatal("changed an interrupted deletion into a manual unregister")
	}
	if err = DeleteStorageBackup(profile, backup); err != nil {
		t.Fatal("failed to durably finish the recorded removal", err)
	}
	location, err = GetStorageLocation(profile)
	if err != nil || location.Backup != "" {
		t.Fatal(location, err)
	}
	assertStorageFile(t, filepath.Join(location.Directory, "state", "disk"), []byte("private backup"))
}

func TestStorageBackupKeysSurviveMovesAndSeparateReusedPaths(t *testing.T) {
	profile, root := newStorageFixture(t)
	x, y, z := filepath.Join(root, "x"), filepath.Join(root, "y"), filepath.Join(root, "z")
	move := func(path string) StorageLocation {
		t.Helper()
		loc, err := MoveStorage(t.Context(), profile, path, storageExpectation(t, profile), nil)
		if err != nil {
			t.Fatal(err)
		}
		return loc
	}
	keyAt := func(loc StorageLocation, path string) string {
		t.Helper()
		for _, b := range loc.BackupCopies {
			if b.Directory == path && len(b.Key) == 64 {
				return b.Key
			}
		}
		t.Fatal("missing registration", path, loc)
		return ""
	}
	writeStorageFixture(t, filepath.Join(storageAnchor(profile), "payload"), []byte("old"))
	move(x)
	k1 := keyAt(move(y), x)
	if got := keyAt(move(z), x); got != k1 {
		t.Fatal("carrying an existing registration changed its key", got, k1)
	}
	if err := DeleteStorageBackup(profile, x, k1); err != nil {
		t.Fatal(err)
	}
	move(x)
	writeStorageFixture(t, filepath.Join(x, "state", "new-only"), []byte("new"))
	k2 := keyAt(move(filepath.Join(root, "active")), x)
	if k1 == k2 {
		t.Fatal("reused immutable key")
	}
	if err := DeleteStorageBackup(profile, x, k1); err != nil {
		t.Fatal("lost successful deletion receipt", err)
	}
	for _, err := range []error{UnregisterMissingStorageBackup(profile, x, k1), DeleteStorageBackup(profile, y, k1),
		DeleteStorageBackup(profile, x, ""), DeleteStorageBackup(profile, x), DeleteStorageBackup(profile, x, strings.Repeat("0", 64))} {
		if err == nil {
			t.Fatal("accepted ambiguous or conflicting request")
		}
	}
	assertStorageFile(t, filepath.Join(x, "state", "new-only"), []byte("new"))
	if got := keyAt(storageExpectation(t, profile), x); got != k2 {
		t.Fatal("replay changed the registration", got)
	}
}

func TestWindowsColdBackupContinuesAfterFinalSharingViolation(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows directory sharing modes")
	}
	profile, root := newStorageFixture(t)
	backup := filepath.Join(root, "external")
	writeStorageFixture(t, filepath.Join(storageAnchor(profile), "data"), []byte("cold"))
	loc, err := MoveStorage(t.Context(), profile, backup, storageExpectation(t, profile), nil)
	if err != nil {
		t.Fatal(err)
	}
	local := loc.BackupCopies[0]
	loc, err = MoveStorage(t.Context(), profile, filepath.Join(root, "active"), loc, nil)
	if err != nil || loc.Backup != backup {
		t.Fatal(loc, err)
	}
	key := loc.BackupCopies[0].Key
	lock, err := os.Open(backup) // FILE_SHARE_READ|FILE_SHARE_WRITE, no FILE_SHARE_DELETE
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := DeleteStorageBackup(profile, backup, key); err == nil {
		t.Fatal("returned success while another handle blocks removal")
	}
	if _, err := os.Lstat(filepath.Join(backup, storageMarker)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("did not reach final directory removal", err)
	}
	if err := ResetBrokenStorageForRebuild(profile); err == nil || !strings.Contains(err.Error(), backup) {
		t.Fatal("reset detached an incomplete deletion from its original key", err)
	}
	if err := WithStorageHistory(profile, func(backups []StorageBackup) error {
		for _, b := range backups {
			if b.Key == key && b.receipt.Action == "deleting" && b.receipt.Identity.complete() && b.CleanGeneration == "" {
				return nil
			}
		}
		t.Fatal("partial deletion missing from inventory", backups)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	extra := filepath.Join(backup, "unexpected")
	writeStorageFixture(t, extra, []byte("keep"))
	if err := DeleteStorageBackup(profile, backup, key); err == nil {
		t.Fatal("resumed into a directory with unexpected content")
	}
	assertStorageFile(t, extra, []byte("keep"))
	if err := os.Remove(extra); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backup, storageMarker), []byte(strings.Repeat("0", 32)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := DeleteStorageBackup(profile, backup, key); err == nil {
		t.Fatal("accepted a replaced marker")
	}
	if err := os.Remove(filepath.Join(backup, storageMarker)); err != nil {
		t.Fatal(err)
	}
	loc = storageExpectation(t, profile)
	if b := loc.BackupCopies[0]; b.Key != key || !b.CanDelete || b.State != "present" || b.CanUnregister {
		t.Fatal("unable to resume by key", b)
	}
	if err := DeleteStorageBackup(profile, backup, key); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(backup); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("remaining directory not removed", err)
	}
	if err := DeleteStorageBackup(profile, backup, key); err != nil {
		t.Fatal("lost completed receipt", err)
	}
	// Local state can initially contain arbitrary top-level files. Once
	// deletion begins, only the initially approved entries may remain.
	hold, err := os.Open(local.Directory)
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Close()
	if err := DeleteStorageBackup(profile, local.Directory, local.Key); err == nil {
		t.Fatal("expected interrupted local removal")
	}
	if err := hold.Close(); err != nil {
		t.Fatal(err)
	}
	extra = filepath.Join(local.Directory, "new-after-deletion")
	writeStorageFixture(t, extra, []byte("keep"))
	if err := DeleteStorageBackup(profile, local.Directory, local.Key); err == nil {
		t.Fatal("unexpected local file removed on retry")
	}
	assertStorageFile(t, extra, []byte("keep"))
	if err := os.Remove(extra); err != nil {
		t.Fatal(err)
	}
	if err := DeleteStorageBackup(profile, local.Directory, local.Key); err != nil {
		t.Fatal(err)
	}

	// A pre-existing detached journal keeps its namespace through a reset.
	detached := filepath.Join(root, "detached")
	id := strings.Repeat("b", 32)
	writeStorageFixture(t, filepath.Join(detached, storageMarker), []byte(id))
	identity, err := identifyStorageBackup(detached)
	if err != nil {
		t.Fatal(err)
	}
	identity.Marker = id
	archive := filepath.Join(profile, "storage-recovery-archive-"+id)
	if err = os.Mkdir(archive, 0700); err != nil {
		t.Fatal(err)
	}
	if err = writeStorageJSON(filepath.Join(archive, locationFile), storageRecord{ID: id, Directory: detached, DirectoryIdentity: &identity}); err != nil {
		t.Fatal(err)
	}
	detachedKey := storageExpectation(t, profile).BackupCopies[0].Key
	hold, err = os.Open(detached)
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Close()
	if err = DeleteStorageBackup(profile, detached, detachedKey); err == nil {
		t.Fatal("expected interrupted detached removal")
	}
	if err = ResetBrokenStorageForRebuild(profile); err != nil {
		t.Fatal("unrelated detached deletion blocked reset", err)
	}
	if err = hold.Close(); err != nil {
		t.Fatal(err)
	}
	if err = DeleteStorageBackup(profile, detached, detachedKey); err != nil {
		t.Fatal("reset lost the immutable detached receipt", err)
	}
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
