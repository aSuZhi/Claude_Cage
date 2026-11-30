package workbench

import (
	"bytes"
	"golang.org/x/sys/unix"
)

func nativeParentImage(pid int) string {
	b, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil || len(b) < 5 {
		return ""
	}
	name, _, ok := bytes.Cut(b[4:], []byte{0})
	if !ok {
		return ""
	}
	return string(name)
}
