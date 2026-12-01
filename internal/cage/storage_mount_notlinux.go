//go:build !linux

package cage

import (
	"os"
	"strings"
)

// Directory IDs on these platforms start with the volume or device number.
func backupMountID(f *os.File) (string, error) {
	id, err := storageDirectoryID(f)
	volume, _, _ := strings.Cut(id, ":")
	return volume, err
}
