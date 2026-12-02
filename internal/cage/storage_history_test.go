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
	"github.com/Lee-xeo/Claude-Cage/internal/testutil"
)

func TestStorageRecoveryArchivePinsIdentityAndName(t *testing.T) {
	for _, mutation := range []string{"none", "directory", "link"} {
		t.Run(mutation, func(t *testing.T) {
			profile, _ := newStorageFixture(t)
			const name = "storage-recovery-archive-original"
			writeStorageFixture(t, filepath.Join(profile, name, "payload"), []byte("original"))
			writeStorageFixture(t, filepath.Join(profile, "replacement", "payload"), []byte("replacement"))
			root, err := os.OpenRoot(profile)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			read := false
			err = readStorageRecoveryArchive(root, name, func(archive *os.Root, archiveName string) error {
				read = true
				if archiveName != name {
					t.Fatal("archive name changed", archiveName)
				}
				if mutation != "none" {
					if err := root.Rename(name, "original-moved"); err != nil {
						t.Fatal(err)
					}
					if mutation == "directory" {
						if err := root.Rename("replacement", name); err != nil {
							t.Fatal(err)
						}
					} else {
						testutil.LinkDirectory(t, filepath.Join(profile, "original-moved"), filepath.Join(profile, name))
					}
				}
				contents, err := archive.ReadFile("payload")
				if err != nil || string(contents) != "original" {
					t.Fatalf("read escaped the pinned directory: %q %v", contents, err)
				}
				return nil
			})
			if !read {
				t.Fatal("stable archive was not opened")
			}
			if mutation == "none" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "存储恢复归档目录已变化") {
				t.Fatalf("archive name replacement was accepted: %v", err)
			}
		})
	}
}

func TestStorageRecoveryArchiveRejectsLinkedDirectory(t *testing.T) {
	profile, _ := newStorageFixture(t)
	const name = "storage-recovery-archive-link"
	writeStorageFixture(t, filepath.Join(profile, "target", "payload"), []byte("retain"))
	testutil.LinkDirectory(t, filepath.Join(profile, "target"), filepath.Join(profile, name))
	root, err := os.OpenRoot(profile)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	err = readStorageRecoveryArchive(root, name, func(*os.Root, string) error {
		t.Fatal("followed a linked archive")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "存储恢复归档目录身份无效") {
		t.Fatalf("linked archive was not rejected: %v", err)
	}
	assertStorageFile(t, filepath.Join(profile, "target", "payload"), []byte("retain"))
}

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
	// The previous operation has emptied this root. Even the formerly
	// approved external name must not authorize deleting newly restored data.
	refilled := filepath.Join(backup, "state", "restored")
	writeStorageFixture(t, refilled, []byte("new external payload"))
	if err := DeleteStorageBackup(profile, backup, key); err == nil {
		t.Fatal("retried an empty-root deletion against a new state directory")
	}
	assertStorageFile(t, refilled, []byte("new external payload"))
	if err := os.RemoveAll(filepath.Dir(refilled)); err != nil {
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
	refilled = filepath.Join(local.Directory, "data")
	writeStorageFixture(t, refilled, []byte("new local payload"))
	if err := DeleteStorageBackup(profile, local.Directory, local.Key); err == nil {
		t.Fatal("removed new file under a previously authorized local name")
	}
	assertStorageFile(t, refilled, []byte("new local payload"))
	if err := os.Remove(refilled); err != nil {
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

func TestPartialBackupDeletionChecksEveryRemainingObject(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("exercises a Windows delete-sharing failure")
	}
	profile, root := newStorageFixture(t)
	for _, name := range []string{"a-first", "m-locked", "z-last"} {
		writeStorageFixture(t, filepath.Join(storageAnchor(profile), "payload", name), []byte(name))
	}
	loc, err := MoveStorage(t.Context(), profile, filepath.Join(root, "active"), storageExpectation(t, profile), nil)
	if err != nil {
		t.Fatal(err)
	}
	b := loc.BackupCopies[0]
	dir := filepath.Join(b.Directory, "payload")
	locked := filepath.Join(dir, "m-locked")
	f, err := os.Open(locked)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	remove := func() error { return DeleteStorageBackup(profile, b.Directory, b.Key) }
	if err := remove(); err == nil {
		t.Fatal("shared file did not interrupt deletion")
	}
	if _, err := os.Stat(filepath.Join(dir, "a-first")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("fault did not occur inside a partially removed subtree", err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	last := filepath.Join(dir, "z-last")
	st, err := os.Stat(last)
	if err != nil {
		t.Fatal(err)
	}
	writeStorageFixture(t, last, []byte("retain"))
	if err := os.Chtimes(last, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := remove(); err == nil {
		t.Fatal("removed an in-place modification with the original mtime and size")
	}
	assertStorageFile(t, last, []byte("retain"))
	assertStorageFile(t, locked, []byte("m-locked"))
	// Allocate the replacement before removing the original so its file ID
	// is necessarily different, even when its length and timestamp match.
	replacement := filepath.Join(root, "replacement")
	writeStorageFixture(t, replacement, []byte("retain"))
	if err := os.Chtimes(replacement, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, last); err != nil {
		t.Fatal(err)
	}
	if err := remove(); err == nil {
		t.Fatal("removed a replacement inside the original subtree")
	}
	assertStorageFile(t, last, []byte("retain"))
	assertStorageFile(t, locked, []byte("m-locked"))
	if err := os.Rename(last, replacement); err != nil {
		t.Fatal(err)
	}
	if err := remove(); err != nil {
		t.Fatal(err)
	}
	assertStorageFile(t, replacement, []byte("retain"))
}

func TestColdPlanHardLinks(t *testing.T) {
	profile, root := newStorageFixture(t)
	st := storageAnchor(profile)
	writeStorageFixture(t, filepath.Join(st, "a"), []byte("linked"))
	if err := os.Link(filepath.Join(st, "a"), filepath.Join(st, "b")); err != nil {
		t.Fatal(err)
	}
	writeStorageFixture(t, filepath.Join(st, "disk"), []byte("ordinary disk"))
	loc, err := MoveStorage(t.Context(), profile, filepath.Join(root, "active"), storageExpectation(t, profile), nil)
	if err != nil {
		t.Fatal(err)
	}
	row := loc.BackupCopies[0]
	backup, err := os.OpenRoot(row.Directory)
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	_, mount, err := storageIDsAt(backup, ".")
	if err != nil {
		t.Fatal(err)
	}
	plan := make(coldPlan)
	for _, name := range []string{"a", "b", "disk"} {
		if err := plan.walk(backup, name, name, mount, true, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := plan.bindAliases(backup); err != nil {
		t.Fatal(err)
	}
	if plan["a"].Digest == "" || plan["a"].Digest != plan["b"].Digest || plan["disk"].Digest != "" {
		t.Fatal("incorrect multi-link evidence", plan)
	}
	backup.Close()
	if err := DeleteStorageBackup(profile, row.Directory, row.Key); err != nil {
		t.Fatal("first unlink invalidated authorization of the second link", err)
	}
}

func TestTerminalBackupReceiptRepairedBeforeMoveOrDetach(t *testing.T) {
	for _, mode := range []string{"move", "detach"} {
		t.Run(mode, func(t *testing.T) {
			profile, root := newStorageFixture(t)
			move := func(dir string) StorageLocation {
				t.Helper()
				next, err := MoveStorage(t.Context(), profile, dir, storageExpectation(t, profile), nil)
				if err != nil {
					t.Fatal(err)
				}
				return next
			}
			x := filepath.Join(root, "reused")
			move(x)
			writeStorageFixture(t, filepath.Join(x, "state", "saved"), []byte("first"))
			b := move(filepath.Join(root, "middle")).BackupCopies[0]
			if b.Directory != x {
				t.Fatal(b)
			}
			index := filepath.Join(profile, locationFile)
			previous, err := os.ReadFile(index)
			if err != nil {
				t.Fatal(err)
			}
			if runtime.GOOS == "windows" {
				f, err := os.Open(index)
				if err != nil {
					t.Fatal(err)
				}
				deletion := DeleteStorageBackup(profile, x, b.Key)
				if err := f.Close(); err != nil {
					t.Fatal(err)
				}
				if deletion == nil {
					t.Fatal("expected active-index publication failure")
				}
			} else {
				// Reconstruct the same durable state immediately before index pruning.
				if err := DeleteStorageBackup(profile, x, b.Key); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(index, previous, 0600); err != nil {
					t.Fatal(err)
				}
			}
			old, err := readStorageRecord(profile)
			if err != nil || !slices.Contains(old.Backups, x) {
				t.Fatal("missing unpruned source record", old, err)
			}
			copies, ledger, err := storageHistoryLocked(profile)
			if err != nil || ledger.Receipts[b.Key].Action != "delete" {
				t.Fatal("missing terminal receipt", copies, err)
			}
			if mode == "detach" {
				if err := ResetBrokenStorageForRebuild(profile); err != nil {
					t.Fatal(err)
				}
			} else {
				move(x)
				writeStorageFixture(t, filepath.Join(x, "state", "new-only"), []byte("second"))
				next := move(filepath.Join(root, "third")).BackupCopies[0]
				if next.Key == b.Key || next.Directory != x {
					t.Fatal(next)
				}
				if err := DeleteStorageBackup(profile, x, b.Key); err != nil {
					t.Fatal(err)
				}
				assertStorageFile(t, filepath.Join(x, "state", "new-only"), []byte("second"))
				if err := DeleteStorageBackup(profile, x, next.Key); err != nil {
					t.Fatal(err)
				}
			}
			for _, row := range storageExpectation(t, profile).BackupCopies {
				if row.Directory == x {
					t.Fatalf("settled copy resurrected after %s: %+v", mode, row)
				}
			}
		})
	}
}

func TestColdPlanPublicationRecovery(t *testing.T) {
	for _, mode := range []string{"matching", "changed", "older-intent"} {
		t.Run(mode, func(t *testing.T) {
			profile, root := newStorageFixture(t)
			writeStorageFixture(t, filepath.Join(storageAnchor(profile), "data"), []byte("original"))
			loc, err := MoveStorage(t.Context(), profile, filepath.Join(root, "active"), storageExpectation(t, profile), nil)
			if err != nil {
				t.Fatal(err)
			}
			row := loc.BackupCopies[0]
			identity, err := identifyStorageBackup(row.Directory)
			if err != nil {
				t.Fatal(err)
			}
			receipt := storageReceipt{Action: "deleting", Active: true, Group: row.Key, Identity: identity, Directory: row.Directory}
			if mode != "older-intent" {
				dir, err := os.OpenRoot(row.Directory)
				if err != nil {
					t.Fatal(err)
				}
				plan := make(coldPlan)
				err = plan.walk(dir, "data", "data", identity.MountID, true, false)
				dir.Close()
				if err != nil {
					t.Fatal(err)
				}
				raw, hash, err := plan.encode()
				if err != nil {
					t.Fatal(err)
				}
				receipt.PlanHash, receipt.PlanSize = hash, int64(len(raw))
			}
			ledger := storageSettlements{Receipts: map[string]storageReceipt{row.Key: receipt}}
			if err := writeStorageJSON(filepath.Join(profile, settledStorageFile), ledger); err != nil {
				t.Fatal(err)
			}
			payload := filepath.Join(row.Directory, "data")
			if mode != "matching" {
				writeStorageFixture(t, payload, []byte("replacement bytes"))
				if err := DeleteStorageBackup(profile, row.Directory, row.Key); err == nil {
					t.Fatal("incomplete inventory accepted different payload")
				}
				assertStorageFile(t, payload, []byte("replacement bytes"))
				if err := os.Remove(payload); err != nil {
					t.Fatal(err)
				}
			}
			if err := DeleteStorageBackup(profile, row.Directory, row.Key); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(profile, coldPlanName(row.Key))); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("settled operation left its inventory", err)
			}
		})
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
