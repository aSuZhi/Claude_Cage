package cage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/Lee-xeo/Claude-Cage/internal/durable"
)

type StorageBackup struct {
	Directory       string
	CleanGeneration string
	identity        storageBackupIdentity
}

type storageBackupIdentity struct {
	DirectoryID       string `json:"directory_id"`
	ParentDirectoryID string `json:"parent_directory_id,omitempty"`
	MountID           string `json:"mount_id,omitempty"`
	ParentMountID     string `json:"parent_mount_id,omitempty"`
	Marker            string `json:"marker,omitempty"` // external volume's original Cage identity
}

func (i storageBackupIdentity) complete() bool {
	return i.DirectoryID != "" && i.ParentDirectoryID != "" && i.MountID != "" && i.ParentMountID != ""
}

func directoryIDs(f *os.File) (string, string, error) {
	id, err := storageDirectoryID(f)
	if err != nil {
		return "", "", err
	}
	mount, err := backupMountID(f)
	return id, mount, err
}

func identifyStorageBackup(path string) (i storageBackupIdentity, err error) {
	parent, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return i, err
	}
	defer parent.Close()
	identify := func(name string) (string, string, error) {
		f, err := parent.Open(name)
		if err != nil {
			return "", "", err
		}
		defer f.Close()
		return directoryIDs(f)
	}
	i.ParentDirectoryID, i.ParentMountID, err = identify(".")
	if err == nil {
		i.DirectoryID, i.MountID, err = identify(filepath.Base(path))
	}
	return i, err
}

// WithVerifiedRoot binds both the generation and the catalog being inspected
// to the directory that the storage transaction actually retained.
func (b StorageBackup) WithVerifiedRoot(inspect func(*os.Root) error) error {
	d, err := os.Lstat(b.Directory)
	if err != nil {
		return err
	}
	if d.Mode().Type() != os.ModeDir {
		return errors.New("冷备份目录身份无效")
	}
	root, err := os.OpenRoot(b.Directory)
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := root.Open(".")
	if err != nil {
		return err
	}
	defer f.Close()
	pinned, err := f.Stat()
	if err != nil || !os.SameFile(d, pinned) {
		return errors.New("冷备份目录已变化")
	}
	id, mount, err := directoryIDs(f)
	if err != nil || !b.identity.complete() || id != b.identity.DirectoryID || mount != b.identity.MountID {
		return errors.New("冷备份目录与登记身份不符")
	}
	if err = inspect(root); err != nil {
		return err
	}
	current, err := os.Lstat(b.Directory)
	if err != nil || !os.SameFile(current, pinned) {
		return errors.New("冷备份目录已变化")
	}
	return nil
}

// A missing volume is still a copy. Confirm absence at a stable, present
// parent before allowing a caller to forget data that lived there.
func storageBackupAbsent(path string, expected storageBackupIdentity) bool {
	return expected.complete() && expected.MountID == expected.ParentMountID && missingOnStorageParent(path, &expected)
}

// A nil identity is reserved for an explicitly confirmed legacy removal.
func missingOnStorageParent(path string, expected *storageBackupIdentity) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return false
	}
	dir := filepath.Dir(path)
	f, err := os.OpenFile(dir, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	parent, err := f.Stat()
	if err != nil || !parent.IsDir() {
		return false
	}
	if expected != nil {
		id, mount, err := directoryIDs(f)
		if err != nil || id != expected.ParentDirectoryID || mount != expected.ParentMountID {
			return false
		}
	} else if localStorageVolume(dir) != nil {
		return false
	}
	named, err := os.Lstat(dir)
	if err != nil || !os.SameFile(parent, named) || durable.SyncDir(dir) != nil {
		return false
	}
	after, err := os.Lstat(dir)
	if err != nil || !os.SameFile(parent, after) {
		return false
	}
	_, err = os.Lstat(path)
	return errors.Is(err, os.ErrNotExist)
}

func storageHistoryJSON(root *os.Root, name string, v any) (bool, error) {
	data, err := readStorageMetadata(root, name, 4<<20)
	if err != nil || data == nil {
		return false, err
	}
	if err = json.Unmarshal(data, v); err != nil {
		return false, fmt.Errorf("存储历史记录损坏: %w", err)
	}
	return true, nil
}

func readStorageMetadata(root *os.Root, name string, limit int64) ([]byte, error) {
	entry, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !entry.Mode().IsRegular() || entry.Size() > limit {
		return nil, errors.New("存储历史记录的文件身份或大小无效")
	}
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	pinned, err := f.Stat()
	if err != nil || !os.SameFile(entry, pinned) {
		return nil, errors.New("存储历史记录已变化")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	named, err := root.Lstat(name)
	if err != nil || !os.SameFile(pinned, named) || int64(len(data)) != pinned.Size() || !pinned.ModTime().Equal(named.ModTime()) {
		return nil, errors.New("存储历史记录已变化")
	}
	return data, nil
}

// WithStorageHistory keeps all three catalogs stable for the entire inspection.
// Pending or detached destinations are not proof of a completed migration.
// The desktop history lock, when used, must already be held by the caller.
func WithStorageHistory(profile string, inspect func([]StorageBackup) error) error {
	lease, err := acquireStorageLock(profile, false)
	if err != nil {
		return err
	}
	defer lease.Close()
	root, err := os.OpenRoot(profile)
	if err != nil {
		return err
	}
	defer root.Close()
	var copies []StorageBackup
	addUnverified := func(path string) {
		copies = append(copies, StorageBackup{Directory: path})
	}
	read := func(dir *os.Root, detached bool) error {
		var r storageRecord
		ok, err := storageHistoryJSON(dir, locationFile, &r)
		if err != nil {
			return err
		}
		if ok {
			if !filepath.IsAbs(r.Directory) || !validStorageID(r.ID) {
				return errors.New("存储位置历史记录损坏")
			}
			if detached {
				addUnverified(r.Directory)
			}
			for _, path := range r.Backups {
				generation := r.CleanBackups[path]
				identity := r.BackupIdentities[path]
				if !identity.complete() {
					generation = ""
				}
				copies = append(copies, StorageBackup{Directory: path, CleanGeneration: generation, identity: identity})
			}
		}
		var pending storageMove
		ok, err = storageHistoryJSON(dir, pendingFile, &pending)
		if err != nil || !ok {
			return err
		}
		if !validStorageID(pending.Next.ID) || !filepath.IsAbs(pending.Next.Directory) {
			return errors.New("存储迁移历史记录损坏")
		}
		addUnverified(pending.Next.Directory)
		for _, path := range pending.Next.Backups {
			addUnverified(path)
		}
		for _, path := range []string{pending.Transition.Backup, pending.Transition.Source} {
			if path != "" && !sameStoragePath(path, storageAnchor(profile)) {
				addUnverified(path)
			}
		}
		return nil
	}
	if err = read(root, false); err != nil {
		return err
	}
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "storage-recovery-archive-") {
			continue
		}
		if entry.Type() != os.ModeDir {
			return errors.New("存储恢复归档目录身份无效")
		}
		archive, err := root.OpenRoot(entry.Name())
		if err != nil {
			return err
		}
		info, statErr := entry.Info()
		pinned, pinErr := archive.Stat(".")
		if statErr != nil || pinErr != nil || !os.SameFile(info, pinned) {
			archive.Close()
			return errors.New("存储恢复归档目录已变化")
		}
		err = read(archive, true)
		archive.Close()
		if err != nil {
			return err
		}
	}
	stillPresent := copies[:0]
	for _, copy := range copies {
		if !filepath.IsAbs(copy.Directory) || filepath.Clean(copy.Directory) != copy.Directory {
			return errors.New("存储历史记录包含无效路径")
		}
		if !storageBackupAbsent(copy.Directory, copy.identity) {
			stillPresent = append(stillPresent, copy)
		}
	}
	return inspect(stillPresent)
}

// DeleteStorageBackup consumes only the selected, registered cold copy. A
// disconnected volume, an active directory or an unrecognized folder survives.
func DeleteStorageBackup(profile, backup string) error {
	return removeStorageBackupRecord(profile, backup, false)
}

func UnregisterMissingStorageBackup(profile, backup string) error {
	return removeStorageBackupRecord(profile, backup, true)
}

func removeStorageBackupRecord(profile, backup string, missingOnly bool) error {
	lock, err := acquireStorageLock(profile, true)
	if err != nil {
		return err
	}
	defer lock.Close()
	if _, err = os.Lstat(filepath.Join(profile, pendingFile)); !errors.Is(err, os.ErrNotExist) {
		return errors.New("请先完成存储迁移再删除备份")
	}
	r, err := readStorageRecord(profile)
	if err != nil {
		return err
	}
	// A crash can follow publishing the shortened index but precede account
	// settlement. A retry of that exact deletion may finish settlement.
	if backup != "" && backup == r.LastDeletedBackup && missingOnStorageParent(backup, nil) {
		return nil
	}
	if !slices.Contains(r.Backups, backup) || !filepath.IsAbs(backup) || filepath.Clean(backup) != backup {
		return errors.New("未找到已登记的存储备份")
	}
	expected := r.BackupIdentities[backup]
	absent := func() bool {
		if !expected.complete() {
			return missingOnStorageParent(backup, nil)
		}
		return storageBackupAbsent(backup, expected)
	}
	if !absent() {
		if missingOnly {
			return errors.New("未能确认旧备份已从本地目录删除，已保留记录")
		}
		if err = removeStorageBackup(profile, r.Directory, backup, expected); err != nil {
			return err
		}
		if !absent() {
			return errors.New("无法确认存储备份已清理，请检查原磁盘")
		}
	}
	r.Backups = slices.DeleteFunc(r.Backups, func(p string) bool { return p == backup })
	delete(r.CleanBackups, backup)
	delete(r.BackupIdentities, backup)
	r.LastDeletedBackup = backup
	return writeStorageJSON(filepath.Join(profile, locationFile), r)
}

func removeStorageBackup(profile, active, path string, expected storageBackupIdentity) error {
	parent, base := filepath.Dir(path), filepath.Base(path)
	local := sameStoragePath(parent, profile) && strings.HasPrefix(base, "state-backup-") && validStorageID(strings.TrimPrefix(base, "state-backup-"))
	real, err := StoragePhysicalPath(path)
	if err != nil || !sameStoragePath(real, path) || sameStoragePath(parent, path) ||
		StoragePathsOverlap(path, active) || !local && StoragePathsOverlap(path, profile) {
		return errors.New("存储备份路径或身份已变化")
	}
	parentRoot, err := os.OpenRoot(parent)
	if err != nil {
		return err
	}
	defer parentRoot.Close()
	entry, err := parentRoot.Lstat(base)
	if err != nil {
		return err
	}
	if entry.Mode().Type() != os.ModeDir {
		return errors.New("存储备份必须是真实目录")
	}
	root, err := parentRoot.OpenRoot(base)
	if err != nil {
		return err
	}
	defer root.Close()
	pinned, err := root.Stat(".")
	if err != nil || !os.SameFile(entry, pinned) {
		return errors.New("存储备份目录已变化")
	}
	f, err := root.Open(".")
	if err != nil {
		return err
	}
	identity, mount, err := directoryIDs(f)
	f.Close()
	if err != nil || expected.DirectoryID == "" || identity != expected.DirectoryID || expected.MountID != "" && mount != expected.MountID {
		return errors.New("未能核对备份目录的原始身份，请核查并手动清理")
	}
	children, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	if !local && len(children) != 0 {
		token, err := readStorageMetadata(root, storageMarker, 32)
		if err != nil || !validStorageID(expected.Marker) || string(token) != expected.Marker {
			return errors.New("存储备份的身份标记无效")
		}
	}
	for _, child := range children {
		if !local && child.Name() != "state" && child.Name() != storageMarker {
			return errors.New("备份目录含有额外文件，请核查并手动清理")
		}
	}
	for _, child := range children {
		if child.Name() != storageMarker {
			if err := removeColdEntry(root, child.Name(), mount); err != nil {
				return err
			}
		}
	}
	if err := root.Remove(storageMarker); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	current, err := parentRoot.Lstat(base)
	if err != nil || !os.SameFile(pinned, current) {
		return errors.New("存储备份目录已变化")
	}
	root.Close()
	return parentRoot.Remove(base)
}

// Never descend into a symlink, junction or nested mount. Every recursive
// removal uses the directory handle whose identity and mount were checked.
func removeColdEntry(parent *os.Root, name, mount string) error {
	entry, err := parent.Lstat(name)
	if err != nil {
		return err
	}
	if entry.Mode().Type() != os.ModeDir {
		return parent.Remove(name)
	}
	dir, err := parent.OpenRoot(name)
	if err != nil {
		return err
	}
	defer dir.Close()
	f, err := dir.Open(".")
	if err != nil {
		return err
	}
	pinned, err := f.Stat()
	mounted, mountErr := backupMountID(f)
	f.Close()
	if err != nil || mountErr != nil || !os.SameFile(entry, pinned) || mounted != mount {
		return errors.New("存储备份含有其他挂载或目录身份已变化")
	}
	children, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return err
	}
	for _, child := range children {
		if err = removeColdEntry(dir, child.Name(), mount); err != nil {
			return err
		}
	}
	now, err := parent.Lstat(name)
	if err != nil || !os.SameFile(pinned, now) {
		return errors.New("存储备份目录已变化")
	}
	dir.Close()
	return parent.Remove(name)
}
