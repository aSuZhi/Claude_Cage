package host

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"github.com/Lee-xeo/Claude-Cage/internal/durable"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

func EnsureSecretDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return errors.New("私有目录不能是链接")
	}
	return protectSecret(path, true)
}
func ProtectSecretFile(path string) error { return protectSecret(path, false) }

// Stable sibling lock files are never renamed with the record. All writers and
// migration readers therefore serialize across processes and atomic replacements.
func WithPrivateLock(path string, fn func() error) error {
	if err := EnsureSecretDir(filepath.Dir(path)); err != nil {
		return err
	}
	if st, err := os.Lstat(path); err == nil && !st.Mode().IsRegular() {
		return ErrSealedRecord
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	opened, e := f.Stat()
	current, e2 := os.Lstat(path)
	if e != nil || e2 != nil || !current.Mode().IsRegular() || !os.SameFile(opened, current) {
		return ErrSealedRecord
	}
	if err = ProtectSecretFile(path); err != nil {
		return err
	}
	if err = lockRecord(f); err != nil {
		return err
	}
	defer unlockRecord(f)
	return fn()
}

// ErrPrivateFileReplaced means the name changed while opening the private record.
var ErrPrivateFileReplaced = errors.New("private file changed during open")

func ReadPrivateBytes(path string, limit int) ([]byte, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, ErrSealedRecord
	}
	f, err := OpenSharedRead(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	now, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !os.SameFile(st, now) {
		return nil, ErrPrivateFileReplaced
	}
	if !now.Mode().IsRegular() {
		return nil, ErrSealedRecord
	}
	if !st.Mode().IsRegular() || st.Size() > int64(limit) || (runtime.GOOS != "windows" && st.Mode().Perm() != 0600) {
		return nil, ErrSealedRecord
	}
	if err := checkSecretHandle(f, st); err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		clear(b)
		return nil, err
	}
	if len(b) > limit {
		clear(b)
		return nil, ErrSealedRecord
	}
	return b, err
}

// ReplacePrivate publishes only bytes that pass verification after closing and
// reopening the staging file on the destination filesystem.
func ReplacePrivate(path string, data []byte, verify func([]byte) error) error {
	_, err := ReplacePrivateWithResult(path, data, verify)
	return err
}

// ReplacePrivateWithResult reports publication even when the subsequent directory flush fails.
func ReplacePrivateWithResult(path string, data []byte, verify func([]byte) error) (bool, error) {
	dir := filepath.Dir(path)
	if err := EnsureSecretDir(dir); err != nil {
		return false, err
	}
	f, err := os.CreateTemp(dir, ".cage-private-*")
	if err != nil {
		return false, err
	}
	temp := f.Name()
	defer os.Remove(temp)
	if err = ProtectSecretFile(temp); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return false, err
	}
	check, err := ReadPrivateBytes(temp, len(data))
	if err != nil {
		return false, err
	}
	defer clear(check)
	if !bytes.Equal(check, data) {
		return false, ErrSealedRecord
	}
	if verify != nil {
		if err := verify(check); err != nil {
			return false, err
		}
	}
	if err = durable.ReplaceFile(temp, path); err != nil {
		return false, err
	}
	if err := durable.SyncDir(dir); err != nil {
		return true, fmt.Errorf("文件已替换，目录同步未确认：%w", err)
	}
	return true, nil
}

type SecretFile struct {
	Path, Purpose  string
	Limit          int
	ValidateLegacy func([]byte) error // nil permits only a validated legacy JSON object
	Validate       func([]byte) error
	Protector      Protector // nil selects the platform backend
}

func (s SecretFile) backend() Protector {
	if s.Protector != nil {
		return s.Protector
	}
	return systemProtector{}
}
func (s SecretFile) Open(envelope []byte) ([]byte, error) {
	b, err := openWith(s.backend(), s.Purpose, envelope)
	if err != nil {
		return nil, err
	}
	if len(b) > s.Limit {
		clear(b)
		return nil, ErrSealedRecord
	}
	return b, nil
}

// EnvelopeUpdate identifies the exact bytes now at Path. A published removal
// has Replaced set and a nil Wire. Durability is reported independently by err.
type EnvelopeUpdate struct {
	Replaced bool
	Wire     []byte
}

func (s SecretFile) sealAndReplace(plain []byte) (EnvelopeUpdate, error) {
	if len(plain) > s.Limit {
		return EnvelopeUpdate{}, ErrSealedRecord
	}
	if err := s.Validate(plain); err != nil {
		return EnvelopeUpdate{}, err
	}
	envelope, err := sealWith(s.backend(), s.Purpose, plain)
	if err != nil {
		return EnvelopeUpdate{}, err
	}
	replaced, err := ReplacePrivateWithResult(s.Path, envelope, func(wire []byte) error {
		read, err := s.Open(wire)
		if err != nil {
			return err
		}
		defer clear(read)
		if !bytes.Equal(read, plain) {
			return ErrSealedRecord
		}
		return s.Validate(read)
	})
	if !replaced {
		clear(envelope)
		return EnvelopeUpdate{}, err
	}
	return EnvelopeUpdate{Replaced: true, Wire: envelope}, err
}
func (s SecretFile) raw() ([]byte, error) { return ReadPrivateBytes(s.Path, s.Limit+64*1024) }
func isEnvelope(b []byte) bool            { return bytes.HasPrefix(b, []byte(sealMagic)) }
func (s SecretFile) ReadEnvelope() ([]byte, error) {
	if _, err := os.Stat(filepath.Dir(s.Path)); err != nil {
		return nil, err
	}
	var out []byte
	// Readers participate in the same OS lock as publishers. In particular,
	// a second launcher must not keep an old Windows record open during rename.
	err := WithPrivateLock(s.Path+".lock", func() error {
		raw, err := s.raw()
		if err != nil {
			return err
		}
		if isEnvelope(raw) {
			out = raw
			return nil
		}
		defer clear(raw)
		if err := s.checkLegacy(raw); err != nil {
			return err
		}
		update, err := s.sealAndReplace(raw)
		out = update.Wire
		return err
	})
	return out, err
}
func (s SecretFile) Read() ([]byte, error) {
	b, err := s.ReadEnvelope()
	defer clear(b)
	if err != nil {
		return nil, err
	}
	return s.Open(b)
}

func (s SecretFile) checkLegacy(raw []byte) error {
	if s.ValidateLegacy != nil {
		return s.ValidateLegacy(raw)
	}
	if trimmed := bytes.TrimSpace(raw); len(trimmed) == 0 || trimmed[0] != '{' {
		return ErrSealedRecord
	}
	return nil
}

var ErrStoreChanged = errors.New("私有记录已被其他进程更改，请重新读取后重试")

// A failed decryption never becomes permission to overwrite or delete a record.
func (s SecretFile) Save(plain []byte) error {
	wire, err := s.save(plain, nil)
	clear(wire.Wire)
	return err
}

// SaveIfCurrent compares the digest of the exact ciphertext under the publication lock.
// A zero digest denotes a previously missing record.
func (s SecretFile) SaveIfCurrent(plain []byte, expected [32]byte) ([32]byte, error) {
	wire, err := s.SaveEnvelopeIfCurrent(plain, expected)
	defer clear(wire.Wire)
	if !wire.Replaced || wire.Wire == nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(wire.Wire), err
}

// SaveEnvelopeIfCurrent returns the authenticated bytes actually published.
func (s SecretFile) SaveEnvelopeIfCurrent(plain []byte, expected [32]byte) (EnvelopeUpdate, error) {
	return s.save(plain, &expected)
}

func (s SecretFile) withCurrent(expected *[32]byte, update func(exists bool) error) error {
	return WithPrivateLock(s.Path+".lock", func() error {
		b, err := s.raw()
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		defer clear(b)
		var current [32]byte
		if err == nil {
			current = sha256.Sum256(b)
		}
		if expected != nil && current != *expected {
			return ErrStoreChanged
		}
		if err == nil {
			old := b
			if isEnvelope(b) {
				old, err = s.Open(b)
				if err != nil {
					return err
				}
				defer clear(old)
			} else if err := s.checkLegacy(b); err != nil {
				return err
			}
			if err = s.Validate(old); err != nil {
				return err
			}
		}
		return update(err == nil)
	})
}

func (s SecretFile) save(plain []byte, expected *[32]byte) (EnvelopeUpdate, error) {
	var wire EnvelopeUpdate
	err := s.withCurrent(expected, func(exists bool) error {
		if plain == nil {
			if !exists {
				return nil
			}
			if err := os.Remove(s.Path); err != nil {
				return err
			}
			wire.Replaced = true
			return durable.SyncDir(filepath.Dir(s.Path))
		}
		var err error
		wire, err = s.sealAndReplace(plain)
		return err
	})
	return wire, err
}

// RestoreEnvelopeIfCurrent republishes a previously authenticated record exactly.
// Both the current record and the staged replacement must still pass validation.
func (s SecretFile) RestoreEnvelopeIfCurrent(wire []byte, expected [32]byte) (bool, error) {
	if wire == nil {
		update, err := s.save(nil, &expected)
		return update.Replaced, err
	}
	if len(wire) > s.Limit+(64<<10) {
		return false, ErrSealedRecord
	}
	var replaced bool
	err := s.withCurrent(&expected, func(bool) error {
		var err error
		replaced, err = ReplacePrivateWithResult(s.Path, wire, func(staged []byte) error {
			plain, err := s.Open(staged)
			if err != nil {
				return err
			}
			defer clear(plain)
			return s.Validate(plain)
		})
		return err
	})
	return replaced, err
}

func (s SecretFile) Create(plain []byte) error {
	return WithPrivateLock(s.Path+".lock", func() error {
		if _, err := os.Lstat(s.Path); err == nil {
			return os.ErrExist
		} else if !os.IsNotExist(err) {
			return err
		}
		wire, err := s.sealAndReplace(plain)
		clear(wire.Wire)
		return err
	})
}
