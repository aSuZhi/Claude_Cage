package workbench

import (
	"os"
	"strconv"
)

func nativeParentImage(pid int) string {
	s, _ := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
	return s
}
