package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Lee-xeo/Claude-Cage/internal/host"
	"github.com/Lee-xeo/Claude-Cage/internal/remotelink"
)

func writeNewPrivate(path string, data []byte) error {
	if path == "" {
		return errors.New("a private output file is required")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errors.New("cannot create private output; choose a new file")
	}
	if err = host.ProtectFile(path); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		_ = os.Remove(path)
		return errors.New("could not save private output")
	}
	return nil
}

func readPrivate(path string, limit int64) ([]byte, error) {
	if err := host.CheckPrivateFile(path); err != nil {
		return nil, errors.New("missing or insecure private file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot open private file")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		clear(data)
		return nil, errors.New("private file exceeds limit or could not be read")
	}
	return data, nil
}

func identityFile(dir string) host.SecretFile {
	return host.SecretFile{Path: filepath.Join(dir, "device.seed"), Purpose: "mobilelink.cli.seed.v1", Limit: ed25519.SeedSize, ValidateLegacy: func([]byte) error {
		return errors.New("旧身份需要使用 recover-identity 和独立核对的原设备指纹恢复")
	}, Validate: func(b []byte) error {
		if len(b) != ed25519.SeedSize {
			return errors.New("invalid device identity")
		}
		return nil
	}}
}

func identityFormat(dir string) host.SecretFile {
	return host.SecretFile{Path: filepath.Join(dir, "device.format"), Purpose: "mobilelink.cli.seed-format.v1", Limit: 80,
		Validate: func(b []byte) error {
			if !validPin(string(b)) {
				return host.ErrSealedRecord
			}
			return nil
		},
		ValidateLegacy: func([]byte) error { return host.ErrSealedRecord }}
}

func rememberSealedIdentity(dir, pin string) error {
	marker := identityFormat(dir)
	b, err := marker.Read()
	if os.IsNotExist(err) {
		if err = marker.Create([]byte(pin)); !os.IsExist(err) {
			return err
		}
		b, err = marker.Read()
	}
	if err != nil {
		return err
	}
	if string(b) != pin {
		return host.ErrSealedRecord
	}
	return nil
}

func sealedIdentity(dir string, seed []byte) (*remotelink.Identity, error) {
	id, err := remotelink.IdentityFromKey(ed25519.NewKeyFromSeed(seed))
	if err != nil {
		return nil, err
	}
	if err := rememberSealedIdentity(dir, id.Pin); err != nil {
		return nil, err
	}
	return id, nil
}

func createIdentity(dir string) (*remotelink.Identity, error) {
	// Require a new directory: do not change permissions on an existing home
	// or other user-supplied directory.
	if err := os.Mkdir(dir, 0700); err != nil {
		return nil, errors.New("identity initialization requires a new state directory in an existing parent")
	}
	if err := host.EnsurePrivateDir(dir); err != nil {
		return nil, err
	}
	seed := make([]byte, ed25519.SeedSize)
	_, _ = rand.Read(seed)
	defer clear(seed)
	if err := identityFile(dir).Create(seed); err != nil {
		return nil, err
	}
	return sealedIdentity(dir, seed)
}

func recoverIdentity(dir, trustedPin string) error {
	if !validPin(trustedPin) {
		return errors.New("需要已独立验证的原设备指纹")
	}
	file := identityFile(dir)
	verify := func(seed []byte) error {
		if len(seed) != ed25519.SeedSize {
			return host.ErrSealedRecord
		}
		key := ed25519.NewKeyFromSeed(seed)
		defer clear(key)
		id, err := remotelink.IdentityFromKey(key)
		if err != nil || id.Pin != trustedPin {
			return host.ErrSealedRecord
		}
		return nil
	}
	file.ValidateLegacy = func(raw []byte) error {
		if _, err := identityFormat(dir).Read(); !os.IsNotExist(err) {
			return host.ErrSealedRecord
		}
		return verify(raw)
	}
	seed, err := file.Read()
	if err != nil {
		return err
	}
	defer clear(seed)
	if err := verify(seed); err != nil {
		return err
	}
	return rememberSealedIdentity(dir, trustedPin)
}

func loadIdentity(dir string) (*remotelink.Identity, error) {
	seed, err := identityFile(dir).Read()
	if err != nil {
		return nil, err
	}
	defer clear(seed)
	if len(seed) != ed25519.SeedSize {
		return nil, errors.New("invalid device identity; preserve its state directory")
	}
	return sealedIdentity(dir, seed)
}

func validPin(value string) bool {
	s, ok := strings.CutPrefix(value, "sha256:")
	b, err := base64.StdEncoding.DecodeString(s)
	return ok && err == nil && len(b) == 32 && base64.StdEncoding.EncodeToString(b) == s
}

func trust(dir, pin string) error {
	if !validPin(pin) {
		return errors.New("invalid verified peer fingerprint")
	}
	identity, err := loadIdentity(dir)
	if err != nil {
		return err
	}
	if pin == identity.Pin {
		return errors.New("peer fingerprint must identify a different device")
	}
	return writeNewPrivate(filepath.Join(dir, "trusted-peer"), []byte(pin))
}

func trustedPeer(dir string) (string, error) {
	b, err := readPrivate(filepath.Join(dir, "trusted-peer"), 256)
	if err != nil || !validPin(string(b)) {
		return "", errors.New("register an independently verified peer fingerprint first")
	}
	return string(b), nil
}
