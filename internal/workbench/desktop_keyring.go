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
	"slices"
	"strings"
	"time"

	"al.essio.dev/pkg/shellescape"
	"golang.org/x/crypto/cryptobyte"
)

const keyringLimit = 16 << 20
const keyringMagic = "GnomeKeyring\n\r\x00\n"

//go:embed desktop-keyring.py
var desktopKeyringIO string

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
	return s.account.desktopKey(ctx, scope, func(ctx context.Context, scope, expected string, next []byte) ([]byte, error) {
		cmd := "cd / && exec " + shellescape.QuoteCommand([]string{"/usr/bin/python3", "-I", "-c", desktopKeyringIO, scope, expected})
		out, _, err := s.link().QuickInput(ctx, cmd, next, keyringLimit+1)
		if err != nil {
			return nil, errors.New("无法迁移 Desktop 密钥环，请先关闭该 Desktop 后重试；原登录数据可保留")
		}
		return out, nil
	})
}

func (a *localAccount) desktopKey(ctx context.Context, scope string, transfer keyringTransfer) ([]byte, error) {
	a.mu.Lock()
	var retired, key []byte
	var epoch context.Context
	err := a.withDiskRecord(func() error {
		var err error
		key, err = a.scopedKeyLocked(scope)
		if err != nil {
			return err
		}
		epoch = a.epoch
		if m := a.record.DesktopMigration; m != nil && slices.Contains(m.Pending, scope) {
			retired, err = openAccountData(a.key, retiredDomain, m.Retired)
		}
		return err
	})
	a.mu.Unlock()
	if err != nil {
		clear(key)
		return nil, err
	}
	if retired == nil {
		return key, nil
	}
	defer clear(retired)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	stop := context.AfterFunc(epoch, cancel)
	defer stop()
	err = migrateDesktopKeyring(ctx, scope, retired, key, transfer)
	if err == nil {
		a.mu.Lock()
		if a.epoch != epoch || epoch.Err() != nil {
			err = errors.New("账户已锁定，请重新登录")
		} else {
			err = a.forgetDesktopScopeLocked(scope)
		}
		a.mu.Unlock()
	}
	if err != nil {
		clear(key)
		return nil, err
	}
	return key, nil
}

// A successful read contains one status byte followed by the exact file.
// A short reply is never a receipt. Verify the republished bytes before
// removing this scope from the host's pending set.
func migrateDesktopKeyring(ctx context.Context, scope string, retired, key []byte, transfer keyringTransfer) error {
	out, err := transfer(ctx, scope, "read", nil)
	if err != nil {
		return err
	}
	if bytes.Equal(out, []byte("0")) {
		return nil
	}
	if len(out) < 2 || out[0] != '1' {
		return errors.New("客机返回的密钥环文件无效")
	}
	original := out[1:]
	next, err := rewrapLoginKeyring(original, retired, key)
	if err != nil || next == nil {
		return err
	}
	digest := sha256.Sum256(original)
	reply, err := transfer(ctx, scope, hex.EncodeToString(digest[:]), next)
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(reply, []byte("1")) || !bytes.Equal(reply[1:], next) {
		return errors.New("客机密钥环写后校验失败")
	}
	return nil
}

func (a *localAccount) forgetDesktopScope(scope string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.forgetDesktopScopeLocked(scope)
}

func (a *localAccount) forgetDesktopScopeLocked(scope string) error {
	if a.record == nil || a.record.DesktopMigration == nil {
		return nil
	}
	m := *a.record.DesktopMigration
	i := slices.Index(m.Pending, scope)
	if i < 0 {
		return nil
	}
	m.Pending = slices.Delete(slices.Clone(m.Pending), i, i+1)
	r := *a.record
	r.DesktopMigration = &m
	if len(m.Pending) == 0 {
		r.DesktopMigration = nil
	}
	if err := a.saveRecord(&r); err != nil {
		return err
	}
	a.record = &r
	return nil
}
