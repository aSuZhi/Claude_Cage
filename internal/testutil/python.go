// Package testutil provides local interpreters for integration tests.
package testutil

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Python3 returns a verified interpreter, including installations reached via py -3.
func Python3(t testing.TB) string {
	t.Helper()
	names := []string{"python3", "python"}
	if runtime.GOOS == "windows" {
		names = append(names, "py")
	}
	for _, name := range names {
		for _, directory := range filepath.SplitList(os.Getenv("PATH")) {
			if !filepath.IsAbs(directory) || runtime.GOOS == "windows" && strings.EqualFold(filepath.Base(directory), "WindowsApps") {
				continue
			}
			path, err := exec.LookPath(filepath.Join(directory, name))
			if err != nil {
				continue
			}
			args := []string{"-I", "-S", "-c", "import json,sys; assert sys.version_info.major == 3; print(json.dumps(sys.executable))"}
			if name == "py" {
				args = append([]string{"-3"}, args...)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			out, err := exec.CommandContext(ctx, path, args...).Output()
			cancel()
			var real string
			if err == nil && json.Unmarshal(out, &real) == nil && filepath.IsAbs(real) {
				return real
			}
		}
	}
	t.Skip("an installed Python 3 interpreter is required")
	return ""
}
