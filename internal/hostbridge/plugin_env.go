package hostbridge

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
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
	for _, base := range []string{os.Getenv("ProgramFiles"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Python")} {
		if !filepath.IsAbs(base) {
			continue
		}
		paths, _ := filepath.Glob(filepath.Join(base, "Python3*"))
		slices.Sort(paths)
		slices.Reverse(paths)
		dirs = append(dirs, paths...)
	}
	return []string{"SystemRoot=" + root, "WINDIR=" + root, "PATH=" + strings.Join(dirs, ";"),
		"TEMP=" + os.TempDir(), "TMP=" + os.TempDir()}
}
