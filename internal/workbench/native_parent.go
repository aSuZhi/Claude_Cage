package workbench

import (
	"os"
	"path/filepath"
	"runtime"
)

func nativeParent(pid int) bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return false
	}
	dir := filepath.Dir(exe)
	var installed string
	switch runtime.GOOS {
	case "windows":
		installed = filepath.Join(dir, "..", "Cage.exe")
	case "darwin":
		installed = filepath.Join(dir, "..", "MacOS", "Cage")
	case "linux":
		installed = filepath.Join(dir, "cage-desktop")
	default:
		return false
	}
	expected, err := os.Stat(installed)
	if err != nil || !expected.Mode().IsRegular() {
		return false
	}
	actual, err := os.Stat(nativeParentImage(pid))
	return err == nil && os.SameFile(expected, actual)
}
