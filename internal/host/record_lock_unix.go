//go:build !windows

package host

import (
	"os"
	"syscall"
)

func lockRecord(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX) }
func unlockRecord(f *os.File)     { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }

func checkSecretHandle(_ *os.File, info os.FileInfo) error {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || uint32(os.Geteuid()) != st.Uid || info.Mode().Perm() != 0600 {
		return ErrSealedRecord
	}
	return nil
}

func OpenSharedRead(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}

func SharingConflict(error) bool { return false }
