package cage

import (
	"errors"
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func storageChangeTime(st *syscall.Stat_t) int64 { return st.Ctim.Nano() }

func backupMountID(f *os.File) (string, error) {
	var st unix.Statx_t
	if err := unix.Statx(int(f.Fd()), "", unix.AT_EMPTY_PATH, unix.STATX_MNT_ID, &st); err != nil {
		return "", err
	}
	if st.Mask&unix.STATX_MNT_ID == 0 {
		return "", errors.New("无法核验存储备份的挂载身份")
	}
	return fmt.Sprint(st.Mnt_id), nil
}

func localStorageVolume(path string) error {
	var info unix.Statfs_t
	if err := unix.Statfs(path, &info); err != nil {
		return err
	}
	// Only admit filesystems with local disk, private mode and sparse-file
	// semantics. FUSE in particular may represent a remote mount.
	switch uint32(info.Type) {
	case unix.EXT4_SUPER_MAGIC, unix.XFS_SUPER_MAGIC, unix.BTRFS_SUPER_MAGIC, unix.F2FS_SUPER_MAGIC, unix.OVERLAYFS_SUPER_MAGIC, 0x2fc12fc1 /* zfs */, 0xca451a4e /* bcachefs */ :
		return nil
	}
	return errors.New("请选择支持私有权限和稀疏文件的本地磁盘（例如 ext4、XFS 或 Btrfs）")
}
