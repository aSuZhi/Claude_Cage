package hostbridge

import (
	"cmp"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// pluginEnv does not consult shell startup files or inherit the user's PATH.
// The bundled Python server needs neither a user profile nor proxy credentials.
func pluginEnv() []string {
	if runtime.GOOS != "windows" {
		return []string{"PATH=/usr/bin:/bin:/usr/local/bin:/opt/homebrew/bin", "LANG=C", "TMPDIR=" + os.TempDir()}
	}
	root := os.Getenv("SystemRoot")
	dirs := []string{filepath.Join(root, "System32"), root}
	var pythonDirs []string
	for _, base := range []string{os.Getenv("ProgramFiles"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Python")} {
		if !filepath.IsAbs(base) {
			continue
		}
		paths, _ := filepath.Glob(filepath.Join(base, "Python3*"))
		pythonDirs = append(pythonDirs, paths...)
	}
	sortPythonDirs(pythonDirs)
	dirs = append(dirs, pythonDirs...)
	return []string{"SystemRoot=" + root, "WINDIR=" + root, "PATH=" + strings.Join(dirs, ";"),
		"TEMP=" + os.TempDir(), "TMP=" + os.TempDir()}
}

// The Windows installer names its directories Python39, Python312, etc.
func sortPythonDirs(paths []string) {
	minor := func(path string) int {
		digits, ok := strings.CutPrefix(filepath.Base(path), "Python3")
		digits = strings.TrimPrefix(digits, ".")
		// Official installers can append an architecture or free-threaded suffix.
		for _, suffix := range []string{"-arm64", "-32", "-64"} {
			digits = strings.TrimSuffix(digits, suffix)
		}
		digits = strings.TrimSuffix(digits, "t")
		if !ok || digits == "" || strings.Trim(digits, "0123456789") != "" {
			return -1
		}
		n, err := strconv.Atoi(digits)
		if err != nil {
			return -1
		}
		return n
	}
	slices.SortStableFunc(paths, func(a, b string) int {
		return cmp.Compare(minor(b), minor(a))
	})
}
