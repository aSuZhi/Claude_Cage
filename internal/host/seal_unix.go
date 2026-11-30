//go:build !windows

package host

import (
	"crypto/sha256"
	"crypto/subtle"
)

// This portable backend provides format/integrity checks. Confidentiality is
// provided by owner-only POSIX permissions, not by a key stored beside the file.
type systemProtector struct{}

func (systemProtector) Backend() string { return "posix-private" }
func (systemProtector) Seal(purpose string, plain []byte) ([]byte, error) {
	h := sha256.New()
	h.Write([]byte(purpose))
	h.Write(plain)
	return append(h.Sum(nil), plain...), nil
}
func (systemProtector) Open(purpose string, b []byte) ([]byte, error) {
	if len(b) < sha256.Size {
		return nil, ErrSealedRecord
	}
	plain := b[sha256.Size:]
	h := sha256.New()
	h.Write([]byte(purpose))
	h.Write(plain)
	if subtle.ConstantTimeCompare(h.Sum(nil), b[:sha256.Size]) != 1 {
		return nil, ErrSealedRecord
	}
	return append([]byte(nil), plain...), nil
}
