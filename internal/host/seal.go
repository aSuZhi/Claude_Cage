package host

import (
	"bytes"
	"errors"
	"strings"
)

// Protector binds the payload to purpose. Backends return caller-owned buffers
// independent of the input; these buffers are cleared after consumption.
type Protector interface {
	Backend() string
	Seal(purpose string, plain []byte) ([]byte, error)
	Open(purpose string, data []byte) ([]byte, error)
}

const sealMagic = "CAGE-SEAL\x00"
const sealVersion = 1

var ErrSealedRecord = errors.New("私有记录无法验证或解密，请保留原件并检查系统用户和备份")

func sealHeader(p Protector, purpose string) ([]byte, error) {
	if purpose == "" || len(purpose) > 128 || strings.IndexByte(purpose, 0) >= 0 || p.Backend() == "" || len(p.Backend()) > 64 || strings.IndexByte(p.Backend(), 0) >= 0 {
		return nil, ErrSealedRecord
	}
	return []byte(sealMagic + string(byte(sealVersion)) + p.Backend() + "\x00" + purpose + "\x00"), nil
}
func sealWith(p Protector, purpose string, plain []byte) ([]byte, error) {
	h, err := sealHeader(p, purpose)
	if err != nil {
		return nil, err
	}
	b, err := p.Seal(string(h), plain)
	if err != nil {
		return nil, ErrSealedRecord
	}
	defer clear(b)
	return append(h, b...), nil
}
func openWith(p Protector, purpose string, data []byte) ([]byte, error) {
	h, err := sealHeader(p, purpose)
	if err != nil || !bytes.HasPrefix(data, h) {
		return nil, ErrSealedRecord
	}
	b, err := p.Open(string(h), data[len(h):])
	if err != nil {
		clear(b)
		return nil, ErrSealedRecord
	}
	return b, nil
}
func Seal(purpose string, plain []byte) ([]byte, error) {
	return sealWith(systemProtector{}, purpose, plain)
}
func Open(purpose string, data []byte) ([]byte, error) {
	return openWith(systemProtector{}, purpose, data)
}
