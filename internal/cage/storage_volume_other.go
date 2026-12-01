//go:build !windows && !linux && !darwin

package cage

import (
	"errors"
	"syscall"
)

func storageChangeTime(*syscall.Stat_t) int64 { return 0 }

func localStorageVolume(string) error { return errors.New("此平台不支持自定义环境存储") }
