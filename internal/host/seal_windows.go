package host

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"golang.org/x/sys/windows"
	"runtime"
	"unsafe"
)

type systemProtector struct{}

func (systemProtector) Backend() string { return "dpapi-user" }
func (systemProtector) Seal(purpose string, plain []byte) ([]byte, error) {
	// DPAPI can ignore trailing bytes. Keep a fresh authentication key
	// inside each DPAPI payload and authenticate its exact external framing.
	inner := make([]byte, sha256.Size+len(plain))
	defer clear(inner)
	key := inner[:sha256.Size]
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	copy(inner[sha256.Size:], plain)
	encrypted, err := dpapi(purpose, inner, true)
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(encrypted)
	return mac.Sum(encrypted), nil
}
func (systemProtector) Open(purpose string, data []byte) ([]byte, error) {
	if len(data) <= sha256.Size {
		return nil, ErrSealedRecord
	}
	body, tag := data[:len(data)-sha256.Size], data[len(data)-sha256.Size:]
	inner, err := dpapi(purpose, body, false)
	if err != nil {
		return nil, err
	}
	defer clear(inner)
	if len(inner) < sha256.Size {
		return nil, ErrSealedRecord
	}
	mac := hmac.New(sha256.New, inner[:sha256.Size])
	mac.Write(body)
	if !hmac.Equal(mac.Sum(nil), tag) {
		return nil, ErrSealedRecord
	}
	return bytes.Clone(inner[sha256.Size:]), nil
}
func dpapi(purpose string, data []byte, protect bool) ([]byte, error) {
	if uint64(len(data)) > 1<<32-1 {
		return nil, ErrSealedRecord
	}
	salt := []byte(purpose)
	defer clear(salt)
	in := windows.DataBlob{Size: uint32(len(data)), Data: unsafe.SliceData(data)}
	entropy := windows.DataBlob{Size: uint32(len(salt)), Data: unsafe.SliceData(salt)}
	var out windows.DataBlob
	var err error
	if protect {
		err = windows.CryptProtectData(&in, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	runtime.KeepAlive(data)
	runtime.KeepAlive(salt)
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	buf := unsafe.Slice(out.Data, out.Size)
	defer clear(buf)
	return append([]byte(nil), buf...), nil
}
