package workbench

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"al.essio.dev/pkg/shellescape"
	"github.com/Lee-xeo/Claude-Cage/internal/cage"
	"github.com/Lee-xeo/Claude-Cage/internal/diagnostics"
	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"golang.org/x/crypto/cryptobyte"
)

const keyringLimit = 16 << 20
const keyringMagic = "GnomeKeyring\n\r\x00\n"

//go:embed desktop-keyring.py
var desktopKeyringSource string

//go:embed desktop-keyring-users.py
var desktopKeyringUsers string

var desktopKeyringIO = "WRITER_CHECK = " + strconv.Quote(desktopKeyringUsers) + "\n" + desktopKeyringSource

func validKeyringScope(scope string) bool {
	kind, id, ok := strings.Cut(scope, ":")
	return scope == "default" || ok && (kind == "account" || kind == "app") && validClaudeID(id)
}

func (a *localAccount) scopedKeyLocked(scope string) ([]byte, error) {
	if len(a.key) != 32 || a.record == nil || a.record.Version != accountVersion || len(a.record.Rekey) != 0 {
		return nil, errors.New("请先登录 Cage 并完成宿主密钥升级，再打开 Desktop")
	}
	if !validKeyringScope(scope) {
		return nil, errors.New("Desktop 密钥环作用域无效")
	}
	key := deriveAccountKey(a.key, "Cage guest Desktop keyring v2\x00"+scope)
	defer clear(key)
	return base64.RawStdEncoding.AppendEncode(nil, key), nil
}

// GNOME's binary login collection v0 uses iterated SHA-256, AES-128-CBC
// and an MD5 checksum inside the ciphertext. Preserve all item metadata and
// secret bytes, including attributes unknown to this version of Cage.
type loginKeyring struct {
	rounds           uint32
	salt, ciphertext []byte
}

func readKeyringString(s *cryptobyte.String) bool {
	var size uint32
	return s.ReadUint32(&size) && (size == 0xffffffff || uint64(size) <= uint64(len(*s)) && s.Skip(int(size)))
}

func parseLoginKeyring(raw []byte) (loginKeyring, error) {
	invalid := errors.New("已有 Desktop 密钥环格式不受支持或损坏，原文件已保留")
	var k loginKeyring
	var items, size uint32
	s := cryptobyte.String(raw)
	const v0Header = keyringMagic + "\x00\x00\x00\x00" // major, minor, cipher and hash IDs
	if len(raw) > keyringLimit || !bytes.HasPrefix(raw, []byte(v0Header)) {
		return k, invalid
	}
	s = s[len(v0Header):]
	// Collection name, two timestamps, lock flags and timeout precede the KDF.
	if !readKeyringString(&s) || !s.Skip(24) || !s.ReadUint32(&k.rounds) || k.rounds == 0 || k.rounds > 1_000_000 {
		return k, invalid
	}
	if !s.ReadBytes(&k.salt, 8) || !s.Skip(16) || !s.ReadUint32(&items) {
		return k, invalid
	}
	for range items {
		var count uint32
		if !s.Skip(8) || !s.ReadUint32(&count) {
			return k, invalid
		}
		for range count {
			var kind uint32
			if !readKeyringString(&s) || !s.ReadUint32(&kind) {
				return k, invalid
			}
			switch kind {
			case 0:
				if !readKeyringString(&s) {
					return k, invalid
				}
			case 1:
				if !s.Skip(4) {
					return k, invalid
				}
			default:
				return k, invalid
			}
		}
	}
	if !s.ReadUint32(&size) || len(s) != int(size) || len(s) < aes.BlockSize || len(s)%aes.BlockSize != 0 {
		return k, invalid
	}
	k.ciphertext = s
	return k, nil
}

func (k loginKeyring) crypt(password, dst []byte, encrypt bool) {
	h := sha256.New()
	h.Write(password)
	h.Write(k.salt)
	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	for i := uint32(1); i < k.rounds; i++ {
		sum = sha256.Sum256(sum[:])
	}
	block, _ := aes.NewCipher(sum[:aes.BlockSize])
	if encrypt {
		cipher.NewCBCEncrypter(block, sum[aes.BlockSize:]).CryptBlocks(dst, dst)
	} else {
		cipher.NewCBCDecrypter(block, sum[aes.BlockSize:]).CryptBlocks(dst, dst)
	}
	clear(sum[:])
}

func (k loginKeyring) decrypt(password []byte) ([]byte, bool) {
	plain := bytes.Clone(k.ciphertext)
	k.crypt(password, plain, false)
	check := md5.Sum(plain[md5.Size:])
	if !hmac.Equal(plain[:md5.Size], check[:]) {
		clear(plain)
		return nil, false
	}
	return plain, true
}

// A lost SSH acknowledgement can be retried using the new password. Neither
// password crosses the transport during conversion, only GNOME ciphertext.
func rewrapLoginKeyring(raw, old, next []byte) ([]byte, error) {
	out := bytes.Clone(raw)
	k, err := parseLoginKeyring(out)
	if err != nil {
		return nil, err
	}
	if plain, ok := k.decrypt(next); ok {
		clear(plain)
		return nil, nil
	}
	plain, ok := k.decrypt(old)
	if !ok {
		return nil, errors.New("已有 Desktop 密钥环无法用原账户解锁，原文件已保留")
	}
	defer clear(plain)
	if _, err = rand.Read(k.salt); err != nil {
		return nil, err
	}
	copy(k.ciphertext, plain)
	k.crypt(next, k.ciphertext, true)
	check, ok := k.decrypt(next)
	defer clear(check)
	if !ok || !bytes.Equal(check, plain) {
		return nil, errors.New("无法验证新 Desktop 密钥环")
	}
	return out, nil
}

type keyringTransfer func(ctx context.Context, scope, expected string, replacement []byte) ([]byte, error)

func (s *Server) desktopPassword(ctx context.Context, scope string) ([]byte, error) {
	return s.account.desktopKey(ctx, scope, s.transferDesktopKeyring, s.keyringHistory)
}

func (s *Server) transferDesktopKeyring(ctx context.Context, scope, expected string, next []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if !validKeyringScope(scope) {
		return nil, errors.New("Desktop 密钥环作用域无效")
	}
	unit := "cage-claude-desktop"
	if _, id, ok := strings.Cut(scope, ":"); ok {
		unit = "desktop-" + id
	}
	cmd := cage.WithDesktopLifecycle("set -eu\ncage_lock_desktop " + shellescape.Quote(unit) + " migrate\ncd / && exec " + shellescape.QuoteCommand([]string{"/usr/bin/python3", "-I", "-c", desktopKeyringIO, scope, expected}))
	out, message, err := s.link().QuickInput(ctx, cmd, next, keyringLimit+256)
	if err != nil {
		if strings.Contains(message, "CAGE_KEYRING_CONFLICT") {
			return nil, errors.New("Desktop 密钥环仍被占用或发生并发保存。请先关闭使用它的程序，核对冲突版本后重试；宿主仍保留迁移凭据")
		}
		return nil, errors.New("无法确认 Desktop 密钥环已安全落盘，请关闭使用它的程序后重试。迁移凭据仍保留在宿主机")
	}
	return out, nil
}

type keyringHistory func(context.Context, string, string) (keyringInventory, error)

func (a *localAccount) desktopKey(ctx context.Context, scope string, transfer keyringTransfer, history keyringHistory) ([]byte, error) {
	var key []byte
	err := host.WithPrivateLock(a.path+".desktop-history.lock", func() (err error) {
		key, err = a.migrateActiveDesktop(ctx, scope, transfer, history)
		return err
	})
	return key, err
}

func (a *localAccount) migrateActiveDesktop(ctx context.Context, scope string, transfer keyringTransfer, history keyringHistory) ([]byte, error) {
	a.mu.Lock()
	var retired, key []byte
	var epoch context.Context
	var checkHistory bool
	err := a.withDiskRecord(func() error {
		var err error
		key, err = a.scopedKeyLocked(scope)
		if err != nil {
			return err
		}
		epoch = a.epoch
		if m := a.record.DesktopMigration; m != nil {
			checkHistory = len(m.Pending) == 0 || m.InventoryPending
			if !slices.Contains(m.Settled, scope) {
				if scope != "default" && !slices.Contains(m.Known, scope) {
					scopes, err := legacyDesktopScopes(filepath.Dir(a.path))
					if err != nil {
						return err
					}
					if !slices.Contains(scopes, scope) {
						return errors.New("Desktop 身份尚未在宿主登记，已保留迁移凭据")
					}
				}
				retired, err = openAccountData(a.key, retiredDomain, m.Retired)
			}
		}
		return err
	})
	a.mu.Unlock()
	if err != nil {
		clear(key)
		return nil, err
	}
	if retired == nil && !checkHistory {
		return key, nil
	}
	defer clear(retired)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	stop := context.AfterFunc(epoch, cancel)
	defer stop()
	if retired != nil {
		err = migrateDesktopKeyring(ctx, scope, retired, key, transfer)
	}
	if err == nil {
		// A history-only probe cannot attest that this particular collection
		// was converted or durably absent.
		settled := ""
		if retired != nil {
			settled = scope
		}
		err = a.settleDesktopScope(ctx, epoch, settled, history)
	}
	if err != nil {
		clear(key)
		return nil, err
	}
	return key, nil
}

// Every reply is issued after file and directory fsync. Bind it to the scope,
// the opened file identity, and the digest of the exact ciphertext returned.
func keyringReceipt(scope string, wire []byte) (token string, raw []byte, err error) {
	header, raw, ok := bytes.Cut(wire, []byte{'\n'})
	if ok && len(header) < 256 {
		token, ok = strings.CutPrefix(string(header), "CAGE-KEYRING/2 "+scope+" ")
		if ok && token == "absent" && len(raw) == 0 {
			return token, nil, nil
		}
		id, sum, found := strings.Cut(token, ".")
		if ok && found && validClaudeSubject(id) && len(raw) > 0 && len(raw) <= keyringLimit {
			digest := sha256.Sum256(raw)
			if sum == hex.EncodeToString(digest[:]) {
				return token, raw, nil
			}
		}
	}
	return "", nil, errors.New("缺少有效的 Desktop 密钥环持久化回执")
}

func migrateDesktopKeyring(ctx context.Context, scope string, retired, key []byte, transfer keyringTransfer) error {
	out, err := transfer(ctx, scope, "read", nil)
	if err != nil {
		return err
	}
	token, original, err := keyringReceipt(scope, out)
	if err != nil || token == "absent" {
		return err
	}
	next, err := rewrapLoginKeyring(original, retired, key)
	if err != nil || next == nil {
		return err
	}
	out, err = transfer(ctx, scope, token, next)
	if err != nil {
		return err
	}
	_, stored, err := keyringReceipt(scope, out)
	if err != nil {
		return err
	}
	if !bytes.Equal(stored, next) {
		return errors.New("客机密钥环写后校验失败")
	}
	return nil
}

func (s *Server) confirmDesktopDeletion(ctx context.Context, scope string) error {
	a := s.account
	return host.WithPrivateLock(a.path+".desktop-history.lock", func() error {
		return s.confirmDesktopAbsent(ctx, scope)
	})
}

func (s *Server) confirmDesktopAbsent(ctx context.Context, scope string) error {
	a := s.account
	a.mu.Lock()
	pending := a.record != nil && a.record.DesktopMigration != nil && slices.Contains(a.record.DesktopMigration.Pending, scope)
	epoch := a.epoch
	a.mu.Unlock()
	if !pending {
		return nil
	}
	out, err := s.transferDesktopKeyring(ctx, scope, "read", nil)
	if err != nil {
		return err
	}
	token, _, err := keyringReceipt(scope, out)
	if err != nil {
		return err
	}
	if token != "absent" {
		return errors.New("删除后仍存在 Desktop 密钥环，已保留迁移凭据")
	}
	return a.settleDesktopScope(ctx, epoch, scope, s.keyringHistory)
}

// The history lock spans the Guest receipt and the host commit. An explicit
// restore uses the same lock and first journals every returning legacy scope.
func (a *localAccount) settleDesktopScope(ctx, epoch context.Context, scope string, history keyringHistory) error {
	a.mu.Lock()
	if a.record == nil || a.record.DesktopMigration == nil || a.epoch != epoch || epoch == nil || epoch.Err() != nil {
		a.mu.Unlock()
		return errors.New("账户已锁定或迁移代际已更新")
	}
	m := *a.record.DesktopMigration
	m.Pending = slices.DeleteFunc(slices.Clone(m.Pending), func(v string) bool { return v == scope })
	if scope != "" {
		m.Settled = mergeKeyringScopes(m.Settled, scope)
		m.Known = mergeKeyringScopes(m.Known, scope)
	}
	generation := a.batchGenerationLocked()
	a.mu.Unlock()

	retire := false
	if len(m.Pending) == 0 || m.InventoryPending {
		if history != nil {
			inventory, err := history(ctx, generation, "")
			if err != nil {
				return err
			}
			if err := m.recordInventory(filepath.Dir(a.path), generation, inventory); err != nil {
				return err
			}
		} else if m.ActiveCleanGeneration != generation && !m.InventoryPending {
			return errors.New("未确认历史恢复批次，已保留迁移凭据")
		}
		if m.ActiveCleanGeneration == generation && !m.InventoryPending && len(m.Pending) == 0 {
			var catalogErr error
			retire, catalogErr = hostArchivesClean(filepath.Dir(a.path), generation)
			if catalogErr != nil {
				retire = false
				diagnostics.Log("warn", "desktop-keyring", "无法核实整机归档，已保留迁移凭据："+catalogErr.Error())
			} else if !retire && scope != "" {
				diagnostics.Log("info", "desktop-keyring", "历史环境仍有待核验的密钥环，已保留迁移凭据")
			}
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.epoch != epoch || epoch.Err() != nil {
		return errors.New("账户已锁定，请重新登录")
	}
	r := *a.record
	r.DesktopMigration = &m
	if retire {
		r.DesktopMigration = nil
	} else {
		prev := a.record.DesktopMigration
		if prev.ActiveCleanGeneration == m.ActiveCleanGeneration && prev.InventoryPending == m.InventoryPending &&
			slices.Equal(prev.Pending, m.Pending) && slices.Equal(prev.Settled, m.Settled) && slices.Equal(prev.Known, m.Known) {
			return a.withDiskRecord(func() error { return nil })
		}
	}
	return a.saveRecord(&r)
}

// Both archive issuance and retirement require the same complete guest receipt.
func (m *desktopMigration) recordInventory(dir, generation string, inventory keyringInventory) error {
	m.ActiveCleanGeneration, m.InventoryPending = "", true
	if inventory.ActiveScopes == nil {
		return nil
	}
	registered, err := legacyDesktopScopes(dir)
	if err != nil {
		return err
	}
	if m.reconcileActiveScopes(inventory.ActiveScopes, registered) && len(m.Pending) == 0 && len(inventory.Scopes) == 0 {
		m.InventoryVersion, m.InventoryPending, m.ActiveCleanGeneration = 2, false, generation
	}
	return nil
}

// Return whether the host has durably settled every guest-reported collection.
func (m *desktopMigration) reconcileActiveScopes(active, registered []string) bool {
	allowed := mergeKeyringScopes(registered, m.Known...)
	settled := mergeKeyringScopes(m.Settled)
	var discovered []string
	allSettled := true
	for _, scope := range active {
		_, known := slices.BinarySearch(allowed, scope)
		_, done := slices.BinarySearch(settled, scope)
		if !known && scope != "default" {
			// Preserve the envelope for later re-registration. An unknown
			// guest identity never becomes a host-authorized one here.
			allSettled = false
		} else if !done {
			allSettled = false
			discovered = append(discovered, scope)
		}
	}
	m.Pending = mergeKeyringScopes(m.Pending, discovered...)
	m.Known = mergeKeyringScopes(m.Known, discovered...)
	return allSettled
}

func mergeKeyringScopes(scopes []string, add ...string) []string {
	merged := append(slices.Clone(scopes), add...)
	slices.Sort(merged)
	return slices.Compact(merged)
}
