package workbench

import (
	"bytes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Lee-xeo/Claude-Cage/internal/durable"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"github.com/Lee-xeo/Claude-Cage/internal/hostbridge"
)

const accountVersion = 2
const accountRecordLimit = 256 << 10
const retiredDomain = "Cage retired Desktop keyrings v2"

func accountKeyDomain(version int) []byte {
	if version == 1 {
		return []byte("Cage local account v1")
	}
	return []byte("Cage local account v2")
}

// Bind non-password grants to their generation format as well. A v1
// device or recovery envelope cannot be transplanted into a v2 record.
func grantDomain(version int, purpose string) []byte {
	if version == 1 {
		return []byte(purpose)
	}
	return []byte("Cage local grant v2\x00" + purpose)
}

type accountSecretFile struct {
	name, domain string
	limit        int
}

var vaultFile = accountSecretFile{"password-vault.json", vaultDomain, vaultLimit}
var pluginFile = accountSecretFile{pluginSecretsFile, pluginSecretsDomain, pluginSecretsLimit}

func deriveAccountKey(root []byte, domain string) []byte {
	mac := hmac.New(sha256.New, root)
	mac.Write([]byte(domain))
	return mac.Sum(nil)
}

func accountCipher(root []byte, domain string) (cipher.AEAD, error) {
	key := deriveAccountKey(root, domain)
	defer clear(key)
	return deviceAEAD(key)
}

func sealAccountData(root []byte, domain string, plain []byte) (vaultEnvelope, error) {
	aead, err := accountCipher(root, domain)
	if err != nil {
		return vaultEnvelope{}, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return vaultEnvelope{}, err
	}
	return vaultEnvelope{1, nonce, aead.Seal(nil, nonce, plain, []byte(domain))}, nil
}

func openAccountData(root []byte, domain string, sealed vaultEnvelope) ([]byte, error) {
	aead, err := accountCipher(root, domain)
	if err != nil {
		return nil, err
	}
	if sealed.Version != 1 || len(sealed.Nonce) != aead.NonceSize() {
		return nil, errors.New("本地机密信封格式无效")
	}
	return aead.Open(nil, sealed.Nonce, sealed.Data, []byte(domain))
}

func (f accountSecretFile) open(key, raw []byte, data any) ([]byte, error) {
	var sealed vaultEnvelope
	if json.Unmarshal(raw, &sealed) != nil {
		return nil, fmt.Errorf("%s 文件损坏", f.name)
	}
	plain, err := openAccountData(key, f.domain, sealed)
	if err != nil {
		return nil, fmt.Errorf("%s 无法解密", f.name)
	}
	if len(plain) > f.limit || json.Unmarshal(plain, data) != nil {
		clear(plain)
		return nil, fmt.Errorf("%s 内容无效", f.name)
	}
	return plain, nil
}

func (f accountSecretFile) read(dir string, key []byte, data any) error {
	raw, err := host.ReadPrivateBytes(filepath.Join(dir, f.name), f.limit*2)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	plain, err := f.open(key, raw, data)
	clear(plain)
	return err
}

func (f accountSecretFile) save(dir string, key []byte, data any) error {
	plain, err := json.Marshal(data)
	if err != nil {
		return err
	}
	defer clear(plain)
	if len(plain) > f.limit {
		return fmt.Errorf("%s 容量已满", f.name)
	}
	sealed, err := sealAccountData(key, f.domain, plain)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(sealed)
	if err != nil {
		return err
	}
	return host.ReplacePrivate(filepath.Join(dir, f.name), raw, nil)
}

// The account and its two encrypted stores share a cross-process commit lock.
// A controller with an older record cannot restore grants or write with a retired key.
func (a *localAccount) withDiskRecord(fn func() error) error {
	return host.WithPrivateLock(a.path+".lock", func() error {
		var digest [32]byte
		raw, err := host.ReadPrivateBytes(a.path, accountRecordLimit)
		if err == nil {
			digest = sha256.Sum256(raw)
		} else if !os.IsNotExist(err) {
			return err
		}
		if a.diskDigest != digest {
			return errors.New("本地账户已由其他操作更新，请重新打开工作台")
		}
		if a.needsSync {
			if err := durable.SyncDir(filepath.Dir(a.path)); err != nil {
				return err
			}
			a.needsSync = false
		}
		return fn()
	})
}

func (a *localAccount) saveRecord(record *accountRecord) error {
	return a.withDiskRecord(func() error { return a.publishRecord(record) })
}

// Caller holds the disk lock. Even a failed directory sync can publish a name.
func (a *localAccount) publishRecord(record *accountRecord) error {
	raw, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	if len(raw) > accountRecordLimit {
		return errors.New("本地账户记录过大")
	}
	published, err := host.ReplacePrivateWithResult(a.path, raw, nil)
	if published {
		a.diskDigest = sha256.Sum256(raw)
		a.record = record
		a.needsSync = err != nil
	}
	return err
}

type accountRekeyFile struct {
	Name   string   `json:"name"`
	Before [32]byte `json:"before"`
	After  [32]byte `json:"after"`
}

type desktopMigration struct {
	ActiveCleanGeneration string        `json:"active_clean_generation,omitempty"`
	InventoryPending      bool          `json:"inventory_pending,omitempty"`
	Settled               []string      `json:"settled,omitempty"`
	InventoryVersion      int           `json:"inventory_version,omitempty"`
	Retired               vaultEnvelope `json:"retired"`
	Pending               []string      `json:"pending"`
	Known                 []string      `json:"known,omitempty"`
}

func validateAccountMigration(r *accountRecord) error {
	if r.Version == 1 && (r.RecoveryReissueRequired || r.DesktopMigration != nil || len(r.Rekey) > 0) {
		return errors.New("账户密钥迁移版本无效")
	}
	seen := map[string]bool{}
	for _, file := range r.Rekey {
		if (file.Name != vaultFile.name && file.Name != pluginFile.name) || seen[file.Name] {
			return errors.New("账户轮换文件记录无效")
		}
		seen[file.Name] = true
	}
	if m := r.DesktopMigration; m != nil {
		if m.ActiveCleanGeneration != "" && (!validClaudeSubject(m.ActiveCleanGeneration) || len(m.Pending) != 0 || m.InventoryPending) {
			return errors.New("Desktop 活动代际记录无效")
		}
		if m.InventoryVersion < 0 || m.InventoryVersion > 2 || m.Retired.Version != 1 || len(m.Retired.Nonce) != 12 || len(m.Retired.Data) != base64.RawStdEncoding.EncodedLen(32)+16 {
			return errors.New("Desktop 密钥环迁移记录无效")
		}
		for _, scope := range m.Known {
			if !validKeyringScope(scope) {
				return errors.New("Desktop 历史作用域无效")
			}
		}
		for _, scope := range m.Settled {
			if !validKeyringScope(scope) || seen[scope] {
				return errors.New("Desktop 已核验作用域无效")
			}
			seen[scope] = true
		}
		for _, scope := range m.Pending {
			if !validKeyringScope(scope) || seen[scope] {
				return errors.New("Desktop 密钥环作用域无效")
			}
			seen[scope] = true
		}
	}
	return nil
}

// The pinned plugin file is opened with read/write/delete sharing on Windows.
// An exclusive handle can still deny a read. Retry the entire inventory and
// never publish a rotation based on a partial scan.
func legacyDesktopScopes(dir string) ([]string, error) {
	deadline := time.Now().Add(500 * time.Millisecond)
	for {
		scopes, err := readLegacyDesktopScopes(dir)
		if !host.SharingConflict(err) || !time.Now().Before(deadline) {
			return scopes, err
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func readLegacyDesktopScopes(dir string) ([]string, error) {
	list, err := (&Server{profile: dir}).loadClaudeAccounts()
	if err != nil {
		return nil, err
	}
	var scopes []string
	add := func(id string) {
		if !validDesktopInstance(id) || list.DesktopRedirects[id] != "" || id == "default" && list.DefaultDesktopRemoved {
			return
		}
		scope := "account:" + id
		if id == "default" {
			scope = id
		}
		scopes = append(scopes, scope)
	}
	// Older Desktop versions could create the default collection before
	// the host learned an account identity or assigned it a label.
	add("default")
	for _, acct := range list.Accounts {
		id := acct.DesktopInstanceID
		if id == "" && (acct.DesktopStatus != "" || acct.DesktopDedicatedNetwork) {
			id = acct.ID
		}
		add(id)
	}
	add(list.PendingDesktop)
	for id := range list.DesktopLabels {
		add(id)
	}
	for _, id := range list.DesktopRedirects {
		add(id)
	}
	// Read both the active directory and the archive. A concurrent
	// installer can move a manifest between them, so the caller serializes
	// the inventory with set-aside on the profile lock.
	for _, collection := range []string{"plugins", "plugins-removed"} {
		apps, err := legacyPluginScopes(filepath.Join(dir, collection))
		if err != nil {
			return nil, err
		}
		scopes = append(scopes, apps...)
	}
	slices.Sort(scopes)
	return slices.Compact(scopes), nil
}

func legacyPluginScopes(plugins string) ([]string, error) {
	before, err := os.Lstat(plugins)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if before.Mode().Type() != os.ModeDir {
		return nil, errors.New("无法确认插件目录的身份")
	}
	root, err := os.OpenRoot(plugins)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	var scopes []string
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("插件目录含链接，无法确认 Desktop 清单：%s", entry.Name())
		}
		if !entry.IsDir() {
			if filepath.Base(plugins) == "plugins-removed" {
				return nil, fmt.Errorf("归档插件目录项无效：%s", entry.Name())
			}
			continue
		}
		// Read metadata only. A valid host plugin is inapplicable regardless
		// of whether runtime policy would permit executing its program.
		m, err := hostbridge.LoadCatalogManifest(root, entry.Name())
		if errors.Is(err, os.ErrNotExist) && filepath.Base(plugins) != "plugins-removed" {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("无法确认插件 %s 的 Desktop 清单：%w", entry.Name(), err)
		}
		expected := m.Name
		if filepath.Base(plugins) == "plugins-removed" {
			suffix, ok := strings.CutPrefix(entry.Name(), m.Name+"-")
			if _, parseErr := time.Parse(pluginArchiveTime, suffix); !ok || parseErr != nil {
				return nil, fmt.Errorf("归档插件 %s 的清单标识不匹配", entry.Name())
			}
			expected = m.Name + "-" + suffix
		}
		if expected != entry.Name() || m.Name == "use-cage" && m.Kind == hostbridge.KindGuest {
			return nil, fmt.Errorf("插件 %s 的清单标识不匹配", entry.Name())
		}
		if m.Kind != hostbridge.KindGuest || m.Contributes == nil {
			continue
		}
		for _, app := range m.Contributes.DesktopApps {
			scopes = append(scopes, "app:"+desktopAppInstance(m.Name, app.ID))
		}
	}
	after, err := os.Lstat(plugins)
	if err != nil {
		return nil, err
	}
	pinned, err := root.Stat(".")
	if err != nil {
		return nil, err
	}
	if !os.SameFile(before, pinned) || !os.SameFile(after, pinned) || !before.ModTime().Equal(pinned.ModTime()) {
		return nil, errors.New("插件目录在密钥轮换期间发生变化，请重试")
	}
	return scopes, nil
}

func (a *localAccount) withLegacyHistory(fn func() error) error {
	a.mu.Lock()
	legacy := a.record != nil && a.record.Version == 1
	a.mu.Unlock()
	if legacy {
		return host.WithPrivateLock(a.path+".desktop-history.lock", fn)
	}
	return fn()
}

// Publish the sealed new generation only after authenticating both old stores
// and verifying their replacements. The account is the durable roll-forward
// record. Its staged files contain only ciphertext encrypted with the new key.
func (a *localAccount) rotateLegacy(old []byte, password string, reset bool) (fresh []byte, err error) {
	fresh = make([]byte, 32)
	if _, err = rand.Read(fresh); err != nil {
		return nil, err
	}
	err = a.withDiskRecord(func() error {
		dir := filepath.Dir(a.path)
		scopes, err := legacyDesktopScopes(dir)
		if err != nil {
			return err
		}
		record := *a.record
		record.Version = accountVersion
		record.TrustedUnlock = nil
		record.Devices = nil
		record.RequireAuthentication = reset
		if reset {
			record.TrustedDevice = ""
		}
		if err = sealAccountKey(&record, password, fresh); err != nil {
			return err
		}
		checkKey, err := openAccountKey(&record, password)
		verified := err == nil && hmac.Equal(checkKey, fresh)
		clear(checkKey)
		if !verified {
			return errors.New("轮换后的账户封装验证失败")
		}
		// Every legacy recovery grant wraps the retired key. Only a verified
		// native recovery action may issue the next plaintext credential.
		record.RecoveryReissueRequired = record.Recovery != nil || reset
		record.Recovery = nil
		// An offline guest may still hold a recoverable batch even without any active scopes.
		{
			retired := base64.RawStdEncoding.AppendEncode(nil, old)
			defer clear(retired)
			sealed, err := sealAccountData(fresh, retiredDomain, retired)
			if err != nil {
				return err
			}
			record.DesktopMigration = &desktopMigration{InventoryVersion: 2, InventoryPending: true, Retired: sealed, Pending: scopes, Known: slices.Clone(scopes)}
		}
		var candidates [][]byte
		for _, file := range []accountSecretFile{vaultFile, pluginFile} {
			raw, err := host.ReadPrivateBytes(filepath.Join(dir, file.name), file.limit*2)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return err
			}
			var decoded any = new(vaultData)
			if file == pluginFile {
				decoded = new(map[string]map[string]string)
			}
			plain, err := file.open(old, raw, decoded)
			if err != nil {
				return err
			}
			sealed, err := sealAccountData(fresh, file.domain, plain)
			if err != nil {
				clear(plain)
				return err
			}
			next, err := json.Marshal(sealed)
			if err == nil {
				check, openErr := file.open(fresh, next, decoded)
				if openErr != nil || !bytes.Equal(check, plain) {
					err = errors.New("无法验证轮换后的本地机密")
				}
				clear(check)
			}
			clear(plain)
			if err != nil {
				return err
			}
			record.Rekey = append(record.Rekey, accountRekeyFile{file.name, sha256.Sum256(raw), sha256.Sum256(next)})
			candidates = append(candidates, next)
		}
		for i, file := range record.Rekey {
			if err = host.ReplacePrivate(filepath.Join(dir, file.Name+".rekey"), candidates[i], nil); err != nil {
				return err
			}
		}
		err = a.publishRecord(&record)
		if err != nil {
			return err
		}
		return a.finishRekeyLocked()
	})
	if err != nil {
		clear(fresh)
		return nil, err
	}
	return fresh, nil
}

func (a *localAccount) resumeRekey() error {
	if a.record == nil || len(a.record.Rekey) == 0 {
		return nil
	}
	return a.withDiskRecord(a.finishRekeyLocked)
}

func (a *localAccount) finishRekeyLocked() error {
	if len(a.record.Rekey) == 0 {
		return nil
	}
	dir := filepath.Dir(a.path)
	for _, file := range a.record.Rekey {
		limit := vaultLimit * 2
		if file.Name == pluginSecretsFile {
			limit = pluginSecretsLimit * 2
		}
		path := filepath.Join(dir, file.Name)
		raw, err := host.ReadPrivateBytes(path, limit)
		if err != nil {
			return err
		}
		switch sha256.Sum256(raw) {
		case file.Before:
			next, err := host.ReadPrivateBytes(path+".rekey", limit)
			if err != nil {
				return err
			}
			if sha256.Sum256(next) != file.After {
				return errors.New("暂存的账户机密校验失败")
			}
			if err = host.ReplacePrivate(path, next, nil); err != nil {
				return err
			}
		case file.After:
			if err = durable.SyncDir(dir); err != nil {
				return err
			}
		default:
			return errors.New("账户机密在轮换中发生变化，请从备份恢复")
		}
		if err = os.Remove(path + ".rekey"); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	next := *a.record
	next.Rekey = nil
	if err := a.publishRecord(&next); err != nil {
		return err
	}
	a.record = &next
	return nil
}
