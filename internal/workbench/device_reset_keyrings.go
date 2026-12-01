package workbench

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/Lee-xeo/Claude-Cage/internal/cage"
	"github.com/Lee-xeo/Claude-Cage/internal/durable"
	"github.com/Lee-xeo/Claude-Cage/internal/guestprofile"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"github.com/Lee-xeo/Claude-Cage/internal/hostbridge"
)

func (a *localAccount) batchGenerationLocked() string {
	// Older batch writers could exempt scopes without a complete inventory.
	tag := deriveAccountKey(a.key, "Cage device reset keyring generation v2 / inventory 2")
	defer clear(tag)
	return hex.EncodeToString(tag)
}

// The guest can veto retirement by reporting a legacy copy. An entry in its
// inventory never authorizes migration of a scope the host has not approved.
type keyringInventory struct {
	Scopes       []string `json:"scopes"`
	ActiveScopes []string `json:"active_scopes"`
}

func (s *Server) keyringHistory(ctx context.Context, generation, batch string) (keyringInventory, error) {
	raw, err := s.guestResetRPC(ctx, map[string]any{"action": "keyring_history", "generation": generation, "batch": batch})
	if err != nil {
		return keyringInventory{}, err
	}
	var receipt struct {
		Version           int
		Generation, Batch string
		keyringInventory
	}
	if len(raw) > accountRecordLimit || !decodeArchiveReceipt(raw, &receipt) || receipt.Version != 1 || receipt.Generation != generation || receipt.Batch != batch || receipt.Scopes == nil {
		return keyringInventory{}, errors.New("缺少可恢复批次密钥代际的持久化回执")
	}
	for _, scope := range receipt.Scopes {
		if !validKeyringScope(scope) || strings.HasPrefix(scope, "app:") {
			return keyringInventory{}, errors.New("设备重置批次报告了无效的密钥环作用域")
		}
	}
	for _, scope := range receipt.ActiveScopes {
		if !validKeyringScope(scope) {
			return keyringInventory{}, errors.New("活动 Desktop 盘点含无效的密钥环作用域")
		}
	}
	return receipt.keyringInventory, nil
}

func (s *Server) runGuestDeviceReset(ctx context.Context, request map[string]any) ([]byte, error) {
	if request["action"] == "inspect" || s.account == nil {
		return s.guestResetRPC(ctx, request)
	}
	var raw []byte
	a := s.account
	err := s.withArchiveHistory(func() error {
		generation, migration, epoch, err := s.archiveAccountState()
		if err != nil {
			return err
		}
		if request["action"] == "reset" && migration != nil {
			known, err := legacyDesktopScopes(filepath.Dir(a.path))
			if err != nil {
				return err
			}
			known = append(known, migration.Known...)
			clean := make([]string, 0)
			for _, scope := range known {
				if !strings.HasPrefix(scope, "app:") && slices.Contains(migration.Settled, scope) {
					clean = append(clean, scope)
				}
			}
			slices.Sort(clean)
			request["generation"], request["clean_scopes"] = generation, slices.Compact(clean)
			if migration.ActiveCleanGeneration != "" {
				a.mu.Lock()
				if a.epoch != epoch || epoch.Err() != nil {
					a.mu.Unlock()
					return errors.New("账户已锁定，请重新登录")
				}
				r := *a.record
				m := *r.DesktopMigration
				m.ActiveCleanGeneration = ""
				r.DesktopMigration = &m
				err = a.saveRecord(&r)
				a.mu.Unlock()
				if err != nil {
					return err
				}
			}
		}
		if request["action"] == "restore" && migration != nil {
			batch, _ := request["batch"].(string)
			inventory, err := s.keyringHistory(ctx, generation, batch)
			if err != nil {
				return err
			}
			scopes := inventory.Scopes
			if err = a.armRestoredScopes(epoch, scopes); err != nil {
				return err
			}
			// No move is allowed if the manifest/roster changed since preflight.
			request["generation"], request["restore_scopes"] = generation, scopes
		}
		raw, err = s.guestResetRPC(ctx, request)
		if err != nil || migration == nil {
			return err
		}
		a.mu.Lock()
		empty := a.record.DesktopMigration != nil && len(a.record.DesktopMigration.Pending) == 0
		a.mu.Unlock()
		if empty {
			return a.settleDesktopScope(ctx, epoch, "", s.keyringHistory)
		}
		return nil
	})
	return raw, err
}

func (a *localAccount) armRestoredScopes(epoch context.Context, scopes []string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.epoch != epoch || epoch == nil || epoch.Err() != nil {
		return errors.New("账户已锁定，请重新登录")
	}
	m := *a.record.DesktopMigration
	known, err := legacyDesktopScopes(filepath.Dir(a.path))
	if err != nil {
		return err
	}
	known = append(known, m.Known...)
	known = append(known, m.Pending...)
	pending := slices.Clone(m.Pending)
	for _, scope := range scopes {
		// The single default instance is a fixed product identity. Other
		// instances require a local roster entry or a retained host identity.
		if scope != "default" && !slices.Contains(known, scope) {
			return errors.New("恢复批次的 Desktop 身份尚未在宿主登记，已保留批次和迁移凭据")
		}
		pending = append(pending, scope)
	}
	slices.Sort(pending)
	m.Pending = slices.Compact(pending)
	if len(scopes) != 0 {
		m.ActiveCleanGeneration = ""
		m.Settled = slices.DeleteFunc(slices.Clone(m.Settled), func(scope string) bool { return slices.Contains(scopes, scope) })
	}
	if slices.Equal(m.Settled, a.record.DesktopMigration.Settled) && m.ActiveCleanGeneration == a.record.DesktopMigration.ActiveCleanGeneration && slices.Equal(m.Pending, a.record.DesktopMigration.Pending) {
		return a.withDiskRecord(func() error { return nil })
	}
	r := *a.record
	r.DesktopMigration = &m
	return a.saveRecord(&r)
}

// All callers that can publish or consume an archive take the same profile
// history lock as active collection migration. Never hold account.mu during
// an RPC, service stop, or environment startup.
func (s *Server) withArchiveHistory(fn func() error) error {
	path := filepath.Join(s.profile, "account.json")
	if s.account != nil {
		path = s.account.path
	}
	return host.WithPrivateLock(path+".desktop-history.lock", fn)
}

func (s *Server) archiveGuestReady() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ready && !s.closing
}

func (s *Server) archiveAccountState() (generation string, migration *desktopMigration, epoch context.Context, err error) {
	a := s.account
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	err = a.withDiskRecord(func() error {
		if a.record == nil {
			return nil
		}
		migration, epoch = a.record.DesktopMigration, a.epoch
		if migration != nil && len(a.key) != 32 {
			return errors.New("请先解锁 Cage，再操作整机归档")
		}
		if a.record.Version == accountVersion && len(a.key) == 32 {
			generation = a.batchGenerationLocked()
		}
		return nil
	})
	return
}

func (s *Server) archiveKeyringState(ctx context.Context, probe bool) (deviceResetArchive, error) {
	generation, migration, epoch, err := s.archiveAccountState()
	stamp := deviceResetArchive{KeyGeneration: generation}
	if err != nil {
		return stamp, err
	}
	if migration != nil && probe && len(migration.Pending) == 0 && migration.ActiveCleanGeneration != generation && s.archiveGuestReady() {
		inventory, err := s.keyringHistory(ctx, generation, "")
		if ctx.Err() != nil {
			return stamp, ctx.Err()
		}
		if err == nil {
			m := *migration
			if err := m.recordInventory(s.profile, generation, inventory); err != nil {
				return stamp, err
			}
			a := s.account
			a.mu.Lock()
			if a.epoch != epoch || epoch.Err() != nil {
				a.mu.Unlock()
				return stamp, errors.New("账户已锁定，请重新登录")
			}
			r := *a.record
			r.DesktopMigration = &m
			err = a.saveRecord(&r)
			a.mu.Unlock()
			if err != nil {
				return stamp, err
			}
			migration = &m
		}
	}
	if generation != "" && (migration == nil || migration.InventoryVersion == 2 && !migration.InventoryPending && migration.ActiveCleanGeneration == generation) {
		stamp.InventoryVersion, stamp.CleanKeyrings = 2, true
		return stamp, nil
	}
	scopes, err := legacyDesktopScopes(s.profile)
	if err != nil {
		return stamp, err
	}
	scopes = append(scopes, "default")
	if migration != nil {
		scopes = append(scopes, migration.Known...)
		scopes = append(scopes, migration.Pending...)
	}
	slices.Sort(scopes)
	stamp.LegacyScopes = slices.Compact(scopes)
	return stamp, nil
}

func (m deviceResetArchive) cleanFor(generation string) bool {
	if m.ContainerArchiveID != "" && m.ContainerEngineID == "" {
		return false
	}
	if m.RuntimeKind == "container" && m.ContainerArchiveID != "" && m.ContainerEngineID == "" {
		return false
	}
	return m.InventoryVersion == 2 && generation != "" && m.State == "ready" && m.CleanKeyrings && m.KeyGeneration == generation
}

func (s *Server) armArchiveKeyrings(manifest deviceResetArchive) error {
	a := s.account
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.withDiskRecord(func() error {
		if a.record == nil || a.record.DesktopMigration == nil {
			return nil
		}
		if len(a.key) != 32 {
			return errors.New("请先解锁 Cage，再还原整机归档")
		}
		if manifest.cleanFor(a.batchGenerationLocked()) {
			return nil
		}
		m := *a.record.DesktopMigration
		pending, err := legacyDesktopScopes(s.profile)
		if err != nil {
			return err
		}
		pending = append(pending, "default")
		pending = append(pending, m.Known...)
		pending = append(pending, m.Pending...)
		pending = append(pending, manifest.LegacyScopes...)
		slices.Sort(pending)
		m.Pending = slices.Compact(pending)
		m.Known = slices.Clone(m.Pending)
		m.Settled = nil
		m.InventoryPending = m.InventoryPending || manifest.InventoryVersion < 2
		m.ActiveCleanGeneration = ""
		r := *a.record
		r.DesktopMigration = &m
		return a.publishRecord(&r)
	})
}

// state may itself be a registered external storage volume. Only its verified
// anchor can be followed. Everything below it is opened relative to that root.
func withHostArchiveRoot(profile string, fn func(*os.Root) error) error {
	state := filepath.Join(profile, "state")
	if _, e := os.Lstat(filepath.Join(profile, "environment-storage-pending.json")); !os.IsNotExist(e) {
		if e != nil {
			return e
		}
		return errors.New("环境存储迁移尚未确认，请完成后重试")
	}
	_, configErr := os.Lstat(filepath.Join(profile, "environment-storage.json"))
	if configErr != nil && !os.IsNotExist(configErr) {
		return configErr
	}
	var custom bool
	if configErr == nil {
		loc, err := cage.GetStorageLocation(profile)
		if err != nil {
			return err
		}
		custom = loc.Custom
	}
	anchor, err := os.Lstat(state)
	if os.IsNotExist(err) && !custom {
		if err = durable.SyncDir(profile); err != nil {
			return err
		}
		if err = fn(nil); err != nil {
			return err
		}
		if _, e := os.Lstat(state); !os.IsNotExist(e) {
			if e != nil {
				return e
			}
			return errors.New("环境存储已变化，请重试")
		}
		return nil
	}
	if err != nil {
		return err
	}
	if anchor.Mode().Type() != os.ModeDir && !custom {
		return errors.New("整机归档的存储锚点未经验证")
	}
	parent, err := os.OpenRoot(state)
	if err != nil {
		return err
	}
	defer parent.Close()
	if err = withArchiveDirectory(parent, "device-reset-archives", fn); err != nil {
		return err
	}
	current, err := os.Stat(state)
	if err != nil {
		return err
	}
	pinned, err := parent.Stat(".")
	if err != nil {
		return err
	}
	if !os.SameFile(current, pinned) {
		return errors.New("环境存储已变化，请重试")
	}
	return nil
}

func withArchiveDirectory(parent *os.Root, name string, fn func(*os.Root) error) error {
	before, err := parent.Lstat(name)
	var root *os.Root
	if err == nil {
		if before.Mode().Type() != os.ModeDir {
			return errors.New("整机归档根目录身份无效")
		}
		root, err = parent.OpenRoot(name)
		if err != nil {
			return err
		}
		defer root.Close()
		pinned, e := root.Stat(".")
		if e != nil {
			return e
		}
		if !os.SameFile(before, pinned) {
			return errors.New("整机归档根目录已变化")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err = fn(root); err != nil {
		return err
	}
	if root != nil {
		if err = durable.SyncDir(root.Name()); err != nil {
			return err
		}
	}
	if err = durable.SyncDir(parent.Name()); err != nil {
		return err
	}
	after, err := parent.Lstat(name)
	if before != nil && (err != nil || !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime())) ||
		before == nil && !os.IsNotExist(err) {
		return errors.New("整机归档清单已变化，请重试")
	}
	return nil
}

var errHostArchiveAbsent = errors.New("未找到指定的旧环境归档")

// A retirement certificate must have one unambiguous spelling and value for
// each top-level field. Older manifests simply lack the generation fields.
func decodeArchiveReceipt(raw []byte, dest any) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return false
	}
	seen := map[string]bool{}
	for d.More() {
		token, err := d.Token()
		name, ok := token.(string)
		if err != nil || !ok || name == "" || strings.Trim(name, "abcdefghijklmnopqrstuvwxyz_") != "" || seen[name] {
			return false
		}
		seen[name] = true
		var value json.RawMessage
		if err = d.Decode(&value); err != nil {
			return false
		}
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(dest) == nil && d.Decode(new(any)) == io.EOF
}

func validateArchiveManifest(m deviceResetArchive, id string) error {
	if m.DiagnosticError != "" || m.ID != id || (m.State != "ready" && m.State != "staging" && m.State != "deleting") ||
		m.State == "deleting" && (m.RuntimeKind != "container" || m.ContainerArchiveID == "" || m.ContainerEngineID == "" || m.HasBaseTemplate || m.HasBaseVersion || m.HasBaseBuiltBy || m.HasInstance) ||
		((m.State == "deleting" && m.HasGuestProfile) != (m.DeleteProfileHash != "")) || m.DeleteProfileHash != "" && !validClaudeSubject(m.DeleteProfileHash) ||
		m.DeleteReplacementID != "" && (m.State != "deleting" || m.DeleteReplacementID == m.ContainerEngineID || strings.ContainsAny(m.DeleteReplacementID, "/\\:\x00") || strings.IndexFunc(m.DeleteReplacementID, unicode.IsSpace) != -1) ||
		m.InventoryVersion < 0 || m.InventoryVersion > 2 || m.KeyGeneration != "" && !validClaudeSubject(m.KeyGeneration) ||
		m.CleanKeyrings && (!validClaudeSubject(m.KeyGeneration) || len(m.LegacyScopes) != 0) ||
		m.InstanceName != "" && (!filepath.IsLocal(m.InstanceName) || filepath.Base(m.InstanceName) != m.InstanceName || m.InstanceName == "." || strings.ContainsAny(m.InstanceName, "/\\:")) ||
		m.ContainerArchiveID != "" && (m.ContainerArchiveID != id || m.RuntimeKind != "container") ||
		m.ContainerEngineID != "" && (m.ContainerArchiveID == "" || strings.ContainsAny(m.ContainerEngineID, "/\\:\x00") ||
			strings.IndexFunc(m.ContainerEngineID, unicode.IsSpace) != -1) {
		return errors.New("整机归档清单无效")
	}
	switch m.RuntimeKind {
	case "container":
		if m.State == "ready" && m.ContainerArchiveID == "" && (!m.HasGuestProfile || m.HasInstance || m.HasBaseTemplate || m.HasBaseVersion || m.HasBaseBuiltBy) {
			return errors.New("归档容器身份无效")
		}
	case "qemu", "vz", "lima", "wsl2":
	default:
		return errors.New("整机归档运行类型无效")
	}
	for _, scope := range m.LegacyScopes {
		if !validKeyringScope(scope) {
			return errors.New("整机归档密钥环作用域无效")
		}
	}
	return nil
}

func readHostArchive(root *os.Root, id string) (deviceResetArchive, error) {
	var m deviceResetArchive
	if !deviceResetIDPattern.MatchString(id) {
		return m, errors.New("整机归档标识无效")
	}
	if root == nil {
		return m, errHostArchiveAbsent
	}
	entry, err := root.Lstat(id)
	if os.IsNotExist(err) {
		return m, errHostArchiveAbsent
	}
	if err != nil {
		return m, err
	}
	if entry.Mode().Type() != os.ModeDir {
		return m, errors.New("整机归档含有非目录项")
	}
	child, err := root.OpenRoot(id)
	if err != nil {
		return m, err
	}
	defer child.Close()
	pinned, err := child.Stat(".")
	if err != nil {
		return m, err
	}
	if !os.SameFile(entry, pinned) {
		return m, errors.New("整机归档目录已变化")
	}
	raw, _, err := hostbridge.ReadPluginFile(child, "manifest.json", accountRecordLimit)
	if os.IsNotExist(err) {
		return m, errors.New("整机归档尚无可验证的清单")
	}
	if err != nil {
		return m, err
	}
	if !decodeArchiveReceipt(raw, &m) {
		return m, errors.New("整机归档清单无效")
	}
	if err := validateArchiveManifest(m, id); err != nil {
		return m, err
	}
	if m.State == "ready" {
		members, err := fs.ReadDir(child.FS(), ".")
		if err != nil {
			return m, err
		}
		expected := map[string]bool{"manifest.json": true, "lima-instance": m.HasInstance, "lima-base": m.HasBaseTemplate,
			"base-version": m.HasBaseVersion, "base-built-by": m.HasBaseBuiltBy, "guest-profile.json": m.HasGuestProfile}
		for _, member := range members {
			name := member.Name()
			entry, err := child.Lstat(name)
			if err != nil {
				return m, err
			}
			kind := entry.Mode().Type()
			dir := name == "lima-instance" || name == "lima-base"
			if !expected[name] || dir && kind != os.ModeDir || !dir && !entry.Mode().IsRegular() {
				return m, errors.New("整机归档载荷或目录类型无效")
			}
			if name == guestprofile.Filename && m.RuntimeKind == "container" && m.ContainerArchiveID == "" {
				raw, _, err := hostbridge.ReadPluginFile(child, name, 8192)
				var p guestprofile.Profile
				if err != nil || !decodeArchiveReceipt(raw, &p) || p.Validate() != nil {
					return m, errors.New("归档中的客机配置无效")
				}
			}
			delete(expected, name)
		}
		for _, required := range expected {
			if required {
				return m, errors.New("整机归档载荷缺失")
			}
		}
	}
	after, err := root.Lstat(id)
	if err != nil {
		return m, err
	}
	if !os.SameFile(entry, after) || !entry.ModTime().Equal(after.ModTime()) {
		return m, errors.New("整机归档清单已变化")
	}
	return m, nil
}

func inspectArchiveGeneration(generation string, clean *bool) func(*os.Root) error {
	return func(root *os.Root) error {
		if root == nil {
			return nil
		}
		entries, err := fs.ReadDir(root.FS(), ".")
		if err != nil {
			return err
		}
		for _, e := range entries {
			m, err := readHostArchive(root, e.Name())
			if err != nil {
				return err
			}
			if !m.cleanFor(generation) {
				*clean = false
			}
		}
		return nil
	}
}

func activeHostArchivesClean(profile, generation string) (bool, error) {
	clean := true
	err := withHostArchiveRoot(profile, inspectArchiveGeneration(generation, &clean))
	return clean && err == nil, err
}

func hostArchivesClean(profile, generation string) (bool, error) {
	clean := true
	inspect := inspectArchiveGeneration(generation, &clean)
	err := cage.WithStorageHistory(profile, func(copies []cage.StorageBackup) error {
		if err := withHostArchiveRoot(profile, inspect); err != nil {
			return err
		}
		for _, backup := range copies {
			if generation == "" || backup.CleanGeneration != generation {
				clean = false
				continue
			}
			if err := backup.WithVerifiedRoot(func(root *os.Root) error { return inspectColdArchiveCatalog(root, inspect) }); err != nil {
				return err
			}
		}
		return nil
	})
	return clean && err == nil, err
}

func inspectColdArchiveCatalog(root *os.Root, inspect func(*os.Root) error) error {
	// The original local state is backed up directly. External locations
	// wrap state in a subdirectory. Inspect both if both exist.
	if err := withArchiveDirectory(root, "device-reset-archives", inspect); err != nil {
		return err
	}
	return withArchiveDirectory(root, "state", func(state *os.Root) error {
		if state == nil {
			return nil
		}
		return withArchiveDirectory(state, "device-reset-archives", inspect)
	})
}

func (s *Server) hostArchive(id string) (deviceResetArchive, error) {
	var m deviceResetArchive
	err := withHostArchiveRoot(s.profile, func(root *os.Root) (err error) { m, err = readHostArchive(root, id); return err })
	return m, err
}
