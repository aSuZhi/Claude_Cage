package cage

import (
	"crypto/sha256"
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
	"github.com/Lee-xeo/Claude-Cage/internal/paths"
)

type StorageBackup struct {
	Key             string
	Directory       string
	CleanGeneration string
	identity        storageBackupIdentity
	source          string // Detached catalog name and its original migration ID.
	pending         bool
	receipt         storageReceipt
}

type StorageBackupView struct {
	Key           string `json:"key"`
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
func (i storageBackupIdentity) verify(parent, root *os.Root, deleting bool) (mount string, separate bool, err error) {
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
		if err != nil || !validStorageID(i.Marker) || string(token) != i.Marker && !(deleting && token == nil) {
			return "", false, errors.New("存储备份的身份标记无效")
		}
	}
	return mount, separate, nil
}

// WithVerifiedRoot binds the inspected catalog to its registered backup.
func (b StorageBackup) WithVerifiedRoot(inspect func(*os.Root) error) error {
	if !b.identity.complete() || b.receipt.Action == "deleting" {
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
	if _, _, err = b.deleteIdentity().verify(parent, root, b.receipt.Action == "deleting"); err != nil {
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
	renamed, err := storageBackupSiblings(path, expected, true)
	if err == nil && len(renamed) != 0 {
		return fmt.Errorf("备份仍存在，已在同一父目录改名为 %s", filepath.Base(renamed[0]))
	}
	return err
}

// Look for the registered directory through its pinned parent. Legacy records
// have a directory ID but no parent ID. Only explicit absence confirmation
// can settle a registration; sharing also reserves the original path offline.
func storageBackupSiblings(path string, expected *storageBackupIdentity, confirmAbsence bool) ([]string, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errors.New("备份路径无效")
	}
	if !confirmAbsence && (expected == nil || expected.DirectoryID == "") {
		return nil, nil
	}
	dir := filepath.Dir(path)
	root, err := os.OpenRoot(dir)
	if !confirmAbsence && errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	name := filepath.Base(path)
	info, err := root.Lstat(name)
	if err == nil {
		if confirmAbsence {
			return nil, errors.New("无法确认备份目录已移除")
		}
		if info.IsDir() {
			id, _, err := storageIDsAt(root, name)
			if err != nil || id == expected.DirectoryID {
				return nil, err
			}
		}
		// The recorded name has been reused. The original may still be next to it.
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := localStorageVolume(dir); err != nil {
		return nil, err
	}
	f, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	parent, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if expected != nil && expected.ParentDirectoryID != "" {
		id, err := storageDirectoryID(f)
		if err != nil {
			return nil, err
		}
		if id != expected.ParentDirectoryID {
			if confirmAbsence {
				return nil, errors.New("无法在原卷的父目录确认备份已清理")
			}
			return nil, nil // The recorded parent is not mounted here.
		}
	}
	var siblings []string
	if expected != nil && expected.DirectoryID != "" {
		entries, err := f.ReadDir(-1)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			sibling, err := root.OpenFile(entry.Name(), os.O_RDONLY|syscall.O_NONBLOCK, 0)
			if err != nil {
				return nil, err
			}
			id, err := storageDirectoryID(sibling)
			sibling.Close()
			if err != nil {
				return nil, err
			}
			if id == expected.DirectoryID {
				siblings = append(siblings, filepath.Join(dir, entry.Name()))
			}
		}
	}
	if confirmAbsence && len(siblings) == 0 {
		// Older records include the volume in the directory ID even though
		// they did not record the parent. An empty replacement disk is not
		// evidence of removal from the original volume.
		if expected != nil && expected.DirectoryID != "" && expected.ParentDirectoryID == "" {
			id, err := storageDirectoryID(f)
			if err != nil {
				return nil, err
			}
			parentVolume, _, _ := strings.Cut(id, ":")
			volume, file, ok := strings.Cut(expected.DirectoryID, ":")
			if !ok || volume != parentVolume || file == "" || len(file) > 16 || strings.Trim(file, "0123456789abcdef") != "" {
				return nil, errors.New("无法在原卷的父目录确认备份已清理")
			}
		}
		if expected != nil && expected.MountID != "" && expected.ParentMountID != "" && expected.MountID != expected.ParentMountID {
			return nil, errors.New("无法仅凭路径缺席注销独立挂载的备份")
		}
		if err := durable.SyncDir(dir); err != nil {
			return nil, err
		}
	}
	named, err := os.Lstat(dir)
	if err != nil || !os.SameFile(parent, named) || !parent.ModTime().Equal(named.ModTime()) {
		return nil, errors.New("备份父目录已变化")
	}
	if confirmAbsence {
		if _, err = root.Lstat(name); !errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("未能确认备份目录缺席")
		}
	}
	return siblings, nil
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

type storageReceipt struct {
	Directory string                `json:"directory"`
	Action    string                `json:"action"`
	Active    bool                  `json:"active,omitempty"`
	Identity  storageBackupIdentity `json:"identity"`            // physical identity checked before removal
	Group     string                `json:"group,omitempty"`     // registrations verified against the same copy
	PlanHash  string                `json:"plan_hash,omitempty"` // immutable payload inventory, shared by aliases
	PlanSize  int64                 `json:"plan_size,omitempty"`
	RootOnly  bool                  `json:"root_only,omitempty"` // only the original marker and empty directory may remain
}

type storageSettlements struct {
	Receipts map[string]storageReceipt    `json:"receipts"`
	Legacy   map[string]map[string]string `json:"legacy,omitempty"`
}

func (b StorageBackup) isSettled() bool {
	return b.receipt.Action == "delete" || b.receipt.Action == "unregister"
}

func (b StorageBackup) deleteIdentity() storageBackupIdentity {
	if b.receipt.Action == "deleting" {
		return b.receipt.Identity
	}
	return b.identity
}

func (r storageRecord) backupOrigin(path string) string {
	if origin := r.BackupOrigins[path]; origin != "" {
		return origin
	}
	return r.ID
}

func backupKey(archive, origin, role, path string, i storageBackupIdentity) string {
	// The record's observed numeric mount IDs may change on remount. Its
	// persistent directory identities and its original marker do not.
	fields := []string{archive, origin, role, paths.Fold(filepath.Clean(path)), i.DirectoryID, i.ParentDirectoryID, i.Marker}
	data, _ := json.Marshal(fields)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func readStorageSettlements(root *os.Root) (*storageSettlements, error) {
	s := &storageSettlements{Receipts: make(map[string]storageReceipt)}
	raw, err := readStorageMetadata(root, settledStorageFile, 4<<20)
	if err != nil || raw == nil {
		return s, err
	}
	// The original detached-only ledger nested path decisions under
	// archive/migration. Continue honoring those immutable journals.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, errors.New("存储备份结算记录无效")
	}
	if _, ok := fields["receipts"]; !ok {
		err = json.Unmarshal(raw, &s.Legacy)
	} else {
		err = json.Unmarshal(raw, s)
	}
	if err != nil || s.Receipts == nil {
		return nil, errors.New("存储备份结算记录无效")
	}
	for key, r := range s.Receipts {
		if len(key) != 64 || strings.Trim(key, "0123456789abcdef") != "" || !filepath.IsAbs(r.Directory) ||
			filepath.Clean(r.Directory) != r.Directory || (r.Action != "delete" && r.Action != "unregister" && r.Action != "deleting") ||
			r.Action == "deleting" && (!r.Identity.complete() || len(r.Group) != 64 || strings.Trim(r.Group, "0123456789abcdef") != "") ||
			r.PlanHash != "" && (len(r.PlanHash) != 64 || strings.Trim(r.PlanHash, "0123456789abcdef") != "" || r.PlanSize <= 0 || r.PlanSize >= 1<<62) {
			return nil, errors.New("存储备份结算记录无效")
		}
	}
	return s, nil
}

// All callers hold environment-storage.lock through their inspection or update.
func storageHistoryLocked(profile string) ([]StorageBackup, *storageSettlements, error) {
	root, err := os.OpenRoot(profile)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	settled, err := readStorageSettlements(root)
	if err != nil {
		return nil, nil, errors.Join(errors.New("存储备份结算记录无效"), err)
	}
	var copies []StorageBackup
	read := func(dir *os.Root, archive string) error {
		add := func(path, id, origin, role, generation string, identity storageBackupIdentity, pending bool, continuation string) error {
			path = filepath.FromSlash(path)
			if !filepath.IsAbs(path) || filepath.Clean(path) != path {
				return errors.New("存储历史记录包含无效路径")
			}
			if !validStorageID(origin) {
				return errors.New("存储备份登记的迁移身份无效")
			}
			if pending {
				role = "pending/" + role
			}
			b := StorageBackup{Key: backupKey(archive, origin, role, path, identity), Directory: path, CleanGeneration: generation, identity: identity, pending: pending && archive == ""}
			if archive != "" {
				b.source = archive + "/" + id
				if continuation != "" && role == "backup" {
					r := settled.Receipts[continuation]
					if continuation != backupKey("", origin, role, path, identity) || !sameStoragePath(r.Directory, path) ||
						(r.Action != "deleting" && r.Action != "delete") {
						return errors.New("存储备份续删登记与原操作不一致")
					}
					b.Key = continuation
				}
				if action := settled.Legacy[b.source][path]; action != "" {
					if action != "delete" && action != "unregister" {
						return errors.New("存储备份结算记录无效")
					}
					if _, ok := settled.Receipts[b.Key]; !ok {
						settled.Receipts[b.Key] = storageReceipt{Action: action, Directory: path, Identity: identity}
					}
				}
			}
			b.receipt = settled.Receipts[b.Key]
			if b.receipt.Action != "" && !sameStoragePath(path, b.receipt.Directory) {
				return errors.New("存储备份结算路径与登记不一致")
			}
			if b.receipt.Action == "deleting" {
				b.CleanGeneration = ""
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
				if err := add(path, r.ID, r.backupOrigin(path), "backup", gen, identity, pending, r.Continuations[path]); err != nil {
					return err
				}
			}
			if archive != "" || pending {
				var identity storageBackupIdentity
				if r.DirectoryIdentity != nil {
					identity = *r.DirectoryIdentity
				}
				return add(r.Directory, r.ID, r.ID, "directory", "", identity, pending, "")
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
				if err = add(path, move.Next.ID, move.Next.ID, "transition", "", storageBackupIdentity{}, true, ""); err != nil {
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
		if err := readStorageRecoveryArchive(root, entry.Name(), read); err != nil {
			return nil, nil, err
		}
	}
	return copies, settled, nil
}

func readStorageRecoveryArchive(root *os.Root, name string, read func(*os.Root, string) error) error {
	// Directory enumeration on Windows may omit the volume/file ID. Obtain
	// a fresh no-follow identity through the pinned parent before opening it.
	info, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if info.Mode().Type() != os.ModeDir {
		return errors.New("存储恢复归档目录身份无效")
	}
	archive, err := root.OpenRoot(name)
	if err != nil {
		return err
	}
	defer archive.Close()
	pinned, err := archive.Stat(".")
	if err != nil || !os.SameFile(info, pinned) {
		return errors.New("存储恢复归档目录已变化")
	}
	if err = read(archive, name); err != nil {
		return err
	}
	// The opened root keeps reads pinned; also reject a changed name binding
	// before returning records whose ledger keys include this archive name.
	current, err := root.Lstat(name)
	if err != nil || current.Mode().Type() != os.ModeDir || !os.SameFile(current, pinned) {
		return errors.New("存储恢复归档目录已变化")
	}
	return nil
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
	return inspect(slices.DeleteFunc(copies, func(b StorageBackup) bool { return b.isSettled() }))
}

func (b StorageBackup) view(profile, active string) StorageBackupView {
	v := StorageBackupView{Key: b.Key, Directory: b.Directory, Detached: b.source != "", Manual: b.identity.DirectoryID == ""}
	st, err := os.Lstat(b.Directory)
	switch {
	case err == nil && st.Mode().Type() == os.ModeDir:
		v.State = "present"
		if !b.pending && !StoragePathsOverlap(active, b.Directory) {
			err = b.withRemovableBackup(profile, active, nil)
			v.CanDelete = err == nil
		}
		if !v.CanDelete && !v.Manual {
			if verifyErr := b.withVerifiedDirectory(func(*os.Root) error { return nil }); verifyErr != nil {
				v.State, err = "unavailable", verifyErr
			}
		}
	case errors.Is(err, os.ErrNotExist):
		v.State = "missing"
		err = nil
		if !b.pending {
			identity := b.deleteIdentity()
			err = confirmMissingStorageBackup(b.Directory, &identity)
			v.CanDelete = err == nil && b.receipt.Action == "deleting"
			v.CanUnregister = err == nil && b.receipt.Action != "deleting"
		}
	default:
		v.State = "unavailable"
		if err == nil {
			err = errors.New("冷备份目录身份无效")
		}
	}
	if err != nil {
		v.Diagnostic = err.Error()
	}
	return v
}

func (loc *StorageLocation) listBackupCopies(profile string) {
	copies, _, err := storageHistoryLocked(profile)
	if err != nil {
		loc.BackupError = "存储备份登记尚未核实：" + err.Error()
		return
	}
	// Coalesce only rows that both independently verified the present directory.
	type physicalCopy struct{ path, id string }
	present := make(map[physicalCopy]int)
	seen := make(map[string]bool)
	for _, b := range copies {
		if b.isSettled() || seen[b.Key] {
			continue
		}
		seen[b.Key] = true
		v := b.view(profile, loc.Directory)
		if v.CanDelete && v.State == "present" {
			identity := physicalCopy{paths.Fold(b.Directory), b.identity.DirectoryID}
			if row, ok := present[identity]; ok {
				loc.BackupCopies[row].Detached = loc.BackupCopies[row].Detached || v.Detached
				continue
			}
			present[identity] = len(loc.BackupCopies)
		}
		loc.BackupCopies = append(loc.BackupCopies, v)
		if loc.Backup == "" && !b.pending {
			loc.Backup, loc.BackupManual, loc.BackupUnregister = b.Directory, !v.CanDelete, v.CanUnregister
		}
	}
}

func DeleteStorageBackup(profile, backup string, key ...string) error {
	return removeStorageBackupRecord(profile, backup, false, key)
}

func UnregisterMissingStorageBackup(profile, backup string, key ...string) error {
	return removeStorageBackupRecord(profile, backup, true, key)
}

// Old in-process callers may omit the key only when the path unambiguously
// identifies one registration or one previously verified physical removal.
func resolveBackupKey(path string, keys []string, copies []StorageBackup, ledger *storageSettlements) (string, error) {
	if len(keys) == 1 && keys[0] != "" {
		return keys[0], nil
	}
	if len(keys) != 0 {
		return "", errors.New("存储备份登记标识无效")
	}
	var key, group string
	var first *StorageBackup
	for _, b := range copies {
		if b.isSettled() || !sameStoragePath(path, b.Directory) {
			continue
		}
		if first == nil {
			first, key = &b, b.Key
			continue
		}
		if b.Key != key && (b.identity.DirectoryID == "" || b.identity.DirectoryID != first.identity.DirectoryID ||
			b.withVerifiedDirectory(func(*os.Root) error { return nil }) != nil || first.withVerifiedDirectory(func(*os.Root) error { return nil }) != nil) {
			return "", errors.New("同一备份路径存在多项登记，请选择具体的备份")
		}
	}
	for k, r := range ledger.Receipts {
		if !sameStoragePath(path, r.Directory) {
			continue
		}
		if key == "" {
			key, group = k, r.Group
		} else if k != key && (r.Group == "" || r.Group != group && r.Group != ledger.Receipts[key].Group) {
			return "", errors.New("同一路径存在多个备份代际，请选择具体的备份")
		}
	}
	if key == "" {
		return "", errors.New("未找到与本次操作匹配的存储备份")
	}
	return key, nil
}

func removeStorageBackupRecord(profile, backup string, missingOnly bool, keys []string) error {
	lock, err := acquireStorageLock(profile, true)
	if err != nil {
		return err
	}
	defer lock.Close()
	if !filepath.IsAbs(backup) || filepath.Clean(backup) != backup {
		return errors.New("存储备份路径无效")
	}
	copies, ledger, err := storageHistoryLocked(profile)
	if err != nil {
		return err
	}
	key, err := resolveBackupKey(backup, keys, copies, ledger)
	if err != nil {
		return err
	}
	action := "delete"
	if missingOnly {
		action = "unregister"
	}
	r, err := readStorageRecord(profile)
	if err != nil {
		return err
	}
	old := ledger.Receipts[key]
	if old.Action != "" {
		if !sameStoragePath(old.Directory, backup) || old.Action != action && !(old.Action == "deleting" && !missingOnly) {
			return errors.New("存储备份结算操作与原登记不匹配")
		}
		if old.Action == action {
			// Only repair an interrupted active-index write for this receipt.
			// A later generation at the same path is never inspected or removed.
			if err := syncStorageDir(profile); err != nil {
				return err
			}
			return pruneSettledBackups(profile, &r, ledger)
		}
	}
	if _, err = os.Lstat(filepath.Join(profile, pendingFile)); !errors.Is(err, os.ErrNotExist) {
		return errors.New("请先完成存储迁移再删除备份")
	}
	n := slices.IndexFunc(copies, func(b StorageBackup) bool { return b.Key == key && sameStoragePath(b.Directory, backup) })
	if n < 0 {
		return errors.New("未找到与本次操作匹配的存储备份")
	}
	b := copies[n]
	active := r.Directory
	if active == "" {
		active = storageAnchor(profile)
	}
	if StoragePathsOverlap(active, backup) {
		return errors.New("备份与活动环境路径重叠")
	}
	receipt := storageReceipt{Directory: backup, Identity: b.deleteIdentity(), Group: key}
	group := map[string]bool{key: b.source == ""}
	saveLedger := func() error { return writeStorageJSON(filepath.Join(profile, settledStorageFile), ledger) }
	if !missingOnly {
		if old.Action == "deleting" {
			receipt = old
			for k, alias := range ledger.Receipts {
				if k != key && alias.Action == "deleting" && alias.Group == receipt.Group && sameStoragePath(alias.Directory, backup) {
					group[k] = alias.Active
				}
			}
		}
		err = b.withRemovableBackup(profile, active, func(parent, root *os.Root, identity storageBackupIdentity, plan coldPlan, rootOnly bool) error {
			var planBytes []byte
			if old.Action != "deleting" && !rootOnly {
				// Verify prospective aliases on these very handles before
				// persisting one removal intent for the physical directory.
				for _, other := range copies {
					if other.Key == key || other.receipt.Action != "" || !sameStoragePath(other.Directory, backup) || other.identity.DirectoryID != identity.DirectoryID {
						continue
					}
					if _, _, err := other.identity.verify(parent, root, false); err == nil {
						group[other.Key] = other.source == ""
					}
				}
				var err error
				planBytes, receipt.PlanHash, err = plan.encode()
				if err != nil {
					return err
				}
				receipt.PlanSize = int64(len(planBytes))
			}
			receipt.Identity, receipt.Action, receipt.RootOnly = identity, "deleting", rootOnly
			for k, activeRecord := range group {
				receipt.Active = activeRecord
				ledger.Receipts[k] = receipt
			}
			if err := saveLedger(); err != nil {
				return err
			}
			if planBytes != nil {
				return writeStorageBytes(filepath.Join(profile, coldPlanName(key)), planBytes)
			}
			return nil
		})
		if err != nil && !(old.Action == "deleting" && errors.Is(err, os.ErrNotExist)) {
			return err
		}
	}
	if err := confirmMissingStorageBackup(backup, &receipt.Identity); err != nil {
		return err
	}
	// Absence is confirmed. A crash before the terminal ledger write can
	// resume from the durable root-only phase without the payload inventory.
	if err := clearColdPlan(profile, receipt); err != nil {
		return err
	}
	receipt.Action = action
	receipt.RootOnly, receipt.PlanHash, receipt.PlanSize = false, "", 0
	for k, activeRecord := range group {
		receipt.Active = activeRecord
		ledger.Receipts[k] = receipt
	}
	if err := saveLedger(); err != nil {
		return err
	}
	return pruneSettledBackups(profile, &r, ledger)
}

// Complete every published active-index commit while its original keys can
// still be reconstructed. A move or detach would change that namespace.
func pruneSettledBackups(profile string, r *storageRecord, ledger *storageSettlements) error {
	previous := len(r.Backups)
	var removed []string
	r.Backups = slices.DeleteFunc(r.Backups, func(path string) bool {
		k := backupKey("", r.backupOrigin(path), "backup", path, r.BackupIdentities[path])
		receipt := ledger.Receipts[k]
		if !receipt.Active || !sameStoragePath(path, receipt.Directory) || receipt.Action != "delete" && receipt.Action != "unregister" {
			return false
		}
		removed = append(removed, path)
		r.LastDeletedBackup, r.LastBackupAction = receipt.Directory, receipt.Action
		return true
	})
	for _, path := range removed {
		delete(r.CleanBackups, path)
		delete(r.BackupIdentities, path)
		delete(r.BackupOrigins, path)
		delete(r.Continuations, path)
	}
	if len(r.Backups) != previous {
		return writeStorageJSON(filepath.Join(profile, locationFile), r)
	}
	return nil
}

func isLocalStateBackup(profile, path string) bool {
	base := filepath.Base(path)
	return sameStoragePath(filepath.Dir(path), profile) && strings.HasPrefix(base, "state-backup-") && validStorageID(strings.TrimPrefix(base, "state-backup-"))
}

// A nil begin callback requests a read-only preflight. For deletion it must
// durably publish the intent while the verified parent and child are pinned.
func (b StorageBackup) withRemovableBackup(profile, active string, begin func(*os.Root, *os.Root, storageBackupIdentity, coldPlan, bool) error) error {
	path, expected := b.Directory, b.deleteIdentity()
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
	mount, separate, err := expected.verify(parentRoot, root, b.receipt.Action == "deleting")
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
	payload := make([]string, 0, len(children))
	for _, child := range children {
		if !local && child.Name() == storageMarker {
			continue
		}
		if !local && child.Name() != "state" {
			return errors.New("备份目录含有额外文件，请核查并手动清理")
		}
		payload = append(payload, child.Name())
	}
	resume := b.receipt.Action == "deleting"
	plan := make(coldPlan)
	capture := !resume
	if resume && len(payload) != 0 {
		// An older intent had only names, not object identities. It can
		// finish an empty directory but cannot authorize another traversal.
		if b.receipt.RootOnly || b.receipt.PlanHash == "" {
			return errors.New("未完成删除的备份含有未经确认的载荷，请保留并核查后重试")
		}
		plan, err = loadColdPlan(profile, b.receipt)
		if errors.Is(err, os.ErrNotExist) {
			// Intent publication precedes writing its inventory. Replay that
			// boundary only if the entire tree still matches the original hash.
			plan, capture = make(coldPlan), true
		} else if err != nil {
			return err
		}
	}
	if begin != nil || resume {
		for _, name := range payload {
			if err := plan.walk(root, name, name, mount, capture, false); err != nil {
				return err
			}
		}
		if capture {
			if err := plan.bindAliases(root); err != nil {
				return err
			}
		}
	}
	if resume && capture {
		data, hash, err := plan.encode()
		if err != nil || hash != b.receipt.PlanHash || int64(len(data)) != b.receipt.PlanSize {
			return errors.Join(errors.New("删除意图的载荷清单无法核实，已保留剩余文件"), err)
		}
		if begin != nil {
			if err := writeStorageBytes(filepath.Join(profile, coldPlanName(b.receipt.Group)), data); err != nil {
				return err
			}
		}
	}
	if begin == nil {
		return nil
	}
	// Complete older registrations with the actual parent and current
	// mount topology before allowing any unlinks (including the marker).
	expected.ParentDirectoryID, expected.ParentMountID, err = storageIDsAt(parentRoot, ".")
	if err != nil {
		return err
	}
	expected.MountID = mount
	if !resume {
		if err := begin(parentRoot, root, expected, plan, false); err != nil {
			return err
		}
	}
	for _, name := range payload {
		if err := plan.walk(root, name, name, mount, false, true); err != nil {
			return err
		}
	}
	left, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return err
	}
	if len(left) != 0 && (local || len(left) != 1 || left[0].Name() != storageMarker) {
		return errors.New("备份正在接收其他文件，已保留新内容")
	}
	if err := durable.SyncDir(path); err != nil {
		return err
	}
	if !b.receipt.RootOnly {
		if err := begin(parentRoot, root, expected, nil, true); err != nil {
			return err
		}
	}
	if !local && len(left) != 0 {
		if _, _, err := expected.verify(parentRoot, root, false); err != nil {
			return err
		}
		if err := root.Remove(storageMarker); err != nil {
			return err
		}
	}
	current, err := parentRoot.Lstat(base)
	if err != nil || !os.SameFile(pinned, current) {
		return errors.New("存储备份目录已变化")
	}
	root.Close()
	return parentRoot.Remove(base)
}
