package cage

import (
	"bytes"
	"encoding/json"

	"github.com/Lee-xeo/Claude-Cage/internal/host"
)

// ConfigUpdate holds the original on-disk representation for one lifecycle
// transaction. Restore compares the exact bytes published by that transaction.
type ConfigUpdate struct {
	path          string
	previous      Config
	before, after []byte
}

// SaveConfigIfCurrent compares only the fields stored in config.json. DNS
// sidecars, guest identity and workbench preferences have their own owners.
func SaveConfigIfCurrent(path string, previous, next Config) (update ConfigUpdate, err error) {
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
		if current != old {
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
		update = ConfigUpdate{path: path, previous: previous, before: before, after: after}
		return replaceConfigBytes(path, disk, after)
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
		return replaceConfigBytes(u.path, disk, u.before)
	})
}
