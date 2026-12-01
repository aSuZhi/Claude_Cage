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
	source          string // Detached catalog name and its original migration ID.
	pending         bool
	settled         string
}

type StorageBackupView struct {
	Directory     string `json:"directory"`
	Diagnostic    string `json:"diagnostic,omitempty"`
	Detached      bool   `json:"detached,omitempty"`
	State         string `json:"state"`
	Manual        bool   `json:"manual,omitempty"`
	CanDelete     bool   `json:"can_delete,omitempty"`
	CanUnregister bool   `json:"can_unregister,omitempty"`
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

func storageIDsAt(dir *os.Root, name string) (string, string, error) {
	f, err := dir.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	return directoryIDs(f)
}

func identifyStorageBackup(path string) (i storageBackupIdentity, err error) {
	parent, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return i, err
	}
	defer parent.Close()
	i.ParentDirectoryID, i.ParentMountID, err = storageIDsAt(parent, ".")
	if err == nil {
		i.DirectoryID, i.MountID, err = storageIDsAt(parent, filepath.Base(path))
	}
	return i, err
}

// Mount IDs describe the topology of one observation, not a persistent volume.
func (i storageBackupIdentity) verify(parent, root *os.Root) (mount string, separate bool, err error) {
	id, mount, err := storageIDsAt(root, ".")
	if err != nil || i.DirectoryID == "" || i.DirectoryID != id {
		return "", false, errors.New("冷备份目录与登记身份不符")
	}
	parentID, parentMount, err := storageIDsAt(parent, ".")
	if err != nil || i.ParentDirectoryID != "" && i.ParentDirectoryID != parentID {
		return "", false, errors.New("冷备份的父目录与登记身份不符")
	}
	separate = mount != parentMount
	if i.ParentMountID != "" && (i.MountID == "" || (i.MountID != i.ParentMountID) != separate) {
		return "", false, errors.New("冷备份的挂载关系已变化")
	}
	if i.Marker != "" {
		token, err := readStorageMetadata(root, storageMarker, 32)
		if err != nil || !validStorageID(i.Marker) || string(token) != i.Marker {
			return "", false, errors.New("存储备份的身份标记无效")
		}
	}
	return mount, separate, nil
}

// WithVerifiedRoot binds the inspected catalog to its registered backup.
func (b StorageBackup) WithVerifiedRoot(inspect func(*os.Root) error) error {
	if !b.identity.complete() {
		return errors.New("冷备份缺少完整目录身份")
	}
	return b.withVerifiedDirectory(inspect)
}

func (b StorageBackup) withVerifiedDirectory(inspect func(*os.Root) error) error {
	parent, err := os.OpenRoot(filepath.Dir(b.Directory))
	if err != nil {
		return err
	}
	defer parent.Close()
	name := filepath.Base(b.Directory)
	d, err := parent.Lstat(name)
	if err != nil {
		return err
	}
	if d.Mode().Type() != os.ModeDir {
		return errors.New("冷备份目录身份无效")
	}
	root, err := parent.OpenRoot(name)
	if err != nil {
		return err
	}
	defer root.Close()
	pinned, err := root.Stat(".")
	if err != nil || !os.SameFile(d, pinned) {
		return errors.New("冷备份目录已变化")
	}
	if _, _, err = b.identity.verify(parent, root); err != nil {
		return err
	}
	if err = inspect(root); err != nil {
		return err
	}
	pinnedParent, err := parent.Stat(".")
	if err != nil {
		return err
	}
	namedParent, err := os.Lstat(filepath.Dir(b.Directory))
	if err != nil || !os.SameFile(pinnedParent, namedParent) {
		return errors.New("冷备份父目录已变化")
	}
	current, err := os.Lstat(b.Directory)
	if err != nil || !os.SameFile(current, pinned) {
		return errors.New("冷备份目录已变化")
	}
	return nil
}

// Only for a rollback that itself removed the staged copy.
func storageBackupAbsent(path string, expected storageBackupIdentity) bool {
	return expected.complete() && missingOnStorageParent(path, &expected)
}

func missingOnStorageParent(path string, expected *storageBackupIdentity) bool {
	return confirmMissingStorageBackup(path, expected) == nil
}

func confirmMissingStorageBackup(path string, expected *storageBackupIdentity) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("备份路径无效")
	}
	dir := filepath.Dir(path)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	name := filepath.Base(path)
	if _, err := root.Lstat(name); !errors.Is(err, os.ErrNotExist) {
		return errors.New("无法确认备份目录已移除")
	}
	if err := localStorageVolume(dir); err != nil {
		return err
	}
	f, err := root.Open(".")
	if err != nil {
		return err
	}
	defer f.Close()
	parent, err := f.Stat()
	if err != nil {
		return err
	}
	if expected != nil && expected.MountID != "" && expected.ParentMountID != "" && expected.MountID != expected.ParentMountID {
		return errors.New("无法仅凭路径缺席注销独立挂载的备份")
	}
	if expected != nil && expected.ParentDirectoryID != "" {
		id, err := storageDirectoryID(f)
		if err != nil || id != expected.ParentDirectoryID {
			return errors.New("无法在原卷的父目录确认备份已清理")
		}
		entries, err := f.ReadDir(-1)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			sibling, err := root.OpenFile(entry.Name(), os.O_RDONLY|syscall.O_NONBLOCK, 0)
			if err != nil {
				return err
			}
			id, err := storageDirectoryID(sibling)
			sibling.Close()
			if err != nil {
				return err
			}
			if id == expected.DirectoryID {
				return fmt.Errorf("备份仍存在，已在同一父目录改名为 %s", entry.Name())
			}
		}
	}
	if err := durable.SyncDir(dir); err != nil {
		return err
	}
	named, err := os.Lstat(dir)
	if err != nil || !os.SameFile(parent, named) || !parent.ModTime().Equal(named.ModTime()) {
		return errors.New("备份父目录已变化")
	}
	if _, err = root.Lstat(name); !errors.Is(err, os.ErrNotExist) {
		return errors.New("未能确认备份目录缺席")
	}
	return nil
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

const settledStorageFile = "environment-storage-settled.json"

// Each detached journal belongs to one immutable migration. A decision about
// one journal cannot settle a later copy at the same filesystem path.
type storageSettlements map[string]map[string]string

// All callers hold environment-storage.lock through their inspection or update.
func storageHistoryLocked(profile string) ([]StorageBackup, storageSettlements, error) {
	root, err := os.OpenRoot(profile)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	settled := storageSettlements{}
	if _, err := storageHistoryJSON(root, settledStorageFile, &settled); err != nil || settled == nil {
		return nil, nil, errors.Join(errors.New("存储备份结算记录无效"), err)
	}
	var copies []StorageBackup
	read := func(dir *os.Root, archive string) error {
		add := func(path, id, generation string, identity storageBackupIdentity, pending bool) error {
			path = filepath.FromSlash(path)
			if !filepath.IsAbs(path) || filepath.Clean(path) != path {
				return errors.New("存储历史记录包含无效路径")
			}
			b := StorageBackup{Directory: path, CleanGeneration: generation, identity: identity, pending: pending && archive == ""}
			if archive != "" {
				b.source = archive + "/" + id
				b.settled = settled[b.source][path]
				if b.settled != "" && b.settled != "delete" && b.settled != "unregister" {
					return errors.New("存储备份结算记录无效")
				}
			}
			copies = append(copies, b)
			return nil
		}
		addRecord := func(r storageRecord, pending bool) error {
			if !filepath.IsAbs(r.Directory) || !validStorageID(r.ID) {
				return errors.New("存储位置历史记录损坏")
			}
			for i := len(r.Backups) - 1; i >= 0; i-- {
				path := r.Backups[i]
				identity, gen := r.BackupIdentities[path], r.CleanBackups[path]
				if pending || !identity.complete() || identity.Marker == "" && !isLocalStateBackup(profile, path) {
					gen = ""
				}
				if err := add(path, r.ID, gen, identity, pending); err != nil {
					return err
				}
			}
			if archive != "" || pending {
				var identity storageBackupIdentity
				if r.DirectoryIdentity != nil {
					identity = *r.DirectoryIdentity
				}
				return add(r.Directory, r.ID, "", identity, pending)
			}
			return nil
		}
		var r storageRecord
		ok, err := storageHistoryJSON(dir, locationFile, &r)
		if err != nil {
			return err
		}
		if ok {
			if err := addRecord(r, false); err != nil {
				return err
			}
		}
		var move storageMove
		ok, err = storageHistoryJSON(dir, pendingFile, &move)
		if err != nil || !ok {
			return err
		}
		if err = addRecord(move.Next, true); err != nil {
			return err
		}
		for _, path := range []string{move.Transition.Backup, move.Transition.Source} {
			// A custom-volume transition names its state child while Backups
			// registers the entire old volume. Both identify the same copy.
			covered := slices.ContainsFunc(move.Next.Backups, func(parent string) bool {
				return sameStoragePath(path, parent) || move.PreviousCustom && sameStoragePath(path, filepath.Join(parent, "state"))
			})
			if path != "" && !sameStoragePath(path, storageAnchor(profile)) && !covered {
				if err = add(path, move.Next.ID, "", storageBackupIdentity{}, true); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err = read(root, ""); err != nil {
		return nil, nil, err
	}
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, nil, err
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "storage-recovery-archive-") {
			continue
		}
		if entry.Type() != os.ModeDir {
			return nil, nil, errors.New("存储恢复归档目录身份无效")
		}
		archive, err := root.OpenRoot(entry.Name())
		if err != nil {
			return nil, nil, err
		}
		info, statErr := entry.Info()
		pinned, pinErr := archive.Stat(".")
		if statErr != nil || pinErr != nil || !os.SameFile(info, pinned) {
			archive.Close()
			return nil, nil, errors.New("存储恢复归档目录已变化")
		}
		err = read(archive, entry.Name())
		archive.Close()
		if err != nil {
			return nil, nil, err
		}
	}
	return copies, settled, nil
}

func WithStorageHistory(profile string, inspect func([]StorageBackup) error) error {
	lease, err := acquireStorageLock(profile, false)
	if err != nil {
		return err
	}
	defer lease.Close()
	copies, _, err := storageHistoryLocked(profile)
	if err != nil {
		return err
	}
	return inspect(slices.DeleteFunc(copies, func(b StorageBackup) bool { return b.settled != "" }))
}

func (loc *StorageLocation) listBackupCopies(profile string) {
	copies, _, err := storageHistoryLocked(profile)
	if err != nil {
		loc.BackupError = "存储备份登记尚未核实：" + err.Error()
		return
	}
	for _, b := range copies {
		if b.settled != "" {
			continue
		}
		view := StorageBackupView{Directory: b.Directory, Detached: b.source != "", Manual: b.identity.DirectoryID == ""}
		st, err := os.Lstat(b.Directory)
		switch {
		case err == nil && st.Mode().Type() == os.ModeDir:
			view.State = "present"
			view.CanDelete = !b.pending && (b.identity.Marker != "" || isLocalStateBackup(profile, b.Directory)) &&
				b.identity.MountID == b.identity.ParentMountID && !StoragePathsOverlap(loc.Directory, b.Directory) && !view.Manual &&
				b.withVerifiedDirectory(func(*os.Root) error { return nil }) == nil
		case errors.Is(err, os.ErrNotExist):
			view.State = "missing"
			if !b.pending {
				if err := confirmMissingStorageBackup(b.Directory, &b.identity); err != nil {
					view.Diagnostic = err.Error()
				} else {
					view.CanUnregister = true
				}
			}
		default:
			view.State = "unavailable"
		}
		found := slices.IndexFunc(loc.BackupCopies, func(v StorageBackupView) bool { return sameStoragePath(v.Directory, b.Directory) })
		if found >= 0 {
			prev := &loc.BackupCopies[found]
			prev.Detached = prev.Detached || view.Detached
			prev.Manual = prev.Manual || view.Manual
			prev.CanDelete = prev.CanDelete && view.CanDelete
			prev.CanUnregister = prev.CanUnregister && view.CanUnregister
			if prev.Diagnostic == "" {
				prev.Diagnostic = view.Diagnostic
			}
		} else {
			loc.BackupCopies = append(loc.BackupCopies, view)
		}
		if loc.Backup == "" && !b.pending {
			loc.Backup = b.Directory
		}
	}
	for _, view := range loc.BackupCopies {
		if sameStoragePath(view.Directory, loc.Backup) {
			loc.BackupManual = !view.CanDelete
			loc.BackupUnregister = view.CanUnregister
			break
		}
	}
}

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
	if !filepath.IsAbs(backup) || filepath.Clean(backup) != backup {
		return errors.New("存储备份路径无效")
	}
	r, err := readStorageRecord(profile)
	if err != nil {
		return err
	}
	copies, settled, err := storageHistoryLocked(profile)
	if err != nil {
		return err
	}
	action := "delete"
	if missingOnly {
		action = "unregister"
	}
	repeated := sameStoragePath(r.LastDeletedBackup, backup) && r.LastBackupAction == action
	conflictingReceipt := sameStoragePath(r.LastDeletedBackup, backup) && !repeated
	var matching []StorageBackup
	for _, b := range copies {
		if !sameStoragePath(b.Directory, backup) {
			continue
		}
		if b.settled != "" {
			repeated = repeated || b.settled == action
			conflictingReceipt = conflictingReceipt || b.settled != action
		} else {
			matching = append(matching, b)
		}
	}
	if len(matching) == 0 {
		if _, err = os.Lstat(backup); repeated && !conflictingReceipt && errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return errors.New("未找到与本次操作匹配的存储备份")
	}
	active := r.Directory
	if active == "" {
		active = storageAnchor(profile)
	}
	if StoragePathsOverlap(active, backup) {
		return errors.New("备份与活动环境路径重叠")
	}
	// When multiple journals name one path, check every registration before
	// a single physical removal. Unknown or conflicting identities remain held.
	for _, b := range matching {
		if missingOnly {
			if err := clearStorageBackup(profile, active, backup, b.identity, true); err != nil {
				return err
			}
		} else if len(matching) > 1 {
			if b.identity.DirectoryID != matching[0].identity.DirectoryID {
				return errors.New("同一备份路径的登记身份不一致，请核查原盘")
			}
			if err := b.withVerifiedDirectory(func(*os.Root) error { return nil }); err != nil {
				return err
			}
		}
	}
	if !missingOnly {
		if err = clearStorageBackup(profile, active, backup, matching[0].identity, false); err != nil {
			return err
		}
	}
	live, detached := false, false
	for _, b := range matching {
		if b.source == "" {
			live = true
			continue
		}
		detached = true
		if settled[b.source] == nil {
			settled[b.source] = map[string]string{}
		}
		settled[b.source][b.Directory] = action
	}
	if detached {
		if err = writeStorageJSON(filepath.Join(profile, settledStorageFile), settled); err != nil {
			return err
		}
	}
	if live {
		r.Backups = slices.DeleteFunc(r.Backups, func(p string) bool {
			if !sameStoragePath(p, backup) {
				return false
			}
			delete(r.CleanBackups, p)
			delete(r.BackupIdentities, p)
			return true
		})
		r.LastDeletedBackup, r.LastBackupAction = backup, action
		return writeStorageJSON(filepath.Join(profile, locationFile), r)
	}
	return nil
}

func clearStorageBackup(profile, active, path string, expected storageBackupIdentity, missingOnly bool) error {
	if missingOnly {
		return confirmMissingStorageBackup(path, &expected)
	}
	if expected.DirectoryID == "" {
		return errors.New("备份缺少原始目录身份，请核查原盘并手动清理")
	}
	if err := removeStorageBackup(profile, active, path, expected); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errors.New("未找到备份，请连接原盘；若已手动清理，请明确注销记录")
		}
		return err
	}
	return confirmMissingStorageBackup(path, &expected)
}

func isLocalStateBackup(profile, path string) bool {
	base := filepath.Base(path)
	return sameStoragePath(filepath.Dir(path), profile) && strings.HasPrefix(base, "state-backup-") && validStorageID(strings.TrimPrefix(base, "state-backup-"))
}

func removeStorageBackup(profile, active, path string, expected storageBackupIdentity) error {
	parent, base := filepath.Dir(path), filepath.Base(path)
	local := isLocalStateBackup(profile, path)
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
	mount, separate, err := expected.verify(parentRoot, root)
	if err != nil {
		return err
	}
	if separate {
		return errors.New("备份目录是独立挂载根，无法直接移除该目录")
	}
	children, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	if !local && expected.Marker == "" {
		return errors.New("存储备份缺少原始身份标记")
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
