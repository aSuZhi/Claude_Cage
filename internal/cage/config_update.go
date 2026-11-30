package cage

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"reflect"

	"github.com/Lee-xeo/Claude-Cage/internal/host"
)

// ConfigUpdate holds the original on-disk representation for one lifecycle
// transaction. Restore compares the exact bytes published by that transaction.
type ConfigUpdate struct {
	path          string
	previous      Config
	before, after []byte
}

// ProxyConfigBaseline captures the exact main file before changing a node
// generation, including an old reference that only LoadForProxyRepair can read.
type ProxyConfigBaseline struct {
	path     string
	previous Config
	digest   [32]byte
}

func CaptureProxyConfig(path string, previous Config) (ProxyConfigBaseline, error) {
	var digest [32]byte
	effective, err := loadConfigFile(path, true, &digest)
	if err != nil {
		return ProxyConfigBaseline{}, err
	}
	if !reflect.DeepEqual(effective, previous) {
		return ProxyConfigBaseline{}, host.ErrStoreChanged
	}
	return ProxyConfigBaseline{path: path, previous: previous, digest: digest}, nil
}

func (b ProxyConfigBaseline) Save(next Config) (ConfigUpdate, error) {
	return saveConfigIfCurrent(b.path, b.previous, next, &b.digest)
}

// SaveConfigIfCurrent compares only the fields stored in config.json. DNS
// sidecars, guest identity and workbench preferences have their own owners.
func SaveConfigIfCurrent(path string, previous, next Config) (ConfigUpdate, error) {
	return saveConfigIfCurrent(path, previous, next, nil)
}

func saveConfigIfCurrent(path string, previous, next Config, digest *[32]byte) (update ConfigUpdate, err error) {
	old, err := previous.ForStorage()
	if err != nil {
		return update, err
	}
	old.GuestProfile, old.DNS, old.TLSClientHelloSplit = nil, DNSOptions{}, false
	old.ExitPolicy = old.ExitPolicy.Normalized()
	disk, err := next.ForStorage()
	if err != nil {
		return update, err
	}
	err = host.WithPrivateLock(path+".lock", func() error {
		before, err := readConfigBytes(path)
		if err != nil {
			return err
		}
		current, err := decodeConfig(before)
		if err != nil {
			return err
		}
		current.ExitPolicy = current.ExitPolicy.Normalized()
		if digest != nil && sha256.Sum256(before) != *digest || digest == nil && current != old {
			return host.ErrStoreChanged
		}
		if err := checkConfigReference(path, next, disk); err != nil {
			return err
		}
		after, err := json.MarshalIndent(disk, "", "  ")
		if err != nil {
			return err
		}
		after = append(after, '\n')
		if currentDisk, err := current.ForStorage(); err != nil {
			return err
		} else if current.ProxyURL != currentDisk.ProxyURL {
			// An unresolved legacy plaintext endpoint is never republished.
			clear(before)
			before, err = json.MarshalIndent(old, "", "  ")
			if err != nil {
				return err
			}
			before = append(before, '\n')
		}
		replaced, err := replaceConfigBytesWithResult(path, disk, after)
		if replaced {
			update = ConfigUpdate{path: path, previous: previous, before: before, after: after}
		}
		return err
	})
	return update, err
}

// Restore is called after the node envelope has been conditionally restored.
// A failed write may have returned an error after publishing the replacement.
func (u ConfigUpdate) Restore() error {
	if u.path == "" {
		return nil
	}
	return host.WithPrivateLock(u.path+".lock", func() error {
		raw, err := readConfigBytes(u.path)
		if err != nil {
			return err
		}
		if bytes.Equal(raw, u.before) {
			return nil
		}
		if !bytes.Equal(raw, u.after) {
			return host.ErrStoreChanged
		}
		disk, err := u.previous.ForStorage()
		if err != nil {
			return err
		}
		if err := checkConfigReference(u.path, u.previous, disk); err != nil {
			return err
		}
		original, err := decodeConfig(u.before)
		if err != nil {
			return err
		}
		return replaceConfigBytes(u.path, original, u.before)
	})
}
