package workbench

import (
	"context"
	"errors"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const vaultDomain = "Cage password vault v1"
const vaultLimit = 4 << 20

type vaultEntry struct {
	ID       string `json:"id"`
	Origin   string `json:"origin"`
	Username string `json:"username"`
	Password string `json:"password,omitempty"`
	Updated  string `json:"updated"`
}
type vaultData struct {
	Entries        []vaultEntry      `json:"entries"`
	Blocked        []string          `json:"blocked"`
	GuestPasswords map[string]string `json:"guest_passwords,omitempty"`
}
type vaultEnvelope struct {
	Version int    `json:"version"`
	Nonce   []byte `json:"nonce"`
	Data    []byte `json:"data"`
}

func vaultOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "\x00\r\n") || len(raw) > 4096 {
		return "", errors.New("密码保险箱只支持 HTTPS 网站地址")
	}
	host := strings.ToLower(u.Host)
	if u.Port() == "443" {
		host = strings.TrimSuffix(host, ":443")
	}
	return "https://" + host, nil
}

// The account mutex serializes vault transactions with lock/password changes.
// No decrypted database or derived key is retained between requests.
func (a *localAccount) withVault(ctx context.Context, mutate bool, fn func(*vaultData) error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.key) != 32 || ctx.Err() != nil {
		return errors.New("请先解锁 Cage")
	}
	return a.withDiskRecord(func() error {
		db := vaultData{Entries: []vaultEntry{}, Blocked: []string{}}
		if err := vaultFile.read(filepath.Dir(a.path), a.key, &db); err != nil {
			return err
		}
		if err := fn(&db); err != nil || !mutate {
			return err
		}
		if ctx.Err() != nil {
			return errors.New("操作已取消")
		}
		return vaultFile.save(filepath.Dir(a.path), a.key, db)
	})
}

func (db *vaultData) save(entry vaultEntry) error {
	origin, err := vaultOrigin(entry.Origin)
	if err != nil {
		return err
	}
	entry.Origin = origin
	if len(entry.Username) > 1024 || len(entry.Password) > 8192 || strings.ContainsAny(entry.Username, "\x00\r\n") {
		return errors.New("账号或密码过长或无效")
	}
	index := -1
	for i, old := range db.Entries {
		if old.ID == entry.ID && entry.ID != "" {
			index = i
		}
		if old.Origin == origin && old.Username == entry.Username && old.ID != entry.ID {
			return errors.New("此网站已有同名账号，请编辑已有记录")
		}
	}
	if entry.ID != "" && index < 0 {
		return errors.New("密码记录不存在，请刷新后重试")
	}
	if index >= 0 && entry.Password == "" {
		entry.Password = db.Entries[index].Password
	}
	if entry.Password == "" {
		return errors.New("请输入密码")
	}
	entry.Updated = time.Now().UTC().Format(time.RFC3339)
	if index >= 0 {
		db.Entries[index] = entry
	} else {
		entry.ID = randomToken()
		db.Entries = append(db.Entries, entry)
	}
	db.Blocked = slices.DeleteFunc(db.Blocked, func(s string) bool { return s == origin })
	return nil
}

// Reauthentication does not rotate the access epoch or enable automatic login.
func (a *localAccount) verifyVaultPassword(password string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.record != nil && a.record.TrustedDevice != "" {
		return errors.New("查看或复制密码前，请在本机的「设置 → 账户」设置密码")
	}
	if len(a.key) != 32 {
		return errors.New("请先解锁 Cage")
	}
	if time.Now().Before(a.nextAttempt) {
		return errors.New("请稍后再试")
	}
	key, err := openAccountKey(a.record, password)
	defer clear(key)
	if err != nil {
		a.nextAttempt = time.Now().Add(time.Second)
		return err
	}
	a.nextAttempt = time.Time{}
	return nil
}
