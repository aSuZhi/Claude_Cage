//go:build !windows

package workbench

import (
	"context"
	"errors"
	"net/url"
	"os/exec"
	"path/filepath"
	"runtime"
)

func hostRevealCommand(ctx context.Context, platform, path string) *exec.Cmd {
	if platform == "darwin" {
		return exec.CommandContext(ctx, "/usr/bin/open", "-R", "--", path)
	}
	uri := (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
	return exec.CommandContext(ctx, "gdbus", "call", "--session", "--dest", "org.freedesktop.FileManager1", "--object-path", "/org/freedesktop/FileManager1", "--method", "org.freedesktop.FileManager1.ShowItems", "[\""+uri+"\"]", "")
}

func revealHostFile(ctx context.Context, path string) error {
	if err := hostRevealCommand(ctx, runtime.GOOS, path).Run(); err == nil {
		return nil
	}
	return errors.New("无法在文件管理器中定位此项目，请检查桌面环境和文件权限")
}
